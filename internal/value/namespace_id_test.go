package value

import (
	"errors"
	"testing"
)

// identifyingResolver resolves like prefixResolver and gives each namespace
// the ID ids holds for it.
func identifyingResolver(namespaces map[string]string, ids map[string]uint32) Resolver {
	resolve := prefixResolver(namespaces).QName
	return Resolver{
		QName: func(lexical string) (ExpandedName, bool) {
			name, bound := resolve(lexical)
			name.NamespaceID = ids[name.Namespace]
			return name, bound
		},
		Notation: func(name ExpandedName) bool { return name.Namespace == "urn:a" && name.Local == "n" },
	}
}

func TestANamespaceIDChangesNoValue(t *testing.T) {
	t.Parallel()
	namespaces := map[string]string{"": "", "a": "urn:a", "a2": "urn:a", "b": "urn:b", "y": "urn:y", "z": "urn:z"}
	ids := map[string]uint32{"": 1, "urn:a": 5, "urn:b": 6, "urn:y": 90, "urn:z": 91}
	byName, byID := identifyingResolver(namespaces, nil), identifyingResolver(namespaces, ids)
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	reserve := func(spec TypeSpec) TypeID {
		t.Helper()
		id, err := builder.Reserve()
		if err != nil {
			t.Fatal(err)
		}
		if err = builder.Complete(id, spec); err != nil {
			t.Fatal(err)
		}
		return id
	}
	enumerate := func(base TypeID, lexicals ...string) TypeID {
		t.Helper()
		admitted := make([]EnumerationLiteral, len(lexicals))
		for i, lexical := range lexicals {
			var err error
			if admitted[i], err = builder.AdmitEnumeration(base, lexical, byID); err != nil {
				t.Fatal(err)
			}
		}
		return reserve(TypeSpec{Base: base, ListItem: NoType, Facets: FacetSpec{Enumeration: admitted}})
	}
	list := reserve(TypeSpec{Base: NoType, ListItem: BuiltinQName})
	names := enumerate(BuiltinQName, "a:x", "b:x", "w")
	lists := enumerate(list, "a:x b:y a2:z w", "b:x")
	notations := enumerate(BuiltinNotation, "a:n")
	single := enumerate(BuiltinQName, "a:x")
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	limits := EvaluationLimits{Work: 1 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}
	for _, test := range []struct {
		id        TypeID
		lexical   string
		canonical string
		valid     bool
	}{
		{id: names, lexical: "a:x", canonical: "{urn:a}x", valid: true},
		{id: names, lexical: "a2:x", canonical: "{urn:a}x", valid: true},
		{id: names, lexical: "b:x", canonical: "{urn:b}x", valid: true},
		{id: names, lexical: "w", canonical: "w", valid: true},
		{id: names, lexical: "z:x"},
		{id: names, lexical: "x"},
		{id: names, lexical: "b:w"},
		{id: single, lexical: "a2:x", canonical: "{urn:a}x", valid: true},
		{id: single, lexical: "b:x"},
		{id: lists, lexical: "a2:x b:y a:z w", canonical: "{urn:a}x {urn:b}y {urn:a}z w", valid: true},
		{id: lists, lexical: "b:x", canonical: "{urn:b}x", valid: true},
		{id: lists, lexical: "a:x z:y a:z w"},
		{id: lists, lexical: "b:x b:y a:z w"},
		{id: lists, lexical: "a:x b:y a:z z:w"},
		{id: notations, lexical: "a2:n", canonical: "{urn:a}n", valid: true},
		{id: notations, lexical: "b:n"},
		{id: list, lexical: "z:p a:q y:r z:s a2:t u b:v", canonical: "{urn:z}p {urn:a}q {urn:y}r {urn:z}s {urn:a}t u {urn:b}v", valid: true},
		{id: list, lexical: "u z:p", canonical: "u {urn:z}p", valid: true},
	} {
		named, namedErr := program.Validate(test.id, test.lexical, byName, NeedCanonical|NeedIdentity, limits, new(Scratch))
		identified, identifiedErr := program.Validate(test.id, test.lexical, byID, NeedCanonical|NeedIdentity, limits, new(Scratch))
		if (namedErr == nil) != test.valid || (identifiedErr == nil) != test.valid {
			t.Errorf("Validate(%q): without IDs %v, with IDs %v, want valid %v", test.lexical, namedErr, identifiedErr, test.valid)
			continue
		}
		if !test.valid {
			continue
		}
		if got := identified.CanonicalText(); got != test.canonical || named.CanonicalText() != test.canonical {
			t.Errorf("Validate(%q) canonical text: without IDs %q, with IDs %q, want %q", test.lexical, named.CanonicalText(), got, test.canonical)
		}
		if !identified.Equal(named) || identified.IdentityKey() != named.IdentityKey() || identified.IdentityTextBytes() != named.IdentityTextBytes() {
			t.Errorf("Validate(%q) with IDs is not the value without them", test.lexical)
		}
	}
}

func TestAdmissionRequiresTheIDOfEveryNamespace(t *testing.T) {
	t.Parallel()
	namespaces := map[string]string{"": "", "a": "urn:a", "b": "urn:b"}
	unidentified := identifyingResolver(namespaces, nil)
	partly := identifyingResolver(namespaces, map[string]uint32{"urn:a": 5})
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	list, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = builder.Complete(list, TypeSpec{Base: NoType, ListItem: BuiltinQName}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name     string
		base     TypeID
		lexical  string
		resolver Resolver
		want     error
	}{
		{name: "a QName in a namespace without an ID", base: BuiltinQName, lexical: "a:x", resolver: unidentified, want: ErrMetadata},
		{name: "a NOTATION in a namespace without an ID", base: BuiltinNotation, lexical: "a:n", resolver: unidentified, want: ErrMetadata},
		{name: "a list with one namespace without an ID", base: list, lexical: "a:x b:y", resolver: partly, want: ErrMetadata},
		{name: "a QName in no namespace", base: BuiltinQName, lexical: "x", resolver: unidentified},
		{name: "a list in an identified namespace and in none", base: list, lexical: "a:x y", resolver: partly},
	} {
		if _, err := builder.AdmitEnumeration(test.base, test.lexical, test.resolver); !errors.Is(err, test.want) || (test.want == nil && err != nil) {
			t.Errorf("AdmitEnumeration(%q), %s: error = %v, want %v", test.lexical, test.name, err, test.want)
		}
	}
}
