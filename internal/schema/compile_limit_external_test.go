package schema_test

import (
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestNegativeCompileLimitNamesItsOption(t *testing.T) {
	t.Parallel()

	typ := reflect.TypeFor[schema.Options]()
	for i := range typ.NumField() {
		field := typ.Field(i)
		// Unsigned limits have no negative error to forward.
		if field.Type.Kind() == reflect.Uint64 {
			continue
		}
		t.Run(field.Name, func(t *testing.T) {
			t.Parallel()
			var opts schema.Options
			value := reflect.ValueOf(&opts).Elem().Field(i)
			if !value.CanSet() || value.Kind() != reflect.Int && value.Kind() != reflect.Int64 {
				t.Fatalf("CompileOptions.%s type = %s, want signed limit", field.Name, field.Type)
			}
			value.SetInt(-1)
			_, err := schema.Compile(opts, []source.Source{})
			expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaOption)
			if !strings.Contains(err.Error(), field.Name) {
				t.Fatalf("Compile() error = %v, want option name %s", err, field.Name)
			}
		})
	}

	const allowedOccursSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="item" maxOccurs="1"/></xs:sequence></xs:complexType></xs:element></xs:schema>`
	if _, err := schema.Compile(schema.Options{MaxFiniteOccurs: 1}, []source.Source{source.Bytes("schema.xsd", []byte(allowedOccursSchema))}); err != nil {
		t.Fatalf("Compile(MaxFiniteOccurs boundary) error = %v", err)
	}

	const rejectedOccursSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="item" maxOccurs="2"/></xs:sequence></xs:complexType></xs:element></xs:schema>`
	_, err := schema.Compile(schema.Options{MaxFiniteOccurs: 1}, []source.Source{source.Bytes("schema.xsd", []byte(rejectedOccursSchema))})
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	if !strings.Contains(err.Error(), "maxOccurs exceeds MaxFiniteOccurs=1") {
		t.Fatalf("Compile(MaxFiniteOccurs exceeded) error = %v, want maxOccurs diagnostic", err)
	}
}

func TestConfiguredLimitDiagnosticsNameTheirOption(t *testing.T) {
	t.Parallel()

	least, err := schema.BuiltinNameCountForTest()
	if err != nil {
		t.Fatal(err)
	}
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="a" maxOccurs="2"/><xs:element name="b"/><xs:element name="c"/></xs:sequence></xs:complexType></xs:element></xs:schema>`
	for _, test := range []struct {
		option string
		opts   schema.Options
	}{
		{"MaxContentModelStates", schema.Options{MaxContentModelStates: 1}},
		{"MaxFiniteOccurs", schema.Options{MaxFiniteOccurs: 1}},
		{"MaxSchemaNames", schema.Options{MaxSchemaNames: least}},
	} {
		t.Run(test.option, func(t *testing.T) {
			t.Parallel()
			_, err := schema.Compile(test.opts, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit || !strings.Contains(diagnostic.Message(), test.option) {
				t.Fatalf("Compile() error = %v, want schema.limit naming %s", err, test.option)
			}
		})
	}
}

func TestConfiguredMaxFiniteOccursIsDecidedAtTheParticleStartTag(t *testing.T) {
	t.Parallel()

	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="first" type="missing"/>
  <xs:group name="unused">
    <xs:sequence>
      <xs:element name="item" maxOccurs="11"/>
    </xs:sequence>
  </xs:group>
</xs:schema>`
	if _, err := schema.Compile(schema.Options{MaxFiniteOccurs: 11}, []source.Source{source.Bytes("schema.xsd", []byte(strings.Replace(xsdText, `type="missing"`, `type="xs:int"`, 1)))}); err != nil {
		t.Fatalf("Compile(MaxFiniteOccurs: 11) error = %v, want maxOccurs 11 admitted", err)
	}
	_, err := schema.Compile(schema.Options{MaxFiniteOccurs: 10}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
	d, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || d.Code() != xsderrors.CodeSchemaLimit || d.Message() != "maxOccurs exceeds MaxFiniteOccurs=10" || d.Line() != 5 || d.Column() != 7 {
		t.Fatalf("Compile(MaxFiniteOccurs: 10) error = %v, want schema.limit %q at 5:7 before the unresolved type at 2:3", err, "maxOccurs exceeds MaxFiniteOccurs=10")
	}
}

func TestNameLimitBreachOnAnXPathNameIsASchemaLimitAtItsSelectorOrFieldWhenTheConstraintCompiles(t *testing.T) {
	t.Parallel()

	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:only-in-xpath">
  <xs:element name="r">
    <xs:key name="k">
      <xs:selector xpath=".//onlyInSelector | p:*"/>
      <xs:field xpath="@onlyInField | @p:onlyInFieldToo"/>
    </xs:key>
  </xs:element>
</xs:schema>`
	least, err := schema.BuiltinNameCountForTest()
	if err != nil {
		t.Fatal(err)
	}
	type location struct{ line, column int64 }
	var located []location
	for limit := least; ; limit++ {
		_, err := schema.Compile(schema.Options{MaxSchemaNames: limit}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
		if err == nil {
			break
		}
		if limit > 10_000 {
			t.Fatalf("Compile(MaxSchemaNames: %d) error = %v, want success below 10000 names", limit, err)
		}
		expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
		d, _ := errors.AsType[*xsderrors.Error](err)
		if d.Line() != 0 {
			located = append(located, location{d.Line(), d.Column()})
		}
	}
	key, selector, field := location{3, 5}, location{4, 7}, location{5, 7}
	want := []location{key, selector, selector, field, field}
	if len(located) < len(want) || !slices.Equal(located[len(located)-len(want):], want) {
		t.Fatalf("located name-limit breaches in increasing limit order = %v, want them to end with the xs:key name (%v), then the xs:selector (%v) for its two new names, then the xs:field (%v) for its two", located, key, selector, field)
	}
}

func TestIdentityXPathSyntaxErrorTakesPrecedenceOverANameLimitBreachOnAnyPathName(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, selector, field string
		want                  xsderrors.Code
	}{
		{name: "field attribute after invalid element path", selector: `xpath="."`, field: `xmlns:p="urn:new" xpath="a[1]/@p:x"`, want: xsderrors.CodeSchemaIdentity},
		{name: "selector predicate after new name", selector: `xmlns:p="urn:new" xpath="p:a/b[1]"`, field: `xpath="@id"`, want: xsderrors.CodeSchemaIdentity},
		{name: "selector invalid axis after new name", selector: `xmlns:p="urn:new" xpath="p:a/child::"`, field: `xpath="@id"`, want: xsderrors.CodeSchemaIdentity},
		{name: "selector branch after a branch with a new name", selector: `xmlns:p="urn:new" xpath="p:a | b[1]"`, field: `xpath="@id"`, want: xsderrors.CodeSchemaIdentity},
		{name: "unbound prefix in a selector branch after a branch with a new name", selector: `xmlns:p="urn:new" xpath="p:a | q:b"`, field: `xpath="@id"`, want: xsderrors.CodeSchemaReference},
		{name: "field after a selector with a new name", selector: `xmlns:p="urn:new" xpath="p:a"`, field: `xpath="b[1]"`, want: xsderrors.CodeSchemaIdentity},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="r">
    <xs:key name="k">
      <xs:selector ` + tt.selector + `/>
      <xs:field ` + tt.field + `/>
    </xs:key>
  </xs:element>
</xs:schema>`
			reachedXPath := false
			for limit := 1; limit <= 1_000; limit++ {
				_, err := schema.Compile(schema.Options{MaxSchemaNames: limit}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
				d, ok := errors.AsType[*xsderrors.Error](err)
				if !ok {
					t.Fatalf("Compile(MaxSchemaNames: %d) error = %v, want a diagnostic", limit, err)
				}
				if d.Line() != 4 && d.Line() != 5 {
					continue
				}
				reachedXPath = true
				if d.Category() != xsderrors.CategorySchema || d.Code() != tt.want {
					t.Fatalf("Compile(MaxSchemaNames: %d) error = %v, want %s for the invalid XPath", limit, err, tt.want)
				}
			}
			if !reachedXPath {
				t.Fatal("no name limit up to 1000 reached the xs:selector or xs:field start tag")
			}
		})
	}
}

func TestCompileOptionsAggregateSchemaSetLimits(t *testing.T) {
	t.Parallel()

	rootData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/><xs:include schemaLocation="child.xsd"/></xs:schema>`)
	childData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	child := source.Bytes("child.xsd", childData)
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if location == "child.xsd" {
			return child, nil
		}
		return source.Source{}, xsderrors.ErrSchemaNotFound
	})
	root := source.Bytes("root.xsd", rootData).WithResolver(resolver)
	totalBytes := int64(len(rootData) + len(childData))

	referenceFree := []source.Source{
		source.Bytes("a.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a"/>`)),
		source.Bytes("b.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:b"/>`)),
	}
	tests := []struct {
		name    string
		opts    schema.Options
		wantErr bool
		sources []source.Source
	}{
		{name: "exact source count", opts: schema.Options{MaxSchemaSources: 2}},
		{name: "source count exceeded", opts: schema.Options{MaxSchemaSources: 1}, wantErr: true},
		{name: "exact total bytes", opts: schema.Options{MaxSchemaTotalBytes: totalBytes}},
		{name: "total bytes exceeded", opts: schema.Options{MaxSchemaTotalBytes: totalBytes - 1}, wantErr: true},
		{name: "exact references", opts: schema.Options{MaxSchemaReferences: 2}},
		{name: "references exceeded", opts: schema.Options{MaxSchemaReferences: 1}, wantErr: true},
		{name: "exact target contexts", opts: schema.Options{MaxSchemaTargetContexts: 2}},
		{name: "target contexts exceeded", opts: schema.Options{MaxSchemaTargetContexts: 1}, wantErr: true},
		{name: "exact instantiated nodes", opts: schema.Options{MaxSchemaInstantiatedNodes: 4}},
		{name: "instantiated nodes exceeded", opts: schema.Options{MaxSchemaInstantiatedNodes: 3}, wantErr: true},
		{name: "reference-free target contexts exact", opts: schema.Options{MaxSchemaTargetContexts: 2}, sources: referenceFree},
		{name: "reference-free target contexts exceeded", opts: schema.Options{MaxSchemaTargetContexts: 1}, sources: referenceFree, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			sources := tt.sources
			if sources == nil {
				sources = []source.Source{root}
			}
			_, err := schema.Compile(tt.opts, sources)
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("Compile() error = %v", err)
				}
				return
			}
			if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaLimit {
				t.Fatalf("Compile() error = %v, want schema limit", err)
			}
		})
	}
}

func TestCompileExplicitSourceLimitPrecedesSameIdentityOpeners(t *testing.T) {
	t.Parallel()

	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
	openCalls := 0
	sourceFor := func() source.Source {
		return source.Opener("same.xsd", func() (io.ReadCloser, error) {
			openCalls++
			return io.NopCloser(strings.NewReader(xsdText)), nil
		})
	}
	_, err := schema.Compile(schema.Options{MaxSchemaSources: 1}, []source.Source{sourceFor(),
		sourceFor()})

	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("Compile() error = %v, want schema limit", err)
	}
	if openCalls != 0 {
		t.Fatalf("schema opener calls = %d, want 0", openCalls)
	}
}

func TestCompileOptionsSubstitutionClosureLimit(t *testing.T) {
	t.Parallel()

	xsdText := source.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="h0" type="xs:string"/>
  <xs:element name="h1" substitutionGroup="h0"/>
  <xs:element name="h2" substitutionGroup="h1"/>
  <xs:element name="h3" substitutionGroup="h2"/>
</xs:schema>`))
	if _, err := schema.Compile(schema.Options{MaxSubstitutionClosureEntries: 6}, []source.Source{xsdText}); err != nil {
		t.Fatalf("Compile(exact limit) error = %v", err)
	}
	_, err := schema.Compile(schema.Options{MaxSubstitutionClosureEntries: 5}, []source.Source{xsdText})
	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("Compile(over limit) error = %v, want schema limit", err)
	}
}

func TestCompileOptionsContentModelAnalysisLimit(t *testing.T) {
	t.Parallel()

	xsdText := source.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:choice><xs:element name="a"/><xs:element name="b"/></xs:choice></xs:complexType>
  </xs:element>
</xs:schema>`))
	_, err := schema.Compile(schema.Options{MaxContentModelAnalysisSteps: 1}, []source.Source{xsdText})
	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaLimit || !strings.Contains(err.Error(), "MaxContentModelAnalysisSteps") {
		t.Fatalf("Compile() error = %v, want content-model analysis limit", err)
	}
}

func TestNameLimitBreachAtATopLevelDeclarationIsLocatedAtTheDeclaration(t *testing.T) {
	t.Parallel()

	sources := func() []source.Source {
		return []source.Source{
			source.Bytes("a.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a"/>`)),
			source.Bytes("b.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a">
  <xs:simpleType name="t1"><xs:restriction base="xs:string"/></xs:simpleType>
  <xs:notation name="n1" public="p"/>
</xs:schema>`)),
		}
	}
	least, err := schema.BuiltinNameCountForTest()
	if err != nil {
		t.Fatal(err)
	}
	type location struct {
		path string
		line int64
	}
	var located []location
	for limit := least; ; limit++ {
		_, err := schema.Compile(schema.Options{MaxSchemaNames: limit}, sources())
		if err == nil {
			break
		}
		if limit > 10_000 {
			t.Fatalf("Compile(MaxSchemaNames: %d) error = %v, want success below 10000 names", limit, err)
		}
		expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
		if d, _ := errors.AsType[*xsderrors.Error](err); d.Line() != 0 {
			located = append(located, location{d.Path(), d.Line()})
		}
	}
	simpleType, notation := location{"b.xsd", 2}, location{"b.xsd", 3}
	if len(located) < 2 || !slices.Equal(located[len(located)-2:], []location{simpleType, notation}) {
		t.Fatalf("located name-limit breaches in increasing limit order = %v, want them to end with the xs:simpleType (%v) and then the xs:notation (%v)", located, simpleType, notation)
	}
}
