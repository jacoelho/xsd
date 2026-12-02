package value

import "testing"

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
	for _, identification := range []struct {
		name string
		id   func(namespace string) (uint32, error)
	}{
		{name: "a program without IDs"},
		{name: "a program with the ID of each namespace", id: func(namespace string) (uint32, error) { return ids[namespace], nil }},
		{name: "a program without the ID of one namespace", id: func(namespace string) (uint32, error) {
			if namespace == "urn:b" {
				return 0, nil
			}
			return ids[namespace], nil
		}},
		{name: "a program with one ID for two namespaces", id: func(string) (uint32, error) { return 5, nil }},
	} {
		t.Run(identification.name, func(t *testing.T) {
			t.Parallel()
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
					if admitted[i], err = builder.AdmitEnumeration(base, lexical, byName); err != nil {
						t.Fatal(err)
					}
				}
				return reserve(TypeSpec{Base: base, ListItem: NoType, Facets: FacetSpec{Enumeration: admitted}})
			}
			list := reserve(TypeSpec{Base: NoType, ListItem: BuiltinQName})
			names := enumerate(BuiltinQName, "a:x", "b:x", "w")
			lists := enumerate(list, "a:x b:y a2:z w", "b:x")
			notations := enumerate(BuiltinNotation, "a:n")
			if identification.id != nil {
				if err := builder.IdentifyNamespaces(identification.id); err != nil {
					t.Fatal(err)
				}
			}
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
		})
	}
}
