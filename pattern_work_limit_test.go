package xsd_test

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func requireDiagnostic(t *testing.T, err error, code xsderrors.Code, mention string) {
	t.Helper()
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || diagnostic.Code() != code || !strings.Contains(diagnostic.Error(), mention) {
		t.Fatalf("error = %v, want %s mentioning %q", err, code, mention)
	}
}

func TestPatternLiteralIsNotCappedByStateCount(t *testing.T) {
	long := strings.Repeat("a", 150_000)
	schema := func(attr string) []byte {
		return []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="T"><xs:restriction base="xs:string"><xs:pattern value="[a-z]+"/></xs:restriction></xs:simpleType>
  <xs:element name="root" type="T" ` + attr + `/>
</xs:schema>`)
	}
	for _, attr := range []string{`fixed="` + long + `"`, `default="` + long + `"`} {
		if _, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaTokenBytes: 1 << 20}, xsd.Bytes("literal.xsd", schema(attr))); err != nil {
			t.Fatalf("%.12s: %v", attr, err)
		}
		_, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaTokenBytes: 1 << 20, MaxSchemaPatternWork: 1_000}, xsd.Bytes("literal.xsd", schema(attr)))
		requireDiagnostic(t, err, xsderrors.CodeSchemaLimit, "MaxSchemaPatternWork")
	}
}

func TestPatternWorkOptionsAcceptFullUnsignedRange(t *testing.T) {
	_, err := xsd.CompileWithOptions(xsd.CompileOptions{
		MaxSchemaPatternWork:      math.MaxUint64,
		MaxSchemaTotalPatternWork: math.MaxUint64,
	}, xsd.Bytes("pattern.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:simpleType><xs:restriction base="xs:string"><xs:pattern value="[a-z]+"/></xs:restriction></xs:simpleType></xs:element></xs:schema>`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
}

// MaxSchemaPatternWork is a per-literal budget. Each enumeration item below is
// 1,000 ASCII runes matched against [a-z]+, which the documented unit
// definition prices at 1000 bytes + 1000 characters = 2,000 units, so a budget of exactly one
// literal's cost must admit any number of such literals on one type.
func TestMaxSchemaPatternWorkIsPerLiteral(t *testing.T) {
	var enumerations strings.Builder
	for _, r := range "abcde" {
		enumerations.WriteString(`<xs:enumeration value="` + strings.Repeat(string(r), 1_000) + `"/>`)
	}
	schema := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Item"><xs:restriction base="xs:string"><xs:pattern value="[a-z]+"/></xs:restriction></xs:simpleType>
  <xs:simpleType name="Items"><xs:list itemType="Item"/></xs:simpleType>
  <xs:simpleType name="T"><xs:restriction base="Items">` + enumerations.String() + `</xs:restriction></xs:simpleType>
  <xs:element name="root" type="T"/>
</xs:schema>`)
	if _, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaPatternWork: 2_000}, xsd.Bytes("enum.xsd", schema)); err != nil {
		t.Fatalf("budget of one literal: %v", err)
	}
	_, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaPatternWork: 1_999}, xsd.Bytes("enum.xsd", schema))
	requireDiagnostic(t, err, xsderrors.CodeSchemaLimit, "MaxSchemaPatternWork")
	// The per-literal pair is unchanged under a large aggregate.
	const large = 1 << 40
	if _, err = xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaPatternWork: 2_000, MaxSchemaTotalPatternWork: large}, xsd.Bytes("enum.xsd", schema)); err != nil {
		t.Fatalf("one literal per value under a large total: %v", err)
	}
	_, err = xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaPatternWork: 1_999, MaxSchemaTotalPatternWork: large}, xsd.Bytes("enum.xsd", schema))
	requireDiagnostic(t, err, xsderrors.CodeSchemaLimit, "MaxSchemaPatternWork=1999")
}

// Every compile-time evaluation is charged to the aggregate. Each of the five
// enumeration literals costs T1 = 2,000 and is evaluated exactly once, when
// it is admitted against its base, so 5*T1 compiles and 5*T1-1 fails.
func TestMaxSchemaTotalPatternWorkSumsLiterals(t *testing.T) {
	var enumerations strings.Builder
	for _, r := range "abcde" {
		enumerations.WriteString(`<xs:enumeration value="` + strings.Repeat(string(r), 1_000) + `"/>`)
	}
	schema := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Item"><xs:restriction base="xs:string"><xs:pattern value="[a-z]+"/></xs:restriction></xs:simpleType>
  <xs:simpleType name="Items"><xs:list itemType="Item"/></xs:simpleType>
  <xs:simpleType name="T"><xs:restriction base="Items">` + enumerations.String() + `</xs:restriction></xs:simpleType>
  <xs:element name="root" type="T"/>
</xs:schema>`)
	const t1, evaluations = 2_000, 5
	compile := func(total uint64) error {
		_, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaPatternWork: t1, MaxSchemaTotalPatternWork: total}, xsd.Bytes("enum.xsd", schema))
		return err
	}
	if err := compile(t1 * evaluations); err != nil {
		t.Fatalf("total of %d*T1: %v", evaluations, err)
	}
	requireDiagnostic(t, compile(t1*evaluations-1), xsderrors.CodeSchemaLimit, "MaxSchemaTotalPatternWork="+strconv.Itoa(t1*evaluations-1))
}

// Default and fixed value constraints are evaluated once, and publication
// never re-evaluates them. Each literal is 1,000
// ASCII runes matched against [a-z]+, priced at 2*1000 = 2,000 units.
func TestMaxSchemaTotalPatternWorkChargesValueConstraintsOnce(t *testing.T) {
	const cost = 2_000
	literal := strings.Repeat("a", 1_000)
	tests := []struct {
		name     string
		literals uint64
		decls    string
	}{
		{name: "element default", literals: 1, decls: `<xs:element name="root" type="T" default="` + literal + `"/>`},
		{name: "attribute fixed", literals: 1, decls: `<xs:element name="root"><xs:complexType><xs:attribute name="a" type="T" fixed="` + literal + `"/></xs:complexType></xs:element>`},
		{name: "element default and attribute fixed", literals: 2, decls: `<xs:element name="e" type="T" default="` + literal + `"/>` +
			`<xs:element name="root"><xs:complexType><xs:attribute name="a" type="T" fixed="` + literal + `"/></xs:complexType></xs:element>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			schema := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="T"><xs:restriction base="xs:string"><xs:pattern value="[a-z]+"/></xs:restriction></xs:simpleType>
  ` + tt.decls + `
</xs:schema>`)
			compile := func(total uint64) error {
				_, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaTotalPatternWork: total}, xsd.Bytes("vc.xsd", schema))
				return err
			}
			w := tt.literals * cost
			if err := compile(w); err != nil {
				t.Fatalf("total W=%d: %v", w, err)
			}
			requireDiagnostic(t, compile(w-1), xsderrors.CodeSchemaLimit, "MaxSchemaTotalPatternWork="+strconv.FormatUint(w-1, 10))
		})
	}
}

// x[a-z]+ on "x"+1000 "a": 1001 bytes + 1001 characters = 2002.
func TestMaxSchemaPatternWorkFollowsDocumentedUnit(t *testing.T) {
	var enumerations strings.Builder
	for _, r := range "abcde" {
		enumerations.WriteString(`<xs:enumeration value="x` + strings.Repeat(string(r), 1_000) + `"/>`)
	}
	schema := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Item"><xs:restriction base="xs:string"><xs:pattern value="x[a-z]+"/></xs:restriction></xs:simpleType>
  <xs:simpleType name="T"><xs:restriction base="Item">` + enumerations.String() + `</xs:restriction></xs:simpleType>
  <xs:element name="root" type="T"/>
</xs:schema>`)
	if _, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaPatternWork: 2_002}, xsd.Bytes("enum.xsd", schema)); err != nil {
		t.Fatalf("budget of one literal: %v", err)
	}
	_, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaPatternWork: 2_001}, xsd.Bytes("enum.xsd", schema))
	requireDiagnostic(t, err, xsderrors.CodeSchemaLimit, "MaxSchemaPatternWork")
}

func compileTotal(t *testing.T, total uint64, schema string) error {
	t.Helper()
	_, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaTotalPatternWork: total}, xsd.Bytes("total.xsd", []byte(schema)))
	return err
}

// This test pins the N-independence of charged work. It does not by itself
// prove that publication replay was removed; that is the deletion of
// Builder.ValidateUncharged.
func TestMaxSchemaTotalPatternWorkSharedFixedAcrossUseSets(t *testing.T) {
	const cost = 2_000
	for _, n := range []int{1, 2000} {
		var types strings.Builder
		for i := range n {
			types.WriteString(`<xs:element name="e` + strconv.Itoa(i) + `"><xs:complexType><xs:attribute name="b` + strconv.Itoa(i) + `"/><xs:attributeGroup ref="g"/></xs:complexType></xs:element>`)
		}
		schema := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="T"><xs:restriction base="xs:string"><xs:pattern value="[a-z]+"/></xs:restriction></xs:simpleType>
  <xs:attribute name="a" type="T" fixed="` + strings.Repeat("a", 1_000) + `"/>
  <xs:attributeGroup name="g"><xs:attribute ref="a"/></xs:attributeGroup>` + types.String() + `
</xs:schema>`
		if err := compileTotal(t, cost, schema); err != nil {
			t.Fatalf("N=%d total %d: %v", n, cost, err)
		}
		requireDiagnostic(t, compileTotal(t, cost-1, schema), xsderrors.CodeSchemaLimit, "MaxSchemaTotalPatternWork=1999")
	}
}

// The facet-literal base-type check is charged, not exempt.
func TestMaxSchemaTotalPatternWorkChargesFacetLiteralBaseCheck(t *testing.T) {
	const cost = 2_000
	literal := strings.Repeat("a", 1_000)
	schema := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="T"><xs:restriction base="xs:string"><xs:pattern value="[a-z]+"/></xs:restriction></xs:simpleType>
  <xs:simpleType name="U"><xs:restriction base="T"><xs:enumeration value="` + literal + `"/></xs:restriction></xs:simpleType>
  <xs:element name="root" type="U"/>
</xs:schema>`
	if err := compileTotal(t, cost, schema); err != nil {
		t.Fatalf("total %d: %v", cost, err)
	}
	requireDiagnostic(t, compileTotal(t, cost-1, schema), xsderrors.CodeSchemaLimit, "MaxSchemaTotalPatternWork=1999")

	// No pattern anywhere: nothing to charge.
	noPattern := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="U"><xs:restriction base="xs:string"><xs:enumeration value="` + literal + `"/></xs:restriction></xs:simpleType>
  <xs:element name="root" type="U"/>
</xs:schema>`
	if err := compileTotal(t, 1, noPattern); err != nil {
		t.Fatalf("pattern-free enumeration under total 1: %v", err)
	}

	// Bound facet path.
	bound := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="D"><xs:restriction base="xs:integer"><xs:pattern value="[0-9]+"/></xs:restriction></xs:simpleType>
  <xs:simpleType name="E"><xs:restriction base="D"><xs:minInclusive value="` + strings.Repeat("1", 1_000) + `"/></xs:restriction></xs:simpleType>
  <xs:element name="root" type="E"/>
</xs:schema>`
	const c = 2_000 // one evaluation of the 1,000-digit literal, measured
	if err := compileTotal(t, c, bound); err != nil {
		t.Fatalf("total C=%d: %v", c, err)
	}
	requireDiagnostic(t, compileTotal(t, c-1, bound), xsderrors.CodeSchemaLimit, "MaxSchemaTotalPatternWork="+strconv.Itoa(c-1))
}
