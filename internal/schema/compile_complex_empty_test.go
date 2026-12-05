package schema

import "testing"

func TestCanonicalComplexContentModelReusesValidEmptyRow(t *testing.T) {
	t.Parallel()

	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := newCompiler(limits)
	if err != nil {
		t.Fatal(err)
	}
	source := &schemaNode{}
	id, err := c.addModel(contentModelNode{Kind: modelEmpty}, source, noComplexType)
	if err != nil {
		t.Fatal(err)
	}
	before := len(c.rt.Models)

	got, err := c.canonicalComplexContentModel(id, contentEmpty, complexTypeOwner{node: &schemaNode{}, id: noComplexType})
	if err != nil {
		t.Fatal(err)
	}
	if got != id {
		t.Fatalf("canonical empty model ID = %d, want existing %d", got, id)
	}
	if len(c.rt.Models) != before {
		t.Fatalf("canonical empty model count = %d, want %d", len(c.rt.Models), before)
	}
}

func TestCanonicalComplexContentModelAllocatesEmptyRowForNonCanonicalInput(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		model contentModelNode
	}{
		{
			name: "empty model with inactive slices",
			model: contentModelNode{
				Kind:      modelEmpty,
				Particles: []contentParticle{elementParticle(1, occurrence{Min: 1, Max: 1})},
			},
		},
		{
			name: "empty model with occurrence",
			model: contentModelNode{
				Kind:   modelEmpty,
				Occurs: occurrence{Min: 1, Max: 1},
			},
		},
		{
			name: "nonempty sequence",
			model: contentModelNode{
				Kind:      modelSequence,
				Occurs:    occurrence{Min: 1, Max: 1},
				Particles: []contentParticle{{Kind: particleElement, Element: 0, Occurs: occurrence{Min: 1, Max: 1}}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			limits, err := normalizeOptions(Options{})
			if err != nil {
				t.Fatal(err)
			}
			c, err := newCompiler(limits)
			if err != nil {
				t.Fatal(err)
			}
			baseSource := &schemaNode{}

			id, err := c.addModel(tt.model, baseSource, noComplexType)
			if err != nil {
				t.Fatal(err)
			}
			before := len(c.rt.Models)
			got, err := c.canonicalComplexContentModel(id, contentEmpty, complexTypeOwner{node: &schemaNode{}, id: noComplexType})
			if err != nil {
				t.Fatal(err)
			}
			if got == id {
				t.Fatalf("canonical empty model reused non-canonical row %d", id)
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
			if c.modelSources[got] != baseSource {
				t.Fatalf("canonical empty model source = %p, want %p", c.modelSources[got], baseSource)
			}
		})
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

func TestCanonicalComplexContentModelRejectsInvalidModelID(t *testing.T) {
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
	invalid := noContentModel - 1

	if _, err := c.canonicalComplexContentModel(invalid, contentEmpty, complexTypeOwner{node: &schemaNode{}, id: noComplexType}); err == nil {
		t.Fatal("canonical empty model accepted invalid model ID")
	}
	if len(c.rt.Models) != before {
		t.Fatalf("invalid model ID changed model count from %d to %d", before, len(c.rt.Models))
	}
}
