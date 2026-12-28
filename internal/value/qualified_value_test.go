package value

import (
	"errors"
	"strings"
	"testing"
)

func TestValueQualifiedNamesFollowAcceptedMembers(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	union, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, union, TypeText{
		Union: []TypeID{BuiltinBoolean, BuiltinQName}, Base: NoType, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, list, TypeText{
		Base: NoType, ListItem: union,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	resolver := prefixResolver(map[string]string{"p": "urn:test"})
	for _, test := range []struct {
		name    string
		lexical string
		typ     TypeID
		want    bool
	}{
		{name: "boolean member", typ: union, lexical: "true"},
		{name: "QName member", typ: union, lexical: "p:item", want: true},
		{name: "boolean list", typ: list, lexical: "true false"},
		{name: "mixed list", typ: list, lexical: "true p:item", want: true},
		{name: "empty list", typ: list, lexical: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, needs := range []Needs{0, NeedCanonical, NeedIdentity, NeedCanonical | NeedIdentity} {
				got, err := p.Validate(test.typ, test.lexical, resolver, needs, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
				if err != nil {
					t.Fatal(err)
				}
				if got.HasQualifiedNames() != test.want {
					t.Fatalf("value %q, needs %d: HasQualifiedNames = %v, want %v", test.lexical, needs, got.HasQualifiedNames(), test.want)
				}
			}
		})
	}
}

func TestProgramQualifiedPrimitiveIdentity(t *testing.T) {
	p, err := SealAll(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	resolver := Resolver{
		Namespace: func(string) (Namespace, error) {
			return Namespace{URI: "urn:test", ID: NamespaceIDForTest("urn:test")}, nil
		},
		Notation: func(name ExpandedName) bool { return name.Namespace == "urn:test" && name.Local == "item" },
	}
	qname, err := p.Validate(BuiltinQName, "p:item", resolver, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
	if err != nil {
		t.Fatal(err)
	}
	notation, err := p.Validate(BuiltinNotation, "p:item", resolver, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
	if err != nil {
		t.Fatal(err)
	}
	if qname.DiagnosticText() != "{urn:test}item" || notation.DiagnosticText() != "{urn:test}item" {
		t.Fatalf("diagnostic names = %q, %q", qname.DiagnosticText(), notation.DiagnosticText())
	}
	if qname.IdentityKey() != "\x11\x1e{urn:test}item" || notation.IdentityKey() != "\x12\x1e{urn:test}item" {
		t.Fatalf("primitive identities = %q, %q", qname.IdentityKey(), notation.IdentityKey())
	}
	if qname.Equal(notation) || notation.Equal(qname) {
		t.Fatal("QName and NOTATION must have distinct value spaces")
	}
	if !qname.HasQualifiedNames() || !notation.HasQualifiedNames() {
		t.Fatal("accepted names must retain qualified-name flags")
	}
}

func TestProgramQualifiedUnionEnumeration(t *testing.T) {
	declared := Resolver{
		Namespace: func(string) (Namespace, error) {
			return Namespace{URI: "urn:test", ID: NamespaceIDForTest("urn:test")}, nil
		},
		Notation: func(name ExpandedName) bool { return name.Namespace == "urn:test" && name.Local == "item" },
	}
	undeclared := declared
	undeclared.Notation = func(ExpandedName) bool { return false }
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	union, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	members := []TypeID{BuiltinNotation, BuiltinQName}
	err = CompleteText(b, union, TypeText{
		Union: members,
		Base:  NoType, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	restricted, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	err = CompleteText(b, restricted, TypeText{
		Base: union, ListItem: NoType,
		Facets: FacetText{Enumeration: []LiteralText{{Lexical: "p:item", Resolver: declared}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	fallback, err := p.Validate(union, "p:item", undeclared, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
	if err != nil {
		t.Fatal(err)
	}
	if fallback.Type() != union || !fallback.HasQualifiedNames() || fallback.DiagnosticText() != "{urn:test}item" || fallback.IdentityKey() != "\x11\x1e{urn:test}item" {
		t.Fatalf("QName fallback = %#v", fallback)
	}
	_, err = p.Validate(restricted, "p:item", undeclared, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
	if !errors.Is(err, errFacet) {
		t.Fatalf("cross-kind enumeration = %v, want enumeration facet failed", err)
	}
	accepted, err := p.Validate(restricted, "p:item", declared, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Type() != restricted || !accepted.HasQualifiedNames() || accepted.DiagnosticText() != "{urn:test}item" || accepted.IdentityKey() != "\x12\x1e{urn:test}item" {
		t.Fatalf("declared NOTATION = %#v", accepted)
	}
}

func TestProgramQualifiedResolverAdmission(t *testing.T) {
	p, err := SealAll(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	validName := Namespace{URI: "urn:test", ID: NamespaceIDForTest("urn:test")}
	for _, tc := range []struct {
		name     string
		builtin  TypeID
		resolver Resolver
		want     string
	}{
		{"unresolved", BuiltinQName, Resolver{Namespace: func(string) (Namespace, error) { return validName, ErrUnresolvedQName }}, "unresolved QName"},
		{"missing declaration resolver", BuiltinNotation, Resolver{Namespace: func(string) (Namespace, error) { return validName, nil }}, "undeclared notation"},
		{"undeclared", BuiltinNotation, Resolver{Namespace: func(string) (Namespace, error) { return validName, nil }, Notation: func(ExpandedName) bool { return false }}, "undeclared notation"},
		{"missing QName resolver", BuiltinQName, Resolver{}, "unresolved QName"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, api := range qualifiedValueAPIs(p) {
				for _, needs := range []Needs{0, NeedCanonical | NeedIdentity} {
					_, err := api.validate(tc.builtin, "p:item", tc.resolver, needs, 16<<20)
					if err == nil || !strings.HasSuffix(err.Error(), tc.want) {
						t.Fatalf("%s needs %d resolver admission = %v, want %q", api.name, needs, err, tc.want)
					}
					if cause := errors.Unwrap(err); cause == nil || cause.Error() != tc.want {
						t.Fatalf("%s needs %d underlying cause = %v, want %q", api.name, needs, cause, tc.want)
					}
				}
			}
		})
	}
}

func TestProgramDoesNotValidateTheNamespaceNameAResolverReturns(t *testing.T) {
	p, err := SealAll(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		t.Fatal(err)
	}
	resolver := Resolver{Namespace: func(string) (Namespace, error) {
		return Namespace{URI: "urn:\xff", ID: NamespaceIDForTest("urn:\xff")}, nil
	}}
	for _, api := range qualifiedValueAPIs(p) {
		for _, needs := range []Needs{0, NeedCanonical | NeedIdentity} {
			if _, err := api.validate(BuiltinQName, "p:item", resolver, needs, 16<<20); err != nil {
				t.Fatalf("%s needs %d = %v, want the name accepted", api.name, needs, err)
			}
		}
	}
}

func TestNamespaceFailureStopsMemberSelection(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	union, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = CompleteText(b, union, TypeText{Union: []TypeID{BuiltinQName, BuiltinString}, Base: NoType, ListItem: NoType}); err != nil {
		t.Fatal(err)
	}
	list, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = CompleteText(b, list, TypeText{Base: NoType, ListItem: union}); err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("namespace budget exhausted")
	resolver := Resolver{Namespace: func(prefix string) (Namespace, error) {
		if prefix == "missing" {
			return Namespace{}, ErrUnresolvedQName
		}
		return Namespace{}, failure
	}}
	for _, api := range qualifiedValueAPIs(p) {
		for _, needs := range []Needs{0, NeedCanonical | NeedIdentity} {
			if got, err := api.validate(list, "missing:name", resolver, needs, 16<<20); err != nil || got.HasQualifiedNames() {
				t.Fatalf("%s: string fallback = %v, %v", api.name, got, err)
			}
			if _, err := api.validate(list, "missing:name p:name", resolver, needs, 16<<20); !errors.Is(err, failure) {
				t.Fatalf("%s: list failure = %v, want %v", api.name, err, failure)
			}
		}
	}
}
