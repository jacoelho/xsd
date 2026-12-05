package value

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

func TestValidateBytesScalarFastPathsRetainNoAllocation(t *testing.T) {
	p, err := SealAll(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	pattern, err := xsdregex.Compile("a+")
	if err != nil {
		t.Fatal(err)
	}
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	patternID, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, patternID, TypeText{
		Base: BuiltinString, ListItem: NoType,
		Facets: FacetText{Patterns: []*Pattern{pattern}},
	})
	if err != nil {
		t.Fatal(err)
	}
	lengthID, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, lengthID, TypeText{
		Base: BuiltinString, ListItem: NoType,
		Facets: FacetText{Length: CardinalityFacet{Value: 64, Present: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	patternProgram, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	var scratch Scratch
	cases := []struct {
		name string
		p    *Program
		id   TypeID
		raw  []byte
	}{
		{name: "boolean", p: p, id: BuiltinBoolean, raw: []byte("true")},
		{name: "integer", p: p, id: BuiltinInt, raw: []byte("2147483647")},
		{name: "double longer than a stack string", p: p, id: BuiltinDouble, raw: []byte("1234567890123456789.12345678901234567")},
		{name: "float longer than a stack string", p: p, id: BuiltinFloat, raw: []byte("1234567890123456789.12345678901234567")},
		{name: "short string", p: p, id: BuiltinString, raw: []byte("value")},
		{name: "long string", p: p, id: BuiltinString, raw: []byte("0123456789abcdefghijklmnopqrstuvwxyz0123456789abcdefghijklmnopqrstuvwxyz")},
		{name: "pattern", p: patternProgram, id: patternID, raw: []byte("aaaa")},
		{name: "unicode length", p: patternProgram, id: lengthID, raw: []byte(strings.Repeat("é", 64))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.p.ValidateBytes(tc.id, tc.raw, Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, &scratch); err != nil {
				t.Fatal(err)
			}
			allocs := testing.AllocsPerRun(100, func() {
				if _, err := tc.p.ValidateBytes(tc.id, tc.raw, Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, &scratch); err != nil {
					t.Fatal(err)
				}
			})
			if allocs != 0 {
				t.Fatalf("ValidateBytes allocations = %v, want 0", allocs)
			}
		})
	}
}

func TestValidateBytesStringEnumerationRetainsBorrowedInput(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Base: BuiltinString, ListItem: NoType,
		Facets: FacetText{Enumeration: []LiteralText{{Lexical: "ready"}, {Lexical: ""}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		raw   []byte
		valid bool
	}{
		{raw: []byte("ready"), valid: true},
		{raw: []byte(""), valid: true},
		{raw: []byte(" ready"), valid: false},
		{raw: []byte("other"), valid: false},
	} {
		raw := append([]byte(nil), tc.raw...)
		got, err := p.ValidateBytes(id, raw, Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
		if (err == nil) != tc.valid {
			t.Fatalf("ValidateBytes(%q) error = %v, valid = %v", raw, err, tc.valid)
		}
		clear(raw)
		if tc.valid && (got.Type() != id || got.CanonicalText() != "") {
			t.Fatalf("unprojected enum result = %#v, want type %d and empty canonical", got, id)
		}
	}
	raw := []byte("ready")
	allocs := testing.AllocsPerRun(100, func() {
		if _, err := p.ValidateBytes(id, raw, Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("string enumeration allocations = %v, want 0", allocs)
	}
}

func TestValidateBytesNMTokensListChargesEveryItem(t *testing.T) {
	p, err := SealAll(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	id, ok := BuiltinTypeByName("NMTOKENS")
	if !ok {
		t.Fatal("missing NMTOKENS builtin")
	}
	for _, tc := range []struct {
		name     string
		input    string
		limit    uint64
		valid    bool
		limitErr bool
	}{
		{name: "valid", input: "one  two\tthree", limit: uint64(1 + len("one  two\tthree") + (1 + len("one")) + (1 + len("two")) + (1 + len("three"))), valid: true},
		{name: "budget boundary", input: "one two", limit: uint64(1 + len("one two") + (1 + len("one")) + (1 + len("two")) - 1), valid: false, limitErr: true},
		{name: "unicode", input: "café", limit: uint64(1 + len("café") + (1 + len("café"))), valid: true},
		{name: "empty", input: "   ", limit: 4, valid: false},
		{name: "invalid item", input: "one two@", limit: uint64(1 + len("one two@") + (1 + len("one")) + (1 + len("two@"))), valid: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.input)
			got, err := p.ValidateBytes(id, raw, Resolver{}, 0, EvaluationLimits{Work: tc.limit, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
			if (err == nil) != tc.valid {
				t.Fatalf("ValidateBytes(%q) error = %v, valid = %v", tc.input, err, tc.valid)
			}
			if tc.limitErr && !errors.Is(err, ErrLimit) {
				t.Fatalf("ValidateBytes(%q) error = %v, want ErrLimit", tc.input, err)
			}
			if tc.valid && got.Type() != id {
				t.Fatalf("result type = %d, want %d", got.Type(), id)
			}
		})
	}
	allocs := testing.AllocsPerRun(100, func() {
		if _, err := p.ValidateBytes(id, []byte("one two three"), Resolver{}, 0, EvaluationLimits{Work: 64, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("NMTOKENS allocations = %v, want 0", allocs)
	}
}

func TestNMTokensListValidatesItemsAtTheLowestDepthLimit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		builtin error
		custom  error
	}{
		{name: "empty", builtin: errFacet},
		{name: "XML whitespace", input: " \t\r\n", builtin: errFacet},
		{name: "items", input: "one two"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxDepth: 1})
			custom, err := b.Reserve()
			if err != nil {
				t.Fatalf("Reserve() error = %v", err)
			}
			err = CompleteText(b, custom, TypeText{
				ListItem: BuiltinNMTOKEN, Base: NoType,
			})
			if err != nil {
				t.Fatal(err)
			}
			p, err := SealAll(b)
			if err != nil {
				t.Fatal(err)
			}
			for _, list := range []struct {
				name string
				id   TypeID
				want error
			}{
				{name: "builtin", id: BuiltinNMTOKENS, want: tc.builtin},
				{name: "custom", id: custom, want: tc.custom},
			} {
				t.Run(list.name, func(t *testing.T) {
					assertListDepthValidation(t, p, list.id, tc.input, 16<<20, listDepthResult{member: NoType, err: list.want})
				})
			}
		})
	}
}

func TestNMTokensUnionSelectsMembersAtTheLowestDepthLimit(t *testing.T) {
	for _, tc := range []struct {
		name       string
		input      string
		maxDepth   uint16
		work       uint64
		customList bool
		wantList   bool
		want       error
	}{
		{name: "empty builtin list falls through", maxDepth: 1, work: 3},
		{name: "empty custom list selected", maxDepth: 2, work: 2, customList: true, wantList: true},
		{name: "empty fallback budget exhausted", maxDepth: 1, work: 2, want: ErrLimit},
		{name: "item selects the builtin list", input: "one", maxDepth: 1, work: 16 << 20, wantList: true},
		{name: "item selects the custom list", input: "one", maxDepth: 2, work: 16 << 20, customList: true, wantList: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxDepth: tc.maxDepth})
			list := BuiltinNMTOKENS
			if tc.customList {
				var err error
				list, err = b.Reserve()
				if err != nil {
					t.Fatalf("Reserve() error = %v", err)
				}
				err = CompleteText(b, list, TypeText{
					ListItem: BuiltinNMTOKEN, Base: NoType,
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			id, err := b.Reserve()
			if err != nil {
				t.Fatalf("Reserve() error = %v", err)
			}
			err = CompleteText(b, id, TypeText{
				Union: []TypeID{list, BuiltinString},
				Base:  NoType, ListItem: NoType,
			})
			if err != nil {
				t.Fatal(err)
			}
			p, err := SealAll(b)
			if err != nil {
				t.Fatal(err)
			}
			member := BuiltinString
			if tc.wantList {
				member = list
			}
			assertListDepthValidation(t, p, id, tc.input, tc.work, listDepthResult{member: member, err: tc.want})
		})
	}
}

// listDepthResult names the union member whose value an accepted input must
// equal, or NoType when id is not a union.
type listDepthResult struct {
	member TypeID
	err    error
}

func assertListDepthValidation(t *testing.T, p *Program, id TypeID, input string, work uint64, want listDepthResult) {
	t.Helper()
	for _, entry := range []struct {
		name     string
		validate func() (Value, error)
	}{
		{name: "string", validate: func() (Value, error) {
			return p.Validate(id, input, Resolver{}, 0, EvaluationLimits{Work: work, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
		}},
		{name: "bytes", validate: func() (Value, error) {
			return p.ValidateBytes(id, []byte(input), Resolver{}, 0, EvaluationLimits{Work: work, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
		}},
		{name: "projected bytes", validate: func() (Value, error) {
			return p.ValidateBytes(id, []byte(input), Resolver{}, NeedCanonical, EvaluationLimits{Work: work, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
		}},
		{name: "identity bytes", validate: func() (Value, error) {
			return p.ValidateBytes(id, []byte(input), Resolver{}, NeedIdentity, EvaluationLimits{Work: work, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
		}},
	} {
		t.Run(entry.name, func(t *testing.T) {
			got, err := entry.validate()
			if !errors.Is(err, want.err) {
				t.Fatalf("validation of %q error = %v, want %v", input, err, want.err)
			}
			if err != nil {
				return
			}
			if got.Type() != id {
				t.Fatalf("result type = %d; want %d", got.Type(), id)
			}
			if want.member == NoType || !got.HasIdentity() {
				return
			}
			member, memberErr := p.Validate(want.member, input, Resolver{}, NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
			if memberErr != nil || got.IdentityKey() != member.IdentityKey() {
				t.Fatalf("union identity = %q; want member %d identity %q, %v", got.IdentityKey(), want.member, member.IdentityKey(), memberErr)
			}
		})
	}
}

func TestValidateBytesIntegerBoundsUseIntegerLexicalRule(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	boundedID, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, boundedID, TypeText{
		Base: BuiltinInteger, ListItem: NoType,
		Facets: FacetText{
			MinInclusive: BoundText{Lexical: "-100", Present: true},
			MaxInclusive: BoundText{Lexical: "100", Present: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		id    TypeID
		input string
		valid bool
	}{
		{name: "integer whitespace", id: BuiltinInteger, input: "  +001  ", valid: true},
		{name: "integer fraction rejected", id: BuiltinInteger, input: "1.0", valid: false},
		{name: "integer zero", id: BuiltinInteger, input: "0", valid: true},
		{name: "integer positive zero", id: BuiltinInteger, input: "+0", valid: true},
		{name: "integer negative zero", id: BuiltinInteger, input: "-0", valid: true},
		{name: "integer huge unbounded", id: BuiltinInteger, input: strings.Repeat("9", 256), valid: true},
		{name: "non-negative zero", id: BuiltinNonNegativeInteger, input: "0", valid: true},
		{name: "non-negative positive zero", id: BuiltinNonNegativeInteger, input: "+0", valid: true},
		{name: "non-negative negative zero", id: BuiltinNonNegativeInteger, input: "-0", valid: true},
		{name: "non-negative negative value", id: BuiltinNonNegativeInteger, input: "-1", valid: false},
		{name: "positive zero", id: BuiltinPositiveInteger, input: "0", valid: false},
		{name: "positive leading zero", id: BuiltinPositiveInteger, input: "+001", valid: true},
		{name: "int upper boundary", id: BuiltinInt, input: "2147483647", valid: true},
		{name: "int above upper boundary", id: BuiltinInt, input: "2147483648", valid: false},
		{name: "int lower boundary", id: BuiltinInt, input: "-2147483648", valid: true},
		{name: "int below lower boundary", id: BuiltinInt, input: "-2147483649", valid: false},
		{name: "unsigned huge boundary", id: BuiltinUnsignedLong, input: "18446744073709551615", valid: true},
		{name: "unsigned huge overflow", id: BuiltinUnsignedLong, input: "18446744073709551616", valid: false},
		{name: "custom bound lower", id: boundedID, input: "-100", valid: true},
		{name: "custom bound upper", id: boundedID, input: "+00100", valid: true},
		{name: "custom bound overflow", id: boundedID, input: "101", valid: false},
		{name: "custom bound fraction", id: boundedID, input: "1.0", valid: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.ValidateBytes(tc.id, []byte(tc.input), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
			if (err == nil) != tc.valid {
				t.Fatalf("ValidateBytes(%q) error = %v, valid = %v", tc.input, err, tc.valid)
			}
		})
	}
	allocs := testing.AllocsPerRun(100, func() {
		if _, err := p.ValidateBytes(BuiltinInt, []byte("2147483647"), Resolver{}, 0, EvaluationLimits{Work: 64, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("integer allocations = %v, want 0", allocs)
	}
}

func TestValidateBytesInheritedStringEnumerationUsesEveryGroup(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, base, TypeText{
		Base: BuiltinString, ListItem: NoType,
		Facets: FacetText{Enumeration: []LiteralText{
			{Lexical: "a"}, {Lexical: "b"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	derived, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, derived, TypeText{
		Base: base, ListItem: NoType,
		Facets: FacetText{Whitespace: WhitespaceFacet{Mode: WhitespacePreserve, Present: true}, Enumeration: []LiteralText{{Lexical: "b"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ValidateBytes(derived, []byte("b"), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); err != nil {
		t.Fatalf("inherited enumeration rejected b: %v", err)
	}
	if _, err := p.ValidateBytes(derived, []byte("a"), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); err == nil {
		t.Fatal("inherited enumeration accepted a")
	}
}

func TestValidateBytesDecimalFractionDigitsZeroUsesDecimalValueSpace(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Base: BuiltinDecimal, ListItem: NoType,
		Facets: FacetText{FractionDigits: CardinalityFacet{Value: 0, Present: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		lexical string
		valid   bool
	}{
		{lexical: "1.0", valid: true},
		{lexical: "1.00", valid: true},
		{lexical: "1.1", valid: false},
	} {
		_, err := p.ValidateBytes(id, []byte(tc.lexical), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
		if (err == nil) != tc.valid {
			t.Fatalf("ValidateBytes(%q) error = %v, valid = %v", tc.lexical, err, tc.valid)
		}
	}
}

func TestValidateBytesFallsBackForProjectionAndList(t *testing.T) {
	p, err := SealAll(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.ValidateBytes(BuiltinString, []byte("value"), Resolver{}, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); err != nil {
		t.Fatal(err)
	}

	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	item, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, item, TypeText{Facets: FacetText{Whitespace: WhitespaceFacet{Mode: WhitespaceCollapse, Present: true}}, Base: BuiltinString, ListItem: NoType})
	if err != nil {
		t.Fatal(err)
	}
	list, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, list, TypeText{Base: NoType, ListItem: item})
	if err != nil {
		t.Fatal(err)
	}
	p, err = SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.ValidateBytes(list, []byte("one two"), Resolver{}, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
	if err != nil || v.CanonicalText() != "one two" {
		t.Fatalf("list raw validation = %q, %v", v.CanonicalText(), err)
	}
}

func TestValidateBytesDecimalInclusiveBoundsAvoidStringMaterialization(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Base:     BuiltinDecimal,
		ListItem: NoType,
		Facets: FacetText{
			MinInclusive: BoundText{Lexical: "0", Present: true},
			MaxInclusive: BoundText{Lexical: "999999", Present: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, lexical := range []string{"42.50", "0", "999999", "-0.0", " 42.50 ", "\t0\n", " -0.0 "} {
		if _, err := p.ValidateBytes(id, []byte(lexical), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); err != nil {
			t.Fatalf("ValidateBytes(%q) error = %v", lexical, err)
		}
	}
	if _, err := p.ValidateBytes(id, []byte("1000000"), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); err == nil {
		t.Fatal("ValidateBytes accepted a value above maxInclusive")
	}
	allocs := testing.AllocsPerRun(100, func() {
		if _, err := p.ValidateBytes(id, []byte("42.50"), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("bounded decimal ValidateBytes allocations = %v, want 0", allocs)
	}
}

func TestValidateBytesUnionPreservesSelectionAndProjections(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Union: []TypeID{BuiltinBoolean, BuiltinID, BuiltinString},
		Base:  NoType, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		lexical  string
		identity string
		ids      string
	}{
		{lexical: "true", identity: PrimitiveIdentityKey(primitiveBoolean, "true")},
		{lexical: "item", identity: PrimitiveIdentityKey(primitiveString, "item"), ids: "item"},
		{lexical: "two words", identity: PrimitiveIdentityKey(primitiveString, "two words")},
		{lexical: "\t item  ", identity: PrimitiveIdentityKey(primitiveString, "item"), ids: "item"},
	} {
		t.Run(tc.lexical, func(t *testing.T) {
			for _, needs := range []Needs{0, NeedIdentity} {
				raw := []byte(tc.lexical)
				v, err := p.ValidateBytes(id, raw, Resolver{}, needs, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
				if err != nil {
					t.Fatal(err)
				}
				clear(raw)
				identity := ""
				if needs != 0 {
					identity = tc.identity
				}
				if v.Type() != id || v.IdentityKey() != identity || v.IDs() != tc.ids {
					t.Fatalf("needs %d: union result = type %d, identity %q, IDs %q; want %d, %q, %q", needs, v.Type(), v.IdentityKey(), v.IDs(), id, identity, tc.ids)
				}
			}
		})
	}
}

func TestValidateBytesUnionChargesFailedAttempts(t *testing.T) {
	for _, budget := range []uint64{4, 6} {
		b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
		id, err := b.Reserve()
		if err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		err = CompleteText(b, id, TypeText{
			Union: []TypeID{BuiltinBoolean, BuiltinString},
			Base:  NoType, ListItem: NoType,
		})
		if err != nil {
			t.Fatal(err)
		}
		p, err := SealAll(b)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.ValidateBytes(id, []byte("x"), Resolver{}, 0, EvaluationLimits{Work: budget, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
		if budget == 4 && !errors.Is(err, ErrLimit) || budget == 6 && err != nil {
			t.Fatalf("work budget %d: %v", budget, err)
		}
	}
}

func TestValidateBytesFallbackRetainsRawWork(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Union: []TypeID{BuiltinBoolean, BuiltinQName},
		Base:  NoType, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ValidateBytes(id, []byte("x"), Resolver{}, 0, EvaluationLimits{Work: 6, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); !errors.Is(err, ErrLimit) {
		t.Fatalf("fallback work was not retained: %v", err)
	}
}

func TestValidateBytesTextFacetsCountNormalizedCharacters(t *testing.T) {
	pattern, err := xsdregex.Compile("é.")
	if err != nil {
		t.Fatal(err)
	}
	for _, whitespace := range []WhitespaceMode{WhitespacePreserve, WhitespaceCollapse} {
		b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
		id, err := b.Reserve()
		if err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		err = CompleteText(b, id, TypeText{
			Base: BuiltinString, ListItem: NoType,
			Facets: FacetText{Whitespace: WhitespaceFacet{Mode: whitespace, Present: true},
				Length:   CardinalityFacet{Value: 2, Present: true},
				Patterns: []*Pattern{pattern},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		p, err := SealAll(b)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			lexical string
			valid   bool
		}{
			{lexical: "éx", valid: true},
			{lexical: "é", valid: false},
			{lexical: "éxy", valid: false},
			{lexical: "xx", valid: false},
			{lexical: "  éx ", valid: whitespace == WhitespaceCollapse},
		} {
			_, err := p.ValidateBytes(id, []byte(tc.lexical), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
			if (err == nil) != tc.valid {
				t.Fatalf("whitespace %d, value %q: %v, want valid %v", whitespace, tc.lexical, err, tc.valid)
			}
		}
	}
}

func TestValidateBytesChecksCustomIntegerLexicalSpace(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Base: BuiltinInteger, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, lexical := range []string{"1.0", "1.5", ".0"} {
		if _, err := p.ValidateBytes(id, []byte(lexical), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); err == nil {
			t.Fatalf("integer accepted %q", lexical)
		}
	}
	if _, err := p.ValidateBytes(id, []byte("123"), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch)); err != nil {
		t.Fatal(err)
	}
}

func TestValidateBytesUnionProjectsSelectedIDMember(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Union: []TypeID{BuiltinID},
		Base:  NoType, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.ValidateBytes(id, []byte("item"), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
	if err != nil || v.IDs() != "item" {
		t.Fatalf("union identity = %q, %v", v.IDs(), err)
	}
}

func TestValidateBytesUnionRetainsIDREFSelectionAndProjection(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Union: []TypeID{BuiltinIDREF, BuiltinString},
		Base:  NoType, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.ValidateBytes(id, []byte("ref"), Resolver{}, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
	if err != nil {
		t.Fatal(err)
	}
	if v.Type() != id || v.IDRefs() != "ref" {
		t.Fatalf("union value = type %d, IDRefs %q; want type %d, IDRefs %q", v.Type(), v.IDRefs(), id, "ref")
	}
}

type numericByteCase struct {
	input   string
	message string
}

func TestAdmittedNumericBoundNormalization(t *testing.T) {
	for _, test := range []struct {
		name, lower, upper string
		builtin            builtinKind
		cases              []numericByteCase
	}{
		{name: "padded-negative-integer", lower: "-00012347", upper: "-00012345", builtin: builtinIntegerLexical,
			cases: []numericByteCase{{input: "-12347"}, {input: "-00012346"}, {input: "-12345"},
				{input: "-12348", message: "minInclusive"}, {input: "-12344", message: "maxInclusive"}, {input: "-12346"}}},
		{name: "signed-zero-integer", lower: "-0000", upper: "+0001", builtin: builtinIntegerLexical,
			cases: []numericByteCase{{input: "-0000"}, {input: "+0001"}, {input: "-1", message: "minInclusive"},
				{input: "2", message: "maxInclusive"}, {input: "1.0", message: "invalid integer"}, {input: "0"}}},
		{name: "padded-decimal", lower: "0", upper: "+" + strings.Repeat("0", 1024) + "1.5000",
			cases: []numericByteCase{{input: "1.5"}, {input: "+0001.5000"}, {input: "1.5001", message: "maxInclusive"}, {input: "1.5"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			id, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			base := BuiltinDecimal
			if test.builtin == builtinIntegerLexical {
				base = BuiltinInteger
			}
			if completeErr := CompleteText(builder, id, TypeText{
				Base: base, ListItem: NoType,
				Facets: FacetText{
					MinInclusive: BoundText{Lexical: test.lower, Present: true},
					MaxInclusive: BoundText{Lexical: test.upper, Present: true},
				},
			}); completeErr != nil {
				t.Fatal(completeErr)
			}
			program, err := SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			assertNumericByteCases(t, program, id, test.cases)
		})
	}
}

func TestBorrowedNumericInheritedAndExclusiveBounds(t *testing.T) {
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	spec := TypeText{
		Base: BuiltinDecimal, ListItem: NoType,
		Facets: FacetText{
			MinInclusive: BoundText{Lexical: "1", Present: true},
			MaxInclusive: BoundText{Lexical: "10", Present: true},
		},
	}
	if completeErr := CompleteText(builder, base, spec); completeErr != nil {
		t.Fatal(completeErr)
	}
	derived, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	spec.Base = base
	spec.Facets.MinInclusive.Lexical = "2"
	spec.Facets.MaxInclusive.Lexical = "8"
	if completeErr := CompleteText(builder, derived, spec); completeErr != nil {
		t.Fatal(completeErr)
	}
	exclusive, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	spec.Base = BuiltinDecimal
	spec.Facets = FacetText{MinExclusive: BoundText{Lexical: "1", Present: true}}
	if completeErr := CompleteText(builder, exclusive, spec); completeErr != nil {
		t.Fatal(completeErr)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	assertNumericByteCases(t, program, derived, []numericByteCase{
		{input: "2"}, {input: "8"}, {input: "1.5", message: "minInclusive"},
		{input: "9", message: "maxInclusive"}, {input: "2"},
	})
	assertNumericByteCases(t, program, exclusive, []numericByteCase{
		{input: "1", message: "minExclusive"}, {input: "2"},
	})
}

func assertNumericByteCases(t *testing.T, program *Program, id TypeID, cases []numericByteCase) {
	t.Helper()
	var scratch Scratch
	for _, test := range cases {
		got, err := program.ValidateBytes(id, []byte(test.input), Resolver{}, 0, EvaluationLimits{Work: 1 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, &scratch)
		if test.message != "" {
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("ValidateBytes(%q) = %v, want %q", test.input, err, test.message)
			}
			if test.message != "invalid integer" && !errors.Is(err, errFacet) {
				t.Fatalf("ValidateBytes(%q) error %v lacks facet classification", test.input, err)
			}
			continue
		}
		if err != nil || got.Type() != id || got.CanonicalText() != "" || got.IdentityKey() != "" || got.IDs() != "" || got.IDRefs() != "" || got.HasQualifiedNames() {
			t.Fatalf("ValidateBytes(%q) = %#v, %v", test.input, got, err)
		}
	}
}

func TestPresentZeroNumericBoundAndRecovery(t *testing.T) {
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	spec := TypeText{
		Base: BuiltinDecimal, ListItem: NoType,
	}
	unbounded, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = CompleteText(builder, unbounded, spec); err != nil {
		t.Fatal(err)
	}
	bounded, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	spec.Facets.MaxInclusive = BoundText{
		Lexical: "-000.000", Present: true,
	}
	if err = CompleteText(builder, bounded, spec); err != nil {
		t.Fatal(err)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	assertNumericByteCases(t, program, bounded, []numericByteCase{
		{input: "-.5"}, {input: "-0"},
		{input: ".0001", message: "maxInclusive"}, {input: "0"},
	})
	assertNumericByteCases(t, program, unbounded, []numericByteCase{{input: ".0001"}})
}

func TestRawDecimalBoundAndDigitOutcomes(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, min, max string
		fraction       bool
		cases          []struct{ input, message string }
	}{
		{name: "negative", min: "-2", max: "-1", cases: []struct{ input, message string }{
			{"-1.5", ""}, {"0", "maxInclusive"},
		}},
		{name: "digits", min: "0", max: "10", fraction: true, cases: []struct{ input, message string }{
			{"1.20", ""}, {"1.25", "fractionDigits"},
		}},
		{name: "fractional", min: "+000.5000", max: "+000.5000", cases: []struct{ input, message string }{
			{".5", ""}, {".4999", "minInclusive"}, {".5001", "maxInclusive"},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			id, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			facets := FacetText{
				MinInclusive: BoundText{Lexical: test.min, Present: true},
				MaxInclusive: BoundText{Lexical: test.max, Present: true},
			}
			if test.fraction {
				facets.FractionDigits = CardinalityFacet{Value: 1, Present: true}
			}
			if completeErr := CompleteText(builder, id, TypeText{
				Base: BuiltinDecimal, ListItem: NoType, Facets: facets,
			}); completeErr != nil {
				t.Fatal(completeErr)
			}
			union, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			if completeErr := CompleteText(builder, union, TypeText{
				Union: []TypeID{id, BuiltinString},
				Base:  NoType, ListItem: NoType,
			}); completeErr != nil {
				t.Fatal(completeErr)
			}
			program, err := SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			var scratch Scratch
			for _, tc := range test.cases {
				got, err := program.ValidateBytes(id, []byte(tc.input), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, &scratch)
				if tc.message == "" {
					if err != nil || got.Type() != id || got.CanonicalText() != "" || got.IdentityKey() != "" {
						t.Fatalf("ValidateBytes(%q) = %#v, %v", tc.input, got, err)
					}
				} else {
					if err == nil || !strings.Contains(err.Error(), tc.message) {
						t.Fatalf("ValidateBytes(%q) = %v, want %q", tc.input, err, tc.message)
					}
					if !errors.Is(err, errFacet) {
						t.Fatalf("ValidateBytes(%q) error %v lacks facet classification", tc.input, err)
					}
				}
				unprojected, unionErr := program.ValidateBytes(union, []byte(tc.input), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, &scratch)
				if unionErr != nil || unprojected.Type() != union {
					t.Fatalf("union ValidateBytes(%q) type=%d, error=%v; want %d", tc.input, unprojected.Type(), unionErr, union)
				}
				member := id
				if tc.message != "" {
					member = BuiltinString
				}
				want, memberErr := program.ValidateBytes(member, []byte(tc.input), Resolver{}, NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, &scratch)
				projected, unionErr := program.ValidateBytes(union, []byte(tc.input), Resolver{}, NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, &scratch)
				if memberErr != nil || unionErr != nil || projected.IdentityKey() != want.IdentityKey() {
					t.Fatalf("union ValidateBytes(%q) identity=%q, error=%v; want member %d identity %q, %v", tc.input, projected.IdentityKey(), unionErr, member, want.IdentityKey(), memberErr)
				}
			}
		})
	}
}

func TestTemporalCanonicalProjectionOwnsBytes(t *testing.T) {
	p, err := SealAll(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id            TypeID
		lexical, want string
	}{
		{BuiltinDateTime, "2000-02-29T24:00:00.000Z", "2000-03-01T00:00:00Z"},
		{BuiltinDateTime, "2000-02-29T00:30:00.1200", "2000-02-29T00:30:00.12"},
		{BuiltinTime, "00:30:00+01:00", "23:30:00Z"},
		{BuiltinTime, "12:34:56.1200Z", "12:34:56.12Z"},
		{BuiltinTime, "12:34:56.000Z", "12:34:56Z"},
		{BuiltinTime, "24:00:00", "00:00:00"},
		{BuiltinTime, "24:00:00.000Z", "00:00:00Z"},
		{BuiltinTime, "24:00:00-01:00", "01:00:00Z"},
		{BuiltinGMonth, "--02+00:00", "--02Z"},
		{BuiltinGYearMonth, "-0001-02+14:00", "-0001-02+14:00"},
		{BuiltinGYear, "0001", "0001"},
		{BuiltinGMonthDay, "--01-01+14:00", "--01-01+14:00"},
		{BuiltinGDay, "---01-14:00", "---01-14:00"},
		{BuiltinGMonth, "--12", "--12"},
	} {
		t.Run(tc.lexical, func(t *testing.T) {
			got, err := p.Validate(tc.id, tc.lexical, Resolver{}, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
			if err != nil {
				t.Fatal(err)
			}
			if got.CanonicalText() != tc.want {
				t.Fatalf("canonical = %q, want %q", got.CanonicalText(), tc.want)
			}
			raw := []byte(tc.lexical)
			got, err = p.ValidateBytes(tc.id, raw, Resolver{}, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, new(Scratch))
			if err != nil {
				t.Fatal(err)
			}
			clear(raw)
			if got.CanonicalText() != tc.want {
				t.Fatalf("canonical after input mutation = %q, want %q", got.CanonicalText(), tc.want)
			}
		})
	}
}

func TestRawPrimitiveTokenValidationReuse(t *testing.T) {
	program, err := SealAll(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	var scratch Scratch
	for _, tc := range []struct {
		id      TypeID
		valid   []string
		invalid string
	}{{BuiltinBoolean, []string{"true", "false", "1", "0"}, "trux"},
		{BuiltinFloat, []string{"INF", "-INF", "NaN"}, "INX"},
		{BuiltinDouble, []string{"INF", "-INF", "NaN"}, "INX"}} {
		id := tc.id
		if _, err := program.ValidateBytes(id, []byte(tc.invalid), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, &scratch); err == nil {
			t.Fatalf("accepted invalid primitive %d", id)
		}
		for _, text := range tc.valid {
			got, err := program.ValidateBytes(id, []byte(text), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, &scratch)
			if err != nil || got.Type() != id || got.CanonicalText() != "" || got.IdentityKey() != "" || got.IDs() != "" || got.IDRefs() != "" || got.HasQualifiedNames() {
				t.Fatalf("primitive %d %q: type/canonical %d/%q, %v", id, text, got.Type(), got.CanonicalText(), err)
			}
		}
	}
}

func TestUnprojectedStringByteResultAndWorkContract(t *testing.T) {
	p, err := SealAll(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range []struct {
		name string
		id   TypeID
	}{
		{"anySimpleType", AnySimpleTypeID}, {"string", BuiltinString},
	} {
		t.Run(typ.name, func(t *testing.T) {
			var scratch Scratch
			for _, test := range []struct {
				name           string
				raw            []byte
				work           uint64
				needs          Needs
				limit          bool
				canonical, key string
				identity       bool
			}{
				{name: "empty", work: 1},
				{name: "multibyte below work", raw: []byte("é"), work: 2, limit: true},
				{name: "multibyte at work", raw: []byte("é"), work: 3},
				{name: "requested projections", raw: []byte("é"), work: 3, needs: NeedCanonical | NeedIdentity, canonical: "é", key: "\x00\x1eé", identity: true},
			} {
				got, err := p.ValidateBytes(typ.id, test.raw, Resolver{}, test.needs, EvaluationLimits{Work: test.work, PatternWork: 1 << 30, PatternTotal: sequentialPatternTotal}, &scratch)
				if test.limit {
					if !errors.Is(err, ErrLimit) || got != (Value{}) {
						t.Fatalf("%s: got %+v, %v; want empty result and ErrLimit", test.name, got, err)
					}
					continue
				}
				if err != nil {
					t.Fatalf("%s: %v", test.name, err)
				}
				if got.Type() != typ.id {
					t.Fatalf("%s: type=%d; want %d", test.name, got.Type(), typ.id)
				}
				if got.CanonicalText() != test.canonical || got.IdentityKey() != test.key || got.HasIdentity() != test.identity {
					t.Fatalf("%s: canonical=%q identity=%q present=%v; want %q/%q/%v", test.name, got.CanonicalText(), got.IdentityKey(), got.HasIdentity(), test.canonical, test.key, test.identity)
				}
				if got.IDs() != "" || got.IDRefs() != "" || got.HasQualifiedNames() {
					t.Fatalf("%s: unexpected document or qualified-name projection", test.name)
				}
			}
		})
	}
}

func TestValidateBytesChargesAValueItLeavesToTheTypedEvaluatorOneVisit(t *testing.T) {
	p, err := SealAll(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	resolver := Resolver{QName: func(string) (ExpandedName, bool) { return ExpandedName{Local: "name"}, true }}
	var scratch Scratch
	for _, tc := range []struct {
		name    string
		id      TypeID
		lexical string
	}{
		{name: "language, which has no borrowed scanner", id: BuiltinLanguage, lexical: "en-GB"},
		{name: "QName, which needs a resolver", id: BuiltinQName, lexical: "name"},
		{name: "token with whitespace that collapsing changes", id: BuiltinToken, lexical: "a  b"},
		{name: "Name with whitespace inside", id: BuiltinName, lexical: "a b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			visit := uint64(len(tc.lexical)) + 1
			limits := func(work uint64) EvaluationLimits {
				return EvaluationLimits{Work: work, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}
			}
			_, typedErr := p.Validate(tc.id, tc.lexical, resolver, 0, limits(visit), &scratch)
			_, borrowedErr := p.ValidateBytes(tc.id, []byte(tc.lexical), resolver, 0, limits(visit), &scratch)
			if errors.Is(typedErr, ErrLimit) || errors.Is(borrowedErr, ErrLimit) {
				t.Fatalf("work %d: Validate = %v, ValidateBytes = %v; want neither to exceed one visit", visit, typedErr, borrowedErr)
			}
			if (typedErr == nil) != (borrowedErr == nil) {
				t.Fatalf("Validate = %v, ValidateBytes = %v; want one decision", typedErr, borrowedErr)
			}
			if _, err := p.ValidateBytes(tc.id, []byte(tc.lexical), resolver, 0, limits(visit-1), &scratch); !errors.Is(err, ErrLimit) {
				t.Fatalf("ValidateBytes with work %d = %v, want ErrLimit", visit-1, err)
			}
		})
	}
}
