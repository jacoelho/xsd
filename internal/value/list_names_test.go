package value

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestListOfNamesAllocatesEachNamespaceOnce(t *testing.T) {
	// docs/RESOURCE_LIMITS.md, Validation: the bytes a list of QName items
	// may allocate for each byte of its text and of its distinct namespace
	// names. Compilation: the bytes admitting a list literal may allocate
	// for each byte of its text, and a copy and an index entry for each
	// distinct namespace name.
	const (
		bytesPerByte         = 16
		admittedBytesPerByte = 40
		items                = 1_000
	)
	long := strings.Repeat("n", 64<<10)
	for _, shape := range []struct {
		name      string
		prefix    func(i int) string
		namespace func(prefix string) string
		distinct  int
	}{
		{
			name:      "one long namespace",
			prefix:    func(int) string { return "p" },
			namespace: func(string) string { return long },
			distinct:  1,
		},
		{
			name:      "a namespace for every item",
			prefix:    func(i int) string { return "p" + strconv.Itoa(i) },
			namespace: func(prefix string) string { return "urn:" + prefix },
			distinct:  items,
		},
	} {
		t.Run(shape.name, func(t *testing.T) {
			bound := make(map[string]string, shape.distinct)
			ids := make(map[string]uint32, shape.distinct)
			var text strings.Builder
			namespaceBytes := 0
			for i := range items {
				prefix := shape.prefix(i)
				if _, seen := bound[prefix]; !seen {
					bound[prefix] = shape.namespace(prefix)
					ids[prefix] = NamespaceIDForTest(bound[prefix])
					namespaceBytes += len(bound[prefix])
				}
				if i != 0 {
					text.WriteByte(' ')
				}
				text.WriteString(prefix + ":a")
			}
			lexical := text.String()
			resolver := Resolver{QName: func(lexical string) (ExpandedName, bool) {
				prefix, local, _ := strings.Cut(lexical, ":")
				return ExpandedName{Namespace: bound[prefix], Local: local, NamespaceID: ids[prefix]}, true
			}}
			limit := uint64(bytesPerByte * (len(lexical) + namespaceBytes))

			builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 1 << 30})
			listID, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			if err = builder.Complete(listID, TypeSpec{Base: NoType, ListItem: BuiltinQName}); err != nil {
				t.Fatal(err)
			}
			var literal EnumerationLiteral
			admitted := allocatedBytes(func() {
				literal, err = builder.AdmitEnumeration(listID, lexical, resolver)
			})
			if err != nil {
				t.Fatal(err)
			}
			if admittedLimit := uint64(admittedBytesPerByte*len(lexical) + 2*namespaceBytes); admitted > admittedLimit {
				t.Errorf("admitting the literal allocated %d bytes, want at most %d", admitted, admittedLimit)
			}
			enumerated, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			err = builder.Complete(enumerated, TypeSpec{Base: listID, ListItem: NoType, Facets: FacetSpec{Enumeration: []EnumerationLiteral{literal}}})
			if err != nil {
				t.Fatal(err)
			}
			program, err := SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			limits := EvaluationLimits{Work: 1 << 30, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}
			for _, projection := range []struct {
				name  string
				id    TypeID
				needs Needs
			}{
				{name: "under an enumeration", id: enumerated},
				{name: "with canonical text", id: listID, needs: NeedCanonical},
				{name: "with an identity", id: listID, needs: NeedIdentity},
			} {
				validated := allocatedBytes(func() {
					_, err = program.Validate(projection.id, lexical, resolver, projection.needs, limits, new(Scratch))
				})
				if err != nil {
					t.Fatal(err)
				}
				if validated > limit {
					t.Errorf("validating the value %s allocated %d bytes, want at most %d", projection.name, validated, limit)
				}
			}
		})
	}
}

// nameListResolver binds p1 and p2 to urn:a, q to urn:b, r to urn:c and no
// default namespace.
func nameListResolver() Resolver {
	bindings := map[string]string{"": "", "p1": "urn:a", "p2": "urn:a", "q": "urn:b", "r": "urn:c"}
	return Resolver{QName: func(lexical string) (ExpandedName, bool) {
		prefix, local, prefixed := strings.Cut(lexical, ":")
		if !prefixed {
			prefix, local = "", lexical
		}
		namespace, bound := bindings[prefix]
		return ExpandedName{Namespace: namespace, Local: local, NamespaceID: NamespaceIDForTest(namespace)}, bound
	}}
}

func TestListOfNamesWritesEveryNameInFullAndCountsANamespaceOnce(t *testing.T) {
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	listID, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = builder.Complete(listID, TypeSpec{Base: NoType, ListItem: BuiltinQName}); err != nil {
		t.Fatal(err)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	limits := EvaluationLimits{Work: 1 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}
	got, err := program.Validate(listID, "p1:x p2:y z q:w q:v p1:u", nameListResolver(), NeedCanonical|NeedIdentity, limits, new(Scratch))
	if err != nil {
		t.Fatal(err)
	}
	const want = "{urn:a}x {urn:a}y z {urn:b}w {urn:b}v {urn:a}u"
	if got.CanonicalText() != want {
		t.Fatalf("canonical text = %q, want %q", got.CanonicalText(), want)
	}
	if got.DiagnosticText() != want {
		t.Fatalf("diagnostic text = %q, want %q", got.DiagnosticText(), want)
	}
	if counted := len("{urn:a}x y z {urn:b}w v u"); got.IdentityTextBytes() != counted {
		t.Fatalf("identity text bytes = %d, want %d", got.IdentityTextBytes(), counted)
	}
}

func TestListsOfNamesAreEqualExactlyWhenTheirItemsAre(t *testing.T) {
	type name struct{ namespace, local string }
	pool := []name{{"", "x"}, {"urn:a", "x"}, {"urn:a", "y"}, {"urn:b", "x"}, {"urn:c", "x"}}
	var lists [][]name
	var extend func(prefix []name, more int)
	extend = func(prefix []name, more int) {
		lists = append(lists, slices.Clone(prefix))
		if more == 0 {
			return
		}
		for _, next := range pool {
			extend(append(prefix, next), more-1)
		}
	}
	extend(nil, 3)
	// spell writes a list with one of the two prefixes bound to urn:a.
	spell := func(list []name, variant int) string {
		prefixes := map[string]string{"urn:a": []string{"p1:", "p2:"}[variant], "urn:b": "q:", "urn:c": "r:"}
		items := make([]string, len(list))
		for i, item := range list {
			items[i] = prefixes[item.namespace] + item.local
		}
		return strings.Join(items, " ")
	}

	resolver := nameListResolver()
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	listID, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = builder.Complete(listID, TypeSpec{Base: NoType, ListItem: BuiltinQName}); err != nil {
		t.Fatal(err)
	}
	enumerated := make([]TypeID, len(lists))
	for i, list := range lists {
		var literal EnumerationLiteral
		if literal, err = builder.AdmitEnumeration(listID, spell(list, 0), resolver); err != nil {
			t.Fatal(err)
		}
		if enumerated[i], err = builder.Reserve(); err != nil {
			t.Fatal(err)
		}
		err = builder.Complete(enumerated[i], TypeSpec{Base: listID, ListItem: NoType, Facets: FacetSpec{Enumeration: []EnumerationLiteral{literal}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	limits := EvaluationLimits{Work: 1 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}
	scratch := new(Scratch)
	values := make([]Value, len(lists))
	for i, list := range lists {
		if values[i], err = program.Validate(listID, spell(list, 0), resolver, NeedCanonical|NeedIdentity, limits, scratch); err != nil {
			t.Fatal(err)
		}
	}
	for _, list := range lists {
		var other Value
		if other, err = program.Validate(listID, spell(list, 1), resolver, NeedCanonical|NeedIdentity, limits, scratch); err != nil {
			t.Fatal(err)
		}
		for j := range lists {
			want := slices.Equal(list, lists[j])
			if got := other.Equal(values[j]); got != want {
				t.Fatalf("%v Equal %v = %t, want %t", list, lists[j], got, want)
			}
			if got := other.IdentityKey() == values[j].IdentityKey(); got != want {
				t.Fatalf("%v and %v share an identity key = %t, want %t", list, lists[j], got, want)
			}
			if got := other.CanonicalText() == values[j].CanonicalText(); got != want {
				t.Fatalf("%v and %v share canonical text = %t, want %t", list, lists[j], got, want)
			}
			_, err = program.Validate(enumerated[j], spell(list, 1), resolver, 0, limits, scratch)
			if got := err == nil; got != want {
				t.Fatalf("%v under the enumeration of %v: error = %v, want accepted = %t", list, lists[j], err, want)
			}
		}
	}
}
