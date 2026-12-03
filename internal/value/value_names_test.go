package value

import (
	"strings"
	"testing"
)

func TestValueOfNamesCopiesNoNamespaceName(t *testing.T) {
	// docs/RESOURCE_LIMITS.md, Validation: a QName or NOTATION value, or a
	// list of them, holds the namespace names its resolver returned.
	const (
		items        = 1_000
		bytesPerByte = 16
	)
	long := strings.Repeat("n", 64<<10)
	resolver := prefixResolver(map[string]string{"p": long, "q": long + "q"})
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
	limits := EvaluationLimits{Work: 1 << 30, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}
	for _, test := range []struct {
		name    string
		id      TypeID
		lexical string
	}{
		{"a name", BuiltinQName, "p:a"},
		{"a list in one namespace", listID, strings.TrimSuffix(strings.Repeat("p:a ", items), " ")},
		{"a list in two namespaces", listID, strings.TrimSuffix(strings.Repeat("p:a q:a ", items/2), " ")},
	} {
		t.Run(test.name, func(t *testing.T) {
			scratch := new(Scratch)
			var fixed, actual Value
			allocated := allocatedBytes(func() {
				fixed, err = program.Validate(test.id, test.lexical, resolver, NeedCanonical|NeedIdentity, limits, scratch)
			})
			if err != nil {
				t.Fatal(err)
			}
			if limit := uint64(bytesPerByte*len(test.lexical) + 1024); allocated > limit {
				t.Errorf("validating the value allocated %d bytes, want at most %d", allocated, limit)
			}
			if actual, err = program.Validate(test.id, test.lexical, resolver, NeedIdentity, limits, scratch); err != nil {
				t.Fatal(err)
			}
			equal := false
			if compared := allocatedBytes(func() { equal = actual.Equal(fixed) }); compared != 0 || !equal {
				t.Errorf("Equal = %t after allocating %d bytes, want true and none", equal, compared)
			}
		})
	}
}

func TestValueOfNamesWritesItsNamespaceNamesInItsIdentityKey(t *testing.T) {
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
	validate := func(id TypeID, lexical string, namespaces map[string]string) Value {
		t.Helper()
		v, err := program.Validate(id, lexical, prefixResolver(namespaces), NeedCanonical|NeedIdentity, limits, new(Scratch))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	name := BuiltinQName
	values := []Value{
		validate(name, "p:a", map[string]string{"p": "urn:a"}),
		validate(name, "p:a", map[string]string{"p": "urn:b"}),
		validate(name, "a", map[string]string{"": ""}),
		validate(listID, "p:a", map[string]string{"p": "urn:a"}),
		validate(listID, "p:a", map[string]string{"p": "urn:b"}),
		validate(listID, "p:a q:a", map[string]string{"p": "urn:a", "q": "urn:b"}),
		validate(listID, "p:a q:a", map[string]string{"p": "urn:b", "q": "urn:a"}),
		validate(listID, "p:a q:a", map[string]string{"p": "urn:a", "q": "urn:a"}),
		validate(listID, "p:a q:a", map[string]string{"p": "urn:a", "q": "urn:a 4:urn:"}),
		validate(listID, "a", map[string]string{"": ""}),
	}
	for i, left := range values {
		for j, right := range values {
			if got := left.IdentityKey() == right.IdentityKey(); got != (i == j) {
				t.Errorf("values %d and %d share an identity key = %t", i, j, got)
			}
			if got := left.Equal(right); got != (i == j) {
				t.Errorf("values %d and %d are equal = %t", i, j, got)
			}
		}
	}
}

func TestValueWithANamespaceNameHasNoCanonicalText(t *testing.T) {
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
	for _, test := range []struct {
		name       string
		id         TypeID
		lexical    string
		canonical  string
		diagnostic string
	}{
		{name: "a QName in a namespace", id: BuiltinQName, lexical: "q:w", diagnostic: "{urn:b}w"},
		{name: "a list with a name in a namespace", id: listID, lexical: "z q:w p1:x", diagnostic: "z {urn:b}w {urn:a}x"},
		{name: "a QName in no namespace", id: BuiltinQName, lexical: "z", canonical: "z", diagnostic: "z"},
		{name: "a list of names in no namespace", id: listID, lexical: "z  y", canonical: "z y", diagnostic: "z y"},
	} {
		got, err := program.Validate(test.id, test.lexical, nameListResolver(), NeedCanonical|NeedIdentity, limits, new(Scratch))
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if got.CanonicalText() != test.canonical {
			t.Errorf("%s: canonical text = %q, want %q", test.name, got.CanonicalText(), test.canonical)
		}
		if got.DiagnosticText() != test.diagnostic {
			t.Errorf("%s: diagnostic text = %q, want %q", test.name, got.DiagnosticText(), test.diagnostic)
		}
	}
}
