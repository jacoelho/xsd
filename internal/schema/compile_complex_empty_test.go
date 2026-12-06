package schema

import (
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestCanonicalComplexContentModelReportsEmptyContentWithAModelAsAnInternalInvariant(t *testing.T) {
	t.Parallel()

	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := newCompiler(limits)
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.addModel(contentModelNode{Kind: modelEmpty}, &schemaNode{}, noComplexType)
	if err != nil {
		t.Fatal(err)
	}
	before := len(c.rt.Models)

	_, err = c.canonicalComplexContentModel(id, contentEmpty, complexTypeOwner{node: &schemaNode{}, id: noComplexType})
	expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	if len(c.rt.Models) != before {
		t.Fatalf("rejected content changed model count from %d to %d", before, len(c.rt.Models))
	}
}

func TestCanonicalComplexContentModelAllocatesEmptyRowForNoModel(t *testing.T) {
	t.Parallel()

	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := newCompiler(limits)
	if err != nil {
		t.Fatal(err)
	}
	before := len(c.rt.Models)
	owner := &schemaNode{}
	got, err := c.canonicalComplexContentModel(noContentModel, contentEmpty, complexTypeOwner{node: owner, id: noComplexType})
	if err != nil {
		t.Fatal(err)
	}
	if got == noContentModel {
		t.Fatal("canonical empty model kept absent model ID")
	}
	if len(c.rt.Models) != before+1 {
		t.Fatalf("canonical empty model count = %d, want %d", len(c.rt.Models), before+1)
	}
	model := c.rt.Models[got]
	if err := validateContentModelKindShape(model); err != nil {
		t.Fatalf("canonical empty model shape invalid: %v", err)
	}
	if model.Kind != modelEmpty {
		t.Fatalf("canonical empty model = %#v, want inactive ModelEmpty", model)
	}
	if c.modelSources[got] != owner {
		t.Fatalf("canonical empty model source = %p, want owner %p", c.modelSources[got], owner)
	}
}

func TestAddModelRejectsModelWithoutSource(t *testing.T) {
	t.Parallel()

	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := newCompiler(limits)
	if err != nil {
		t.Fatal(err)
	}
	before := len(c.rt.Models)
	if _, err := c.addModel(contentModelNode{Kind: modelEmpty}, nil, noComplexType); err == nil {
		t.Fatal("addModel admitted a model without a source")
	}
	if len(c.rt.Models) != before {
		t.Fatalf("rejected model changed model count from %d to %d", before, len(c.rt.Models))
	}
}
