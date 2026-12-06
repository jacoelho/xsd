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
	}, []contentModelID{0, 0}, []attributeUseSet{{}})
	if err != nil {
		t.Fatal(err)
	}
	rt := &Schema{program: schemaProgram{
		AttributeUseSets: []AttributeUseSetRead{{}},
		ComplexTypes:     reads,
		CompiledModels:   testCompiledModelReads([]compiledModelRead{{Kind: compiledModelEmpty}}),
	}}
	info := typeInfo(rt, complexRef(0))
	if info != (TypeInfo{Block: DerivationRestriction, Abstract: true}) {
		t.Fatalf("TypeInfo(abstract) = %+v, want restriction block and abstract", info)
	}
	concrete := typeInfo(rt, complexRef(1))
	if concrete != (TypeInfo{Block: DerivationRestriction}) {
		t.Fatalf("TypeInfo(concrete) = %+v, want restriction block and concrete", concrete)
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
		Base:     value.NoType,
		ListItem: value.BuiltinString,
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
		AttributeUseSets:      []AttributeUseSetRead{{}},
		SimpleTypeUnavailable: unavailable,
		ComplexTypes: []complexTypeRead{
			{textType: unavailableList, contentKind: contentSimple},
			{textType: missing, contentKind: contentSimple},
		},
		CompiledModels: testCompiledModelReads([]compiledModelRead{{Kind: compiledModelEmpty}}),
	}}

	for _, id := range []TypeID{simpleRef(missing), simpleRef(unavailableList), complexRef(0)} {
		if info := typeInfo(rt, id); !info.Unavailable {
			t.Fatalf("TypeInfo(%+v) = %+v; want unavailable", id, info)
		}
	}
	for _, id := range []SimpleTypeID{missing, unavailableList} {
		if !rt.SimpleTypeUnavailable(id) {
			t.Fatalf("SimpleTypeUnavailable(%d) = false, want true", id)
		}
	}
	available := value.BuiltinString
	if rt.SimpleTypeUnavailable(available) {
		t.Fatal("SimpleTypeUnavailable(available) = true, want false")
	}
	for _, id := range []TypeID{simpleRef(available), simpleRef(availableList)} {
		if info := typeInfo(rt, id); info.Unavailable {
			t.Fatalf("TypeInfo(%+v) = %+v; want available", id, info)
		}
	}
	if info := typeInfo(rt, complexRef(1)); !info.Unavailable {
		t.Fatalf("TypeInfo(complex type with direct missing text type) = %+v; want unavailable", info)
	}
}
