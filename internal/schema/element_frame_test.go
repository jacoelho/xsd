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
			{Kind: compiledModelEmpty},
		}),
		Elements: newElementReadTable([]elementDecl{
			{Type: simpleRef(stringID)},
			{Type: simpleRef(integerID), ValueConstraint: &valueConstraint{Fixed: true}},
		}, allReachable(2)),
	}}

	read := elementFrame(rt, complexRef(1), 1)
	if read.SimpleContent != stringID {
		t.Fatalf("SimpleContent = %d, want %d from effective type", read.SimpleContent, stringID)
	}
	if read.TextContent.AllowsMixedContent() || !read.TextContent.HasFixedElementValue() || !read.TextContent.HasValueConstraint() {
		t.Fatalf("TextContent = %+v, want simple content and fixed constraint", read.TextContent)
	}
	state := read.Content
	if state.model != modelID || !rt.CompleteContent(state) || read.AllWords != 0 {
		t.Fatalf("Content = %+v, want empty model %d with no all-group storage", read.Content, modelID)
	}

	// The declaration's type is deliberately simple while the effective type
	// is complex. The frame must use the selected effective type and retain the
	// declaration only for constraints.
	if complexRead := elementFrame(rt, complexRef(0), 0); complexRead.SimpleContent != NoSimpleType {
		t.Fatalf("complex type without simple content = %d, want NoSimpleType", complexRead.SimpleContent)
	}
}

func TestSchemaReadsReportSimpleContentOnlyForTheSimpleVariety(t *testing.T) {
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
			{textType: stringID, contentKind: contentSimple},
			{textType: stringID, contentKind: contentEmpty},
		},
		CompiledModels: testCompiledModelReads([]compiledModelRead{{Kind: compiledModelEmpty}}),
	}}
	if info := typeInfo(rt, complexRef(0)); info.Unavailable {
		t.Fatalf("TypeInfo(simple content) = %+v, want available", info)
	}
	if frame := elementFrame(rt, complexRef(0), NoElement); frame.SimpleContent != stringID {
		t.Fatalf("ElementFrame(simple content) = %+v; want string type", frame)
	}
	if frame := elementFrame(rt, complexRef(1), NoElement); frame.SimpleContent != NoSimpleType {
		t.Fatalf("ElementFrame(empty content with stray text ID) = %+v; want NoSimpleType", frame)
	}
}
