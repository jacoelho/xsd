package schema

import (
	"slices"
	"testing"
)

func TestContentModelAnalysisBoundsAndMemoizesFacts(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	rt := particleFixture{
		models: []contentModelNode{
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{modelParticle(1, one)}},
			{Kind: modelEmpty},
		},
		elements: []QName{{local: 1}},
	}
	spent := 0
	work := func(steps int) error {
		spent += steps
		return nil
	}
	analysis := newContentModelAnalysis(rt.build(), work)
	if emptiable, err := analysis.ModelEmptiable(0); err != nil || !emptiable {
		t.Fatalf("ModelEmptiable() = %v, %v; want true, nil", emptiable, err)
	}
	afterEmpty := spent
	if _, err := analysis.ModelEmptiable(0); err != nil {
		t.Fatal(err)
	}
	if spent != afterEmpty {
		t.Fatalf("memoized emptiability spent %d additional steps", spent-afterEmpty)
	}
	if _, err := analysis.ModelCountRange(0); err != nil {
		t.Fatal(err)
	}
	afterRange := spent
	if _, err := analysis.ModelCountRange(0); err != nil {
		t.Fatal(err)
	}
	if spent != afterRange {
		t.Fatalf("memoized count range spent %d additional steps", spent-afterRange)
	}

	cyclic := particleFixture{models: []contentModelNode{{
		Kind:      modelSequence,
		Occurs:    one,
		Particles: []contentParticle{modelParticle(0, one)},
	}}}
	cycleAnalysis := unlimitedContentModelAnalysis(cyclic.build())
	if _, err := cycleAnalysis.ModelEmptiable(0); err == nil {
		t.Fatal("ModelEmptiable() accepted a model cycle")
	}
	if _, err := cycleAnalysis.ModelCountRange(0); err == nil {
		t.Fatal("ModelCountRange() accepted a model cycle")
	}
	if _, err := analysis.ModelEmptiable(99); err == nil {
		t.Fatal("ModelEmptiable() accepted a missing model")
	}
}

func TestParticleModelEmptiability(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	optional := occurrence{Min: 0, Max: 1}
	rt := particleFixture{
		models: []contentModelNode{
			{Kind: modelEmpty},
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(0, one)}},
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{modelParticle(0, one)}},
			{Kind: modelChoice, Occurs: one, Particles: []contentParticle{elementParticle(0, one), elementParticle(1, optional)}},
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(0, optional), elementParticle(1, one)}},
			{Kind: modelChoice, Occurs: one, Particles: []contentParticle{elementParticle(0, one)}},
		},
	}
	tests := []struct {
		name    string
		model   contentModelID
		want    bool
		wantErr bool
	}{
		{name: "absent", model: noContentModel, want: true},
		{name: "empty", model: 0, want: true},
		{name: "required element sequence", model: 1, want: false},
		{name: "nested empty sequence", model: 2, want: true},
		{name: "choice with empty branch", model: 3, want: true},
		{name: "sequence with required tail", model: 4, want: false},
		{name: "choice without empty branch", model: 5, want: false},
		{name: "invalid", model: 99, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := unlimitedContentModelAnalysis(rt.build()).ModelEmptiable(tt.model)
			if tt.wantErr {
				if err == nil {
					t.Fatal("ModelEmptiable() succeeded, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("ModelEmptiable() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("ModelEmptiable() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParticleCountRange(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	optional := occurrence{Min: 0, Max: 1}
	repeat := occurrence{Min: 2, Max: 3}
	rt := particleFixture{
		models: []contentModelNode{
			{
				Kind:   modelSequence,
				Occurs: one,
				Particles: []contentParticle{
					elementParticle(0, repeat),
					elementParticle(1, optional),
				},
			},
			{
				Kind:      modelChoice,
				Occurs:    occurrence{Min: 2, Max: 2},
				Particles: []contentParticle{elementParticle(0, one), elementParticle(1, repeat)},
			},
			{Kind: modelChoice, Occurs: one},
			{
				Kind:      modelChoice,
				Occurs:    one,
				Particles: []contentParticle{elementParticle(0, repeat), modelParticle(2, one)},
			},
			{
				Kind:      modelSequence,
				Occurs:    one,
				Particles: []contentParticle{elementParticle(0, one), modelParticle(2, one)},
			},
			{
				Kind:      modelSequence,
				Occurs:    one,
				Particles: []contentParticle{elementParticle(0, one), modelParticle(2, optional)},
			},
		},
	}
	tests := []struct {
		name  string
		model contentModelID
		want  countRange
	}{
		{name: "sequence sums particles", model: 0, want: countRange{counts: occurrenceRange{Min: 2, Max: 4}}},
		{name: "choice unions then multiplies", model: 1, want: countRange{counts: occurrenceRange{Min: 2, Max: 6}}},
		{name: "absent", model: noContentModel, want: countRange{}},
		{name: "required empty choice matches nothing", model: 2, want: countRange{nothing: true}},
		{name: "choice ignores a member matching nothing", model: 3, want: countRange{counts: declaredRange(repeat)}},
		{name: "sequence holding a term matching nothing matches nothing", model: 4, want: countRange{nothing: true}},
		{name: "optional term matching nothing counts zero", model: 5, want: countRange{counts: declaredRange(one)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := unlimitedContentModelAnalysis(rt.build()).ModelCountRange(tt.model)
			if err != nil {
				t.Fatalf("ModelCountRange() error = %v", err)
			}
			if got.nothing != tt.want.nothing || !tt.want.nothing && got.counts != tt.want.counts {
				t.Fatalf("ModelCountRange() = %+v, want %+v", got, tt.want)
			}
		})
	}
	got, err := unlimitedContentModelAnalysis(rt.build()).ParticleCountRange(modelParticle(0, occurrence{Min: 2, Max: 2}))
	if err != nil {
		t.Fatalf("ParticleCountRange() error = %v", err)
	}
	if want := (countRange{counts: occurrenceRange{Min: 4, Max: 8}}); got != want {
		t.Fatalf("ParticleCountRange() = %+v, want %+v", got, want)
	}
}

func TestOccurrenceRangeSubset(t *testing.T) {
	t.Parallel()

	if !(occurrenceRange{Min: 2, Max: 3}).subsetOf(occurrenceRange{Min: 1, Max: 5}) {
		t.Fatal("narrow finite range should be subset")
	}
	if (occurrenceRange{Min: 0, Max: 3}).subsetOf(occurrenceRange{Min: 1, Max: 5}) {
		t.Fatal("lower minimum should not be subset")
	}
	if (occurrenceRange{Min: 2, Unbounded: true}).subsetOf(occurrenceRange{Min: 1, Max: 5}) {
		t.Fatal("unbounded derived range should not be subset of finite base")
	}
}

func TestParticlesOverlap(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	optional := occurrence{Min: 0, Max: 1}
	nameA := QName{namespace: emptyNamespaceID, local: 1}
	nameB := QName{namespace: emptyNamespaceID, local: 2}
	nameC := QName{namespace: emptyNamespaceID, local: 3}
	rt := particleFixture{
		models: []contentModelNode{
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(1, optional), elementParticle(2, one)}},
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(1, one), elementParticle(2, one)}},
		},
		elements: []QName{nameA, nameB, nameC},
		wildcards: []wildcardComponent{
			{Mode: wildcardList, Namespaces: []namespaceID{emptyNamespaceID}, Process: ProcessStrict},
			{Mode: wildcardList, Namespaces: []namespaceID{1}, Process: ProcessStrict},
			{Mode: wildcardAny, Process: ProcessStrict},
		},
		substitutions: map[ElementID][]ElementID{
			0: {2},
		},
		substitutionLookup: map[ElementID]map[QName]ElementID{
			0: {nameC: 2},
		},
	}
	tests := []struct {
		name     string
		a        contentParticle
		b        contentParticle
		want     particleOverlap
		overlaps bool
		wantErr  bool
	}{
		{
			name:     "same element",
			a:        elementParticle(0, one),
			b:        elementParticle(0, one),
			want:     particleOverlap{left: elementParticle(0, one), right: elementParticle(0, one), name: nameA},
			overlaps: true,
		},
		{
			name:     "substitution member",
			a:        elementParticle(0, one),
			b:        elementParticle(2, one),
			want:     particleOverlap{left: elementParticle(0, one), right: elementParticle(2, one), name: nameC},
			overlaps: true,
		},
		{
			name:     "element wildcard",
			a:        elementParticle(0, one),
			b:        wildcardParticle(0, one),
			want:     particleOverlap{left: elementParticle(0, one), right: wildcardParticle(0, one), name: nameA},
			overlaps: true,
		},
		{
			name:     "wildcard element",
			a:        wildcardParticle(0, one),
			b:        elementParticle(0, one),
			want:     particleOverlap{left: wildcardParticle(0, one), right: elementParticle(0, one), name: nameA},
			overlaps: true,
		},
		{
			name: "disjoint wildcards",
			a:    wildcardParticle(0, one),
			b:    wildcardParticle(1, one),
		},
		{
			name:     "overlapping wildcards",
			a:        wildcardParticle(1, one),
			b:        wildcardParticle(2, one),
			want:     particleOverlap{left: wildcardParticle(1, one), right: wildcardParticle(2, one)},
			overlaps: true,
		},
		{
			name:     "sequence start skips optional",
			a:        modelParticle(0, one),
			b:        elementParticle(2, one),
			want:     particleOverlap{left: elementParticle(2, one), right: elementParticle(2, one), name: nameC},
			overlaps: true,
		},
		{
			name:     "model on the right keeps the compared order",
			a:        elementParticle(0, one),
			b:        modelParticle(0, one),
			want:     particleOverlap{left: elementParticle(0, one), right: elementParticle(2, one), name: nameC},
			overlaps: true,
		},
		{
			name: "sequence start stops at required",
			a:    modelParticle(1, one),
			b:    elementParticle(2, one),
		},
		{
			name:    "invalid model",
			a:       modelParticle(99, one),
			b:       elementParticle(0, one),
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, overlaps, err := unlimitedContentModelAnalysis(rt.build()).Overlap(tt.a, tt.b)
			if tt.wantErr {
				if err == nil {
					t.Fatal("Overlap() succeeded, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Overlap() error = %v", err)
			}
			if overlaps != tt.overlaps || (overlaps && got != tt.want) {
				t.Fatalf("Overlap() = (%+v, %v), want (%+v, %v)", got, overlaps, tt.want, tt.overlaps)
			}
		})
	}
}

type particleFixture struct {
	substitutionLookup map[ElementID]map[QName]ElementID
	substitutions      map[ElementID][]ElementID
	models             []contentModelNode
	elements           []QName
	wildcards          []wildcardComponent
}

func fixtureElements(names []QName, restrictions []particleRestrictionElement) []elementDecl {
	out := make([]elementDecl, max(len(names), len(restrictions)))
	for i, name := range names {
		out[i].Name = name
	}
	for i, r := range restrictions {
		out[i].Type = r.Type
		out[i].Scope = r.Scope
		out[i].Nillable = r.Nillable
		out[i].Block = r.Block
		out[i].Identity = slices.Clone(r.Identities.values)
		out[i].ValueConstraint = r.Fixed
	}
	return out
}

func (f particleFixture) build() *schemaBuild {
	b := &schemaBuild{Models: cloneContentModels(f.models), Elements: fixtureElements(f.elements, nil), Wildcards: slices.Clone(f.wildcards), typeWork: testDependencyWork()}
	b.Substitutions = fixtureSubstitutions(b.Elements, f.substitutions, f.substitutionLookup)
	return b
}

func TestOccurrenceProductAtUint32Boundary(t *testing.T) {
	t.Parallel()

	const maxUint32 = ^uint32(0)
	for _, test := range []struct {
		name   string
		a, b   occurrence
		want   occurrence
		wantOK bool
	}{
		{"max times one", occurrence{Min: maxUint32, Max: maxUint32}, occurrence{Min: 1, Max: 1}, occurrence{Min: maxUint32, Max: maxUint32}, true},
		{"min product overflows", occurrence{Min: 1 << 16, Max: 1 << 16}, occurrence{Min: 1 << 16, Max: 1 << 16}, occurrence{}, false},
		{"largest min product", occurrence{Min: 65535, Unbounded: true}, occurrence{Min: 65537, Unbounded: true}, occurrence{Min: maxUint32, Unbounded: true}, true},
		{"max product overflows", occurrence{Min: 0, Max: 1 << 16}, occurrence{Min: 0, Max: 1 << 16}, occurrence{}, false},
		{"largest max product", occurrence{Min: 0, Max: 65535}, occurrence{Min: 1, Max: 65537}, occurrence{Min: 0, Max: maxUint32}, true},
		{"unbounded ignores max", occurrence{Min: 0, Unbounded: true}, occurrence{Min: 0, Max: maxUint32}, occurrence{Min: 0, Unbounded: true}, true},
		{"absent factor", occurrence{}, occurrence{Min: 0, Unbounded: true}, occurrence{}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, ok := occurrenceProduct(test.a, test.b)
			if ok != test.wantOK || ok && got != test.want {
				t.Fatalf("occurrenceProduct(%+v, %+v) = %+v, %v, want %+v, %v", test.a, test.b, got, ok, test.want, test.wantOK)
			}
		})
	}
}

func TestOccurrenceRangeAboveTheDeclaredCapIsNotSubsetOfIt(t *testing.T) {
	t.Parallel()

	const maxUint32 = ^uint32(0)
	declaredMax := declaredRange(occurrence{Min: 0, Max: maxUint32})
	for _, test := range []struct {
		name    string
		derived occurrenceRange
		want    bool
	}{
		{"declared cap", declaredMax, true},
		{"sum past the cap", declaredMax.plus(declaredRange(occurrence{Min: 0, Max: 1})), false},
		{"sum of two caps", declaredMax.plus(declaredMax), false},
		{"product past the cap", declaredMax.times(occurrence{Min: 1, Max: 2}), false},
		{"product past uint64", declaredMax.times(occurrence{Max: maxUint32}).times(occurrence{Max: maxUint32}), false},
		{"minimum past the cap", declaredRange(occurrence{Min: maxUint32, Unbounded: true}).times(occurrence{Min: 2, Max: 2}), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := test.derived.subsetOf(declaredMax); got != test.want {
				t.Fatalf("%+v.subsetOf(%+v) = %v, want %v", test.derived, declaredMax, got, test.want)
			}
		})
	}
	unbounded := occurrenceRange{Unbounded: true}
	if overflowed := declaredMax.plus(declaredMax); !overflowed.subsetOf(unbounded) {
		t.Fatalf("%+v.subsetOf(%+v) = false, want true", overflowed, unbounded)
	}
	pair := restrictionGroup{
		model:  contentModelNode{Kind: modelSequence, Particles: []contentParticle{elementParticle(0, occurrence{Min: 1, Max: 1}), elementParticle(1, occurrence{Min: 1, Max: 1})}},
		occurs: declaredRange(occurrence{Min: 1, Max: maxUint32}),
	}
	if got := mapAndSumRange(pair); got.subsetOf(declaredMax) {
		t.Fatalf("mapAndSumRange() = %+v, want a range not subset of %+v", got, declaredMax)
	}
}
