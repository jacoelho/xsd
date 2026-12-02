package schema

import (
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestAttributeWildcardBuilderRestriction(t *testing.T) {
	t.Parallel()

	c := newAttributeWildcardCompiler(t)
	base := mustAppendWildcard(t, c, wildcardComponent{Mode: wildcardAny, Process: ProcessStrict})
	subset := mustAppendWildcard(t, c, wildcardComponent{Mode: wildcardList, Namespaces: []namespaceID{1}, Process: ProcessStrict})

	builder := newAttributeWildcardBuilder(base, derivationKindRestriction)
	if err := builder.addAnyAttribute(c, subset); err != nil {
		t.Fatalf("addAnyAttribute() error = %v", err)
	}
	got, err := builder.finish(c)
	if err != nil {
		t.Fatalf("Finish() error = %v", err)
	}
	if got != subset {
		t.Fatalf("restriction wildcard = %d, want %d", got, subset)
	}
}

func TestAttributeWildcardBuilderRejectsRestrictionWithoutBase(t *testing.T) {
	t.Parallel()

	c := newAttributeWildcardCompiler(t)
	declared := mustAppendWildcard(t, c, wildcardComponent{Mode: wildcardAny, Process: ProcessStrict})
	builder := newAttributeWildcardBuilder(NoWildcard, derivationKindRestriction)
	if err := builder.addAnyAttribute(c, declared); err != nil {
		t.Fatalf("addAnyAttribute() error = %v", err)
	}

	_, err := builder.finish(c)
	expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaInvalidAttribute)
}

func TestAttributeWildcardBuilderRejectsRestrictionOutsideBase(t *testing.T) {
	t.Parallel()

	c := newAttributeWildcardCompiler(t)
	base := mustAppendWildcard(t, c, wildcardComponent{Mode: wildcardList, Namespaces: []namespaceID{1}, Process: ProcessStrict})
	declared := mustAppendWildcard(t, c, wildcardComponent{Mode: wildcardAny, Process: ProcessLax})
	builder := newAttributeWildcardBuilder(base, derivationKindRestriction)
	if err := builder.addAnyAttribute(c, declared); err != nil {
		t.Fatalf("addAnyAttribute() error = %v", err)
	}

	_, err := builder.finish(c)
	expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaInvalidAttribute)
}

func TestAttributeWildcardBuilderExtensionUnionsDeclaredWithInherited(t *testing.T) {
	t.Parallel()

	c := newAttributeWildcardCompiler(t)
	inherited := mustAppendWildcard(t, c, wildcardComponent{Mode: wildcardList, Namespaces: []namespaceID{1}, Process: ProcessStrict})
	declared := mustAppendWildcard(t, c, wildcardComponent{Mode: wildcardList, Namespaces: []namespaceID{2}, Process: ProcessSkip})
	builder := newAttributeWildcardBuilder(inherited, derivationKindExtension)
	if err := builder.addAnyAttribute(c, declared); err != nil {
		t.Fatalf("addAnyAttribute() error = %v", err)
	}

	got, err := builder.finish(c)
	if err != nil {
		t.Fatalf("Finish() error = %v", err)
	}
	wildcard, ok := wildcardByID(c.rt.Wildcards, got)
	if !ok {
		t.Fatalf("union wildcard %d was not stored", got)
	}
	if wildcard.Mode != wildcardList || wildcard.Process != ProcessSkip {
		t.Fatalf("union wildcard = %#v, want list with declared process", wildcard)
	}
	if len(wildcard.Namespaces) != 2 || wildcard.Namespaces[0] != 1 || wildcard.Namespaces[1] != 2 {
		t.Fatalf("union namespaces = %v, want [1 2]", wildcard.Namespaces)
	}
}

func TestAttributeWildcardBuilderIntersectsGroupWithDeclaredProcess(t *testing.T) {
	t.Parallel()

	c := newAttributeWildcardCompiler(t)
	declared := mustAppendWildcard(t, c, wildcardComponent{Mode: wildcardAny, Process: ProcessLax})
	group := mustAppendWildcard(t, c, wildcardComponent{Mode: wildcardList, Namespaces: []namespaceID{1}, Process: ProcessStrict})
	builder := newAttributeWildcardBuilder(NoWildcard, derivationKindNone)
	if err := builder.addAnyAttribute(c, declared); err != nil {
		t.Fatalf("addAnyAttribute() error = %v", err)
	}
	if err := builder.addGroup(c, group); err != nil {
		t.Fatalf("addGroup() error = %v", err)
	}

	wildcard, ok := wildcardByID(c.rt.Wildcards, builder.wildcard)
	if !ok {
		t.Fatalf("declared wildcard %d was not stored", builder.wildcard)
	}
	if wildcard.Mode != wildcardList || wildcard.Process != ProcessLax {
		t.Fatalf("intersection wildcard = %#v, want list with declared process", wildcard)
	}
}

func newAttributeWildcardCompiler(t *testing.T) *compiler {
	t.Helper()
	limits, err := NormalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := newCompiler(limits)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func mustAppendWildcard(t *testing.T, c *compiler, w wildcardComponent) WildcardID {
	t.Helper()
	id, err := c.appendWildcard(w)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
