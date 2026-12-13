package schema

import (
	"errors"
	"slices"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestCompileRootContentModelChargesItsRecordRowsEdgesAndTerms(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		kind modelKind
		want int
	}{
		{name: "sequence of eight elements", kind: modelSequence, want: 2 + 9 + 8},
		{name: "choice of eight elements", kind: modelChoice, want: 2 + 2 + 8},
		{name: "all group of eight elements", kind: modelAll, want: 2 + 8},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			rt := compiledModelRuntimeFixture(t, test.kind)
			compiles := func(limit int) bool {
				work := newWorkBudget(contentModelWorkBudget, 1_000_000)
				retained := newWorkBudget(dependencyWorkBudget, limit)
				analysis := newContentModelAnalysis(rt.build(), work.spend)
				cc := newContentModelCompiler(rt.build(), 32, &work, &retained, analysis)
				_, err := cc.compileReachedModel(0, namedComplexTypeLabel(QName{}))
				if err == nil {
					return true
				}
				if diagnostic, ok := errors.AsType[*xsderrors.Error](err); !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit {
					t.Fatalf("compileReachedModel() error = %v, want schema.limit", err)
				}
				return false
			}
			if !compiles(test.want) || compiles(test.want-1) {
				t.Fatalf("least MaxSchemaDependencySteps that compiles the model is not %d", test.want)
			}
		})
	}
}

func TestCompileRootContentModelChargesOnlyAutomatonTablesWhenDirectCompilationDoesNotApply(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	for _, test := range []struct {
		name         string
		root, nested modelKind
	}{
		{name: "sequence of six elements and a choice of two", root: modelSequence, nested: modelChoice},
		{name: "choice of six elements and a sequence of two", root: modelChoice, nested: modelSequence},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			rt := compiledModelRuntimeFixture(t, test.root)
			elements := rt.models[0].Particles
			rt.models[0] = contentModelNode{Kind: test.root, Occurs: one, Particles: append(elements[:6:6], modelParticle(1, one))}
			rt.models[1] = contentModelNode{Kind: test.nested, Occurs: one, Particles: elements[6:]}
			compile := func(limit int) (compiledModel, error) {
				work := newWorkBudget(contentModelWorkBudget, 1_000_000)
				retained := newWorkBudget(dependencyWorkBudget, limit)
				analysis := newContentModelAnalysis(rt.build(), work.spend)
				cc := newContentModelCompiler(rt.build(), 32, &work, &retained, analysis)
				return cc.compileReachedModel(0, namedComplexTypeLabel(QName{}))
			}
			compiled, err := compile(1_000_000)
			if err != nil {
				t.Fatalf("compileReachedModel() error = %v", err)
			}
			want := 2 + len(compiled.Rows)
			for _, row := range compiled.Rows {
				want += len(row.Edges)
			}
			if _, err = compile(want); err != nil {
				t.Fatalf("compileReachedModel() at its table's %d records error = %v", want, err)
			}
			_, err = compile(want - 1)
			expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
		})
	}
}

func TestCompileDirectModelDeclinesWithinThreeStepsPerParticleAndNoRetainedSteps(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	optional := occurrence{Min: 0, Max: 1}
	rt := compiledModelRuntimeFixture(t, modelSequence)
	elements := rt.models[0].Particles
	particles := make([]contentParticle, 0, 7)
	for _, element := range elements[:6] {
		particles = append(particles, elementParticle(element.Element, optional))
	}
	particles = append(particles, modelParticle(1, one))
	rt.models[0] = contentModelNode{Kind: modelSequence, Occurs: one, Particles: particles}
	rt.models[1] = contentModelNode{Kind: modelChoice, Occurs: one, Particles: elements[6:]}
	build := rt.build()
	work := newWorkBudget(contentModelWorkBudget, 3*len(particles))
	retained := newWorkBudget(dependencyWorkBudget, 0)
	analysisWork := newWorkBudget(contentModelWorkBudget, 1_000_000)
	analysis := newContentModelAnalysis(build, analysisWork.spend)
	cc := newContentModelCompiler(build, 32, &work, &retained, analysis)
	_, ok, err := cc.compileDirectModel(build.Models[0])
	if err != nil || ok {
		t.Fatalf("compileDirectModel() = (ok %v, error %v), want a decline within %d steps", ok, err, 3*len(particles))
	}
}

func TestDirectBuildRejectsWhatItsAdmissionDidNotCount(t *testing.T) {
	t.Parallel()

	rt := compiledModelRuntimeFixture(t, modelSequence)
	model := rt.build().Models[0]
	for _, test := range []struct {
		name         string
		walkSteps    int
		admittedRows int
	}{
		{name: "walk longer than admission", walkSteps: 0, admittedRows: 9},
		{name: "more rows than admission", walkSteps: 1_000_000, admittedRows: 8},
	} {
		for _, kind := range []struct {
			name string
			kind modelKind
		}{{"sequence", modelSequence}, {"choice", modelChoice}} {
			build := rt.build()
			work := newWorkBudget(contentModelWorkBudget, 1_000_000)
			retained := newWorkBudget(dependencyWorkBudget, 1_000_000)
			analysis := newContentModelAnalysis(build, work.spend)
			cc := newContentModelCompiler(build, 32, &work, &retained, analysis)
			walk := cc
			walkBudget := newWorkBudget(contentModelWorkBudget, test.walkSteps)
			walk.work = &walkBudget
			model.Kind = kind.kind
			shape := directModelShape{edges: test.admittedRows - 1, minimum: 1, supported: true}
			_, err := cc.buildDirectTable(model, &walk, shape)
			t.Run(test.name+" in a "+kind.name, func(t *testing.T) {
				t.Parallel()
				expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			})
		}
	}
}

func TestCheckContentModelsUPAChargesSharedModelForEachRoot(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	rt := compiledModelFixture{models: map[contentModelID]contentModelNode{
		0: {Kind: modelChoice, Occurs: one, Particles: []contentParticle{modelParticle(2, one)}},
		1: {Kind: modelChoice, Occurs: one, Particles: []contentParticle{modelParticle(2, one)}},
		2: {Kind: modelChoice, Occurs: one, Particles: []contentParticle{modelParticle(3, one)}},
		3: {Kind: modelEmpty},
	}}
	// Root traversal charges are 6+6+4+2: each of roots 0 and 1 visits
	// model 2 and then model 3, root 2 visits model 3, and root 3 is empty.
	// All direct choice checks have one particle and therefore no pairwise work.
	for _, tt := range []struct {
		name  string
		limit int
		err   bool
	}{
		{name: "exact", limit: 18},
		{name: "one short", limit: 17, err: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			work := newWorkBudget(contentModelWorkBudget, tt.limit)
			analysis := newContentModelAnalysis(rt.build(), work.spend)
			upa := newContentModelUPACheck(rt.build(), &work, analysis)
			var err error
			for id := range contentModelID(4) {
				if err = upa.checkModel(id, namedComplexTypeLabel(QName{})); err != nil {
					break
				}
			}
			if tt.err {
				expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
				return
			}
			if err != nil {
				t.Fatalf("CheckContentModelsUPA() error = %v", err)
			}
		})
	}
}

func checkUPAWithin(t *testing.T, models map[contentModelID]contentModelNode, roots []contentModelID, limit int) (int, error) {
	t.Helper()
	rt := compiledModelFixture{models: models}
	work := newWorkBudget(contentModelWorkBudget, limit)
	analysis := newContentModelAnalysis(rt.build(), work.spend)
	upa := newContentModelUPACheck(rt.build(), &work, analysis)
	for _, id := range roots {
		if err := upa.checkModel(id, namedComplexTypeLabel(QName{})); err != nil {
			return work.limit - work.remaining, err
		}
	}
	return work.limit - work.remaining, nil
}

func expectChargeLimit(t *testing.T, limit int, run func(limit int) (int, error)) {
	t.Helper()
	if _, err := run(limit); err != nil {
		t.Fatalf("check at limit %d error = %v, want none", limit, err)
	}
	_, err := run(limit - 1)
	expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
}

func TestCheckContentModelsUPAChargesNothingForContinuationsOfTheLastSequenceMember(t *testing.T) {
	t.Parallel()

	const roots, width = 6, 40
	one := occurrence{Min: 1, Max: 1}
	twice := occurrence{Min: 1, Max: 2}
	sequencesEndingIn := func(memberOccurs occurrence) map[contentModelID]contentModelNode {
		group := make([]contentParticle, width)
		for i := range group {
			group[i] = elementParticle(ElementID(i), memberOccurs)
		}
		models := map[contentModelID]contentModelNode{0: {Kind: modelChoice, Occurs: one, Particles: group}}
		for r := 1; r <= roots; r++ {
			models[contentModelID(r)] = contentModelNode{Kind: modelSequence, Occurs: one, Particles: []contentParticle{
				elementParticle(ElementID(width+r), one),
				modelParticle(0, one),
			}}
		}
		return models
	}
	ids := make([]contentModelID, 0, roots)
	for r := 1; r <= roots; r++ {
		ids = append(ids, contentModelID(r))
	}
	withoutContinuations, err := checkUPAWithin(t, sequencesEndingIn(one), ids, 1_000_000)
	if err != nil {
		t.Fatalf("checkModel() error = %v", err)
	}
	expectChargeLimit(t, withoutContinuations, func(limit int) (int, error) {
		return checkUPAWithin(t, sequencesEndingIn(twice), ids, limit)
	})
}

func TestCheckContentModelsUPAChargesNothingAfterASplitIsDecided(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	optional := occurrence{Min: 0, Max: 1}
	twice := occurrence{Min: 1, Max: 2}
	splitRootWith := func(members int) map[contentModelID]contentModelNode {
		particles := []contentParticle{modelParticle(1, twice)}
		for i := range members {
			particles = append(particles, elementParticle(ElementID(10+i), optional))
		}
		return map[contentModelID]contentModelNode{
			0: {Kind: modelSequence, Occurs: one, Particles: particles},
			1: {Kind: modelChoice, Occurs: one, Particles: []contentParticle{elementParticle(0, one), elementParticle(1, optional)}},
		}
	}
	oneMember, err := checkUPAWithin(t, splitRootWith(1), []contentModelID{0}, 1_000_000)
	if err != nil {
		t.Fatalf("checkModel() error = %v", err)
	}
	expectChargeLimit(t, oneMember, func(limit int) (int, error) {
		return checkUPAWithin(t, splitRootWith(30), []contentModelID{0}, limit)
	})
}

func TestDFAFollowStateLookupChargesCacheHits(t *testing.T) {
	t.Parallel()

	newBuilder := func(limit int) *dfaBuilder {
		work := newWorkBudget(contentModelWorkBudget, limit)
		b := &dfaBuilder{
			c:         &contentModelCompiler{work: &work, retained: testDependencyWork()},
			follow:    followTableOf(map[int][]int{0: {0}}),
			states:    newDFAStates(),
			positions: []contentParticle{elementParticle(1, occurrence{Min: 1, Max: 1})},
			limit:     1,
		}
		return b
	}

	// Normalization charges one follow-map entry plus one entry admission (3).
	// Each row edge charges itself plus one follow lookup (3), so one lookup
	// costs 6 and a repeated lookup costs 9; the second case must fail at 8.
	t.Run("first lookup charges normalized admission once", func(t *testing.T) {
		t.Parallel()
		b := newBuilder(6)
		if err := b.normalizeFollows(); err != nil {
			t.Fatalf("normalizeFollows() error = %v", err)
		}
		if err := b.row([]dfaStateEntry{{Pos: 0}}); err != nil {
			t.Fatalf("row() error = %v", err)
		}
	})

	t.Run("repeated lookup charges the hit", func(t *testing.T) {
		t.Parallel()
		b := newBuilder(8)
		if err := b.normalizeFollows(); err != nil {
			t.Fatalf("normalizeFollows() error = %v", err)
		}
		if err := b.row([]dfaStateEntry{{Pos: 0}}); err != nil {
			t.Fatalf("first row() error = %v", err)
		}
		err := b.row([]dfaStateEntry{{Pos: 0}})
		expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	})
}

func TestDirectTablesAllocateIndependentlyOfWidth(t *testing.T) {
	for _, kind := range []modelKind{modelSequence, modelChoice} {
		build := compiledModelRuntimeFixture(t, kind).build()
		model := build.Models[0]
		if kind == modelSequence {
			model.Particles = slices.Repeat(model.Particles, 128)
		}
		work := newWorkBudget(contentModelWorkBudget, 1_000_000)
		retained := newWorkBudget(dependencyWorkBudget, 1_000_000)
		cc := newContentModelCompiler(build, 2048, &work, &retained, newContentModelAnalysis(build, work.spend))
		allocs := testing.AllocsPerRun(3, func() {
			if _, ok, err := cc.compileDirectModel(model); err != nil || !ok {
				t.Fatalf("direct compilation of %d particles failed (supported %t, error %v)", len(model.Particles), ok, err)
			}
		})
		t.Logf("direct table of %d particles took %.0f allocations", len(model.Particles), allocs)
		if allocs > 5 {
			t.Errorf("direct table of %d particles took %.0f allocations, want at most 5", len(model.Particles), allocs)
		}
	}
}

func TestLeadingWildcardRequiresNoNameStorage(t *testing.T) {
	particles := make([]contentParticle, 40_000)
	for i := range particles {
		particles[i] = wildcardParticle(WildcardID(i), occurrence{Min: 1, Max: 1})
	}
	work := newWorkBudget(contentModelWorkBudget, 1_000_000)
	allocs := testing.AllocsPerRun(5, func() {
		c := contentModelCompiler{work: &work}
		check, err := particlesNeedUPACheck(&c, particles, func(p contentParticle) contentParticle { return p })
		if err != nil || !check {
			t.Fatalf("leading wildcard requires pairwise analysis, got %t, %v", check, err)
		}
	})
	if allocs != 0 {
		t.Fatalf("leading wildcard took %.0f allocations, want none", allocs)
	}
}

func TestOptionalParticleNeedsNoExitStorage(t *testing.T) {
	work := newWorkBudget(contentModelWorkBudget, 10000)
	b := dfaBuilder{c: &contentModelCompiler{work: &work}, follow: newFollowTable()}
	child := b.leaf(elementParticle(1, occurrence{Max: 1}), 1)
	allocs := testing.AllocsPerRun(10, func() {
		node, err := b.repeat(child, occurrence{Max: 1})
		if err != nil || !node.Nullable {
			t.Fatalf("optional particle nullable=%t, err=%v", node.Nullable, err)
		}
	})
	if allocs != 0 {
		t.Fatalf("optional particle took %.0f allocations, want none", allocs)
	}
}
