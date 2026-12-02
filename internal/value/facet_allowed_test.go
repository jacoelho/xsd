package value_test

import (
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func facetAllowedTypes(t *testing.T) (builder *value.Builder, booleanList, booleanUnion value.TypeID) {
	t.Helper()
	builder = value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	booleanList = completeCanonicalProjectionType(t, builder, value.TypeText{Base: value.NoType, ListItem: value.BuiltinBoolean})
	booleanUnion = completeCanonicalProjectionType(t, builder, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinBoolean}})
	return builder, booleanList, booleanUnion
}

func TestBuilderFacetAllowed(t *testing.T) {
	t.Parallel()

	builder, booleanList, booleanUnion := facetAllowedTypes(t)
	tests := []struct {
		name  string
		base  value.TypeID
		facet value.FacetMask
		want  bool
	}{
		{name: "atomic string length", base: value.BuiltinString, facet: value.FacetLength, want: true},
		{name: "atomic string order disallowed", base: value.BuiltinString, facet: value.FacetMinInclusive},
		{name: "atomic decimal digits", base: value.BuiltinDecimal, facet: value.FacetTotalDigits, want: true},
		{name: "atomic decimal length disallowed", base: value.BuiltinDecimal, facet: value.FacetLength},
		{name: "derived decimal digits", base: value.BuiltinInt, facet: value.FacetFractionDigits, want: true},
		{name: "atomic date order", base: value.BuiltinDate, facet: value.FacetMaxExclusive, want: true},
		{name: "atomic boolean pattern", base: value.BuiltinBoolean, facet: value.FacetPattern, want: true},
		{name: "atomic boolean enumeration disallowed", base: value.BuiltinBoolean, facet: value.FacetEnumeration},
		{name: "atomic boolean whitespace", base: value.BuiltinBoolean, facet: value.FacetWhiteSpace, want: true},
		{name: "list of boolean enumeration", base: booleanList, facet: value.FacetEnumeration, want: true},
		{name: "union of boolean enumeration", base: booleanUnion, facet: value.FacetEnumeration, want: true},
		{name: "list length", base: value.BuiltinNMTOKENS, facet: value.FacetMinLength, want: true},
		{name: "list order disallowed", base: value.BuiltinNMTOKENS, facet: value.FacetMinInclusive},
		{name: "list whitespace", base: value.BuiltinNMTOKENS, facet: value.FacetWhiteSpace, want: true},
		{name: "union pattern", base: booleanUnion, facet: value.FacetPattern, want: true},
		{name: "union whitespace disallowed", base: booleanUnion, facet: value.FacetWhiteSpace},
		{name: "zero facet mask", base: value.BuiltinString},
		{name: "unknown facet bit", base: value.BuiltinString, facet: value.FacetMask(1 << 15)},
		{name: "two facet bits", base: value.BuiltinString, facet: value.FacetLength | value.FacetPattern},
	}
	for _, test := range tests {
		got, ok := builder.FacetAllowed(test.base, test.facet)
		if !ok || got != test.want {
			t.Errorf("%s: FacetAllowed(%d, %d) = %v, %v; want %v, true", test.name, test.base, test.facet, got, ok, test.want)
		}
	}
}

func TestBuilderFacetAllowedNeedsCompletedType(t *testing.T) {
	t.Parallel()

	builder := value.NewBuilder(value.BuilderOptions{})
	reserved, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	for _, base := range []value.TypeID{reserved, reserved + 1, value.NoType} {
		if allowed, ok := builder.FacetAllowed(base, value.FacetPattern); allowed || ok {
			t.Errorf("FacetAllowed(%d, pattern) = %v, %v; want false, false", base, allowed, ok)
		}
	}
}

func TestOrderedFacetApplicabilityContract(t *testing.T) {
	t.Parallel()

	builder, booleanList, booleanUnion := facetAllowedTypes(t)
	decimalList := completeCanonicalProjectionType(t, builder, value.TypeText{Base: value.NoType, ListItem: value.BuiltinDecimal})
	decimalUnion := completeCanonicalProjectionType(t, builder, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinDecimal}})
	for _, tc := range []struct {
		name string
		base value.TypeID
		want bool
	}{
		{"string", value.BuiltinString, false},
		{"boolean", value.BuiltinBoolean, false},
		{"decimal", value.BuiltinDecimal, true},
		{"float", value.BuiltinFloat, true},
		{"double", value.BuiltinDouble, true},
		{"duration", value.BuiltinDuration, true},
		{"dateTime", value.BuiltinDateTime, true},
		{"time", value.BuiltinTime, true},
		{"date", value.BuiltinDate, true},
		{"gYearMonth", value.BuiltinGYearMonth, true},
		{"gYear", value.BuiltinGYear, true},
		{"gMonthDay", value.BuiltinGMonthDay, true},
		{"gDay", value.BuiltinGDay, true},
		{"gMonth", value.BuiltinGMonth, true},
		{"hexBinary", value.BuiltinHexBinary, false},
		{"base64Binary", value.BuiltinBase64Binary, false},
		{"anyURI", value.BuiltinAnyURI, false},
		{"QName", value.BuiltinQName, false},
		{"NOTATION", value.BuiltinNotation, false},
		{"list of boolean", booleanList, false},
		{"union of boolean", booleanUnion, false},
		{"list of decimal", decimalList, false},
		{"union of decimal", decimalUnion, false},
	} {
		for _, facet := range []value.FacetMask{value.FacetMinInclusive, value.FacetMinExclusive, value.FacetMaxInclusive, value.FacetMaxExclusive} {
			if got, ok := builder.FacetAllowed(tc.base, facet); !ok || got != tc.want {
				t.Errorf("%s: FacetAllowed(%d, %d) = %t, %t; want %t, true", tc.name, tc.base, facet, got, ok, tc.want)
			}
		}
	}
}
