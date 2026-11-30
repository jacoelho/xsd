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
		{name: "string", id: builtinString, wantLexical: true, wantUnconstrain: true},
		{name: "derived string", id: types["derived"], wantLexical: true, wantUnconstrain: true},
		{name: "normalized string", id: builtinNormalizedString},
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
		{name: "string", id: builtinString, unconstrainedString: true},
		{name: "identity", id: types["identity"], documentIdentity: true, carriesID: true},
		{name: "reference", id: types["reference"], documentIdentity: true},
		{name: "IDREFS", id: builtinIDREFS, documentIdentity: true},
		{name: "list", id: types["list"]},
		{name: "qname", id: builtinQName, needsQName: true},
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
	assertUnavailable(nil, builtinString)
	assertUnavailable(&Builder{}, builtinString)
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	assertUnavailable(builder, NoType)
	assertUnavailable(builder, BuiltinTypeCount+99)
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	assertUnavailable(builder, id)
	spec := TypeText{
		Base: BuiltinType(PrimitiveString), ListItem: NoType,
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
		{name: "nil", id: builtinString},
		{name: "zero", program: &Program{}, id: builtinString},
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

func TestBuilderTypeViewOwnsUnionCopy(t *testing.T) {
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if completeErr := CompleteText(builder, id, TypeText{
		Base: NoType, ListItem: NoType,
		Union: []TypeID{builtinBoolean, builtinDecimal},
	}); completeErr != nil {
		t.Fatal(completeErr)
	}
	view, valid := builder.TypeView(id)
	if !valid || len(view.Union) != 2 {
		t.Fatalf("TypeView() = %#v, %v; want two union members", view, valid)
	}
	view.Union[0] = builtinInt
	again, valid := builder.TypeView(id)
	if !valid || !reflect.DeepEqual(again.Union, []TypeID{builtinBoolean, builtinDecimal}) {
		t.Fatalf("TypeView() after returned-slice mutation = %#v, %v; want boolean, decimal", again, valid)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	validated, err := program.Validate(id, "true", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
	if err != nil || validated.Type() != id {
		t.Fatalf("Validate(true) = type %d, %v; want %d through the boolean member", validated.Type(), err, id)
	}
}

func TestBuilderTypeViewReportsEffectiveEnumeration(t *testing.T) {
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base := BuiltinType(PrimitiveString)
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

func BenchmarkProgramInputRequirementsUnconstrainedString(b *testing.B) {
	program, types := unconstrainedStringQueryProgram(b)
	for _, test := range []struct {
		name string
		id   TypeID
	}{
		{name: "builtin", id: builtinString},
		{name: "union", id: types["union"]},
		{name: "facet", id: types["facet"]},
	} {
		b.Run(test.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				requirements, _ := program.InputRequirements(test.id)
				benchmarkUnconstrainedStringResult = requirements.UnconstrainedString
			}
		})
	}
}

var benchmarkUnconstrainedStringResult bool

func unconstrainedStringQueryProgram(tb testing.TB) (*Program, map[string]TypeID) {
	tb.Helper()
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	types := make(map[string]TypeID)
	for name, spec := range map[string]TypeText{
		"derived": {
			Base:     builtinString,
			ListItem: NoType,
		},
		"identity": {
			Base:     builtinID,
			ListItem: NoType,
		},
		"reference": {
			Base:     builtinIDREF,
			ListItem: NoType,
		},
		"facet": {
			Base:     BuiltinType(PrimitiveString),
			ListItem: NoType,
			Facets: FacetText{Enumeration: []LiteralText{{
				Lexical: "value",
			}}},
		},
		"union": {
			Union:    []TypeID{builtinString, builtinInt},
			Base:     NoType,
			ListItem: NoType,
		},
		"list": {
			Base:     NoType,
			ListItem: builtinString,
		},
	} {
		id, err := builder.Reserve()
		if err != nil {
			tb.Fatalf("Reserve() error = %v", err)
		}
		err = CompleteText(builder, id, spec)
		if err != nil {
			tb.Fatalf("Add(%s) error = %v", name, err)
		}
		types[name] = id
	}
	// Completed after the map loop because it derives from "facet".
	inherited, err := builder.Reserve()
	if err != nil {
		tb.Fatalf("Reserve() error = %v", err)
	}
	if err = CompleteText(builder, inherited, TypeText{
		Base: types["facet"], ListItem: NoType,
	}); err != nil {
		tb.Fatalf("Add(inherited facet) error = %v", err)
	}
	types["inherited facet"] = inherited
	program, err := SealAll(builder)
	if err != nil {
		tb.Fatalf("SealKeeping() error = %v", err)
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
				spec.Union = []TypeID{builtinInteger}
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
