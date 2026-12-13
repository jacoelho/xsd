package schema

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestPublishSchemaRejectsRawCorruptionWithoutMutation(t *testing.T) {
	badName := QName{local: 1}
	build := schemaBuild{
		GlobalElements: map[QName]ElementID{badName: 0},
		Elements:       []elementDecl{{Name: badName}},
	}
	want := schemaBuild{
		GlobalElements: map[QName]ElementID{badName: 0},
		Elements:       []elementDecl{{Name: badName}},
	}

	_, err := publishSchema(&build, unlimitedContentModelWork)
	if err == nil {
		t.Fatal("PublishSchema() succeeded for invalid name references")
	}
	if !reflect.DeepEqual(build, want) {
		t.Fatalf("PublishSchema() mutated failed build: got %#v want %#v", build, want)
	}
}

func TestPublishSchemaRejectsEmptyComplexTypeModelMismatchWithoutConsumingBuild(t *testing.T) {
	t.Parallel()

	const document = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType/></xs:element>
</xs:schema>`
	tests := []struct {
		name   string
		mutate func(*contentModelNode)
	}{
		{
			name: "required choice without particles",
			mutate: func(model *contentModelNode) {
				model.Kind = modelChoice
				model.Occurs = occurrence{Min: 1, Max: 1}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, modelID := newEmptyComplexTypePublicationCompiler(t, document)
			validModel := c.rt.Models[modelID]
			if validModel.Kind != modelEmpty {
				t.Fatalf("compiled source model = %#v, want ModelEmpty", validModel)
			}
			tt.mutate(&c.rt.Models[modelID])
			if err := c.compileReachedContentModelsForTest(); err != nil {
				t.Fatalf("compileContentModels(corrupt) error = %v", err)
			}

			expected, expectedModelID := newEmptyComplexTypePublicationCompiler(t, document)
			tt.mutate(&expected.rt.Models[expectedModelID])
			if err := expected.compileReachedContentModelsForTest(); err != nil {
				t.Fatalf("compileContentModels(expected) error = %v", err)
			}

			published, err := c.publishSchema()
			expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if published != nil {
				t.Fatal("publishSchema() returned a schema for an empty content model mismatch")
			}
			if !reflect.DeepEqual(c.rt, expected.rt) {
				t.Fatalf("publishSchema() changed failed build: got %#v want %#v", c.rt, expected.rt)
			}

			c.rt.Models[modelID] = validModel
			if err := c.compileReachedContentModelsForTest(); err != nil {
				t.Fatalf("compileContentModels(restored) error = %v", err)
			}
			if published, err := c.publishSchema(); err != nil || published == nil {
				t.Fatalf("publishSchema() retry = %v/%v, want success", published, err)
			}
		})
	}
}

func newEmptyComplexTypePublicationCompiler(t *testing.T, document string) (*compiler, contentModelID) {
	t.Helper()
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatalf("normalizeOptions() error = %v", err)
	}
	c, err := newCompiler(limits)
	if err != nil {
		t.Fatalf("newCompiler() error = %v", err)
	}
	if err := c.loadOwned([]source.Source{source.Bytes("schema.xsd", []byte(document))}); err != nil {
		t.Fatalf("loadOwned() error = %v", err)
	}
	if err := c.index(); err != nil {
		t.Fatalf("index() error = %v", err)
	}
	if err := c.reserveIndexedComponentStorage(); err != nil {
		t.Fatalf("reserveIndexedComponentStorage() error = %v", err)
	}
	if err := c.compileGlobals(); err != nil {
		t.Fatalf("compileGlobals() error = %v", err)
	}
	rootName, ok := c.rt.Names.LookupQName("", "root")
	if !ok {
		t.Fatal("root QName not interned")
	}
	rootID, ok := c.rt.GlobalElements[rootName]
	if !ok {
		t.Fatal("root element not registered")
	}
	typ, ok := c.rt.Elements[rootID].Type.complexID()
	if !ok {
		t.Fatal("root element does not use a complex type")
	}
	return c, c.rt.ComplexTypes[typ].Content
}

func TestPublishedSchemaExcludesCompilerSources(t *testing.T) {
	t.Parallel()

	// A QName enumeration forces compilation to create both namespace replay
	// and notation callbacks in the temporary facet literal. The published
	// value program owns the resulting value; those callbacks must not remain
	// reachable through another schema projection.
	const document = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:test">
  <xs:simpleType name="QNameEnum">
    <xs:restriction base="xs:QName"><xs:enumeration value="t:item"/></xs:restriction>
  </xs:simpleType>
  <xs:element name="root" type="QNameEnum"/>
</xs:schema>`
	published, err := Compile(Options{}, []source.Source{source.Bytes("schema.xsd", []byte(document))})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if err := auditPublishedSchemaOwnership(published); err != nil {
		t.Fatal(err)
	}
}

var (
	schemaPackagePath = reflect.TypeFor[Schema]().PkgPath()
	sourcePackagePath = reflect.TypeFor[source.Source]().PkgPath()
	valuePackagePath  = reflect.TypeFor[value.TypeSpec]().PkgPath()
)

type publishedSchemaVisit struct {
	typ reflect.Type
	ptr uintptr
}

// auditPublishedSchemaOwnership walks the values reachable from Schema. It
// checks ownership by type and value category rather than relying on the
// private field layout of the published program. Compiler records, source
// documents, and live callbacks are construction-time state and must not be
// retained by a sealed schema.
func auditPublishedSchemaOwnership(schema *Schema) error {
	if schema == nil {
		return fmt.Errorf("published schema is nil")
	}
	return auditPublishedSchemaValue(reflect.ValueOf(schema), "Schema", make(map[publishedSchemaVisit]bool))
}

func auditPublishedSchemaValue(v reflect.Value, path string, seen map[publishedSchemaVisit]bool) error {
	if !v.IsValid() {
		return nil
	}
	forbidden := forbiddenPublishedSchemaType(v.Type())

	switch v.Kind() {
	case reflect.Invalid, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr, reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128, reflect.String:
	case reflect.Chan, reflect.UnsafePointer:
		return fmt.Errorf("published schema retains opaque mutable state %s at %s", v.Type(), path)
	case reflect.Interface:
		if v.IsNil() {
			return nil
		}
		if err := auditPublishedSchemaValue(v.Elem(), path, seen); err != nil {
			return err
		}
	case reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		visit := publishedSchemaVisit{typ: v.Type(), ptr: v.Pointer()}
		if seen[visit] {
			return nil
		}
		seen[visit] = true
		if err := auditPublishedSchemaValue(v.Elem(), path, seen); err != nil {
			return err
		}
	case reflect.Func:
		if !v.IsNil() {
			return fmt.Errorf("published schema retains callback %s at %s", v.Type(), path)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			field := v.Type().Field(i)
			if err := auditPublishedSchemaValue(v.Field(i), path+"."+field.Name, seen); err != nil {
				return err
			}
		}
	case reflect.Array, reflect.Slice:
		if v.Kind() == reflect.Slice {
			if v.IsNil() {
				return nil
			}
			if ptr := v.Pointer(); ptr != 0 {
				visit := publishedSchemaVisit{typ: v.Type(), ptr: ptr}
				if seen[visit] {
					return nil
				}
				seen[visit] = true
			}
		}
		for i := range v.Len() {
			if err := auditPublishedSchemaValue(v.Index(i), fmt.Sprintf("%s[%d]", path, i), seen); err != nil {
				return err
			}
		}
	case reflect.Map:
		if v.IsNil() {
			return nil
		}
		iter := v.MapRange()
		for iter.Next() {
			if err := auditPublishedSchemaValue(iter.Key(), path+".key", seen); err != nil {
				return err
			}
			if err := auditPublishedSchemaValue(iter.Value(), path+".value", seen); err != nil {
				return err
			}
		}
	}
	if forbidden {
		return fmt.Errorf("published schema retains construction type %s at %s", v.Type(), path)
	}
	return nil
}

func forbiddenPublishedSchemaType(typ reflect.Type) bool {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.PkgPath() == sourcePackagePath {
		return true
	}
	if typ.PkgPath() == valuePackagePath {
		switch typ.Name() {
		case "BoundLiteral", "Builder", "EnumerationLiteral", "FacetSpec", "Resolver", "TypeSpec":
			return true
		}
	}
	if typ.PkgPath() != schemaPackagePath {
		return false
	}
	name := typ.Name()
	if name == "schemaBuild" || name == "compiler" || name == "schemaNode" || name == "schemaComponent" || name == "schemaContext" {
		return true
	}
	return strings.Contains(name, "Document") || strings.HasSuffix(name, "Source") || strings.HasPrefix(name, "compiler")
}

func TestComplexTypeReadDerivesValidationViews(t *testing.T) {
	t.Parallel()

	ct := complexTypeMetadata{
		Content:     3,
		Attrs:       4,
		TextType:    5,
		ContentKind: contentSimple,
		Block:       DerivationExtension,
		Abstract:    true,
	}
	read := newComplexTypeRead(ct, ct.Content, ct.Attrs)
	if read.contentModel != ct.Content || read.attributeUseSet != ct.Attrs {
		t.Fatalf("complex type IDs = content %d attrs %d", read.contentModel, read.attributeUseSet)
	}
	wantInfo := TypeInfo{Block: DerivationExtension, Abstract: true}
	if got := read.typeInfo(); got != wantInfo {
		t.Fatalf("typeInfo() = %+v, want %+v", got, wantInfo)
	}
	if typ, present := read.simpleContent(); typ != 5 || !present {
		t.Fatalf("simpleContent() = %d, %v; want 5, true", typ, present)
	}
	for _, constraint := range []*ElementValueConstraint{nil, {fixed: true}} {
		wantText := ElementTextContent{constraint: constraint, kind: ct.ContentKind}
		if got := read.textContent(constraint); got != wantText {
			t.Fatalf("textContent(%+v) = %+v, want %+v", constraint, got, wantText)
		}
	}
}

func TestPublicationRejectsInvalidContentAddresses(t *testing.T) {
	t.Parallel()
	const doc = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="T"><xs:choice><xs:any namespace="##other"/><xs:element name="x"/></xs:choice></xs:complexType></xs:schema>`
	for name, corrupt := range map[string]func(*compiledModelRead){
		"missing entry row": func(m *compiledModelRead) { m.Rows = nil },
		"unknown model":     func(m *compiledModelRead) { m.Kind = 255 },
		"missing wildcard":  func(m *compiledModelRead) { m.Rows[0].Edges[0].Particle.Wildcard = NoWildcard },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			build := compiledTestBuild(t, doc)
			for i := range build.CompiledContent.Models {
				if model := &build.CompiledContent.Models[i]; model.Kind == compiledModelDFA {
					corrupt(model)
					_, err := publishSchema(build, unlimitedContentModelWork)
					expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
					return
				}
			}
			t.Fatal("no compiled choice")
		})
	}
}

func TestProjectionRejectsUnrelatedRunEdges(t *testing.T) {
	one := occurrence{Min: 1, Max: 1}
	model := compiledModel{Kind: compiledModelDFA,
		Run:  []compiledModelEdge{{Particle: elementParticle(0, one), To: 1}},
		Rows: []compiledModelRow{{Edges: []compiledModelEdge{{Particle: elementParticle(1, one), To: 1}}}, {Accept: true}},
	}
	_, run, err := newCompiledModelRead(model, unlimitedContentModelWork, identityElements(2))
	if err == nil {
		t.Fatalf("projected detached row onto run %v", run)
	}
	expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func TestPublicationRejectsRedirectedRunEdge(t *testing.T) {
	build := compiledTestBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r"><xs:complexType><xs:sequence><xs:element name="a" maxOccurs="2"/><xs:element name="b"/></xs:sequence></xs:complexType></xs:element></xs:schema>`)
	for _, run := range build.CompiledContent.Runs {
		if len(run) == 2 {
			run[1].To = 1
			_, err := publishSchema(build, unlimitedContentModelWork)
			expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			return
		}
	}
	t.Fatal("missing two-edge run")
}
