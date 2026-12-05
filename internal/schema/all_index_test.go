package schema

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func largeAllModel(first ElementID) compiledModel {
	terms := make([]compiledAllTerm, compiledDFARowIndexMinEdges)
	for i := range terms {
		terms[i].Particle = contentParticle{Kind: particleElement, Element: first + ElementID(i)}
	}
	return compiledModel{Kind: compiledModelAll, All: terms}
}

func allTermNames(models ...compiledModel) map[ElementID]QName {
	names := make(map[ElementID]QName)
	for _, model := range models {
		for _, term := range model.All {
			names[term.Particle.Element] = QName{local: localNameID(term.Particle.Element)}
		}
	}
	return names
}

func TestAllContentIndexBoundsSubstitutionWork(t *testing.T) {
	t.Parallel()
	const head = ElementID(1)
	// substituted's head expands to extra names; plain has none.
	substituted := largeAllModel(1)
	plain := largeAllModel(31)
	source := dfaRowIndexFixture{
		elementNames: allTermNames(substituted, plain),
		substitutionByName: map[ElementID]map[QName]ElementID{
			head: {{local: 20}: 2, {local: 21}: 3},
		},
	}
	exhausted := errors.New("content work exhausted")
	index := func(model compiledModel) (compiledModelRead, error) {
		read := testProjectedModel(model)
		remaining := 1 + compiledDFARowIndexMinEdges
		err := newBuildNumberedDFARowIndexAnalysis(source.build(), func(steps int) error {
			remaining -= steps
			if remaining < 0 {
				return exhausted
			}
			return nil
		}, testDependencyWork()).indexModel(&read, nil)
		return read, err
	}
	if read, err := index(plain); err != nil || read.allNames == nil {
		t.Fatalf("plain index = %v, installed %v; want it to fit the budget", err, read.allNames != nil)
	}
	read, err := index(substituted)
	if !errors.Is(err, exhausted) {
		t.Fatalf("indexModel() = %v, want work exhaustion", err)
	}
	if read.allNames != nil {
		t.Fatal("failed index construction installed lookup data on the published model")
	}
}

func TestAllContentIndexMapsEachTermOfAnIndexableModel(t *testing.T) {
	t.Parallel()
	small := compiledModel{Kind: compiledModelAll, All: largeAllModel(61).All[:compiledDFARowIndexMinEdges-1]}
	for _, tt := range []struct {
		name    string
		model   compiledModel
		indexed bool
	}{
		{name: "large", model: largeAllModel(1), indexed: true},
		{name: "below the index threshold", model: small},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			names := allTermNames(tt.model)
			read := testProjectedModel(tt.model)
			if err := newBuildNumberedDFARowIndexAnalysis((dfaRowIndexFixture{elementNames: names}).build(), unlimitedContentModelWork, testDependencyWork()).indexModel(&read, nil); err != nil {
				t.Fatalf("indexModel() error = %v", err)
			}
			if !tt.indexed {
				if read.allNames != nil {
					t.Fatal("model carries an all-group index it cannot own")
				}
				return
			}
			if len(read.allNames) != len(tt.model.All) {
				t.Fatalf("index has %d names, want %d", len(read.allNames), len(tt.model.All))
			}
			for pos, term := range tt.model.All {
				if read.allNames[names[term.Particle.Element]] != uint32(pos) {
					t.Fatalf("index does not map term %d to its position", pos)
				}
			}
		})
	}
}

func TestAllContentIndexRejectsTwoTermsAcceptingOneName(t *testing.T) {
	t.Parallel()
	model := largeAllModel(41)
	model.All[1].Particle.Element = model.All[0].Particle.Element
	read := testProjectedModel(model)
	err := newBuildNumberedDFARowIndexAnalysis((dfaRowIndexFixture{elementNames: allTermNames(model)}).build(), unlimitedContentModelWork, testDependencyWork()).indexModel(&read, nil)
	expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}
