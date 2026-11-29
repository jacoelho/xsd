package schema

import (
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestSchemaTypeInfoProjection(t *testing.T) {
	t.Parallel()

	reads, _, err := newComplexTypeReads([]complexTypeMetadata{
		{Block: DerivationRestriction, Abstract: true},
		{Block: DerivationRestriction},
	}, []contentModelID{noContentModel, noContentModel}, []attributeUseSet{{}})
	if err != nil {
		t.Fatal(err)
	}
	rt := &Schema{program: schemaProgram{ComplexTypes: reads}}
	info, ok := typeInfo(rt, ComplexRef(0))
	if !ok || info != (TypeInfo{Block: DerivationRestriction, Abstract: true}) {
		t.Fatalf("TypeInfo(abstract) = %+v, %v, want restriction block and abstract", info, ok)
	}
	concrete, ok := typeInfo(rt, ComplexRef(1))
	if !ok || concrete != (TypeInfo{Block: DerivationRestriction}) {
		t.Fatalf("TypeInfo(concrete) = %+v, %v, want restriction block and concrete", concrete, ok)
	}
	if info == concrete {
		t.Fatal("type info values match despite different abstract flag")
	}
}

func TestSchemaTypeInfoClassifiesUnavailableSimpleDependencies(t *testing.T) {
	t.Parallel()

	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	availableList, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = builder.Complete(availableList, value.TypeSpec{
		Variety:           value.List,
		Primitive:         value.PrimitiveString,
		Whitespace:        value.WhitespaceCollapse,
		WhitespacePresent: true,
		Base:              value.NoType,
		ListItem:          value.BuiltinType(value.PrimitiveString),
	})
	if err != nil {
		t.Fatalf("value.Builder.Complete() error = %v", err)
	}
	program, err := sealAll(builder)
	if err != nil {
		t.Fatalf("value.Builder.SealKeeping() error = %v", err)
	}
	missing := value.BuiltinTypeCount + 1
	unavailableList := value.BuiltinTypeCount + 2
	unavailable := make([]bool, int(unavailableList)+1)
	unavailable[missing] = true
	unavailable[unavailableList] = true
	rt := &Schema{program: schemaProgram{
		Value:                 program,
		SimpleTypeUnavailable: unavailable,
		ComplexTypes: []complexTypeRead{
			{contentModel: noContentModel, textType: unavailableList, contentKind: contentSimple},
			{contentModel: noContentModel, textType: missing, contentKind: contentSimple},
		},
	}}

	for _, id := range []TypeID{SimpleRef(missing), SimpleRef(unavailableList), ComplexRef(0)} {
		info, ok := typeInfo(rt, id)
		if !ok || !info.Unavailable {
			t.Fatalf("TypeInfo(%+v) = %+v, %v; want unavailable", id, info, ok)
		}
	}
	for _, id := range []SimpleTypeID{missing, unavailableList} {
		unavailable, ok := rt.SimpleTypeUnavailable(id)
		if !ok || !unavailable {
			t.Fatalf("SimpleTypeUnavailable(%d) = %v, %v; want true, true", id, unavailable, ok)
		}
	}
	available := value.BuiltinType(value.PrimitiveString)
	if unavailable, ok := rt.SimpleTypeUnavailable(available); !ok || unavailable {
		t.Fatalf("SimpleTypeUnavailable(available) = %v, %v", unavailable, ok)
	}
	invalid := unavailableList + 1
	if _, ok := rt.SimpleTypeUnavailable(invalid); ok {
		t.Fatal("SimpleTypeUnavailable(invalid) succeeded")
	}
	for _, id := range []TypeID{SimpleRef(available), SimpleRef(availableList)} {
		info, ok := typeInfo(rt, id)
		if !ok || info.Unavailable {
			t.Fatalf("TypeInfo(%+v) = %+v, %v; want available", id, info, ok)
		}
	}
	if _, ok := typeInfo(rt, SimpleRef(invalid)); ok {
		t.Fatal("TypeInfo(invalid simple ID) succeeded")
	}
	if info, ok := typeInfo(rt, ComplexRef(1)); !ok || !info.Unavailable {
		t.Fatalf("TypeInfo(complex type with direct missing text type) = %+v, %v; want unavailable", info, ok)
	}
}
