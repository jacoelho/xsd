package validate_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
)

// wildcardDefaultUse is one attribute use of the type of row and cell, and
// the values a document writes for it.
type wildcardDefaultUse struct {
	name       string
	declared   string
	constraint string
	fieldName  string
	written    []string
}

var wildcardDefaultUses = []wildcardDefaultUse{
	{name: "s0", declared: `name="s0" type="xs:string"`, constraint: `default="s"`, fieldName: "@s0", written: []string{"w"}},
	{name: "t:n1", declared: `name="n1" form="qualified" type="xs:int"`, constraint: `default="1"`, fieldName: "@t:n1", written: []string{"2", "x"}},
	{name: "t:f2", declared: `name="f2" form="qualified" type="xs:string"`, constraint: `fixed="f"`, fieldName: "@t:f2", written: []string{"f", "g"}},
	{name: "t:s3", declared: `name="s3" form="qualified" type="xs:string"`, constraint: `default="s"`, fieldName: "@t:s3", written: []string{"w"}},
	{name: "r4", declared: `name="r4" type="xs:IDREF"`, constraint: `default="target"`, fieldName: "@r4", written: []string{"target"}},
	{name: "s5", declared: `name="s5" type="xs:string"`, constraint: `default="s"`, fieldName: "@s5", written: []string{"w"}},
}

// wildcardDefaultSchema declares root > row* > cell*, row and cell of one type
// whose uses have a default or fixed value where valued has their bit and
// which admits any other attribute laxly, and constraints on root.
func wildcardDefaultSchema(valued int, constraints ...string) string {
	var uses strings.Builder
	for i, use := range wildcardDefaultUses {
		uses.WriteString("<xs:attribute " + use.declared)
		if valued&(1<<i) != 0 {
			uses.WriteString(" " + use.constraint)
		}
		uses.WriteString("/>")
	}
	return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" targetNamespace="urn:t" elementFormDefault="qualified">
<xs:complexType name="wide">
<xs:sequence><xs:element name="cell" type="t:wide" minOccurs="0" maxOccurs="unbounded"/></xs:sequence>` + uses.String() + `
<xs:anyAttribute processContents="lax"/>
</xs:complexType>
<xs:element name="root">
<xs:complexType>
<xs:sequence><xs:element name="row" type="t:wide" maxOccurs="unbounded"/></xs:sequence>
<xs:attribute name="id" type="xs:ID"/>
</xs:complexType>` + strings.Join(constraints, "") + `
</xs:element>
</xs:schema>`
}

// wildcardDefaultConstraint is a constraint of kind that selects row.
func wildcardDefaultConstraint(kind string, fields []string) string {
	var constraint strings.Builder
	constraint.WriteString(`<xs:` + kind + ` name="u"><xs:selector xpath="t:row"/>`)
	for _, field := range fields {
		constraint.WriteString(`<xs:field xpath="` + field + `"/>`)
	}
	constraint.WriteString("</xs:" + kind + ">")
	return constraint.String()
}

// everyNameConstraint is a constraint that selects no element and names every
// attribute of wildcardDefaultUses in a field, so that a field path of the
// schema names every default.
func everyNameConstraint() string {
	var constraint strings.Builder
	constraint.WriteString(`<xs:unique name="names"><xs:selector xpath="t:none"/>`)
	for _, use := range wildcardDefaultUses {
		constraint.WriteString(`<xs:field xpath="` + use.fieldName + `"/>`)
	}
	constraint.WriteString("</xs:unique>")
	return constraint.String()
}

// wildcardDefaultDocuments returns two documents for every choice of writing
// each use or leaving it out, with and without an attribute no use declares:
// one with the attributes on the first row, one with them on its cell.
func wildcardDefaultDocuments() []string {
	attributes := []string{"", ` undeclared="u"`}
	for _, use := range wildcardDefaultUses {
		var next []string
		for _, prefix := range attributes {
			next = append(next, prefix)
			for _, value := range use.written {
				next = append(next, fmt.Sprintf(`%s %s="%s"`, prefix, use.name, value))
			}
		}
		attributes = next
	}
	documents := make([]string, 0, 2*len(attributes))
	for _, written := range attributes {
		documents = append(documents,
			`<t:root xmlns:t="urn:t" id="target"><t:row`+written+`><t:cell/></t:row><t:row/></t:root>`,
			`<t:root xmlns:t="urn:t" id="target"><t:row><t:cell`+written+`/></t:row><t:row/></t:root>`)
	}
	return documents
}

func TestWildcardFieldReportsTheSameWhetherOrNotAFieldNamesEveryDefault(t *testing.T) {
	t.Parallel()
	documents := wildcardDefaultDocuments()
	for _, fields := range [][]string{
		{"@*"},
		{"@t:*"},
		{"t:cell/@*"},
		{".//@t:*"},
		{"@*", "@t:*"},
		{"@t:* | t:cell/@*"},
		{"@s5", "@*"},
		{"t:cell/@t:n1 | @*"},
	} {
		for _, kind := range []string{"unique", "key"} {
			t.Run(kind+" "+strings.Join(fields, ", "), func(t *testing.T) {
				t.Parallel()
				outcomes := make(map[string]struct{})
				for _, valued := range []int{0b111111, 0b000001, 0b000010, 0b000011, 0b001010, 0b010001, 0b101101, 0b001110} {
					diagnostics := func(constraints ...string) [][]selfSelectorDiagnostic {
						session, err := validate.NewSessionPool(compileSchema(t, wildcardDefaultSchema(valued, constraints...))).NewSession(validate.Options{})
						if err != nil {
							t.Fatal(err)
						}
						reported := make([][]selfSelectorDiagnostic, len(documents))
						for i, document := range documents {
							reported[i], err = selfSelectorDiagnostics(session.Validate(strings.NewReader(document)))
							if err != nil {
								t.Fatalf("valued uses %06b, %s: %v", valued, document, err)
							}
						}
						return reported
					}
					constraint := wildcardDefaultConstraint(kind, fields)
					got, want := diagnostics(constraint), diagnostics(constraint, everyNameConstraint())
					for i, document := range documents {
						if !slices.Equal(got[i], want[i]) {
							t.Fatalf("valued uses %06b, %s: diagnostics =\n%+v\nwith a field for every name\n%+v", valued, document, got[i], want[i])
						}
						outcomes[fmt.Sprint(want[i])] = struct{}{}
					}
				}
				if len(outcomes) < 2 {
					t.Fatalf("every document reports %v, want documents the fields tell apart", outcomes)
				}
			})
		}
	}
}
