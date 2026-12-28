package value_test

import (
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestBuiltinValueContracts(t *testing.T) {
	t.Parallel()
	program, err := value.SealAll(value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	resolver := value.Resolver{
		Namespace: func(prefix string) (value.Namespace, error) {
			if prefix != "p" {
				return value.Namespace{}, value.ErrUnresolvedQName
			}

			return value.Namespace{URI: "urn:test", ID: value.NamespaceIDForTest("urn:test")}, nil
		},
		Notation: func(name value.ExpandedName) bool { return name.Namespace == "urn:test" && name.Local == "item" },
	}
	for _, tc := range []struct {
		typ, lexical string
		valid        bool
	}{
		{"anySimpleType", "", true},
		{"string", "a b", true},
		{"string", "", true},
		{"normalizedString", "a\tb", true},
		{"token", "  a\tb  ", true},
		{"language", "en-GB", true},
		{"language", "en GB", false},
		{"Name", "p:item", true},
		{"Name", "7item", false},
		{"NCName", "item", true},
		{"NCName", "p:item", false},
		{"boolean", " 1 ", true},
		{"boolean", "True", false},
		{"decimal", "+123.00", true},
		{"decimal", "1e2", false},
		{"integer", "+123", true},
		{"integer", "123.0", false},
		{"nonPositiveInteger", "0", true},
		{"nonPositiveInteger", "1", false},
		{"negativeInteger", "-1", true},
		{"negativeInteger", "0", false},
		{"nonNegativeInteger", "0", true},
		{"nonNegativeInteger", "-1", false},
		{"positiveInteger", "1", true},
		{"positiveInteger", "0", false},
		{"long", "-9223372036854775808", true},
		{"long", "9223372036854775808", false},
		{"int", "2147483647", true},
		{"int", "2147483648", false},
		{"short", "-32768", true},
		{"short", "-32769", false},
		{"byte", "127", true},
		{"byte", "128", false},
		{"unsignedLong", "18446744073709551615", true},
		{"unsignedLong", "18446744073709551616", false},
		{"unsignedInt", "4294967295", true},
		{"unsignedInt", "4294967296", false},
		{"unsignedShort", "65535", true},
		{"unsignedShort", "65536", false},
		{"unsignedByte", "255", true},
		{"unsignedByte", "256", false},
		{"float", "INF", true},
		{"float", "1e2", true},
		{"double", "NaN", true},
		{"double", "nan", false},
		{"duration", "P1Y2M3DT4H5M6.7S", true},
		{"duration", "P", false},
		{"date", "2024-02-29Z", true},
		{"date", "2023-02-29Z", false},
		{"date", "123456789012345678902000-02-29", true},
		{"date", "-123456789012345678901900-02-29", false},
		{"date", "0004-02-29", true},
		{"dateTime", "2024-02-29T12:34:56Z", true},
		{"dateTime", "2024-02-29", false},
		{"dateTime", "2016-12-31T23:59:59Z", true},
		{"dateTime", "2016-12-31T23:59:60Z", false},
		{"dateTime", "2016-12-31T23:59:60+02:00", false},
		{"dateTime", "2016-12-31T23:59:60", false},
		{"time", "12:34:56+01:00", true},
		{"time", "25:00:00", false},
		{"time", "23:59:59Z", true},
		{"time", "23:59:60Z", false},
		{"time", "23:59:60+02:00", false},
		{"time", "23:59:60", false},
		{"time", "12:00:60Z", false},
		{"gYearMonth", "2024-02", true},
		{"gYear", "2024", true},
		{"gMonthDay", "--02-29", true},
		{"gDay", "---31", true},
		{"gMonth", "--02", true},
		{"anyURI", "../a", true},
		{"hexBinary", "00aF", true},
		{"hexBinary", "0", false},
		{"base64Binary", "YQ==", true},
		{"base64Binary", "YQ=", false},
		{"base64Binary", " Y\t Q=\r\n= ", true},
		{"base64Binary", " Y\t R=\r\n= ", false},
		{"QName", "p:item", true},
		{"QName", "q:item", false},
		{"NOTATION", "p:item", true},
		{"ID", "item", true},
		{"ID", "two words", false},
		{"IDREF", "item", true},
		{"IDREFS", "one two", true},
		{"IDREFS", "", false},
		{"NMTOKEN", "7item", true},
		{"NMTOKEN", "two words", false},
		{"NMTOKENS", "one two", true},
		{"NMTOKENS", "", false},
		{"ENTITY", "entity", false},
		{"ENTITIES", "one two", false},
	} {
		t.Run(tc.typ+"/"+tc.lexical, func(t *testing.T) {
			t.Parallel()
			id, ok := value.BuiltinTypeByName(tc.typ)
			if !ok {
				t.Fatalf("missing builtin %q", tc.typ)
			}
			for _, needs := range []value.Needs{0, value.NeedCanonical | value.NeedIdentity} {
				want, err := program.Validate(id, tc.lexical, resolver, needs, lawLimits(), new(value.Scratch))
				if (err == nil) != tc.valid {
					t.Errorf("Validate(%q, needs=%d) = %v, valid = %v", tc.lexical, needs, err, tc.valid)
				}
				raw := []byte(tc.lexical)
				got, bytesErr := program.ValidateBytes(id, raw, resolver, needs, lawLimits(), new(value.Scratch))
				clear(raw)
				if !sameValueOutcome(bytesErr, err) {
					t.Errorf("needs=%d: ValidateBytes = %v, Validate = %v", needs, bytesErr, err)
				}
				if tc.valid && (got.Type() != id || got.CanonicalText() != want.CanonicalText() ||
					got.IdentityKey() != want.IdentityKey() || got.IDs() != want.IDs() || got.IDRefs() != want.IDRefs()) {
					t.Errorf("needs=%d: borrowed projections = %#v, want %#v", needs, got, want)
				}
			}
		})
	}
}

func TestForwardBaseRetainsFacets(t *testing.T) {
	t.Parallel()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	derived, reserveErr := builder.Reserve()
	if reserveErr != nil {
		t.Fatal(reserveErr)
	}
	base, reserveErr := builder.Reserve()
	if reserveErr != nil {
		t.Fatal(reserveErr)
	}
	if err := value.CompleteText(builder, base, value.TypeText{
		Base: value.BuiltinDecimal, ListItem: value.NoType,
		Facets: value.FacetText{MinInclusive: value.BoundText{Lexical: "10", Present: true}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := value.CompleteText(builder, derived, value.TypeText{Base: base, ListItem: value.NoType}); err != nil {
		t.Fatal(err)
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := program.Validate(derived, "9", value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); err == nil {
		t.Fatal("derived type accepted value below inherited bound")
	}
	if _, err := program.Validate(derived, "10", value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); err != nil {
		t.Fatal(err)
	}
}

func TestValueEqualityUsesValueSpace(t *testing.T) {
	t.Parallel()
	program, err := value.SealAll(value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		leftType, left, rightType, right string
		equal                            bool
	}{
		{"decimal", "1", "integer", "+01", true},
		{"decimal", "1.0", "decimal", "1.00", true},
		{"string", "", "string", "", true},
		{"string", "1", "decimal", "1", false},
		{"boolean", "1", "boolean", "true", true},
		{"boolean", "1", "string", "true", false},
		{"duration", "P1D", "duration", "PT24H", true},
	} {
		t.Run(tc.leftType+"/"+tc.rightType+"/"+tc.left, func(t *testing.T) {
			t.Parallel()
			leftID, _ := value.BuiltinTypeByName(tc.leftType)
			rightID, _ := value.BuiltinTypeByName(tc.rightType)
			left, err := program.Validate(leftID, tc.left, value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
			if err != nil {
				t.Fatal(err)
			}
			right, err := program.Validate(rightID, tc.right, value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
			if err != nil {
				t.Fatal(err)
			}
			if got := left.Equal(right); got != tc.equal {
				t.Fatalf("Equal = %v, want %v", got, tc.equal)
			}
		})
	}
}

func TestBuiltinEntityUnionFallback(t *testing.T) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	entity, _ := value.BuiltinTypeByName("ENTITY")
	stringID := value.BuiltinString
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = value.CompleteText(builder, id, value.TypeText{Union: []value.TypeID{entity, stringID}, Base: value.NoType, ListItem: value.NoType}); err != nil {
		t.Fatal(err)
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, bytesInput := range []bool{false, true} {
		var got value.Value
		if bytesInput {
			got, err = program.ValidateBytes(id, []byte("name"), value.Resolver{}, value.NeedCanonical, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
		} else {
			got, err = program.Validate(id, "name", value.Resolver{}, value.NeedCanonical, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
		}
		if err != nil || got.Type() != id || got.CanonicalText() != "name" {
			t.Fatalf("bytes=%t: union value=%#v, error=%v; want string fallback", bytesInput, got, err)
		}
	}
}

func TestBooleanValues(t *testing.T) {
	for _, tc := range []struct {
		lexical string
		want    bool
	}{{"true", true}, {"false", false}, {"1", true}, {"0", false}} {
		got, err := value.ParseBooleanValue(tc.lexical)
		if err != nil || got != tc.want {
			t.Fatalf("ParseBooleanValue(%q) = %t, %v, want %t", tc.lexical, got, err, tc.want)
		}
		bytesValue, bytesErr := value.ParseBooleanValue([]byte(tc.lexical))
		if bytesErr != nil || bytesValue != tc.want {
			t.Fatalf("ParseBooleanValue bytes(%q) = %t, %v, want %t", tc.lexical, bytesValue, bytesErr, tc.want)
		}
	}
	if _, err := value.ParseBooleanValue(""); err == nil {
		t.Fatal("empty boolean accepted")
	}
}

func TestNamedLexicalInputs(t *testing.T) {
	type booleanText string
	if got, err := value.ParseBooleanValue(booleanText("true")); err != nil || !got {
		t.Fatalf("named boolean = %t, %v; want true", got, err)
	}
}
