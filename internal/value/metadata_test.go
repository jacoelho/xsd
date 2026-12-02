package value

import (
	"errors"
	"reflect"
	"testing"
)

func TestProgramInputRequirementsUnconstrainedString(t *testing.T) {
	program, types := unconstrainedStringQueryProgram(t)
	tests := []struct {
		name                         string
		id                           TypeID
		wantLexical, wantUnconstrain bool
	}{
		{name: "anySimpleType", id: AnySimpleTypeID, wantLexical: true, wantUnconstrain: true},
		{name: "string", id: BuiltinString, wantLexical: true, wantUnconstrain: true},
		{name: "derived string", id: types["derived"], wantLexical: true, wantUnconstrain: true},
		{name: "normalized string", id: BuiltinNormalizedString},
		{name: "identity string", id: types["identity"]},
		{name: "reference string", id: types["reference"]},
		{name: "facet string", id: types["facet"], wantLexical: true},
		{name: "inherited facet string", id: types["inherited facet"], wantLexical: true},
		{name: "union", id: types["union"]},
		{name: "list", id: types["list"]},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requirements, valid := program.InputRequirements(test.id)
			if !valid {
				t.Fatal("InputRequirements reported an invalid type")
			}
			if requirements.LexicalCanonical != test.wantLexical || requirements.UnconstrainedString != test.wantUnconstrain {
				t.Fatalf("LexicalCanonical=%v UnconstrainedString=%v, want %v %v",
					requirements.LexicalCanonical, requirements.UnconstrainedString, test.wantLexical, test.wantUnconstrain)
			}
		})
	}

	if got, valid := program.InputRequirements(NoType); valid || got.UnconstrainedString || got.LexicalCanonical {
		t.Fatalf("InputRequirements(NoType) = %v, %v, want zero, false", got, valid)
	}
}

func TestProgramInputRequirementsOwnsScalarAdmissionPolicy(t *testing.T) {
	program, types := unconstrainedStringQueryProgram(t)
	for _, test := range []struct {
		name                string
		id                  TypeID
		needsQName          bool
		documentIdentity    bool
		carriesID           bool
		unconstrainedString bool
	}{
		{name: "string", id: BuiltinString, unconstrainedString: true},
		{name: "identity", id: types["identity"], documentIdentity: true, carriesID: true},
		{name: "reference", id: types["reference"], documentIdentity: true},
		{name: "IDREFS", id: BuiltinIDREFS, documentIdentity: true},
		{name: "list", id: types["list"]},
		{name: "qname", id: BuiltinQName, needsQName: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, valid := program.InputRequirements(test.id)
			if !valid {
				t.Fatal("InputRequirements reported an invalid type")
			}
			if got.NeedsQName != test.needsQName || got.CarriesID != test.carriesID || got.DocumentIdentity != test.documentIdentity || got.UnconstrainedString != test.unconstrainedString {
				t.Fatalf("InputRequirements() = %#v, want NeedsQName=%v DocumentIdentity=%v CarriesID=%v UnconstrainedString=%v", got, test.needsQName, test.documentIdentity, test.carriesID, test.unconstrainedString)
			}
		})
	}
	if got, valid := program.InputRequirements(NoType); valid || got != (InputRequirements{}) {
		t.Fatalf("InputRequirements(NoType) = %#v, %v, want zero,false", got, valid)
	}
}

func TestBuilderMetadataLifecycle(t *testing.T) {
	assertUnavailable := func(builder *Builder, id TypeID) {
		t.Helper()
		if got, valid := builder.InputRequirements(id); valid || got != (InputRequirements{}) {
			t.Fatalf("builder InputRequirements(%d) = %#v, %v; want zero, false", id, got, valid)
		}
		if got, valid := builder.TypeView(id); valid || !reflect.DeepEqual(got, TypeView{}) {
			t.Fatalf("builder TypeView(%d) = %#v, %v; want zero, false", id, got, valid)
		}
	}
	assertUnavailable(nil, BuiltinString)
	assertUnavailable(&Builder{}, BuiltinString)
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	assertUnavailable(builder, NoType)
	assertUnavailable(builder, BuiltinTypeCount+99)
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	assertUnavailable(builder, id)
	spec := TypeText{
		Base: BuiltinString, ListItem: NoType,
	}
	if completeErr := CompleteText(builder, id, spec); completeErr != nil {
		t.Fatal(completeErr)
	}
	requirements, requirementsValid := builder.InputRequirements(id)
	if !requirementsValid || !requirements.UnconstrainedString {
		t.Fatalf("builder InputRequirements() = %#v, %v; want unconstrained string, true", requirements, requirementsValid)
	}
	view, viewValid := builder.TypeView(id)
	if !viewValid || view.Variety != Atomic || view.Primitive != PrimitiveString || view.Whitespace != WhitespacePreserve {
		t.Fatalf("completed TypeView() = %#v, %v; want atomic string with preserved whitespace", view, viewValid)
	}
	if _, validateErr := builder.Validate(id, "value", Resolver{}, 0); validateErr != nil {
		t.Fatalf("builder Validate() = %v", validateErr)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	assertUnavailable(builder, id)
	if reserved, reserveErr := builder.Reserve(); reserved != NoType || !errors.Is(reserveErr, ErrMetadata) {
		t.Fatalf("Reserve after SealKeeping = %d, %v; want NoType, ErrMetadata", reserved, reserveErr)
	}
	if capacityErr := builder.ReserveCapacity(2); !errors.Is(capacityErr, ErrMetadata) {
		t.Fatalf("ReserveCapacity after SealKeeping = %v; want ErrMetadata", capacityErr)
	}
	if completionErr := CompleteText(builder, id, spec); !errors.Is(completionErr, ErrMetadata) {
		t.Fatalf("Complete after SealKeeping = %v; want ErrMetadata", completionErr)
	}
	if _, validationErr := builder.Validate(id, "x", Resolver{}, NeedCanonical); !errors.Is(validationErr, ErrMetadata) {
		t.Fatalf("Builder Validate after SealKeeping = %v; want ErrMetadata", validationErr)
	}
	if repeated, sealErr := SealAll(builder); repeated != nil || !errors.Is(sealErr, ErrMetadata) {
		t.Fatalf("repeated SealKeeping = %v, %v; want nil, ErrMetadata", repeated, sealErr)
	}
	if got, validationErr := program.Validate(id, "x", Resolver{}, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch)); validationErr != nil || got.CanonicalText() != "x" {
		t.Fatalf("published Validate after rejected Builder calls = %q, %v; want x, nil", got.CanonicalText(), validationErr)
	}
	if got, valid := program.InputRequirements(id); !valid || got != requirements {
		t.Fatalf("sealed InputRequirements() = %#v, %v; want %#v, true", got, valid, requirements)
	}
	for _, test := range []struct {
		name    string
		program *Program
		id      TypeID
	}{
		{name: "absent type", program: program, id: NoType},
		{name: "out of range", program: program, id: id + 99},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, valid := test.program.InputRequirements(test.id); valid || got != (InputRequirements{}) {
				t.Fatalf("InputRequirements(%d) = %#v, %v; want zero, false", test.id, got, valid)
			}
		})
	}
}

func TestBuilderTypeViewOfAUnionDoesNotAllocate(t *testing.T) {
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if completeErr := CompleteText(builder, id, TypeText{
		Base: NoType, ListItem: NoType,
		Union: []TypeID{BuiltinBoolean, BuiltinDecimal},
	}); completeErr != nil {
		t.Fatal(completeErr)
	}
	if allocs := testing.AllocsPerRun(10, func() {
		if view, ok := builder.TypeView(id); !ok || view.Variety != Union {
			t.Fatalf("TypeView() = %#v, %v; want a union", view, ok)
		}
	}); allocs != 0 {
		t.Errorf("TypeView() allocations = %v, want 0", allocs)
	}
}

func TestBuilderTypeViewReportsEffectiveEnumeration(t *testing.T) {
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base := BuiltinString
	for _, test := range []struct {
		name   string
		facets FacetText
		want   bool
	}{
		{name: "absent"},
		{name: "own", facets: FacetText{Enumeration: []LiteralText{{Lexical: "value"}}}, want: true},
		{name: "inherited", want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			id, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			if err := CompleteText(builder, id, TypeText{
				Base: base, ListItem: NoType, Facets: test.facets,
			}); err != nil {
				t.Fatal(err)
			}
			view, valid := builder.TypeView(id)
			if !valid || view.HasEnumeration != test.want {
				t.Fatalf("TypeView().HasEnumeration = %v, %v; want %v, true", view.HasEnumeration, valid, test.want)
			}
			base = id
		})
	}
}

func unconstrainedStringQueryProgram(t *testing.T) (*Program, map[string]TypeID) {
	t.Helper()
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	types := make(map[string]TypeID)
	for name, spec := range map[string]TypeText{
		"derived": {
			Base:     BuiltinString,
			ListItem: NoType,
		},
		"identity": {
			Base:     BuiltinID,
			ListItem: NoType,
		},
		"reference": {
			Base:     BuiltinIDREF,
			ListItem: NoType,
		},
		"facet": {
			Base:     BuiltinString,
			ListItem: NoType,
			Facets: FacetText{Enumeration: []LiteralText{{
				Lexical: "value",
			}}},
		},
		"union": {
			Union:    []TypeID{BuiltinString, BuiltinInt},
			Base:     NoType,
			ListItem: NoType,
		},
		"list": {
			Base:     NoType,
			ListItem: BuiltinString,
		},
	} {
		id, err := builder.Reserve()
		if err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		err = CompleteText(builder, id, spec)
		if err != nil {
			t.Fatalf("Add(%s) error = %v", name, err)
		}
		types[name] = id
	}
	// Completed after the map loop because it derives from "facet".
	inherited, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	if err = CompleteText(builder, inherited, TypeText{
		Base: types["facet"], ListItem: NoType,
	}); err != nil {
		t.Fatalf("Add(inherited facet) error = %v", err)
	}
	types["inherited facet"] = inherited
	program, err := SealAll(builder)
	if err != nil {
		t.Fatalf("SealKeeping() error = %v", err)
	}
	return program, types
}

func TestBuilderUnionHasFacetsRequiresCompletionAndIncludesInheritance(t *testing.T) {
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base := NoType
	for _, test := range []struct {
		name   string
		facets FacetText
		want   bool
	}{
		{name: "plain"},
		{name: "enumeration", facets: FacetText{Enumeration: []LiteralText{{Lexical: "1"}}}, want: true},
		{name: "inherited", want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			id, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			if constrained, available := builder.UnionHasFacets(id); available || constrained {
				t.Fatalf("reserved union facets = %v, %v, want false, false", constrained, available)
			}
			spec := TypeText{Base: base, ListItem: NoType, Facets: test.facets}
			if base == NoType {
				spec.Union = []TypeID{BuiltinInteger}
			}
			if err := CompleteText(builder, id, spec); err != nil {
				t.Fatal(err)
			}
			if constrained, available := builder.UnionHasFacets(id); !available || constrained != test.want {
				t.Fatalf("completed union facets = %v, %v, want %v, true", constrained, available, test.want)
			}
			base = id
		})
	}
}
