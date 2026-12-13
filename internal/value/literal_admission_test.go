package value_test

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func literalBuilder() *value.Builder {
	return value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
}

func completeNew(t *testing.T, builder *value.Builder, spec value.TypeSpec) value.TypeID {
	t.Helper()
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err := builder.Complete(id, spec); err != nil {
		t.Fatal(err)
	}
	return id
}

func restriction(base value.TypeID, facets value.FacetSpec) value.TypeSpec {
	return value.TypeSpec{Base: base, ListItem: value.NoType, Facets: facets}
}

func TestLiteralAdmissionRequiresACompletedBase(t *testing.T) {
	t.Parallel()
	builder := literalBuilder()
	reserved, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []value.TypeID{value.NoType, reserved} {
		if _, err := builder.AdmitEnumeration(id, "1", value.Resolver{}); !errors.Is(err, value.ErrMetadata) {
			t.Errorf("AdmitEnumeration(%d) = %v, want ErrMetadata", id, err)
		}
		if _, err := builder.AdmitBound(id, value.FacetMinInclusive, "1"); !errors.Is(err, value.ErrMetadata) {
			t.Errorf("AdmitBound(%d) = %v, want ErrMetadata", id, err)
		}
	}
	if err := builder.Complete(reserved, restriction(value.BuiltinDecimal, value.FacetSpec{})); err != nil {
		t.Fatal(err)
	}
	if _, err := builder.AdmitEnumeration(reserved, "1", value.Resolver{}); err != nil {
		t.Fatal(err)
	}
	if _, err := builder.AdmitBound(reserved, value.FacetMinInclusive, "1"); err != nil {
		t.Fatal(err)
	}
}

func TestAdmitEnumerationAppliesEveryFacetOfTheBase(t *testing.T) {
	t.Parallel()
	builder := literalBuilder()
	short := completeNew(t, builder, restriction(value.BuiltinString, value.FacetSpec{
		MaxLength: value.CardinalityFacet{Value: 2, Present: true},
	}))
	_, err := builder.AdmitEnumeration(short, "abcdef", value.Resolver{})
	if want := `value "abcdef" has length 6 characters; expected at most 2`; !errors.Is(err, value.ErrFacet) || err.Error() != want {
		t.Fatalf("AdmitEnumeration(%q) = %v, want ErrFacet %q", "abcdef", err, want)
	}
	if _, err := builder.AdmitEnumeration(short, "ab", value.Resolver{}); err != nil {
		t.Fatalf("AdmitEnumeration(%q) = %v, want nil", "ab", err)
	}
}

func TestAdmitBoundAppliesTheDigitFacetsOfTheBase(t *testing.T) {
	t.Parallel()
	builder := literalBuilder()
	twoDigits := completeNew(t, builder, restriction(value.BuiltinDecimal, value.FacetSpec{
		TotalDigits: value.CardinalityFacet{Value: 2, Present: true},
	}))
	_, err := builder.AdmitBound(twoDigits, value.FacetMinInclusive, "12345")
	if want := `value "12345" has 5 total digits; totalDigits permits at most 2`; !errors.Is(err, value.ErrFacet) || err.Error() != want {
		t.Fatalf("AdmitBound(%q) = %v, want ErrFacet %q", "12345", err, want)
	}
}

func TestCompleteAcceptsOnlyLiteralsAdmittedAgainstItsBase(t *testing.T) {
	t.Parallel()
	decimal := value.BuiltinDecimal
	other := func(t *testing.T, builder *value.Builder) value.TypeID {
		t.Helper()
		return completeNew(t, builder, restriction(decimal, value.FacetSpec{}))
	}
	admitEnumeration := func(t *testing.T, builder *value.Builder, base value.TypeID) value.EnumerationLiteral {
		t.Helper()
		literal, err := builder.AdmitEnumeration(base, "1", value.Resolver{})
		if err != nil {
			t.Fatal(err)
		}
		return literal
	}
	admitBound := func(t *testing.T, builder *value.Builder, base value.TypeID, facet value.FacetMask) value.BoundLiteral {
		t.Helper()
		literal, err := builder.AdmitBound(base, facet, "1")
		if err != nil {
			t.Fatal(err)
		}
		return literal
	}
	tests := []struct {
		name string
		spec func(t *testing.T, builder *value.Builder) value.TypeSpec
		want error
	}{
		{name: "enumeration admitted against the base", spec: func(t *testing.T, builder *value.Builder) value.TypeSpec {
			t.Helper()
			return restriction(decimal, value.FacetSpec{Enumeration: []value.EnumerationLiteral{admitEnumeration(t, builder, decimal)}})
		}},
		{name: "bound admitted against the base for its facet", spec: func(t *testing.T, builder *value.Builder) value.TypeSpec {
			t.Helper()
			return restriction(decimal, value.FacetSpec{MaxExclusive: admitBound(t, builder, decimal, value.FacetMaxExclusive)})
		}},
		{name: "enumeration never admitted", want: value.ErrMetadata, spec: func(*testing.T, *value.Builder) value.TypeSpec {
			return restriction(decimal, value.FacetSpec{Enumeration: []value.EnumerationLiteral{{}}})
		}},
		{name: "enumeration admitted against another base", want: value.ErrMetadata, spec: func(t *testing.T, builder *value.Builder) value.TypeSpec {
			t.Helper()
			return restriction(decimal, value.FacetSpec{Enumeration: []value.EnumerationLiteral{admitEnumeration(t, builder, other(t, builder))}})
		}},
		{name: "bound admitted against another base", want: value.ErrMetadata, spec: func(t *testing.T, builder *value.Builder) value.TypeSpec {
			t.Helper()
			return restriction(decimal, value.FacetSpec{MinInclusive: admitBound(t, builder, other(t, builder), value.FacetMinInclusive)})
		}},
		{name: "bound admitted for another facet", want: value.ErrMetadata, spec: func(t *testing.T, builder *value.Builder) value.TypeSpec {
			t.Helper()
			return restriction(decimal, value.FacetSpec{MinInclusive: admitBound(t, builder, decimal, value.FacetMinExclusive)})
		}},
		{name: "enumeration admitted by another builder", want: value.ErrMetadata, spec: func(t *testing.T, _ *value.Builder) value.TypeSpec {
			t.Helper()
			return restriction(decimal, value.FacetSpec{Enumeration: []value.EnumerationLiteral{admitEnumeration(t, literalBuilder(), decimal)}})
		}},
		{name: "bound admitted by another builder", want: value.ErrMetadata, spec: func(t *testing.T, _ *value.Builder) value.TypeSpec {
			t.Helper()
			return restriction(decimal, value.FacetSpec{MinInclusive: admitBound(t, literalBuilder(), decimal, value.FacetMinInclusive)})
		}},
		{name: "enumeration on a list that has no base", want: value.ErrMetadata, spec: func(t *testing.T, builder *value.Builder) value.TypeSpec {
			t.Helper()
			return value.TypeSpec{Base: value.NoType, ListItem: decimal, Facets: value.FacetSpec{
				Enumeration: []value.EnumerationLiteral{admitEnumeration(t, builder, decimal)},
			}}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			builder := literalBuilder()
			id, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			if err := builder.Complete(id, test.spec(t, builder)); !errors.Is(err, test.want) {
				t.Fatalf("Complete() = %v, want %v", err, test.want)
			}
			if _, available := builder.TypeView(id); available != (test.want == nil) {
				t.Fatalf("TypeView() available = %t after Complete() = %v", available, test.want)
			}
		})
	}
}

func TestCompleteRefusesALiteralWhoseUserBaseATruncateMayHaveReplaced(t *testing.T) {
	t.Parallel()
	builder := literalBuilder()
	decimal := value.BuiltinDecimal
	base := completeNew(t, builder, restriction(decimal, value.FacetSpec{}))
	fromUserBase, err := builder.AdmitEnumeration(base, "1", value.Resolver{})
	if err != nil {
		t.Fatal(err)
	}
	fromBuiltin, err := builder.AdmitEnumeration(decimal, "1", value.Resolver{})
	if err != nil {
		t.Fatal(err)
	}
	if err = builder.Truncate(base, value.NoType); err != nil {
		t.Fatal(err)
	}
	replacement := completeNew(t, builder, restriction(value.BuiltinString, value.FacetSpec{}))
	if replacement != base {
		t.Fatalf("replacement ID = %d, want the removed ID %d", replacement, base)
	}
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	stale := restriction(base, value.FacetSpec{Enumeration: []value.EnumerationLiteral{fromUserBase}})
	if err = builder.Complete(id, stale); !errors.Is(err, value.ErrMetadata) {
		t.Fatalf("Complete() with a literal of the removed base = %v, want ErrMetadata", err)
	}
	kept := restriction(decimal, value.FacetSpec{Enumeration: []value.EnumerationLiteral{fromBuiltin}})
	if err = builder.Complete(id, kept); err != nil {
		t.Fatalf("Complete() with a literal of a builtin base after Truncate = %v", err)
	}
}

func TestEachLiteralAdmissionHasItsOwnConstructionWork(t *testing.T) {
	t.Parallel()
	// One visit of a lexical value costs its byte length plus one.
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxConstructionWork: 2})
	decimal := value.BuiltinDecimal
	for range 3 {
		if _, err := builder.AdmitEnumeration(decimal, "1", value.Resolver{}); err != nil {
			t.Fatalf("AdmitEnumeration(%q) within the work limit = %v", "1", err)
		}
		if _, err := builder.AdmitBound(decimal, value.FacetMinInclusive, "1"); err != nil {
			t.Fatalf("AdmitBound(%q) within the work limit = %v", "1", err)
		}
	}
	if _, err := builder.AdmitEnumeration(decimal, "12", value.Resolver{}); !errors.Is(err, value.ErrLimit) {
		t.Fatalf("AdmitEnumeration(%q) above the work limit = %v, want ErrLimit", "12", err)
	}
	if _, err := builder.AdmitBound(decimal, value.FacetMinInclusive, "12"); !errors.Is(err, value.ErrLimit) {
		t.Fatalf("AdmitBound(%q) above the work limit = %v, want ErrLimit", "12", err)
	}
}
