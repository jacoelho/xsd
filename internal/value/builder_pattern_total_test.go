package value_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xsdregex"
)

// patternTotalUnit is the documented cost of matching 1,000 ASCII characters
// against a one-class repeat such as [a-z]+: 1,000 bytes plus 1,000
// characters.
const patternTotalUnit = 2_000

func patternItemType(t *testing.T, builder *value.Builder) value.TypeID {
	t.Helper()
	pattern, err := xsdregex.Compile("[a-z]+")
	if err != nil {
		t.Fatal(err)
	}
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err := value.CompleteText(builder, id, value.TypeText{
		Base: value.BuiltinType(value.PrimitiveString), ListItem: value.NoType,
		Facets: value.FacetText{Whitespace: value.WhitespaceFacet{Mode: value.WhitespacePreserve, Present: true}, Patterns: [][]*value.Pattern{{pattern}}},
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestBuilderValidateChargesAggregatePatternAccount(t *testing.T) {
	t.Parallel()

	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: patternTotalUnit})
	id := patternItemType(t, builder)
	input := strings.Repeat("a", 1_000)
	if _, err := builder.Validate(id, input, value.Resolver{}, 0); err != nil {
		t.Fatalf("first Validate() error = %v", err)
	}
	_, err := builder.Validate(id, input, value.Resolver{}, 0)
	if !errors.Is(err, value.ErrPatternTotalLimit) || errors.Is(err, value.ErrPatternLimit) {
		t.Fatalf("second Validate() error = %v, want ErrPatternTotalLimit and not ErrPatternLimit", err)
	}
}

func TestBuilderAdmitEnumerationChargesAggregatePatternAccount(t *testing.T) {
	t.Parallel()

	admit := func(total uint64) error {
		builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: total})
		item := patternItemType(t, builder)
		list, err := builder.Reserve()
		if err != nil {
			t.Fatal(err)
		}
		if listErr := builder.Complete(list, value.TypeSpec{Base: value.NoType, ListItem: item}); listErr != nil {
			t.Fatal(listErr)
		}
		_, err = builder.AdmitEnumeration(list, strings.Repeat("a", 1_000), value.Resolver{})
		return err
	}
	if err := admit(patternTotalUnit); err != nil {
		t.Fatalf("AdmitEnumeration() at the cost of one evaluation: %v", err)
	}
	if err := admit(patternTotalUnit - 1); !errors.Is(err, value.ErrPatternTotalLimit) {
		t.Fatalf("AdmitEnumeration() at cost-1 error = %v, want ErrPatternTotalLimit", err)
	}
}

func TestBuilderAdmitBoundChargesAggregatePatternAccount(t *testing.T) {
	t.Parallel()

	pattern, err := xsdregex.Compile("[0-9]+")
	if err != nil {
		t.Fatal(err)
	}
	admit := func(total uint64) error {
		builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: total})
		base, reserveErr := builder.Reserve()
		if reserveErr != nil {
			t.Fatal(reserveErr)
		}
		if completeErr := builder.Complete(base, value.TypeSpec{
			Base: value.BuiltinType(value.PrimitiveDecimal), ListItem: value.NoType,
			Facets: value.FacetSpec{Patterns: [][]*value.Pattern{{pattern}}},
		}); completeErr != nil {
			t.Fatal(completeErr)
		}
		_, admitErr := builder.AdmitBound(base, value.FacetMinInclusive, strings.Repeat("1", 1_000))
		return admitErr
	}
	if err := admit(patternTotalUnit); err != nil {
		t.Fatalf("AdmitBound() at the cost of one evaluation: %v", err)
	}
	if err := admit(patternTotalUnit - 1); !errors.Is(err, value.ErrPatternTotalLimit) {
		t.Fatalf("AdmitBound() at cost-1 error = %v, want ErrPatternTotalLimit", err)
	}
}
