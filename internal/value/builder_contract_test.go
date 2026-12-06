package value_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestBuilderReserveChargesTypeStorage(t *testing.T) {
	t.Parallel()

	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 1})
	if _, err := builder.Reserve(); !errors.Is(err, value.ErrLimit) {
		t.Fatalf("Reserve() error = %v, want ErrLimit", err)
	}
}

func TestBuilderCoreReferenceAdmission(t *testing.T) {
	tests := []struct {
		name    string
		variety value.Variety
		late    string
	}{
		{name: "atomic self base", variety: value.Atomic, late: "self"},
		{name: "list self item", variety: value.List, late: "self"},
		{name: "atomic unreserved base", variety: value.Atomic, late: "unreserved"},
		{name: "list unreserved item", variety: value.List, late: "unreserved"},
		{name: "deep union then absent", variety: value.Union, late: "absent"},
		{name: "deep union then unreserved", variety: value.Union, late: "unreserved"},
		{name: "deep union then incomplete", variety: value.Union, late: "incomplete"},
		{name: "deep union then self", variety: value.Union, late: "self"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxDepth: 1})
			completed, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			atomic := value.TypeText{
				Base: value.BuiltinString, ListItem: value.NoType,
			}
			if completionErr := value.CompleteText(builder, completed, atomic); completionErr != nil {
				t.Fatal(completionErr)
			}
			target, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			incomplete, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			ref := target
			switch test.late {
			case "absent":
				ref = value.NoType
			case "unreserved":
				ref = incomplete + 1
			case "incomplete":
				ref = incomplete
			}
			spec := value.TypeText{Base: value.NoType, ListItem: value.NoType}
			switch test.variety {
			case value.Atomic:
				spec.Base = ref
			case value.List:
				spec.ListItem = ref
			case value.Union:
				spec.Union = []value.TypeID{completed, ref}
			}
			if err := value.CompleteText(builder, target, spec); !errors.Is(err, value.ErrMetadata) {
				t.Fatalf("Complete() error = %v, want ErrMetadata before any depth error", err)
			}
			if _, available := builder.InputRequirements(target); available {
				t.Fatal("rejected type became available")
			}
			if test.name == "atomic self base" {
				if err := value.CompleteText(builder, target, atomic); err != nil {
					t.Fatalf("Complete() retry error = %v", err)
				}
				got, err := builder.Validate(target, "x", value.Resolver{}, value.NeedCanonical)
				if err != nil || got.CanonicalText() != "x" {
					t.Fatalf("Validate() after retry = %q, %v, want x, nil", got.CanonicalText(), err)
				}
			}
		})
	}
}

func TestBuilderFailedCompleteExposesNoMetadataAndMayBeRetried(t *testing.T) {
	t.Parallel()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	resolved := value.Resolver{QName: func(string) (value.ExpandedName, bool) {
		return value.ExpandedName{Namespace: "urn:test", Local: "item", NamespaceID: value.NamespaceIDForTest("urn:test")}, true
	}}
	item, err := builder.AdmitEnumeration(value.BuiltinQName, "p:item", resolved)
	if err != nil {
		t.Fatal(err)
	}
	spec := value.TypeSpec{
		Base: value.BuiltinQName, ListItem: value.NoType,
		Facets: value.FacetSpec{Enumeration: []value.EnumerationLiteral{item}, Fixed: value.FacetEnumeration},
	}
	if err = builder.Complete(id, spec); !errors.Is(err, value.ErrMetadata) {
		t.Fatalf("Complete() with a fixed enumeration = %v, want ErrMetadata", err)
	}
	if got, available := builder.InputRequirements(id); available || got != (value.InputRequirements{}) {
		t.Fatalf("failed InputRequirements() = %#v, %t, want zero, false", got, available)
	}
	if got, available := builder.TypeView(id); available || !reflect.DeepEqual(got, value.TypeView{}) {
		t.Fatalf("failed TypeView() = %#v, %t, want zero, false", got, available)
	}
	spec.Facets.Fixed = 0
	if completionErr := builder.Complete(id, spec); completionErr != nil {
		t.Fatalf("Complete() retry = %v", completionErr)
	}
	if got, available := builder.InputRequirements(id); !available || !got.NeedsQName {
		t.Fatalf("retried InputRequirements() = %#v, %t, want QName requirement", got, available)
	}
	if got, available := builder.TypeView(id); !available || !got.HasEnumeration {
		t.Fatalf("retried TypeView() = %#v, %t, want enumeration", got, available)
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := program.Validate(id, "p:item", resolved, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); err != nil {
		t.Fatalf("sealed retried QName validation = %v", err)
	}
}

func TestBuilderCompleteRejectsANilPatternBeforeChargingStorage(t *testing.T) {
	t.Parallel()
	// docs/RESOURCE_LIMITS.md: a type slot is 512 bytes, so the builder has no
	// storage left for a pattern group after Reserve.
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 512})
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	text := value.BuiltinString
	spec := value.TypeSpec{Base: text, ListItem: value.NoType, Facets: value.FacetSpec{Patterns: []*value.Pattern{nil}}}
	if err = builder.Complete(id, spec); !errors.Is(err, value.ErrMetadata) || errors.Is(err, value.ErrLimit) {
		t.Fatalf("Complete() with a nil pattern = %v, want ErrMetadata and no limit failure", err)
	}
	if err = builder.Complete(id, value.TypeSpec{Base: text, ListItem: value.NoType}); err != nil {
		t.Fatalf("Complete() without facets after the rejection = %v, want nil", err)
	}
}

func TestBuilderMaxDepthBoundsDependencyDepthAtComplete(t *testing.T) {
	limits := value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}
	unionOf := func(t *testing.T, b *value.Builder, member value.TypeID) (value.TypeID, error) {
		t.Helper()
		id, err := b.Reserve()
		if err != nil {
			t.Fatal(err)
		}
		return id, value.CompleteText(b, id, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{member}})
	}
	for _, test := range []struct {
		name     string
		maxDepth uint16
		outer    error
	}{
		{name: "a union of a user union reaches depth one", maxDepth: 1, outer: value.ErrDepthLimit},
		{name: "a union of a user union is below depth two", maxDepth: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxDepth: test.maxDepth})
			inner, err := unionOf(t, b, value.BuiltinString)
			if err != nil {
				t.Fatalf("Complete() of a union of xs:string = %v, want nil", err)
			}
			outer, err := unionOf(t, b, inner)
			if !errors.Is(err, test.outer) {
				t.Fatalf("Complete() of a union of that union = %v, want %v", err, test.outer)
			}
			valid := []value.TypeID{inner}
			if test.outer == nil {
				valid = append(valid, outer)
			} else if err = value.CompleteText(b, outer, value.TypeText{Base: value.BuiltinString, ListItem: value.NoType}); err != nil {
				t.Fatal(err)
			}
			p, err := value.SealAll(b)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range valid {
				if _, err := p.Validate(id, "x", value.Resolver{}, 0, limits, new(value.Scratch)); err != nil {
					t.Fatalf("Validate(%d, %q) = %v, want nil", id, "x", err)
				}
				if _, err := p.ValidateBytes(id, []byte("x"), value.Resolver{}, 0, limits, new(value.Scratch)); err != nil {
					t.Fatalf("ValidateBytes(%d, %q) = %v, want nil", id, "x", err)
				}
			}
		})
	}
}

func TestIncrementalBuilderValidatesCompletedTypesBeforeSeal(t *testing.T) {
	b := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	derived, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = value.CompleteText(b, derived, value.TypeText{
		Facets: value.FacetText{Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true}},
		Base:   base, ListItem: value.NoType,
	}); !errors.Is(err, value.ErrMetadata) {
		t.Fatalf("Complete before base = %v, want ErrMetadata", err)
	}
	if err = value.CompleteText(b, base, value.TypeText{
		Base: value.BuiltinDecimal, ListItem: value.NoType,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Validate(base, "2", value.Resolver{}, value.NeedCanonical); err != nil {
		t.Fatalf("Validate completed base = %v", err)
	}
	if err = value.CompleteText(b, derived, value.TypeText{
		Facets: value.FacetText{Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true}},
		Base:   base, ListItem: value.NoType,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Validate(derived, "2", value.Resolver{}, 0); err != nil {
		t.Fatalf("Validate completed derived = %v", err)
	}
	p, err := value.SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Validate(derived, "2", value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); err != nil {
		t.Fatalf("Validate sealed derived = %v", err)
	}
}
