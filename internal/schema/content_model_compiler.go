package schema

import (
	"slices"

	"github.com/jacoelho/xsd/xsderrors"
)

// errContentModelStateLimit reports a content model whose table needs more
// states than the configured limit.
var errContentModelStateLimit = xsderrors.New(xsderrors.CodeSchemaLimit, "content model DFA states exceed "+optionMaxContentModelStates, nil)

// contentModelCompiler charges compilation work to work and each record of a
// compiled table to retained before allocating it: two units per compiled
// model, whose record the compiled table and the published table both hold, and
// one per row, edge and xs:all term. The rows of a direct sequence share one
// run of edges, so each of its edges counts once. A root model's rows and edges
// are its published ones, and the rows and edges that withoutEmptyChoiceEdges
// and directSequence remove stay charged, so the charge
// also bounds the tables publication keeps. A nested model that
// compileContentModels compiles on its own keeps no table but is charged for
// its rows and edges all the same: its Unique Particle Attribution check and
// determinization read them while it compiles, so this over-count is intended.
// typeLabel names the complex type a Unique Particle Attribution violation is
// reported against; one compiler serves the models of a compilation in turn,
// and its caller sets typeLabel for each.
type contentModelCompiler struct {
	rt                    *schemaBuild
	work                  *workBudget
	retained              *workBudget
	analysis              *contentModelAnalysis
	names                 particleNameSet
	typeLabel             complexTypeLabel
	maxContentModelStates int
}

func newContentModelCompiler(
	rt *schemaBuild,
	maxContentModelStates int,
	work *workBudget,
	retained *workBudget,
	analysis *contentModelAnalysis,
) contentModelCompiler {
	return contentModelCompiler{
		rt:                    rt,
		work:                  work,
		retained:              retained,
		analysis:              analysis,
		maxContentModelStates: maxContentModelStates,
	}
}

// compileReachedModel compiles one reached model of the table, root or
// nested, already lowered, to its execution form: an empty, all-group or
// direct table, or a finite automaton it constructs and determinizes,
// charging every traversal, configuration and transition to the compiler's
// budget.
func (c *contentModelCompiler) compileReachedModel(id contentModelID) (compiledModel, error) {
	if err := c.work.spend(1); err != nil {
		return compiledModel{}, err
	}
	if err := c.retained.spend(2); err != nil {
		return compiledModel{}, err
	}
	return c.compileContentModel(id)
}

// contentModelUPACheck validates the direct unique-particle-attribution checks
// that can be proven before compiled DFA construction, one model of a table at
// a time. Verdicts are root-local: each root uses its own seen tag, so a
// root's verdict and the work of its own traversal are never shared across
// roots. The analysis facts it reads, such as emptiability and continuation
// sets, are computed once per model and charged to the root that first reads
// them. Its compiler builds no table, so it holds neither a retained budget
// nor a state limit.
type contentModelUPACheck struct {
	seen     []uint64
	compiler contentModelCompiler
}

func newContentModelUPACheck(
	rt *schemaBuild,
	work *workBudget,
	analysis *contentModelAnalysis,
) *contentModelUPACheck {
	return &contentModelUPACheck{
		compiler: contentModelCompiler{rt: rt, work: work, analysis: analysis},
		seen:     make([]uint64, len(rt.Models)),
	}
}

// checkModel checks the model id, naming typ in a violation.
func (u *contentModelUPACheck) checkModel(id contentModelID, typ complexTypeLabel) error {
	u.compiler.typeLabel = typ
	return u.compiler.checkContentModelUPA(id, u.seen, uint64(id)+1)
}

// checkContentModelUPA checks the Unique Particle Attribution of the model id
// directly, reading nested groups as declared. It leaves to the row checks of
// the table compileContentModel builds a model that reaches a repeated choice
// with a non-unit particle (modelNeedsRuntimeSplitSeen): the rows of a direct
// table (checkSequenceRowsUPA for a sequence,
// checkCompiledRowsUPA for a choice), or the source rows (checkUPA),
// determinized rows (checkCompiledRowsUPA) and the edges that join one
// transition during determinization (checkSharedTermUPA) of an automaton. Those row checks run
// on every other compiled model too. Every check compares positions, not
// terms (I-028 of docs/spec/INTERPRETATIONS.md).
func (c *contentModelCompiler) checkContentModelUPA(id contentModelID, seen []uint64, tag uint64) error {
	if err := c.work.spend(1); err != nil {
		return err
	}
	model, ok := contentModelByID(c.rt.Models, id)
	if !ok {
		return xsderrors.InternalInvariant("UPA check references missing content model", nil)
	}
	needsSplit, err := c.modelNeedsRuntimeSplitSeen(id, occurrence{Min: 1, Max: 1}, seen, tag)
	if err != nil || needsSplit {
		return err
	}
	return c.checkDirectUPA(model)
}

// modelNeedsRuntimeSplitSeen reports whether the table model id, reached
// with the occurrence reached, or a model it reaches that the root tag has not
// visited, is a repeated choice with a non-unit particle.
func (c *contentModelCompiler) modelNeedsRuntimeSplitSeen(id contentModelID, reached occurrence, seen []uint64, tag uint64) (bool, error) {
	model, ok := contentModelByID(c.rt.Models, id)
	if !ok {
		return false, xsderrors.InternalInvariant("UPA runtime-split check references missing content model", nil)
	}
	if choiceNeedsRuntimeSplit(model, reached) {
		return true, nil
	}
	first, err := c.visitRuntimeSplitModel(id, seen, tag)
	if err != nil || !first {
		return false, err
	}
	if choiceNeedsRuntimeSplit(model, model.Occurs) {
		return true, nil
	}
	for _, p := range model.Particles {
		needsSplit, err := c.particleNeedsRuntimeSplit(p, seen, tag)
		if err != nil {
			return false, err
		}
		if needsSplit {
			return true, nil
		}
	}
	return false, nil
}

// visitRuntimeSplitModel marks model id visited for the root tag and reports
// whether this is its first visit.
func (c *contentModelCompiler) visitRuntimeSplitModel(id contentModelID, seen []uint64, tag uint64) (bool, error) {
	if err := c.work.spend(1); err != nil {
		return false, err
	}
	if !validUint32Index(uint32(id), len(seen)) {
		return false, xsderrors.InternalInvariant("UPA runtime-split check references content model outside its visit table", nil)
	}
	if seen[id] == tag {
		return false, nil
	}
	seen[id] = tag
	return true, nil
}

func (c *contentModelCompiler) particleNeedsRuntimeSplit(particle contentParticle, seen []uint64, tag uint64) (bool, error) {
	if err := c.work.spend(1); err != nil {
		return false, err
	}
	if particle.Kind != particleModel {
		return false, nil
	}
	return c.modelNeedsRuntimeSplitSeen(particle.Model, particle.Occurs, seen, tag)
}

// choiceNeedsRuntimeSplit reports whether model, reached with occurs, is a
// repeated choice with a non-unit particle. model is a record of the model
// table, which modelNeedsRuntimeSplitSeen alone looks up: NonUnitParticle
// holds only there.
func choiceNeedsRuntimeSplit(model contentModelNode, occurs occurrence) bool {
	return model.Kind == modelChoice && !occurs.IsExactlyOne() && model.NonUnitParticle
}

func (c *contentModelCompiler) checkDirectUPA(model contentModelNode) error {
	switch model.Kind {
	case modelEmpty:
		return nil
	case modelChoice, modelAll, modelSequence:
		needsCheck, err := particlesNeedUPACheck(c, model.Particles, func(p contentParticle) contentParticle { return p })
		if err != nil || !needsCheck {
			return err
		}
		if model.Kind == modelSequence {
			return c.checkSequenceUPA(model)
		}
		return c.checkPairwiseUPA(model.Particles)
	default:
		return xsderrors.InternalInvariant("content model has unknown kind", nil)
	}
}

// checkSequenceUPA compares the continuations of each member with the members
// after it. The last member has none after it, so its continuations, which
// can be a set shared with every model ending in the same group, are never
// computed or read.
func (c *contentModelCompiler) checkSequenceUPA(model contentModelNode) error {
	for i := range len(model.Particles) - 1 {
		sets, err := c.analysis.ParticleContinuations(model.Particles, i)
		if err != nil {
			return err
		}
		for _, candidates := range sets {
			if err := c.checkCandidatesUPA(model, candidates, i+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *contentModelCompiler) checkCandidatesUPA(model contentModelNode, candidates []contentParticle, start int) error {
	if err := c.work.spend(len(candidates)); err != nil {
		return err
	}
	for _, candidate := range candidates {
		if err := c.checkSequenceContinuationUPA(model, candidate, start); err != nil {
			return err
		}
	}
	return nil
}

func (c *contentModelCompiler) checkSequenceContinuationUPA(model contentModelNode, candidate contentParticle, start int) error {
	for j := start; j < len(model.Particles); j++ {
		if err := c.work.spend(1); err != nil {
			return err
		}
		stop, err := c.checkSequenceContinuation(candidate, model.Particles[j])
		if err != nil {
			return err
		}
		if stop {
			break
		}
	}
	return nil
}

func (c *contentModelCompiler) checkSequenceContinuation(candidate, next contentParticle) (bool, error) {
	particles, overlap, err := c.analysis.Overlap(candidate, next)
	if err != nil {
		return false, err
	}
	if !overlap {
		emptiable, err := c.analysis.ParticleEmptiable(next)
		return !emptiable, err
	}
	return false, c.upaError(particles)
}

func (c *contentModelCompiler) compileContentModel(id contentModelID) (compiledModel, error) {
	model, ok := contentModelByID(c.rt.Models, id)
	if !ok {
		return compiledModel{}, xsderrors.InternalInvariant("content model compiler references missing content model", nil)
	}
	model, err := c.executionModel(model)
	if err != nil {
		return compiledModel{}, err
	}
	if c.laxAnyContent(model) {
		return compiledModel{Kind: compiledModelAny}, nil
	}
	switch model.Kind {
	case modelEmpty:
		return compiledModel{Kind: compiledModelEmpty}, nil
	case modelAll:
		return c.compileAllModel(model)
	case modelSequence, modelChoice:
		if m, ok, err := c.compileDirectModel(c.directRoot(model)); ok || err != nil {
			return m, err
		}
		b := &dfaBuilder{
			c:      c,
			follow: newFollowTable(),
			states: newDFAStates(),
			limit:  c.maxContentModelStates,
		}
		return b.compile(id, model)
	default:
		return compiledModel{}, xsderrors.InternalInvariant("content model has unknown kind", nil)
	}
}

// laxAnyContent reports whether model, an execution model, holds only the
// particle of xs:anyType's content, which compiledModelAny executes without a
// DFA. The decision reads the content, never the owning type: xs:anyType and
// every declaration of the same content share it.
func (c *contentModelCompiler) laxAnyContent(model contentModelNode) bool {
	return model.Kind == modelSequence && len(model.Particles) == 1 &&
		builtinAnyTypeContentParticleShape(c.rt.Wildcards, model.Particles[0])
}

// flattenedSingleParticle returns the one particle of a sequence or choice, its
// occurrence multiplied by the model's, when the product describes the
// model's language (flattenedOccurrence).
func flattenedSingleParticle(model contentModelNode) (contentParticle, bool) {
	if (model.Kind != modelSequence && model.Kind != modelChoice) || len(model.Particles) != 1 {
		return contentParticle{}, false
	}
	particle := model.Particles[0]
	occurs, ok := flattenedOccurrence(model.Occurs, particle.Occurs)
	if !ok {
		return contentParticle{}, false
	}
	particle.Occurs = occurs
	return particle, true
}

func normalizeSingleParticleModel(model contentModelNode) contentModelNode {
	particle, ok := flattenedSingleParticle(model)
	if !ok {
		return model
	}
	model.Kind = modelSequence
	model.Occurs = occurrence{Min: 1, Max: 1}
	model.Particles = []contentParticle{particle}
	return model
}

// executionModel is the root that direct compilation and automaton
// construction compile for a declared model. The declared model keeps its
// groups for Particle Valid (Restriction) clause 2.2, and a shared group is
// never copied into the models that refer to it: execution reads the
// language-preserving splice of same-compositor 1..1 groups through
// executionParticles. A model whose splice is one particle becomes a model of
// that particle as executionParticle reduces it. A model whose splice is
// empty becomes empty content when it matches the empty sequence, and
// otherwise, being a choice without branches, a choice that occurs once (I-052
// of docs/spec/INTERPRETATIONS.md). Any other model is returned as declared,
// and automaton construction walks its nested groups as declared.
func (c *contentModelCompiler) executionModel(model contentModelNode) (contentModelNode, error) {
	if model.Kind != modelSequence && model.Kind != modelChoice {
		return model, nil
	}
	var first contentParticle
	count := 0
	err := c.executionParticles(model, func(p contentParticle) (bool, error) {
		first = p
		count++
		return count < 2, nil
	})
	if err != nil {
		return model, err
	}
	switch {
	case count == 0 && (model.Kind == modelSequence || model.Occurs.Min == 0):
		return contentModelNode{Kind: modelEmpty}, nil
	case count == 0:
		model.Occurs = occurrence{Min: 1, Max: 1}
		return model, nil
	case count != 1:
		return model, nil
	}
	if first, err = c.executionParticle(first); err != nil {
		return model, err
	}
	single := contentModelNode{Kind: model.Kind, Occurs: model.Occurs, Particles: []contentParticle{first}}
	return normalizeSingleParticleModel(single), nil
}

// executionParticles yields the particles of model with every 1..1 child
// group of the same compositor spliced in place, without copying, charging
// one step per particle it visits.
func (c *contentModelCompiler) executionParticles(model contentModelNode, yield func(contentParticle) (bool, error)) error {
	_, err := c.yieldExecutionParticles(model, yield)
	return err
}

func (c *contentModelCompiler) yieldExecutionParticles(model contentModelNode, yield func(contentParticle) (bool, error)) (bool, error) {
	for _, p := range model.Particles {
		next, err := c.yieldExecutionParticle(model.Kind, p, yield)
		if err != nil || !next {
			return false, err
		}
	}
	return true, nil
}

func (c *contentModelCompiler) yieldExecutionParticle(parent modelKind, p contentParticle, yield func(contentParticle) (bool, error)) (bool, error) {
	if err := c.work.spend(1); err != nil {
		return false, err
	}
	child, ok, err := c.executionGroup(parent, p)
	if err != nil {
		return false, err
	}
	if !ok {
		return yield(p)
	}
	termless, err := c.groupTermless(p.Model)
	switch {
	case err != nil:
		return false, err
	case !termless:
		return c.yieldExecutionParticles(child, yield)
	case parent == modelChoice:
		return yield(p)
	}
	return true, nil
}

// groupTermless reports ModelTermless for model id. A model its own
// particles decide is answered here, and the walk that then descends into a
// model with terms charges the particles read. A model of groups is asked of
// the analysis, which decides and charges it once and caches the answer, so
// an earlier walk of the same model, which asked first, leaves nothing to
// spend on it. The groups of a termless model, which no walk visits, are
// charged here.
func (c *contentModelCompiler) groupTermless(id contentModelID) (bool, error) {
	model, ok := contentModelByID(c.rt.Models, id)
	if !ok {
		return false, xsderrors.InternalInvariant("content model compiler references missing content model", nil)
	}
	own, err := ownTerms(model)
	if err != nil || own.decided {
		return own.termless, err
	}
	termless, err := c.analysis.ModelTermless(id)
	if err != nil || !termless {
		return false, err
	}
	return true, c.work.spend(len(model.Particles))
}

// executionGroup returns the group p contributes to a parent of kind parent
// when its particles replace p there.
func (c *contentModelCompiler) executionGroup(parent modelKind, p contentParticle) (contentModelNode, bool, error) {
	if p.Kind != particleModel || !p.Occurs.IsExactlyOne() {
		return contentModelNode{}, false, nil
	}
	child, ok := contentModelByID(c.rt.Models, p.Model)
	if !ok {
		return contentModelNode{}, false, xsderrors.InternalInvariant("execution particle references missing content model", nil)
	}
	return child, child.Kind == parent, nil
}

// executionParticle collapses representable singleton repetitions only in the
// execution projection; semantic models retain structural restriction guards.
func (c *contentModelCompiler) executionParticle(p contentParticle) (contentParticle, error) {
	for p.Kind == particleModel {
		child, flattened, err := c.executionSingleton(p)
		if err != nil || !flattened {
			return p, err
		}
		p = child
	}
	return p, nil
}

func (c *contentModelCompiler) executionSingleton(p contentParticle) (contentParticle, bool, error) {
	if err := c.work.spend(1); err != nil {
		return contentParticle{}, false, err
	}
	if !validID(p.Model, len(c.rt.Models)) {
		return contentParticle{}, false, xsderrors.InternalInvariant("execution particle references missing content model", nil)
	}
	child, ok := flattenedSingleParticle(c.rt.Models[p.Model])
	if !ok {
		return p, false, nil
	}
	occurs, ok := flattenedOccurrence(p.Occurs, child.Occurs)
	if !ok {
		return p, false, nil
	}
	child.Occurs = occurs
	return child, true, nil
}

// directRoot exposes a non-unit group behind a singleton wrapper. The
// execution model has already combined compatible occurrences and checked
// the group reference. Keep the declared model for general construction
// when a branch needs more than one item.
func (c *contentModelCompiler) directRoot(model contentModelNode) contentModelNode {
	if !model.Occurs.IsExactlyOne() || len(model.Particles) != 1 {
		return model
	}
	p := model.Particles[0]
	if p.Kind != particleModel || p.Occurs.IsExactlyOne() {
		return model
	}
	child := c.rt.Models[p.Model]
	if (child.Kind != modelChoice && child.Kind != modelSequence) || len(child.Particles) == 0 {
		return model
	}
	child.Occurs = p.Occurs
	return child
}

// compileDirectModel compiles sequences and choices of elements,
// wildcards and choices without branches. Repeated sequences qualify
// when every position is required exactly once. A repeated choice qualifies if
// every branch consumes at most one item. Then every child is one iteration
// and one row counts them all. An empty alternative can pad any shorter
// sequence to the minimum. A branch consuming multiple items needs the
// general automaton to track possible partitions.
//
// Admission walks the particles without allocating a table. Only a
// supported model pays for rows and edges. The build repeats the walk
// with the same analysis budget and fills the admitted edge array.
func (c *contentModelCompiler) compileDirectModel(model contentModelNode) (compiledModel, bool, error) {
	before := c.work.remaining
	shape, err := c.directShape(model, nil)
	if err != nil || !shape.supported {
		return compiledModel{}, false, err
	}
	budget := newWorkBudget(contentModelWorkBudget, before-c.work.remaining)
	walk := contentModelCompiler{rt: c.rt, work: &budget, analysis: c.analysis}
	compiled, err := c.buildDirectTable(model, &walk, shape)
	return compiled, err == nil, err
}

// A direct choice or sequence has one edge per consuming particle. A
// choice branch that repeats also owns a loop in its destination row.
// In a repeated choice every edge instead loops on the entry row.
type directModelShape struct {
	edges, loops int
	minimum      uint32
	supported    bool
}

func (c *contentModelCompiler) directShape(model contentModelNode, dst []compiledModelEdge) (directModelShape, error) {
	shape := directModelShape{minimum: model.Occurs.Min, supported: true}
	err := c.executionParticles(model, func(p contentParticle) (bool, error) {
		if err := c.work.spend(1); err != nil {
			return false, err
		}
		p, ok, err := c.directParticle(p)
		variable := !p.Occurs.IsExactlyOne() && !p.Occurs.IsAbsent()
		if err != nil || !ok || model.Kind == modelSequence && model.Occurs.Repeats() && variable {
			shape.supported = false
			return false, err
		}
		return shape.add(model, p, dst)
	})
	return shape, err
}

func (s *directModelShape) add(model contentModelNode, p contentParticle, dst []compiledModelEdge) (bool, error) {
	branch := model.Kind == modelChoice
	if branch && p.Occurs.Min == 0 {
		s.minimum = 0
	}
	if p.Occurs.IsAbsent() || branch && p.Kind == particleModel {
		return true, nil
	}
	if branch && p.Occurs.Repeats() {
		s.loops++
		s.supported = !model.Occurs.Repeats()
	}
	if dst != nil {
		if s.edges >= len(dst) {
			return false, newBuildDefect("direct content model exceeds its admitted edge count")
		}
		dst[s.edges].Particle = p
	}
	s.edges++
	return s.supported, nil
}

// directParticle returns particle as direct compilation takes it, and whether
// it takes it: an element, a wildcard or a choice without branches, which is
// absent when it may occur zero times (choiceWithoutBranches).
func (c *contentModelCompiler) directParticle(particle contentParticle) (contentParticle, bool, error) {
	particle, err := c.executionParticle(particle)
	if err != nil {
		return contentParticle{}, false, err
	}
	if particle.Kind != particleModel {
		return particle, particle.Kind == particleElement || particle.Kind == particleWildcard, nil
	}
	empty, optional, err := c.choiceWithoutBranches(particle)
	if optional {
		particle.Occurs = occurrence{}
	} else if empty {
		particle.Occurs = occurrence{Min: 1, Max: 1}
	}
	return particle, empty, err
}

func (s *directModelShape) rows(model contentModelNode) int {
	switch {
	case model.Kind == modelSequence && model.Occurs.Repeats():
		return max(1, s.edges)
	case model.Kind == modelSequence:
		return 1 + s.edges
	case model.Occurs.Repeats():
		return 1
	default:
		return 1 + min(s.edges, s.loops+1)
	}
}

func (c *contentModelCompiler) buildDirectTable(model contentModelNode, walk *contentModelCompiler, shape directModelShape) (compiledModel, error) {
	rows := shape.rows(model)
	if rows > c.maxContentModelStates || rows-1 > maxUint32Index {
		return compiledModel{}, errContentModelStateLimit
	}
	for _, n := range [...]int{rows, shape.edges, shape.loops} {
		if err := c.retained.spend(n); err != nil {
			return compiledModel{}, err
		}
	}
	edges := make([]compiledModelEdge, shape.edges)
	got, err := walk.directShape(model, edges)
	if err != nil || got != shape {
		return compiledModel{}, xsderrors.InternalInvariant("direct content model build diverged from its admission", err)
	}
	if model.Kind == modelSequence {
		return c.directSequence(edges, model.Occurs)
	}
	model.Occurs.Min = shape.minimum
	table := choiceRows(edges, rows, model.Occurs)
	if err := c.checkCompiledRowsUPA(table); err != nil {
		return compiledModel{}, err
	}
	return compiledModel{Kind: compiledModelDFA, Rows: table}, nil
}

func choiceRows(edges []compiledModelEdge, count int, occurs occurrence) []compiledModelRow {
	rows := make([]compiledModelRow, count)
	if occurs.Repeats() {
		rows[0] = groupEntry(occurs)
		rows[0].Edges = edges
		return rows
	}
	rows[0] = compiledModelRow{Edges: edges, Accept: occurs.Min == 0}
	// Each branch that repeats needs its own loop. All other branches
	// finish in the same accepting row, after the loops.
	next := 1
	for i, edge := range edges {
		if !edge.Particle.Occurs.Repeats() {
			edges[i].To = uint32(count - 1) // #nosec G115 -- buildDirectTable checked the last row index.
			rows[count-1].Accept = true
			continue
		}
		edges[i].To = uint32(next)
		row := compiledParticleRow(edge.Particle.Occurs)
		row.Accept = true
		row.Edges = edges[i : i+1 : i+1]
		rows[next] = row
		next++
	}
	return rows
}

func groupEntry(occurs occurrence) compiledModelRow {
	return compiledModelRow{Accept: true, Counter: countGroup, Min: occurs.Min, Max: occurs.Max, Unbounded: occurs.Unbounded}
}

// Every fixed position has one successor. A required choice without
// branches blocks its position and makes the suffix unreachable (I-052).
func repeatedSequence(edges []compiledModelEdge, occurs occurrence) compiledModel {
	rows := make([]compiledModelRow, len(edges))
	rows[0] = groupEntry(occurs)
	for i := range edges {
		if edges[i].Particle.Kind == particleModel {
			rows = rows[:i+1]
			break
		}
		if i+1 < len(edges) {
			edges[i].To = uint32(i + 1)
		}
		rows[i].Edges = edges[i : i+1 : i+1]
	}
	return compiledModel{Kind: compiledModelDFA, Rows: rows}
}

func (c *contentModelCompiler) directSequence(run []compiledModelEdge, occurs occurrence) (compiledModel, error) {
	if occurs.Repeats() && len(run) != 0 {
		return repeatedSequence(run, occurs), nil
	}
	if err := c.work.spend(len(run)); err != nil {
		return compiledModel{}, err
	}
	rows, reachable := sequenceRows(run)
	rows[0].Accept = rows[0].Accept || occurs.Min == 0
	if err := c.checkSequenceRowsUPA(rows, run); err != nil {
		return compiledModel{}, err
	}
	return compiledModel{Kind: compiledModelDFA, Rows: rows[:reachable+1], Run: run[:reachable:reachable]}, nil
}

// Required choices without branches separate windows like required
// elements. They consume nothing, so end the preceding windows just before
// them. Later rows participate in UPA but are unreachable (I-052).
func sequenceRows(run []compiledModelEdge) ([]compiledModelRow, int) {
	rows := make([]compiledModelRow, len(run)+1)
	end, reachable := len(run), len(run)
	accept := true
	for i := len(run); i >= 0; i-- {
		rows[i] = sequenceRow(run, i, end)
		rows[i].Accept = accept
		if i == 0 {
			break
		}
		run[i-1].To = uint32(i) // #nosec G115 -- buildDirectTable admitted len(run)+1 states with uint32 indexes.
		if run[i-1].Particle.Occurs.Min == 0 {
			continue
		}
		end, accept = i, false
		if run[i-1].Particle.Kind == particleModel {
			end--
			reachable = end
		}
	}
	return rows, reachable
}

func sequenceRow(run []compiledModelEdge, start, end int) compiledModelRow {
	var row compiledModelRow
	if start > 0 && run[start-1].Particle.Occurs.Repeats() {
		start--
		row = compiledParticleRow(run[start].Particle.Occurs)
	}
	if start < end {
		row.Edges = run[start:end:end]
	}
	return row
}

// Windows with the same end are nested, widest first. Consecutive widest
// windows share at most one edge, the previous required particle's loop.
// Checking only those widest windows compares each competing pair once.
func (c *contentModelCompiler) checkSequenceRowsUPA(rows []compiledModelRow, run []compiledModelEdge) error {
	if !slices.ContainsFunc(rows, func(row compiledModelRow) bool { return len(row.Edges) > 1 }) {
		return nil
	}
	needsCheck, err := particlesNeedUPACheck(c, run, compiledModelEdge.particle)
	if err != nil || !needsCheck {
		return err
	}
	var compared uint32
	for state, row := range rows {
		if n := len(row.Edges); n > 1 && row.Edges[n-1].To > compared {
			if err := c.checkCompiledRowUPA(uint32(state), row); err != nil {
				return err
			}
			compared = row.Edges[n-1].To
		}
	}
	return nil
}

func compiledParticleRow(occurs occurrence) compiledModelRow {
	if !repeatNeedsCounter(occurs) {
		return compiledModelRow{}
	}
	return compiledModelRow{
		Counter:   countParticle,
		Min:       occurs.Min,
		Max:       occurs.Max,
		Unbounded: occurs.Unbounded,
	}
}

func (c *contentModelCompiler) checkCompiledRowsUPA(rows []compiledModelRow) error {
	for state, row := range rows {
		needsCheck, err := particlesNeedUPACheck(c, row.Edges, compiledModelEdge.particle)
		if err != nil {
			return err
		}
		if !needsCheck {
			continue
		}
		if err := c.checkCompiledRowUPA(uint32(state), row); err != nil {
			return err
		}
	}
	return nil
}

func (c *contentModelCompiler) checkCompiledRowUPA(state uint32, row compiledModelRow) error {
	edges, err := withoutEmptyChoices(c, row.Edges, compiledModelEdge.particle)
	if err != nil {
		return err
	}
	for i, edge := range edges {
		for j := i + 1; j < len(edges); j++ {
			if err := c.checkCompiledEdgePairUPA(state, row, edge, edges[j]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *contentModelCompiler) checkCompiledEdgePairUPA(state uint32, row compiledModelRow, a, b compiledModelEdge) error {
	if err := c.work.spend(1); err != nil {
		return err
	}
	particles, overlap, err := c.analysis.Overlap(a.Particle, b.Particle)
	if err != nil || !overlap {
		return err
	}
	if compiledCountingException(state, row, a, b) {
		return nil
	}
	return c.upaError(particles)
}

// particlesNeedUPACheck reports whether the particles of s hold a pair and,
// among them, one that needs the pairwise check or two that are compared by
// one name: no two particles of any other set overlap. It charges one step for
// each particle after the first.
func particlesNeedUPACheck[E any](c *contentModelCompiler, s []E, particle func(E) contentParticle) (bool, error) {
	count := len(s)
	if count < 2 {
		return false, nil
	}
	if err := c.work.spend(count - 1); err != nil {
		return false, err
	}
	wide := count > upaNameScanLimit
	if wide {
		defer c.names.reset()
	}
	var scanned [upaNameScanLimit]QName
	narrow := scanned[:0]
	for i := range s {
		name, comparison, err := c.particleUPAComparison(particle(s[i]))
		switch {
		case err != nil || comparison == upaPairwise:
			return comparison == upaPairwise, err
		case comparison == upaUncompared:
		case wide:
			if c.names.add(name, count) {
				return true, nil
			}
		case slices.Contains(narrow, name):
			return true, nil
		default:
			narrow = append(narrow, name)
		}
	}
	return false, nil
}

// upaNameScanLimit is the widest particle set whose names the needs-check
// compares pairwise. A wider set records them in the compiler's
// particleNameSet.
const upaNameScanLimit = 16

// particleNameSet holds the names of one particle set wider than
// upaNameScanLimit while the needs-check reads it. reset deletes the names
// that set added, so reading a set costs its own width, however wide an
// earlier set was.
type particleNameSet struct {
	held  map[QName]struct{}
	added []QName
}

// add records name and reports whether the set already held it.
func (s *particleNameSet) add(name QName, width int) bool {
	if s.held == nil {
		s.held = make(map[QName]struct{}, width)
		s.added = make([]QName, 0, width)
	}
	if _, held := s.held[name]; held {
		return true
	}
	s.held[name] = struct{}{}
	s.added = append(s.added, name)
	return false
}

func (s *particleNameSet) reset() {
	for _, name := range s.added {
		delete(s.held, name)
	}
	s.added = s.added[:0]
}

// matchesNoItem reports whether p is a choice without branches, which matches
// no item (I-042 of docs/spec/INTERPRETATIONS.md) and so overlaps no particle
// (I-052): Unique Particle Attribution compares it with none. The direct
// sequence check needs no such test: the choice has no start particles, so
// Overlap finds none, and ParticleEmptiable decides whether it ends the
// members a continuation reaches.
func (c *contentModelCompiler) matchesNoItem(p contentParticle) (bool, error) {
	empty, _, err := c.choiceWithoutBranches(p)
	return empty, err
}

// choiceWithoutBranches reports whether p is a choice without branches, and
// whether it may also occur zero times, so that direct compilation and
// automaton construction omit it (I-052 of docs/spec/INTERPRETATIONS.md).
func (c *contentModelCompiler) choiceWithoutBranches(p contentParticle) (empty, optional bool, err error) {
	if p.Kind != particleModel {
		return false, false, nil
	}
	model, ok := contentModelByID(c.rt.Models, p.Model)
	if !ok {
		return false, false, xsderrors.InternalInvariant("content model compiler references missing content model", nil)
	}
	if model.Kind != modelChoice || len(model.Particles) != 0 {
		return false, false, nil
	}
	return true, p.Occurs.Min == 0, nil
}

// withoutEmptyChoices returns the edges of s whose particles are not choices
// without branches, so the row checks compare none of those. It
// returns s itself when s holds none, and otherwise a copy, which the charge
// for s bounds.
func withoutEmptyChoices[E any](c *contentModelCompiler, s []E, particle func(E) contentParticle) ([]E, error) {
	kept, copied := s, false
	for i, e := range s {
		noItem, err := c.matchesNoItem(particle(e))
		if err != nil {
			return nil, err
		}
		switch {
		case noItem && !copied:
			kept, copied = slices.Clone(s[:i]), true
		case !noItem && copied:
			kept = append(kept, e)
		}
	}
	return kept, nil
}

// upaComparison is how the needs-check compares one particle with the others
// of its set.
type upaComparison uint8

const (
	// upaUncompared is a choice without branches, which is compared with no
	// particle (I-052 of docs/spec/INTERPRETATIONS.md).
	upaUncompared upaComparison = iota
	// upaByName is an element declaration without substitution members, which
	// overlaps exactly the particles of its name.
	upaByName
	// upaPairwise is any other particle, which needs the pairwise check.
	upaPairwise
)

// particleUPAComparison returns how the needs-check compares particle, and its
// name when that is upaByName.
func (c *contentModelCompiler) particleUPAComparison(particle contentParticle) (QName, upaComparison, error) {
	if particle.Kind == particleElement && !c.rt.Substitutions.HasMembers(particle.Element) {
		if name, ok := c.rt.ElementName(particle.Element); ok {
			return name, upaByName, nil
		}
	}
	noItem, err := c.matchesNoItem(particle)
	if err != nil || noItem {
		return QName{}, upaUncompared, err
	}
	return QName{}, upaPairwise, nil
}

func (c *contentModelCompiler) compileAllModel(model contentModelNode) (compiledModel, error) {
	if err := c.retained.spend(len(model.Particles)); err != nil {
		return compiledModel{}, err
	}
	for _, p := range model.Particles {
		if p.Kind != particleElement {
			return compiledModel{}, xsderrors.InternalInvariant("xs:all content model holds a non-element particle", nil)
		}
	}
	return compiledModel{Kind: compiledModelAll, All: model.Particles, AllOptional: model.Occurs.Min == 0}, nil
}

func (c *contentModelCompiler) checkPairwiseUPA(particles []contentParticle) error {
	for i, p := range particles {
		noItem, err := c.matchesNoItem(p)
		switch {
		case err != nil:
			return err
		case noItem:
			err = c.work.spend(1)
		default:
			err = c.checkParticleAgainstFollowingUPA(p, particles[i+1:])
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *contentModelCompiler) checkParticleAgainstFollowingUPA(particle contentParticle, following []contentParticle) error {
	for _, next := range following {
		if err := c.checkParticlePairUPA(particle, next); err != nil {
			return err
		}
	}
	return nil
}

func (c *contentModelCompiler) checkParticlePairUPA(particle, next contentParticle) error {
	if err := c.work.spend(1); err != nil {
		return err
	}
	noItem, err := c.matchesNoItem(next)
	if err != nil || noItem {
		return err
	}
	particles, overlap, err := c.analysis.Overlap(particle, next)
	if err != nil || !overlap {
		return err
	}
	return c.upaError(particles)
}

// upaError reports the two competing particles every check finds through
// upaViolation.
func (c *contentModelCompiler) upaError(overlap particleOverlap) error {
	named, err := c.analysis.declaredNameOverlap(overlap)
	if err != nil {
		return err
	}
	return upaViolation(c.rt, c.typeLabel, named)
}

// flattenedOccurrence returns the occurrence of a particle lifted out of a
// group that holds only it, and false when the product of the two ranges
// does not describe the group's language or overflows a declared occurrence.
func flattenedOccurrence(modelOccurs, particleOccurs occurrence) (occurrence, bool) {
	preservesLanguage := modelOccurs.IsExactlyOne() ||
		particleOccurs.Min == 0 ||
		particleOccurs.IsExactlyOne() ||
		(particleOccurs.Unbounded && (modelOccurs.Min > 0 || particleOccurs.Min == 1)) ||
		(!modelOccurs.Unbounded && modelOccurs.Min == modelOccurs.Max)
	if !preservesLanguage {
		return occurrence{}, false
	}
	return occurrenceProduct(particleOccurs, modelOccurs)
}

// compiledCountingException reports whether overlapping counted-row edges are
// the one deterministic loop/exit pair produced for a fixed repeated particle.
func compiledCountingException(index uint32, row compiledModelRow, a, b compiledModelEdge) bool {
	if row.Counter != countParticle || row.Unbounded || row.Min != row.Max {
		return false
	}
	return (a.To == index) != (b.To == index)
}
