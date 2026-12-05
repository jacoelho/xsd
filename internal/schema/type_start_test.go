package schema

import (
	"testing"

	"github.com/jacoelho/xsd/internal/source"
)

func typeInfo(rt *Schema, typ TypeID) (TypeInfo, bool) {
	var start TypeStart
	ok := rt.TypeStart(typ, NoElement, &start)
	return start.Info, ok
}

func elementFrame(rt *Schema, typ TypeID, elem ElementID) (ElementFrameRead, bool) {
	var start TypeStart
	ok := rt.TypeStart(typ, elem, &start)
	return start.Frame, ok
}

func compileStartSchema(t *testing.T, body string) *Schema {
	t.Helper()
	rt, err := Compile(Options{}, []source.Source{source.Bytes("start.xsd", []byte(
		`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`+body+`</xs:schema>`))})
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func globalElementID(t *testing.T, rt *Schema, local string) ElementID {
	t.Helper()
	id, ok := rt.GlobalElement(rt.ResolveName("", local))
	if !ok {
		t.Fatalf("GlobalElement(%q) is missing", local)
	}
	return id
}

func globalElementStart(t *testing.T, rt *Schema, local string) (ElementID, ElementStartInfo, TypeStart) {
	t.Helper()
	id := globalElementID(t, rt, local)
	var start TypeStart
	declaration, ok := rt.ElementStart(id, &start)
	if !ok {
		t.Fatalf("ElementStart(%q) is missing", local)
	}
	return id, declaration, start
}

func globalTypeStart(t *testing.T, rt *Schema, local string) TypeStart {
	t.Helper()
	var start TypeStart
	if _, ok := rt.ElementStart(globalElementID(t, rt, local), &start); !ok {
		t.Fatalf("ElementStart(%q) is missing", local)
	}
	return start
}

func TestElementStartStartsTheDeclaredTypeUnderItsDeclaration(t *testing.T) {
	t.Parallel()

	rt := compileStartSchema(t, `
<xs:complexType name="row"><xs:sequence><xs:element name="cell" type="xs:int"/></xs:sequence></xs:complexType>
<xs:complexType name="note" mixed="true"/>
<xs:element name="plain" type="xs:string"/>
<xs:element name="fixed" type="xs:string" fixed="a"/>
<xs:element name="defaulted" type="xs:int" default="1"/>
<xs:element name="row" type="row" nillable="true"/>
<xs:element name="defaultedNote" type="note" default="n"/>
<xs:element name="fixedNote" type="note" fixed="n"/>`)

	for _, test := range []struct {
		local              string
		fixed, constrained bool
	}{
		{local: "plain"},
		{local: "fixed", fixed: true, constrained: true},
		{local: "defaulted", constrained: true},
		{local: "row"},
		{local: "defaultedNote", constrained: true},
		{local: "fixedNote", fixed: true, constrained: true},
	} {
		id, declaration, start := globalElementStart(t, rt, test.local)
		if start.Type != declaration.typ {
			t.Errorf("%s starts type %+v, want its declared type %+v", test.local, start.Type, declaration.typ)
		}
		var typeStart TypeStart
		if ok := rt.TypeStart(declaration.typ, id, &typeStart); !ok || typeStart != start {
			t.Errorf("TypeStart(declared type, %s) = %+v, %v; want %+v", test.local, typeStart, ok, start)
		}
		text := start.Frame.TextContent
		if text.HasFixedElementValue() != test.fixed || text.HasValueConstraint() != test.constrained {
			t.Errorf("%s text content: fixed %v, constrained %v; want %v, %v",
				test.local, text.HasFixedElementValue(), text.HasValueConstraint(), test.fixed, test.constrained)
		}
		if declaration.Fixed != test.fixed || declaration.constrained != test.constrained {
			t.Errorf("%s declaration: fixed %v, constrained %v", test.local, declaration.Fixed, declaration.constrained)
		}
	}
}

func TestTypeStartKeepsTheDeclarationConstraintUnderAnotherType(t *testing.T) {
	t.Parallel()

	rt := compileStartSchema(t, `
<xs:complexType name="base" mixed="true"/>
<xs:complexType name="derived" mixed="true"><xs:complexContent><xs:extension base="base"><xs:attribute name="a"/></xs:extension></xs:complexContent></xs:complexType>
<xs:element name="fixed" type="base" fixed="x"/>
<xs:element name="free" type="base"/>
<xs:element name="other" type="derived"/>`)

	fixedID, freeID := globalElementID(t, rt, "fixed"), globalElementID(t, rt, "free")
	derived := globalTypeStart(t, rt, "other").Type

	var underFixed, underFree, undeclared, rejected TypeStart
	if ok := rt.TypeStart(derived, fixedID, &underFixed); !ok || underFixed.Type != derived || !underFixed.Frame.TextContent.HasFixedElementValue() {
		t.Fatalf("TypeStart(derived, fixed) = %+v, %v; want the derived type with the declaration's fixed constraint", underFixed, ok)
	}
	if ok := rt.TypeStart(derived, freeID, &underFree); !ok || underFree.Frame.TextContent.HasValueConstraint() {
		t.Fatalf("TypeStart(derived, free) = %+v, %v; want no value constraint", underFree, ok)
	}
	if ok := rt.TypeStart(derived, NoElement, &undeclared); !ok || undeclared != underFree {
		t.Fatalf("TypeStart(derived, NoElement) = %+v, %v; want %+v", undeclared, ok, underFree)
	}
	if rt.TypeStart(derived, ElementID(1<<30), &rejected) {
		t.Fatal("TypeStart accepted an invalid declaration ID")
	}
	if rt.TypeStart(TypeID{}, NoElement, &rejected) {
		t.Fatal("TypeStart accepted an untyped runtime type")
	}
}

func TestTypeStartRefusesAComplexTypeWithoutAContentModel(t *testing.T) {
	t.Parallel()

	withModel, withoutModel := complexRef(0), complexRef(1)
	rt := &Schema{program: schemaProgram{
		AttributeUseSets: []AttributeUseSetRead{{}},
		ComplexTypes: []complexTypeRead{
			{contentModel: 0},
			{contentModel: noContentModel},
		},
		CompiledModels: testCompiledModelReads([]compiledModelRead{{Kind: compiledModelEmpty}}),
		Elements: newElementReadTable([]elementDecl{
			{Type: withModel},
			{Type: withoutModel},
		}, allReachable(2)),
	}}

	var start TypeStart
	if !rt.TypeStart(withModel, NoElement, &start) {
		t.Fatal("TypeStart() refused a complex type with a content model")
	}
	if _, ok := rt.ElementStart(0, &start); !ok {
		t.Fatal("ElementStart() refused a declaration whose complex type has a content model")
	}
	if rt.TypeStart(withoutModel, NoElement, &start) {
		t.Fatal("TypeStart() started a complex type without a content model")
	}
	if _, ok := rt.ElementStart(1, &start); ok {
		t.Fatal("ElementStart() started a declaration whose complex type has no content model")
	}
}

func TestTypeStartReportsWhetherAnElementWithoutAttributesIsComplete(t *testing.T) {
	t.Parallel()

	rt := compileStartSchema(t, `
<xs:element name="simple" type="xs:int"/>
<xs:element name="noAttributes"><xs:complexType/></xs:element>
<xs:element name="optional"><xs:complexType><xs:attribute name="a"/></xs:complexType></xs:element>
<xs:element name="prohibited"><xs:complexType><xs:attribute name="a" use="prohibited"/></xs:complexType></xs:element>
<xs:element name="wildcard"><xs:complexType><xs:anyAttribute/></xs:complexType></xs:element>
<xs:element name="required"><xs:complexType><xs:attribute name="a" use="required"/></xs:complexType></xs:element>
<xs:element name="defaulted"><xs:complexType><xs:attribute name="a" default="1"/></xs:complexType></xs:element>
<xs:element name="fixed"><xs:complexType><xs:attribute name="a" fixed="1"/></xs:complexType></xs:element>
<xs:element name="defaultedReference"><xs:complexType><xs:attribute name="r" type="xs:IDREF" default="target"/></xs:complexType></xs:element>
<xs:element name="defaultedField"><xs:complexType><xs:attribute name="k" default="1"/></xs:complexType>
<xs:unique name="u"><xs:selector xpath="."/><xs:field xpath="@k"/></xs:unique></xs:element>
<xs:element name="requiredAmongOptional"><xs:complexType><xs:attribute name="a"/><xs:attribute name="b" use="required"/></xs:complexType></xs:element>`)

	for _, test := range []struct {
		local    string
		complete bool
	}{
		{"simple", true},
		{"noAttributes", true},
		{"optional", true},
		{"prohibited", true},
		{"wildcard", true},
		{"required", false},
		{"defaulted", true},
		{"fixed", true},
		{"defaultedReference", false},
		{"defaultedField", false},
		{"requiredAmongOptional", false},
	} {
		if start := globalTypeStart(t, rt, test.local); start.EmptyAttributesComplete != test.complete {
			t.Errorf("%s: EmptyAttributesComplete = %v, want %v", test.local, start.EmptyAttributesComplete, test.complete)
		}
	}
	if anyType := rt.AnyTypeStart(); !anyType.EmptyAttributesComplete || !anyType.Type.IsComplex() || anyType.Info.Abstract {
		t.Errorf("AnyTypeStart() = %+v, want a concrete complex type an element without attributes completes", anyType)
	}
}

func TestAnyTypeStartIsTheStartOfAnyTypeUnderNoDeclaration(t *testing.T) {
	t.Parallel()

	rt := compileStartSchema(t, `<xs:element name="root"><xs:complexType><xs:sequence><xs:any processContents="lax"/></xs:sequence></xs:complexType></xs:element>`)
	var want TypeStart
	if !rt.TypeStart(complexRef(rt.program.TypeDerivations.AnyTypeID()), NoElement, &want) {
		t.Fatal("TypeStart(xs:anyType, NoElement) is missing")
	}
	if got := rt.AnyTypeStart(); got != want {
		t.Errorf("AnyTypeStart() = %+v, want %+v", got, want)
	}
}
