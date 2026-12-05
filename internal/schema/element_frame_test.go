package schema

import (
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestElementFrameUsesEffectiveTypeAndDeclarationConstraint(t *testing.T) {
	t.Parallel()

	program, err := sealAll(value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatalf("value.Builder.SealKeeping() error = %v", err)
	}
	stringID := value.BuiltinString
	integerID, ok := builtinTypeID("integer")
	if !ok {
		t.Fatal("missing builtin integer type")
	}
	modelID := contentModelID(1)
	rt := &Schema{program: schemaProgram{
		Value:                 program,
		AttributeUseSets:      []AttributeUseSetRead{{}},
		SimpleTypeUnavailable: make([]bool, value.BuiltinTypeCount),
		ComplexTypes: []complexTypeRead{
			{},
			{
				contentModel: modelID,
				textType:     stringID,
				contentKind:  contentSimple,
			},
		},
		CompiledModels: testCompiledModelReads([]compiledModelRead{
			{},
			{Start: 7, AllBitLen: 2},
		}),
		Elements: newElementReadTable([]elementDecl{
			{Type: simpleRef(stringID)},
			{Type: simpleRef(integerID), ValueConstraint: &valueConstraint{Fixed: true}},
		}, allReachable(2)),
	}}

	read, ok := elementFrame(rt, complexRef(1), 1)
	if !ok {
		t.Fatal("ElementFrame() failed for valid effective type and declaration")
	}
	if read.SimpleContent != stringID {
		t.Fatalf("SimpleContent = %d, want %d from effective type", read.SimpleContent, stringID)
	}
	if read.TextContent.AllowsMixedContent() || !read.TextContent.HasFixedElementValue() || !read.TextContent.HasValueConstraint() {
		t.Fatalf("TextContent = %+v, want simple content and fixed constraint", read.TextContent)
	}
	state := read.Content
	if state.model != modelID || state.state != 7 || read.AllBitLen != 2 {
		t.Fatalf("Content = %+v, want model %d start 7 all-bit length 2", read.Content, modelID)
	}

	// The declaration's type is deliberately simple while the effective type
	// is complex. The frame must use the selected effective type and retain the
	// declaration only for constraints.
	complexRead, ok := elementFrame(rt, complexRef(0), 0)
	if !ok {
		t.Fatal("ElementFrame() failed for valid complex type without simple content")
	}
	if complexRead.SimpleContent != NoSimpleType {
		t.Fatalf("complex type without simple content = %d, want NoSimpleType", complexRead.SimpleContent)
	}

	if _, ok := elementFrame(rt, TypeID{}, 1); ok {
		t.Fatal("ElementFrame() accepted an untyped runtime type")
	}
	if _, ok := elementFrame(rt, complexRef(1), 2); ok {
		t.Fatal("ElementFrame() accepted an invalid declaration ID")
	}
}

func TestSchemaReadsRejectInvalidSimpleContent(t *testing.T) {
	program, sealErr := sealAll(value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if sealErr != nil {
		t.Fatal(sealErr)
	}
	stringID := value.BuiltinString
	rt := &Schema{program: schemaProgram{
		Value:                 program,
		AttributeUseSets:      []AttributeUseSetRead{{}},
		SimpleTypeUnavailable: make([]bool, value.BuiltinTypeCount),
		ComplexTypes: []complexTypeRead{
			{textType: NoSimpleType, contentKind: contentSimple},
			{textType: stringID, contentKind: contentSimple},
			{textType: stringID, contentKind: contentEmpty},
		},
		CompiledModels: testCompiledModelReads([]compiledModelRead{{Kind: compiledModelEmpty}}),
	}}
	for _, id := range []complexTypeID{0} {
		if info, valid := typeInfo(rt, complexRef(id)); valid {
			t.Fatalf("TypeInfo(%d) accepted present invalid simple content: %+v", id, info)
		}
		if frame, valid := elementFrame(rt, complexRef(id), NoElement); valid {
			t.Fatalf("ElementFrame(%d) accepted present invalid simple content: %+v", id, frame)
		}
	}
	if info, valid := typeInfo(rt, complexRef(1)); !valid || info.Unavailable {
		t.Fatalf("TypeInfo(valid simple content) = %+v, %v", info, valid)
	}
	if frame, valid := elementFrame(rt, complexRef(1), NoElement); !valid || frame.SimpleContent != stringID {
		t.Fatalf("ElementFrame(valid simple content) = %+v, %v; want string type", frame, valid)
	}
	if _, valid := typeInfo(rt, complexRef(2)); !valid {
		t.Fatal("TypeInfo(absent simple content with stray text ID) failed")
	}
	if frame, valid := elementFrame(rt, complexRef(2), NoElement); !valid || frame.SimpleContent != NoSimpleType {
		t.Fatalf("ElementFrame(absent simple content) = %+v, %v; want NoSimpleType", frame, valid)
	}
}
