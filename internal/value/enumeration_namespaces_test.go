package value

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/diagnostictext"
)

// prefixResolver resolves a QName whose prefix is a key of namespaces.
func prefixResolver(namespaces map[string]string) Resolver {
	return Resolver{QName: func(lexical string) (ExpandedName, bool) {
		prefix, local, prefixed := strings.Cut(lexical, ":")
		if !prefixed {
			prefix, local = "", lexical
		}
		namespace, bound := namespaces[prefix]
		return ExpandedName{Namespace: namespace, Local: local, NamespaceID: NamespaceIDForTest(namespace)}, bound
	}}
}

func TestEnumerationHoldsEachNamespaceNameOnce(t *testing.T) {
	// docs/RESOURCE_LIMITS.md, Compilation: a type slot is charged 512 bytes,
	// an enumeration literal 96 bytes, its text and its key, and a namespace
	// name 64 bytes and its length, once.
	const (
		literals          = 100
		literalBytes      = 96 + 2*32
		allocatedAName    = 4
		allocatedALiteral = 1024
	)
	namespace := strings.Repeat("n", 60_000)
	resolver := prefixResolver(map[string]string{"p": namespace, "q": "urn:other"})
	for _, shape := range []struct {
		name     string
		list     bool
		lexical  func(i int) string
		member   string
		outsider string
	}{
		{name: "names", lexical: func(i int) string { return fmt.Sprintf("p:l%d", i) }, member: "p:l7", outsider: "q:l7"},
		{name: "lists of names", list: true, lexical: func(i int) string { return fmt.Sprintf("p:a%d p:b%d", i, i) }, member: "p:a7 p:b7", outsider: "p:a7 q:b7"},
	} {
		t.Run(shape.name, func(t *testing.T) {
			storage := uint64(2*512 + 64 + len(namespace) + literals*literalBytes)
			builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: storage})
			base := BuiltinQName
			var err error
			if shape.list {
				if base, err = builder.Reserve(); err != nil {
					t.Fatal(err)
				}
				if err = builder.Complete(base, TypeSpec{Base: NoType, ListItem: BuiltinQName}); err != nil {
					t.Fatal(err)
				}
			}
			enumerated, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			var program *Program
			allocated := allocatedBytes(func() {
				admitted := make([]EnumerationLiteral, literals)
				for i := range admitted {
					if admitted[i], err = builder.AdmitEnumeration(base, shape.lexical(i), resolver); err != nil {
						return
					}
				}
				if err = builder.Complete(enumerated, TypeSpec{Base: base, ListItem: NoType, Facets: FacetSpec{Enumeration: admitted}}); err != nil {
					return
				}
				program, err = SealAll(builder)
			})
			if err != nil {
				t.Fatalf("%d literals in one namespace under %d bytes of storage: %v", literals, storage, err)
			}
			if limit := uint64(allocatedAName*len(namespace) + literals*allocatedALiteral); allocated > limit {
				t.Errorf("compiling the enumeration allocated %d bytes, want at most %d", allocated, limit)
			}
			limits := EvaluationLimits{Work: 1 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}
			if _, err = program.Validate(enumerated, shape.member, resolver, 0, limits, new(Scratch)); err != nil {
				t.Errorf("Validate(%q) = %v, want a literal accepted", shape.member, err)
			}
			if _, err = program.Validate(enumerated, shape.outsider, resolver, 0, limits, new(Scratch)); err == nil {
				t.Errorf("Validate(%q) accepted a name in a namespace no literal has", shape.outsider)
			}
		})
	}
}

func TestEnumerationDiagnosticWritesTheCanonicalTextOfALiteralOfNames(t *testing.T) {
	resolver := prefixResolver(map[string]string{"": "", "a": "urn:a", "a2": "urn:a", "b": "urn:b", "z": "urn:z"})
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	list, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = builder.Complete(list, TypeSpec{Base: NoType, ListItem: BuiltinQName}); err != nil {
		t.Fatal(err)
	}
	enumerate := func(base TypeID, lexicals ...string) TypeID {
		t.Helper()
		admitted := make([]EnumerationLiteral, len(lexicals))
		for i, lexical := range lexicals {
			if admitted[i], err = builder.AdmitEnumeration(base, lexical, resolver); err != nil {
				t.Fatal(err)
			}
		}
		var id TypeID
		if id, err = builder.Reserve(); err != nil {
			t.Fatal(err)
		}
		if err = builder.Complete(id, TypeSpec{Base: base, ListItem: NoType, Facets: FacetSpec{Enumeration: admitted}}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	names := enumerate(BuiltinQName, "b:x", "a:x", "y")
	lists := enumerate(list, "a:x b:y a2:z w b:v", "b:x")
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	limits := EvaluationLimits{Work: 1 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}
	for _, test := range []struct {
		id      TypeID
		lexical string
		want    string
	}{
		{names, "a:y", `value "a:y" is not one of ["{urn:b}x", "{urn:a}x", "y"]`},
		{names, "z:x", `value "z:x" is not one of ["{urn:b}x", "{urn:a}x", "y"]`},
		{lists, "a:x z:y", `value "a:x z:y" is not one of ["{urn:a}x {urn:b}y {urn:a}z w {urn:b}v", "{urn:b}x"]`},
	} {
		_, err := program.Validate(test.id, test.lexical, resolver, 0, limits, new(Scratch))
		if err == nil || !strings.HasSuffix(err.Error(), test.want) {
			t.Errorf("Validate(%q) = %v, want %s", test.lexical, err, test.want)
		}
	}
	for _, accepted := range []struct {
		id      TypeID
		lexical string
	}{{names, "a2:x"}, {names, "y"}, {lists, "a2:x b:y a:z w b:v"}, {lists, "b:x"}} {
		if _, err := program.Validate(accepted.id, accepted.lexical, resolver, 0, limits, new(Scratch)); err != nil {
			t.Errorf("Validate(%q) = %v, want a literal accepted", accepted.lexical, err)
		}
	}
}

func TestLiteralTextBytesQuoteAsTheWholeText(t *testing.T) {
	for _, unit := range []string{"a", "\xc3\xa9", "\x00"} {
		text := strings.Repeat(unit, 2*literalTextBytes)
		if got, want := diagnostictext.Quote(text[:literalTextBytes]), diagnostictext.Quote(text); got != want {
			t.Errorf("Quote of the first %d bytes of %q repeated = %s, want %s as for the whole text", literalTextBytes, unit, got, want)
		}
	}
}
