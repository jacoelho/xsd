package value_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xsdregex"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestCompositeValueIdentityProjections(t *testing.T) {
	for _, tc := range []struct {
		name, member string
		id, ref      string
	}{
		{name: "ID union", member: "ID", id: "item"},
		{name: "IDREF union", member: "IDREF", ref: "item"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			member, _ := value.BuiltinTypeByName(tc.member)
			integer, _ := value.BuiltinTypeByName("int")
			union, err := builder.Reserve()
			if err != nil {
				t.Fatalf("Reserve() error = %v", err)
			}
			err = value.CompleteText(builder, union, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{member, integer}})
			if err != nil {
				t.Fatal(err)
			}
			program, err := value.SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			for _, needs := range []value.Needs{0, value.NeedCanonical | value.NeedIdentity} {
				got, err := program.Validate(union, "item", value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
				if err != nil {
					t.Fatal(err)
				}
				if got.IDs() != tc.id || got.IDRefs() != tc.ref {
					t.Errorf("needs %d: IDs=%q, IDRefs=%q; want %q, %q", needs, got.IDs(), got.IDRefs(), tc.id, tc.ref)
				}
			}
		})
	}
}

func TestListIdentityComposesTheListOfItsItems(t *testing.T) {
	limits := value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	integer, _ := value.BuiltinTypeByName("int")
	list := func(item value.TypeID) value.TypeID {
		t.Helper()
		id, err := builder.Reserve()
		if err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		if err := value.CompleteText(builder, id, value.TypeText{Base: value.NoType, ListItem: item}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	uris, integers := list(value.BuiltinAnyURI), list(integer)
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		list      value.TypeID
		item      value.TypeID
		items     []string
		textBytes int
	}{
		{name: "no items", list: uris, item: value.BuiltinAnyURI, textBytes: 0},
		{name: "one item", list: uris, item: value.BuiltinAnyURI, items: []string{"urn:first"}, textBytes: 9},
		{name: "two items", list: uris, item: value.BuiltinAnyURI, items: []string{"urn:first", "urn:second"}, textBytes: 20},
		{name: "canonical items", list: integers, item: integer, items: []string{"+01", "-0", "300"}, textBytes: 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var composed value.ListIdentity
			for _, lexical := range tc.items {
				item, err := program.Validate(tc.item, lexical, value.Resolver{}, value.NeedIdentity, limits, new(value.Scratch))
				if err != nil {
					t.Fatalf("Validate(item %q) error = %v", lexical, err)
				}
				if err := composed.Append(item); err != nil {
					t.Fatalf("Append(%q) error = %v", lexical, err)
				}
			}
			whole, err := program.Validate(tc.list, strings.Join(tc.items, " "), value.Resolver{}, value.NeedIdentity, limits, new(value.Scratch))
			if err != nil {
				t.Fatalf("Validate(list) error = %v", err)
			}
			if composed.Key() != whole.IdentityKey() {
				t.Errorf("Key() = %q, want the list value's IdentityKey %q", composed.Key(), whole.IdentityKey())
			}
			if composed.TextBytes() != tc.textBytes || whole.IdentityTextBytes() != tc.textBytes {
				t.Errorf("TextBytes() = %d, list IdentityTextBytes = %d; want %d", composed.TextBytes(), whole.IdentityTextBytes(), tc.textBytes)
			}
		})
	}
}

func TestListIdentityRejectsItemsAListDoesNotFrameAsAtoms(t *testing.T) {
	limits := value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	uris, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = value.CompleteText(builder, uris, value.TypeText{Base: value.NoType, ListItem: value.BuiltinAnyURI})
	if err != nil {
		t.Fatal(err)
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	qname, _ := value.BuiltinTypeByName("QName")
	resolve := value.Resolver{QName: func(string) (value.ExpandedName, bool) { return value.ExpandedName{Local: "local"}, true }}
	validate := func(id value.TypeID, lexical string, resolver value.Resolver, needs value.Needs) value.Value {
		t.Helper()
		v, err := program.Validate(id, lexical, resolver, needs, limits, new(value.Scratch))
		if err != nil {
			t.Fatalf("Validate(%q) error = %v", lexical, err)
		}
		return v
	}
	for _, tc := range []struct {
		name string
		item value.Value
	}{
		{name: "no identity", item: validate(value.BuiltinAnyURI, "urn:a", value.Resolver{}, 0)},
		{name: "list", item: validate(uris, "urn:a", value.Resolver{}, value.NeedIdentity)},
		{name: "QName", item: validate(qname, "local", resolve, value.NeedIdentity)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var composed value.ListIdentity
			err := composed.Append(tc.item)
			var xsdErr *xsderrors.Error
			if !errors.As(err, &xsdErr) || xsdErr.Code() != xsderrors.CodeInternalInvariant {
				t.Fatalf("Append() error = %v, want an internal invariant", err)
			}
		})
	}
}

func TestIdentityPayloadsSurviveLaterEvaluation(t *testing.T) {
	pattern, err := xsdregex.Compile("[a-z]+")
	if err != nil {
		t.Fatal(err)
	}
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	item := completeCanonicalProjectionType(t, builder, value.TypeText{
		Base: value.BuiltinString, ListItem: value.NoType,
		Facets: value.FacetText{Patterns: []*value.Pattern{pattern}},
	})
	list := completeCanonicalProjectionType(t, builder, value.TypeText{
		Base: value.NoType, ListItem: item,
	})
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	var scratch value.Scratch
	raw := []byte("first")
	primitive, err := program.ValidateBytes(item, raw, value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, &scratch)
	clear(raw)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte("first last")
	aggregate, err := program.ValidateBytes(list, raw, value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, &scratch)
	clear(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := program.Validate(list, "a much longer pair", value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, &scratch); err != nil {
		t.Fatal(err)
	}
	if _, err := program.Validate(item, "123", value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, &scratch); !errors.Is(err, value.ErrFacet) {
		t.Fatalf("invalid patterned value error = %v", err)
	}
	scratch.Reset(0)
	for _, test := range []struct {
		name, lexical, identity string
		typ                     value.TypeID
		retained                value.Value
	}{
		{"primitive", "first", "first", item, primitive},
		{"list", "first last", value.ListIdentityKey([]string{"first", "last"}), list, aggregate},
	} {
		fresh, err := program.Validate(test.typ, test.lexical, value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, &scratch)
		if err != nil {
			t.Fatal(err)
		}
		if !test.retained.HasIdentity() || test.retained.IdentityKey() != test.identity || !test.retained.Equal(fresh) {
			t.Fatalf("%s identity after later evaluation = %q", test.name, test.retained.IdentityKey())
		}
	}
}

func TestEmptyListIdentityThroughUnions(t *testing.T) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	stringType := value.BuiltinString
	list, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = value.CompleteText(builder, list, value.TypeText{Base: value.NoType, ListItem: stringType}); err != nil {
		t.Fatal(err)
	}
	inner, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = value.CompleteText(builder, inner, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{list, stringType}}); err != nil {
		t.Fatal(err)
	}
	outer, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = value.CompleteText(builder, outer, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{inner, stringType}}); err != nil {
		t.Fatal(err)
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []struct {
		name   string
		typeID value.TypeID
	}{
		{name: "list", typeID: list},
		{name: "union", typeID: inner},
		{name: "nested union", typeID: outer},
	} {
		t.Run(route.name, func(t *testing.T) {
			for _, needs := range []value.Needs{value.NeedIdentity, value.NeedCanonical | value.NeedIdentity} {
				atomic, err := program.Validate(stringType, "", value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
				if err != nil {
					t.Fatal(err)
				}
				for _, bytes := range []bool{false, true} {
					var got value.Value
					if bytes {
						got, err = program.ValidateBytes(route.typeID, []byte{}, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
					} else {
						got, err = program.Validate(route.typeID, "", value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
					}
					if err != nil {
						t.Fatalf("needs %d, bytes %t: %v", needs, bytes, err)
					}
					if !got.HasIdentity() || got.Type() != route.typeID || got.IdentityKey() != value.ListIdentityKey(nil) || got.CanonicalText() != "" {
						t.Fatalf("needs %d, bytes %t: type=%d, identity=%q, canonical=%q", needs, bytes, got.Type(), got.IdentityKey(), got.CanonicalText())
					}
					if got.Equal(atomic) {
						t.Fatalf("needs %d, bytes %t: empty list equals empty string", needs, bytes)
					}
				}
			}
		})
	}
}

func TestCanonicalProjectionRequestsAndOwnership(t *testing.T) {
	if (value.Value{}).HasIdentity() {
		t.Fatal("zero value has an identity projection")
	}
	program, err := value.SealAll(value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name                         string
		primitive                    value.TypeID
		lexical, canonical, identity string
	}{
		{"float exponent", value.BuiltinFloat, "1e2", "1.0E2", "\x03\x1e1.0E2"},
		{"float precision", value.BuiltinFloat, "16777217", "1.6777216E7", "\x03\x1e1.6777216E7"},
		{"float maximum", value.BuiltinFloat, "3.4028235e38", "3.4028235E38", "\x03\x1e3.4028235E38"},
		{"float subnormal", value.BuiltinFloat, "1e-45", "1.0E-45", "\x03\x1e1.0E-45"},
		{"float positive overflow", value.BuiltinFloat, "1e39", "INF", "\x03\x1eINF"},
		{"float negative overflow", value.BuiltinFloat, "-1e39", "-INF", "\x03\x1e-INF"},
		{"float positive underflow", value.BuiltinFloat, "1e-50", "0.0E0", "\x03\x1e0.0E0"},
		{"float negative underflow", value.BuiltinFloat, "-1e-50", "0.0E0", "\x03\x1e0.0E0"},
		{"double precision", value.BuiltinDouble, "16777217", "1.6777217E7", "\x04\x1e1.6777217E7"},
		{"negative zero", value.BuiltinDouble, "-0", "0.0E0", "\x04\x1e0.0E0"},
		{"infinity", value.BuiltinDouble, "INF", "INF", "\x04\x1eINF"},
		{"not a number", value.BuiltinDouble, "NaN", "NaN", "\x04\x1eNaN"},
		{"date", value.BuiltinDate, "2000-02-29+00:00", "2000-02-29Z", "\x08\x1e2000-02-29Z"},
		{"dateTime", value.BuiltinDateTime, "2000-02-29T00:30:00.1200+01:00", "2000-02-28T23:30:00.12Z", "\x06\x1e2000-02-28T23:30:00.12Z"},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, needs := range []value.Needs{0, value.NeedCanonical, value.NeedIdentity, value.NeedCanonical | value.NeedIdentity} {
				for _, bytes := range []bool{false, true} {
					id := test.primitive
					var got value.Value
					if bytes {
						raw := []byte(test.lexical)
						got, err = program.ValidateBytes(id, raw, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
						clear(raw)
					} else {
						got, err = program.Validate(id, test.lexical, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
					}
					if err != nil {
						t.Fatalf("needs %d, bytes %t: %v", needs, bytes, err)
					}
					if got.Type() != id {
						t.Fatalf("type=%d; want %d", got.Type(), id)
					}
					assertRequestedCanonicalProjection(t, got, needs, test.canonical, test.identity)
				}
			}
		})
	}
}

func TestCanonicalProjectionClearsRejectedUnionMember(t *testing.T) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	first := completeCanonicalProjectionType(t, builder, atomicFacetType(value.BuiltinFloat, boundFacet("2")))
	stringType := value.BuiltinString
	union := completeCanonicalProjectionType(t, builder, value.TypeText{
		Base: value.NoType, ListItem: value.NoType,
		Union: []value.TypeID{first, stringType},
	})
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, needs := range []value.Needs{0, value.NeedCanonical, value.NeedIdentity, value.NeedCanonical | value.NeedIdentity} {
		for _, bytes := range []bool{false, true} {
			var got value.Value
			if bytes {
				got, err = program.ValidateBytes(union, []byte("1"), value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
			} else {
				got, err = program.Validate(union, "1", value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Type() != union {
				t.Fatalf("type=%d; want union=%d", got.Type(), union)
			}
			assertRequestedCanonicalProjection(t, got, needs, "1", "1")
		}
	}
}

func TestCanonicalProjectionRetainsFloatListEnumeration(t *testing.T) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id := completeCanonicalProjectionType(t, builder, value.TypeText{
		Base: value.NoType, ListItem: value.BuiltinFloat,
		Facets: value.FacetText{Enumeration: []value.LiteralText{{Lexical: "1 2"}}},
	})
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, needs := range []value.Needs{0, value.NeedCanonical, value.NeedIdentity, value.NeedCanonical | value.NeedIdentity} {
		got, err := program.Validate(id, "1e0 2e0", value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
		if err != nil {
			t.Fatal(err)
		}
		assertRequestedCanonicalProjection(t, got, needs, "1.0E0 2.0E0", value.ListIdentityKey([]string{value.PrimitiveIdentityKey(value.PrimitiveFloat, "1.0E0"), value.PrimitiveIdentityKey(value.PrimitiveFloat, "2.0E0")}))
		for _, lexical := range []string{"1e0", "1e0 3e0"} {
			if _, err := program.Validate(id, lexical, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); !errors.Is(err, value.ErrFacet) {
				t.Fatalf("Validate(%q) error=%v; want enumeration facet failed", lexical, err)
			}
		}
	}
}

func completeCanonicalProjectionType(t *testing.T, builder *value.Builder, spec value.TypeText) value.TypeID {
	t.Helper()
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err := value.CompleteText(builder, id, spec); err != nil {
		t.Fatal(err)
	}
	return id
}

func assertRequestedCanonicalProjection(t *testing.T, got value.Value, needs value.Needs, canonical, identity string) {
	t.Helper()
	if got.HasIdentity() != needs.Has(value.NeedIdentity) {
		t.Fatalf("needs %d: identity availability = %t", needs, got.HasIdentity())
	}
	if !needs.Has(value.NeedCanonical) {
		canonical = ""
	}
	if !needs.Has(value.NeedIdentity) {
		identity = ""
	}
	if got.CanonicalText() != canonical || got.IdentityKey() != identity {
		t.Fatalf("needs %d: canonical=%q, identity=%q; want %q, %q", needs, got.CanonicalText(), got.IdentityKey(), canonical, identity)
	}
}

func TestDecimalAndIntegerProjectionRequests(t *testing.T) {
	program, err := value.SealAll(value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		builtin, lexical, canonical, identity string
	}{
		{"integer", "-00012", "-12", "\x02\x1e-12.0"},
		{"decimal", "-00012", "-12.0", "\x02\x1e-12.0"},
		{"integer", "-000", "0", "\x02\x1e0.0"},
		{"decimal", "-000.000", "0.0", "\x02\x1e0.0"},
		{"decimal", "-00012.3400", "-12.34", "\x02\x1e-12.34"},
	} {
		t.Run(test.builtin+"/"+test.lexical, func(t *testing.T) {
			id, ok := value.BuiltinTypeByName(test.builtin)
			if !ok {
				t.Fatalf("missing builtin %s", test.builtin)
			}
			for _, needs := range []value.Needs{0, value.NeedCanonical, value.NeedIdentity, value.NeedCanonical | value.NeedIdentity} {
				for _, bytes := range []bool{false, true} {
					var got value.Value
					if bytes {
						raw := []byte(test.lexical)
						got, err = program.ValidateBytes(id, raw, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
						clear(raw)
					} else {
						got, err = program.Validate(id, test.lexical, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
					}
					if err != nil {
						t.Fatalf("needs %d, bytes %t: %v", needs, bytes, err)
					}
					if got.Type() != id {
						t.Fatalf("needs %d, bytes %t: type=%d, want %d", needs, bytes, got.Type(), id)
					}
					assertRequestedCanonicalProjection(t, got, needs, test.canonical, test.identity)
					if got.IDs() != "" || got.IDRefs() != "" {
						t.Fatalf("needs %d, bytes %t: unsolicited document identity %q/%q", needs, bytes, got.IDs(), got.IDRefs())
					}
				}
			}
		})
	}
}

func TestListIdentityKeysAgreeWithEquality(t *testing.T) {
	b := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	complete := func(spec value.TypeText) value.TypeID {
		t.Helper()
		id, err := b.Reserve()
		if err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		if spec.Base != value.NoType {
			spec.Facets.Whitespace = value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true}
		}
		if err := value.CompleteText(b, id, spec); err != nil {
			t.Fatal(err)
		}
		return id
	}
	stringType := complete(value.TypeText{Base: value.BuiltinString, ListItem: value.NoType})
	stringList := complete(value.TypeText{Base: value.NoType, ListItem: stringType})
	decimalList := complete(value.TypeText{Base: value.NoType, ListItem: value.BuiltinDecimal})
	number := complete(value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinInteger, value.BuiltinDecimal}})
	numberList := complete(value.TypeText{Base: value.NoType, ListItem: number})
	p, err := value.SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	validate := func(id value.TypeID, lexical string) value.Value {
		t.Helper()
		v, err := p.Validate(id, lexical, value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
		if err != nil {
			t.Fatalf("Validate(%q) error = %v", lexical, err)
		}
		return v
	}
	values := map[string]value.Value{
		"empty string":       validate(stringType, ""),
		"empty string list":  validate(stringList, ""),
		"empty decimal list": validate(decimalList, ""),
		"string a":           validate(stringType, "a"),
		"string list a":      validate(stringList, "a"),
		"string 1":           validate(stringType, "1"),
		"string 1.0":         validate(stringType, "1.0"),
		"decimal 1.0":        validate(value.BuiltinDecimal, "1.0"),
		"string list 1.0":    validate(stringList, "1.0"),
		"decimal list 1":     validate(decimalList, "1"),
		"decimal list 1.0":   validate(decimalList, "1.0"),
		"union integer":      validate(number, "+001"),
		"mixed numbers":      validate(numberList, "-0012 0.25 -0"),
		"decimal numbers":    validate(decimalList, "-12.0 .250 0.0"),
	}
	equal := map[[2]string]bool{
		{"empty string list", "empty decimal list"}: true,
		{"decimal list 1", "decimal list 1.0"}:      true,
		{"union integer", "decimal 1.0"}:            true,
		{"mixed numbers", "decimal numbers"}:        true,
	}
	for leftName, left := range values {
		for rightName, right := range values {
			want := leftName == rightName || equal[[2]string{leftName, rightName}] || equal[[2]string{rightName, leftName}]
			if got := left.Equal(right); got != want {
				t.Errorf("%s.Equal(%s) = %t, want %t", leftName, rightName, got, want)
			}
			if got := left.IdentityKey() == right.IdentityKey(); got != want {
				t.Errorf("identity keys of %s and %s equal = %t, want %t", leftName, rightName, got, want)
			}
		}
	}
}
