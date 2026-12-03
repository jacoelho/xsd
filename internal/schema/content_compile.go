package schema

import (
	"math"
	"slices"

	"github.com/jacoelho/xsd/xsderrors"
)

const dfaEndPos = -1

// errContentModelStateLimit reports a content model whose table needs more
// states than the configured limit.
var errContentModelStateLimit = xsderrors.New(xsderrors.CodeSchemaLimit, "content model DFA states exceed "+optionMaxContentModelStates, nil)

func checkedSchemaUint32(n int, msg string) (uint32, error) {
	if n < 0 || uint64(n) > math.MaxUint32 {
		return 0, xsderrors.New(xsderrors.CodeSchemaLimit, msg, nil)
	}
	return uint32(n), nil
}

type compiledGuardKind uint8

const (
	compiledGuardExitMin compiledGuardKind = iota
	compiledGuardLoopMax
)

type compiledGuard struct {
	Slot uint32
	N    uint32
	Kind compiledGuardKind
}

type compiledActionKind uint8

const (
	compiledActionInc compiledActionKind = iota
	compiledActionReset
)

type compiledAction struct {
	Slot uint32
	Kind compiledActionKind
}

type dfaEntry struct {
	Guards  []compiledGuard
	Actions []compiledAction
	Pos     int
}

// dfaNode is the position-automaton summary of one particle. First holds
// ascending positions: only a tail carries guards and actions, which the
// follow entries composed from it apply to every first position. First, Last
// and Counters are normalized and may be shared with the nodes it was built
// from, so they are never modified in place.
type dfaNode struct {
	First    []int
	Last     []dfaEntry
	Counters []uint32
	Nullable bool
}

// dfaBuilder builds the counted source automaton of one content model and
// determinizes it. positions holds the particle of each position: an element,
// a wildcard, or, for a choice without branches, a model particle naming the
// choice (choiceWithoutBranchesNode); emptyChoices reports whether any
// position is one. repeatedGroups counts the repeating groups that enclose
// the particle being built. leafSets is the chunk the next leaf takes its
// sets from.
type dfaBuilder struct {
	c              *contentModelCompiler
	states         map[string]uint32
	positions      []contentParticle
	rows           []dfaSourceRow
	keys           []string
	rowEntries     []dfaStateEntry
	leafSets       []dfaLeafSets
	key            []byte
	follow         followTable
	limit          int
	repeatedGroups int
	counters       uint32
	emptyChoices   bool
}

// cachedID caches an ID assigned on first use. known distinguishes the
// valid ID zero from an unpopulated entry.
type cachedID struct {
	id    uint32
	known bool
}

// contentModelCompiler charges compilation work to work and each record of a
// compiled table to retained before allocating it: two units per compiled
// model, whose record the compiled table and the published table both hold, and
// one per row, edge and xs:all term. The rows of a direct sequence share one
// run of edges, so each of its edges counts once. A root model's rows and edges
// are its published ones, and the rows and edges that withoutEmptyChoiceEdges
// and directSequenceCompilation.reachable remove stay charged, so the charge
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

type dfaSourceRow struct {
	Edges  []dfaSourceEdge
	Accept []dfaAccept
}

type dfaSourceEdge struct {
	Guards   []compiledGuard
	Actions  []compiledAction
	Pos      int
	Particle contentParticle
	To       uint32
}

// dfaSourceEdgeSteps is the most a row edge is charged for a target state
// that already exists. The edge holds 88 bytes on a 64-bit platform, 2.75
// bytes for each step of this charge; docs/RESOURCE_LIMITS.md gives the heap
// measured for whole content models.
const dfaSourceEdgeSteps = 32

type dfaAccept struct {
	Guards []compiledGuard
}

// compileRootContentModel lowers the source graph of one model in the table,
// constructs its finite automaton and determinizes it, charging every
// traversal, configuration and transition to the compiler's budget.
func (c *contentModelCompiler) compileRootContentModel(id contentModelID) (compiledModel, error) {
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
	count int,
	work *workBudget,
	analysis *contentModelAnalysis,
) *contentModelUPACheck {
	return &contentModelUPACheck{
		compiler: contentModelCompiler{rt: rt, work: work, analysis: analysis},
		seen:     make([]uint64, count),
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
// with a non-unit particle (modelNeedsRuntimeSplitSeen) and a sequence with a
// wildcard-equivalent overlap (sequenceHasWildcardEquivalentOverlap): the rows
// of a direct table (checkCompiledRowsUPA), or the source rows (checkUPA) and
// determinized rows (checkSharedTermUPA) of an automaton. Those row checks run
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
	wildcardOverlap, err := c.sequenceHasWildcardEquivalentOverlap(model)
	if err != nil || wildcardOverlap {
		return err
	}
	return c.checkDirectUPA(model)
}

// elementDeclarationConsistencyChecker is the one charged, model-cached EDC
// check. Distinct same-named element
// declarations, including effective transitive substitution members, must
// share one named global type, which an anonymous type, being non-global, never
// is. One declaration reached through several particles,
// groups or substitution heads counts once (I-026 in
// docs/spec/INTERPRETATIONS.md). A single particle is visited once regardless
// of its occurrence range. Declarations are collected and merged in particle
// order, so work charging and the reported conflict do not depend on map
// iteration.
type elementDeclarationConsistencyChecker struct {
	rt   *schemaBuild
	work contentModelWork
	// models holds the collection state of each content model of rt, indexed
	// by contentModelID.
	models []collectedContentModel
	// scratch holds one empty name index per content model on the collection
	// stack, and depth counts the ones in use. A model empties its index by
	// deleting the names it added, so reusing an index costs a model its own
	// size, however many names an earlier model at that depth had.
	scratch []map[QName]ElementID
	depth   int
}

// namedElementDeclaration is the first element declaration EDC saw for a name
// in one content model.
type namedElementDeclaration struct {
	name    QName
	element ElementID
}

// elementDeclarationSet collects the first declaration EDC saw for each name
// in one content model: ordered lists them in particle order and first indexes
// them by name.
//
// ordered has room only for counts already charged. collectParticles charges,
// before it makes ordered, the model's particles and one merge of each nested
// list collected before the model: pending counts the element particles not
// yet collected and prepaid the merge steps not yet spent. A nested list
// collected later gets its room after its merge is charged, and any other
// declaration is appended after its own step. A model that references one
// group many times is therefore charged every merge and holds the group's
// declarations once.
type elementDeclarationSet struct {
	first   map[QName]ElementID
	ordered []namedElementDeclaration
	pending int
	prepaid int
}

// collectedContentModel is the EDC collection state of one content model and,
// once visited, its declarations. counted is set only while countParticles
// scans one particle list.
type collectedContentModel struct {
	declarations []namedElementDeclaration
	state        contentModelVisitState
	counted      bool
}

type contentModelVisitState uint8

const (
	contentModelVisiting contentModelVisitState = iota + 1
	contentModelVisited
)

func newElementDeclarationConsistencyChecker(
	rt *schemaBuild,
	work contentModelWork,
) *elementDeclarationConsistencyChecker {
	return &elementDeclarationConsistencyChecker{
		rt:     rt,
		work:   work,
		models: make([]collectedContentModel, len(rt.Models)),
	}
}

func (c *elementDeclarationConsistencyChecker) checkModel(id contentModelID) error {
	_, err := c.collectModel(id)
	return err
}

func (c *elementDeclarationConsistencyChecker) collectModel(
	id contentModelID,
) ([]namedElementDeclaration, error) {
	if err := c.work(1); err != nil {
		return nil, err
	}
	if !validContentModelID(id, len(c.models)) {
		return nil, xsderrors.InternalInvariant("element declaration consistency check references missing content model", nil)
	}
	collected := &c.models[id]
	switch collected.state {
	case contentModelVisiting:
		return nil, xsderrors.InternalInvariant("element declaration consistency check references cyclic content model", nil)
	case contentModelVisited:
		return collected.declarations, nil
	}
	collected.state = contentModelVisiting
	declarations, err := c.collectParticles(c.rt.Models[id].Particles)
	if err != nil {
		collected.state = 0
		return nil, err
	}
	*collected = collectedContentModel{state: contentModelVisited, declarations: declarations}
	return declarations, nil
}

func (c *elementDeclarationConsistencyChecker) collectParticles(
	particles []contentParticle,
) ([]namedElementDeclaration, error) {
	if err := c.work(len(particles)); err != nil {
		return nil, err
	}
	elements, collected := c.countParticles(particles)
	if err := c.work(collected); err != nil {
		return nil, err
	}
	if c.depth == len(c.scratch) {
		c.scratch = append(c.scratch, make(map[QName]ElementID, elements+collected))
	}
	declarations := elementDeclarationSet{
		first:   c.scratch[c.depth],
		ordered: make([]namedElementDeclaration, 0, elements+collected),
		pending: elements,
		prepaid: collected,
	}
	c.depth++
	defer func() {
		c.depth--
		for _, declaration := range declarations.ordered {
			delete(declarations.first, declaration.name)
		}
	}()
	for _, p := range particles {
		if err := c.collectParticle(&declarations, p); err != nil {
			return nil, err
		}
	}
	return declarations.ordered, nil
}

// countParticles returns the number of element particles and the summed
// lengths of the distinct nested lists already collected.
func (c *elementDeclarationConsistencyChecker) countParticles(particles []contentParticle) (elements, collected int) {
	for _, p := range particles {
		if p.Kind == particleElement {
			elements++
		} else if model := c.nestedModel(p); model != nil && !model.counted && len(model.declarations) != 0 {
			model.counted = true
			collected += len(model.declarations)
		}
	}
	if collected == 0 {
		return elements, 0
	}
	for _, p := range particles {
		if model := c.nestedModel(p); model != nil {
			model.counted = false
		}
	}
	return elements, collected
}

// nestedModel returns the collection state of the model a model particle
// names, and nil for any other particle and for a name collectModel rejects.
func (c *elementDeclarationConsistencyChecker) nestedModel(p contentParticle) *collectedContentModel {
	if p.Kind != particleModel || !validContentModelID(p.Model, len(c.models)) {
		return nil
	}
	return &c.models[p.Model]
}

func (c *elementDeclarationConsistencyChecker) collectParticle(declarations *elementDeclarationSet, particle contentParticle) error {
	switch particle.Kind {
	case particleElement:
		return c.collectElementParticle(declarations, particle.Element)
	case particleModel:
		return c.collectModelParticle(declarations, particle.Model)
	case particleWildcard:
		return nil
	default:
		return xsderrors.InternalInvariant("content model particle has unknown kind", nil)
	}
}

// collectElementParticle collects element and the members of its actual
// substitution group in expanded-name order (substitutionTable.forEachEntryByName),
// so the first conflict found, and the work spent before it, do not depend on
// the order names were interned.
func (c *elementDeclarationConsistencyChecker) collectElementParticle(declarations *elementDeclarationSet, element ElementID) error {
	declarations.pending--
	if err := c.collectElementDeclaration(declarations, element); err != nil {
		return err
	}
	var err error
	c.rt.Substitutions.forEachEntryByName(element, func(entry rawSubstitutionEntry) bool {
		err = c.collectSubstitutionMember(declarations, entry)
		return err == nil
	})
	return err
}

func (c *elementDeclarationConsistencyChecker) collectSubstitutionMember(declarations *elementDeclarationSet, entry rawSubstitutionEntry) error {
	// EDC includes the actual substitution group, but every raw member scan
	// consumes work even when abstractness or blocking excludes that member.
	if err := c.work(1); err != nil {
		return err
	}
	if !entry.effective {
		return nil
	}
	return c.collectElementDeclaration(declarations, entry.member)
}

func (c *elementDeclarationConsistencyChecker) collectElementDeclaration(declarations *elementDeclarationSet, element ElementID) error {
	name, ok := c.rt.ElementName(element)
	if !ok {
		return xsderrors.InternalInvariant("element declaration consistency check references missing element name", nil)
	}
	return c.addElementDeclaration(declarations, namedElementDeclaration{name: name, element: element})
}

func (c *elementDeclarationConsistencyChecker) collectModelParticle(declarations *elementDeclarationSet, model contentModelID) error {
	nested, err := c.collectModel(model)
	if err != nil {
		return err
	}
	paid := min(declarations.prepaid, len(nested))
	declarations.prepaid -= paid
	if err := c.work(len(nested) - paid); err != nil {
		return err
	}
	if paid < len(nested) {
		// A list whose first declaration the set holds is most often one
		// merged before, which adds nothing.
		if _, held := declarations.first[nested[0].name]; !held {
			declarations.ordered = slices.Grow(declarations.ordered, len(nested)+declarations.pending+declarations.prepaid)
		}
	}
	for _, declaration := range nested {
		if err := c.addElementDeclaration(declarations, declaration); err != nil {
			return err
		}
	}
	return nil
}

func (c *elementDeclarationConsistencyChecker) addElementDeclaration(
	declarations *elementDeclarationSet,
	declaration namedElementDeclaration,
) error {
	previous, ok := declarations.first[declaration.name]
	if !ok {
		declarations.first[declaration.name] = declaration.element
		declarations.ordered = append(declarations.ordered, declaration)
		return nil
	}
	if previous == declaration.element {
		return nil
	}
	previousType, previousOK := elementTypeByID(c.rt.Elements, previous)
	typ, ok := elementTypeByID(c.rt.Elements, declaration.element)
	if !previousOK || !ok {
		return xsderrors.InternalInvariant("element declaration consistency check references missing element type", nil)
	}
	if previousType != typ {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "element declarations with the same name must have the same type", nil)
	}
	named, err := c.hasNamedType(typ)
	if err != nil {
		return err
	}
	if !named {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "element declarations with the same name must use a named top-level type", nil)
	}
	return nil
}

func (c *elementDeclarationConsistencyChecker) hasNamedType(typ TypeID) (bool, error) {
	name, valid := typeNameByID(c.rt.SimpleTypes, c.rt.ComplexTypes, typ)
	if !valid {
		return false, xsderrors.InternalInvariant("element declaration consistency references invalid type", nil)
	}
	var scope declarationScope
	if id, simple := typ.simpleID(); simple {
		st := c.rt.SimpleTypes[id]
		if st.Missing {
			return true, nil
		}
		scope = st.Scope
	} else {
		id, _ := typ.complexID()
		scope = c.rt.ComplexTypes[id].Scope
	}
	bound, ok := c.rt.GlobalTypes[name]
	return scope == declarationScopeGlobal && ok && bound == typ, nil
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
	case modelChoice, modelAll:
		return c.checkPairwiseUPA(model.Particles)
	case modelSequence:
		return c.checkSequenceUPA(model)
	case modelEmpty:
		return nil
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
		stop, err := c.checkSequenceContinuation(candidate, model.Particles[j], model.Occurs)
		if err != nil {
			return err
		}
		if stop {
			break
		}
	}
	return nil
}

func (c *contentModelCompiler) checkSequenceContinuation(candidate, next contentParticle, modelOccurs occurrence) (bool, error) {
	particles, overlap, err := c.analysis.Overlap(candidate, next)
	if err != nil {
		return false, err
	}
	if !overlap {
		emptiable, err := c.analysis.ParticleEmptiable(next)
		return !emptiable, err
	}
	if !modelOccurs.IsExactlyOne() {
		equivalent, err := c.wildcardEquivalentOverlap(candidate, next)
		if err != nil || equivalent {
			return false, err
		}
	}
	return false, c.upaError(particles)
}

// sequenceHasWildcardEquivalentOverlap reports whether a wildcard that can
// continue a member of the sequence model meets a following member that is a
// wildcard with the same namespaces. Only a wildcard candidate can meet one,
// so the pass reads only the wildcards among each member's continuations.
func (c *contentModelCompiler) sequenceHasWildcardEquivalentOverlap(model contentModelNode) (bool, error) {
	if model.Kind != modelSequence {
		return false, nil
	}
	for i := range len(model.Particles) - 1 {
		sets, err := c.analysis.ParticleWildcardContinuations(model.Particles, i)
		if err != nil {
			return false, err
		}
		overlap, err := c.wildcardContinuationOverlaps(sets, model.Particles[i+1:])
		if err != nil || overlap {
			return overlap, err
		}
	}
	return false, nil
}

func (c *contentModelCompiler) wildcardContinuationOverlaps(sets continuationSets, following []contentParticle) (bool, error) {
	for _, wildcards := range sets {
		overlap, err := c.wildcardCandidatesOverlap(wildcards, following)
		if err != nil || overlap {
			return overlap, err
		}
	}
	return false, nil
}

func (c *contentModelCompiler) wildcardCandidatesOverlap(wildcards, following []contentParticle) (bool, error) {
	if err := c.work.spend(len(wildcards)); err != nil {
		return false, err
	}
	for _, candidate := range wildcards {
		overlap, err := c.wildcardCandidateOverlaps(following, candidate)
		if err != nil || overlap {
			return overlap, err
		}
	}
	return false, nil
}

func (c *contentModelCompiler) wildcardCandidateOverlaps(following []contentParticle, candidate contentParticle) (bool, error) {
	for _, next := range following {
		if err := c.work.spend(1); err != nil {
			return false, err
		}
		overlap, err := c.wildcardEquivalentOverlap(candidate, next)
		if err != nil || overlap {
			return overlap, err
		}
		emptiable, err := c.analysis.ParticleEmptiable(next)
		if err != nil || !emptiable {
			return false, err
		}
	}
	return false, nil
}

func (c *contentModelCompiler) wildcardEquivalentOverlap(a, b contentParticle) (bool, error) {
	if a.Kind != particleWildcard || b.Kind != particleWildcard {
		return false, nil
	}
	wa, aOK := wildcardByID(c.rt.Wildcards, a.Wildcard)
	wb, bOK := wildcardByID(c.rt.Wildcards, b.Wildcard)
	if !aOK || !bOK {
		return false, newBuildDefect("content model wildcard equivalence references missing wildcard")
	}
	return wildcardNamespaceEqual(wa, wb, c.work.spend)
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
		return compiledModel{Kind: compiledModelAny, Empty: true}, nil
	}
	switch model.Kind {
	case modelEmpty:
		return compiledModel{Kind: compiledModelEmpty, Empty: true}, nil
	case modelAll:
		return c.compileAllModel(model)
	case modelSequence, modelChoice:
		if m, ok, err := c.compileDirectModel(model); ok || err != nil {
			return m, err
		}
		b := &dfaBuilder{
			c:      c,
			follow: newFollowTable(),
			states: make(map[string]uint32),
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

func normalizeSingleParticleModel(model contentModelNode) contentModelNode {
	if (model.Kind != modelSequence && model.Kind != modelChoice) ||
		len(model.Particles) != 1 {
		return model
	}
	particle := model.Particles[0]
	if !canFlattenSingleParticleModel(model.Occurs, particle.Occurs) {
		return model
	}
	particle.Occurs = multiplyOccurrence(particle.Occurs, model.Occurs)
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

// groupTermless reports ModelTermless for model id. It asks the analysis,
// which caches the answer, only about a model whose groups include a model of
// groups, so the direct model build spends on it what its admission walk
// spent, and a model whose groups decide it allocates no cache. The particles
// it reads of a model with terms are charged by the walk that then descends
// into that model and its groups; the groups of a termless model, which no
// walk visits, are charged here.
func (c *contentModelCompiler) groupTermless(id contentModelID) (bool, error) {
	model, ok := contentModelByID(c.rt.Models, id)
	if !ok {
		return false, newBuildDefect("content model compiler references missing content model")
	}
	own, err := ownTerms(model)
	if err != nil || own.decided {
		return own.termless, err
	}
	own, err = c.groupsTerms(model.Particles)
	if err != nil || (own.decided && !own.termless) {
		return false, err
	}
	termless := own.termless
	if !own.decided {
		termless, err = c.analysis.ModelTermless(id)
	}
	if err != nil || !termless {
		return false, err
	}
	return true, c.work.spend(len(model.Particles))
}

// groupsTerms decides whether groups, the particles of a model of groups,
// match only the empty sequence from their own particles, leaving it undecided
// when some group is itself a model of groups and none holds a term.
func (c *contentModelCompiler) groupsTerms(groups []contentParticle) (ownTermsVerdict, error) {
	verdict := ownTermsVerdict{termless: true, decided: true}
	for _, group := range groups {
		model, ok := contentModelByID(c.rt.Models, group.Model)
		if !ok {
			return ownTermsVerdict{}, newBuildDefect("content model compiler references missing content model")
		}
		own, err := ownTerms(model)
		switch {
		case err != nil:
			return ownTermsVerdict{}, err
		case !own.decided:
			verdict.decided = false
		case !own.termless:
			return own, nil
		}
	}
	return verdict, nil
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
	return child, child.Occurs.IsExactlyOne() && child.Kind == parent, nil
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
	if !validContentModelID(p.Model, len(c.rt.Models)) {
		return contentParticle{}, false, xsderrors.InternalInvariant("execution particle references missing content model", nil)
	}
	model := c.rt.Models[p.Model]
	if (model.Kind != modelSequence && model.Kind != modelChoice) || len(model.Particles) != 1 {
		return p, false, nil
	}
	child := model.Particles[0]
	if !canFlattenSingleParticleModel(model.Occurs, child.Occurs) {
		return p, false, nil
	}
	child.Occurs = multiplyOccurrence(child.Occurs, model.Occurs)
	if !canFlattenSingleParticleModel(p.Occurs, child.Occurs) {
		return p, false, nil
	}
	child.Occurs = multiplyOccurrence(child.Occurs, p.Occurs)
	return child, true, nil
}

// compileDirectModel compiles a 1..1 sequence or choice whose execution
// particles are all elements, wildcards and choices without branches to a table
// without automaton construction. It walks the particles to decide that before
// it builds or charges a row, so a model that automaton construction compiles
// instead keeps no direct rows and spends no MaxSchemaDependencySteps on them.
// The build walks the particles again under a budget of exactly the steps the
// first walk spent, which the second walk, the same traversal, cannot exceed,
// and builds no more rows than admission counted.
func (c *contentModelCompiler) compileDirectModel(model contentModelNode) (compiledModel, bool, error) {
	if !model.Occurs.IsExactlyOne() || (model.Kind != modelSequence && model.Kind != modelChoice) {
		return compiledModel{}, false, nil
	}
	before := c.work.remaining
	admission, err := c.admitDirectModel(model)
	if err != nil || !admission.supported {
		return compiledModel{}, false, err
	}
	walkBudget := newWorkBudget(contentModelWorkBudget, before-c.work.remaining)
	walk := contentModelCompiler{rt: c.rt, work: &walkBudget, analysis: c.analysis}
	var compiled compiledModel
	if model.Kind == modelSequence {
		compiled, err = c.compileDirectSequenceModel(model, &walk, admission.rows)
	} else {
		compiled, err = c.compileDirectChoiceModel(model, &walk, admission.rows)
	}
	return compiled, err == nil, err
}

// directParticles passes each execution particle of model, as
// executionParticle reduces it and directParticle takes it, to add. c is the
// walk compileDirectModel builds with, so an error of the walk itself, or a
// particle directParticle does not take, means it diverged from the admission
// walk.
func (c *contentModelCompiler) directParticles(model contentModelNode, add func(contentParticle) error) error {
	var addErr error
	err := c.executionParticles(model, func(particle contentParticle) (bool, error) {
		particle, err := c.executionParticle(particle)
		if err != nil {
			return false, err
		}
		particle, ok, err := c.directParticle(particle)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, newBuildDefect("direct content model build met a particle its admission rejected")
		}
		addErr = add(particle)
		return addErr == nil, nil
	})
	if addErr != nil {
		return addErr
	}
	if err != nil {
		return xsderrors.InternalInvariant("direct content model build walk diverged from its admission", err)
	}
	return nil
}

// admitDirectModel walks model and admits it to direct compilation when every
// execution particle is an element, a wildcard or a choice without branches.
// It rejects a model whose direct table would exceed MaxContentModelStates at
// the particle that would add the excess row.
func (c *contentModelCompiler) admitDirectModel(model contentModelNode) (directModelAdmission, error) {
	admission := directModelAdmission{compiler: c, rows: 1, supported: true}
	err := c.executionParticles(model, admission.admit)
	return admission, err
}

// directModelAdmission owns the rules of direct compilation: which particles
// it takes and how many rows its table holds. The build walk fails with an
// internal invariant when it meets a particle the admission did not take, and
// the builders when they add a row it did not count.
type directModelAdmission struct {
	compiler  *contentModelCompiler
	rows      int
	supported bool
}

func (a *directModelAdmission) admit(particle contentParticle) (bool, error) {
	c := a.compiler
	if err := c.work.spend(1); err != nil {
		return false, err
	}
	particle, err := c.executionParticle(particle)
	if err != nil {
		return false, err
	}
	particle, ok, err := c.directParticle(particle)
	if err != nil {
		return false, err
	}
	if !ok {
		a.supported = false
		return false, nil
	}
	if particle.Occurs.IsAbsent() {
		return true, nil
	}
	if a.rows >= c.maxContentModelStates {
		return false, errContentModelStateLimit
	}
	a.rows++
	return true, nil
}

// directParticle returns particle as direct compilation takes it, and whether
// it takes it: an element, a wildcard or a choice without branches, which is
// absent when it may occur zero times (choiceWithoutBranches).
func (c *contentModelCompiler) directParticle(particle contentParticle) (contentParticle, bool, error) {
	if particle.Kind != particleModel {
		return particle, particle.Kind == particleElement || particle.Kind == particleWildcard, nil
	}
	empty, optional, err := c.choiceWithoutBranches(particle)
	if optional {
		particle.Occurs = occurrence{}
	}
	return particle, empty, err
}

func (c *contentModelCompiler) compileDirectSequenceModel(model contentModelNode, walk *contentModelCompiler, admittedRows int) (compiledModel, error) {
	if err := c.retained.spend(1); err != nil {
		return compiledModel{}, err
	}
	compilation := directSequenceCompilation{compiler: c, rows: []compiledModelRow{{}}, spans: []directSequenceSpan{{}}, admittedRows: admittedRows, blockedAt: -1}
	if err := walk.directParticles(model, compilation.addParticle); err != nil {
		return compiledModel{}, err
	}
	rows := compilation.table()
	if err := compilation.checkRowsUPA(rows); err != nil {
		return compiledModel{}, err
	}
	rows, run := compilation.reachable(rows)
	return compiledModel{
		Kind:  compiledModelDFA,
		Rows:  rows,
		Run:   slices.Clip(run),
		Start: 0,
		Empty: rows[0].Accept,
	}, nil
}

// directSequenceCompilation compiles a sequence of element, wildcard and
// required choice-without-branches particles. Each particle appends one row
// and one edge to that row, so edge k targets row k+1, and the rows that take
// an edge are always a contiguous run ending at the last row, so each row's
// edges are a window of the shared edge array. blockedAt is the edge of the
// first choice without branches, or -1.
type directSequenceCompilation struct {
	compiler     *contentModelCompiler
	rows         []compiledModelRow
	spans        []directSequenceSpan
	edges        []compiledModelEdge
	active       uint32
	admittedRows int
	blockedAt    int
}

// directSequenceSpan is a row's run of edges. The run of an active row
// extends to the last edge.
type directSequenceSpan struct {
	start, end int
}

func (b *directSequenceCompilation) addParticle(particle contentParticle) error {
	if particle.Occurs.IsAbsent() {
		return nil
	}
	if particle.Kind == particleModel {
		return b.addBlockingEdge(particle)
	}
	row := compiledModelRow{}
	if !particle.Occurs.IsExactlyOne() {
		row = compiledParticleRow(singleParticle(particle), particle.Occurs, compiledRowReject)
	}
	return b.addEdge(particle, row)
}

func (b *directSequenceCompilation) addEdge(particle contentParticle, row compiledModelRow) error {
	to, err := b.appendRow(row)
	if err != nil {
		return err
	}
	if err := b.compiler.work.spend(int(to - b.active)); err != nil {
		return err
	}
	if err := b.compiler.retained.spend(1); err != nil {
		return err
	}
	repeats := particle.Occurs.Repeats()
	edge := len(b.edges)
	b.edges = append(b.edges, compiledModelEdge{Particle: singleParticle(particle), To: to})
	start := edge + 1
	if repeats {
		start = edge
	}
	b.spans = append(b.spans, directSequenceSpan{start: start})
	if particle.Occurs.Min > 0 {
		for state := b.active; state < to; state++ {
			b.spans[state].end = edge + 1
		}
		b.active = to
	}
	return nil
}

// addBlockingEdge adds a required choice without branches as a required
// element no item matches, with a row without a counter (I-052 of
// docs/spec/INTERPRETATIONS.md); the rows after it take part in the row
// checks.
func (b *directSequenceCompilation) addBlockingEdge(particle contentParticle) error {
	if b.blockedAt < 0 {
		b.blockedAt = len(b.edges)
	}
	return b.addEdge(singleParticle(particle), compiledModelRow{})
}

// reachable returns rows, the table, and its edge run without the first
// blocking edge and everything after it, which no item reaches. The rows
// before it end their windows at that edge, as it is required.
func (b *directSequenceCompilation) reachable(rows []compiledModelRow) ([]compiledModelRow, []compiledModelEdge) {
	if b.blockedAt < 0 {
		return rows, b.edges
	}
	rows = rows[:b.blockedAt+1]
	for state := range rows {
		edges := rows[state].Edges
		if len(edges) != 0 && b.spans[state].end > b.blockedAt {
			rows[state].Edges = edges[: len(edges)-1 : len(edges)-1]
		}
		if len(rows[state].Edges) == 0 {
			rows[state].Edges = nil
		}
	}
	return rows, b.edges[:b.blockedAt]
}

func (b *directSequenceCompilation) appendRow(row compiledModelRow) (uint32, error) {
	to, err := checkedSchemaUint32(len(b.rows), "content model DFA state limit exceeded")
	if err != nil {
		return 0, err
	}
	b.rows, err = b.compiler.appendCompiledModelRow(b.rows, row, b.admittedRows)
	return to, err
}

// table's rows share one edge array, and each row's Edges has no spare
// capacity, so appending to it never writes into another row's edges.
func (b *directSequenceCompilation) table() []compiledModelRow {
	for state := range b.rows {
		span := &b.spans[state]
		if state >= int(b.active) {
			span.end = len(b.edges)
			b.rows[state].Accept = true
		}
		if span.start < span.end {
			b.rows[state].Edges = b.edges[span.start:span.end:span.end]
		}
	}
	return b.rows
}

// checkRowsUPA runs the row checks of rows, the table. Every row's edges are a
// window of the edge run, so a run that needs no check leaves none to its
// rows, and the run is read only when some row holds a pair.
//
// Each pair of edges is compared once, in the first row whose window holds
// both. A window starts and ends no earlier than the window of the row before
// it, so the pairs a row adds are those whose later edge lies past every
// earlier window. A later row that holds the pair too would decide it the same
// way: the overlap of two particles does not depend on the row, and the
// counting exception holds only in the row a required repeated particle loops
// on, which is the one row whose window holds that loop edge with a later
// edge.
func (b *directSequenceCompilation) checkRowsUPA(rows []compiledModelRow) error {
	if !slices.ContainsFunc(rows, func(row compiledModelRow) bool { return len(row.Edges) > 1 }) {
		return nil
	}
	needsCheck, err := b.compiler.compiledEdgesNeedUPACheck(b.edges)
	if err != nil || !needsCheck {
		return err
	}
	compared := 0
	for state, row := range rows {
		end := b.spans[state].end
		if end <= compared {
			continue
		}
		if err := b.checkAddedPairsUPA(uint32(state), row, compared); err != nil {
			return err
		}
		compared = end
	}
	return nil
}

// checkAddedPairsUPA compares the pairs of row's window whose later edge is at
// compared or past it. The table's only model particles are choices without
// branches (addBlockingEdge), which overlap no particle (I-052 of
// docs/spec/INTERPRETATIONS.md).
func (b *directSequenceCompilation) checkAddedPairsUPA(state uint32, row compiledModelRow, compared int) error {
	span := b.spans[state]
	for i := span.start; i < span.end; i++ {
		for j := max(i+1, compared); j < span.end; j++ {
			a, next := b.edges[i], b.edges[j]
			if a.Particle.Kind == particleModel || next.Particle.Kind == particleModel {
				continue
			}
			if err := b.compiler.checkCompiledEdgePairUPA(state, row, a, next); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *contentModelCompiler) compileDirectChoiceModel(model contentModelNode, walk *contentModelCompiler, admittedRows int) (compiledModel, error) {
	if err := c.retained.spend(1); err != nil {
		return compiledModel{}, err
	}
	compilation := directChoiceCompilation{compiler: c, rows: []compiledModelRow{{}}, admittedRows: admittedRows}
	if err := walk.directParticles(model, compilation.addParticle); err != nil {
		return compiledModel{}, err
	}
	if err := c.checkCompiledRowsUPA(compilation.rows); err != nil {
		return compiledModel{}, err
	}
	return compiledModel{
		Kind:  compiledModelDFA,
		Rows:  compilation.rows,
		Start: 0,
		Empty: compilation.rows[0].Accept,
	}, nil
}

type directChoiceCompilation struct {
	compiler     *contentModelCompiler
	rows         []compiledModelRow
	admittedRows int
}

func (b *directChoiceCompilation) addParticle(particle contentParticle) error {
	if particle.Occurs.IsAbsent() {
		b.rows[0].Accept = true
		return nil
	}
	if particle.Kind == particleModel {
		return nil
	}
	if particle.Occurs.Min == 0 {
		b.rows[0].Accept = true
	}
	to, err := checkedSchemaUint32(len(b.rows), "content model DFA state limit exceeded")
	if err != nil {
		return err
	}
	edge := compiledModelEdge{Particle: singleParticle(particle), To: to}
	return b.appendParticleRow(particle, edge)
}

func (b *directChoiceCompilation) appendParticleRow(particle contentParticle, edge compiledModelEdge) error {
	row := compiledParticleRow(edge.Particle, particle.Occurs, compiledRowAccept)
	if particle.Occurs.IsExactlyOne() {
		row = compiledModelRow{Accept: true}
	}
	var err error
	b.rows, err = b.compiler.appendCompiledModelRow(b.rows, row, b.admittedRows)
	if err != nil {
		return err
	}
	loops := particle.Occurs.Repeats()
	references := 1
	if loops {
		references++
	}
	if err := b.compiler.retained.spend(references); err != nil {
		return err
	}
	b.rows[0].Edges = append(b.rows[0].Edges, edge)
	if loops {
		b.rows[edge.To].Edges = append(b.rows[edge.To].Edges, edge)
	}
	return nil
}

// appendCompiledModelRow appends a row of a direct table whose admission
// counted admittedRows rows, which MaxContentModelStates bounds.
func (c *contentModelCompiler) appendCompiledModelRow(rows []compiledModelRow, row compiledModelRow, admittedRows int) ([]compiledModelRow, error) {
	if len(rows) >= admittedRows {
		return nil, xsderrors.InternalInvariant("direct content model build exceeds the rows its admission counted", nil)
	}
	if err := c.retained.spend(1); err != nil {
		return nil, err
	}
	return append(rows, row), nil
}

type compiledRowAcceptance uint8

const (
	compiledRowReject compiledRowAcceptance = iota
	compiledRowAccept
)

func compiledParticleRow(p contentParticle, occurs occurrence, accept compiledRowAcceptance) compiledModelRow {
	row := compiledModelRow{Accept: accept == compiledRowAccept}
	if repeatNeedsCounter(occurs) {
		row.Counted = true
		row.CountParticle = p
		row.Min = occurs.Min
		row.Max = occurs.Max
		row.Unbounded = occurs.Unbounded
	}
	return row
}

func (c *contentModelCompiler) checkCompiledRowsUPA(rows []compiledModelRow) error {
	for state, row := range rows {
		needsCheck, err := c.compiledEdgesNeedUPACheck(row.Edges)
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
	edges, err := withoutEmptyChoices(c, row.Edges, func(edge compiledModelEdge) contentParticle { return edge.Particle })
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

func (c *contentModelCompiler) compiledEdgesNeedUPACheck(edges []compiledModelEdge) (bool, error) {
	return c.particleSetNeedsUPACheck(len(edges), func(index int) contentParticle {
		return edges[index].Particle
	})
}

func (c *contentModelCompiler) particlesNeedUPACheck(particles []contentParticle) (bool, error) {
	return c.particleSetNeedsUPACheck(len(particles), func(index int) contentParticle {
		return particles[index]
	})
}

// particleSetNeedsUPACheck reports whether the count particles particleAt
// returns hold a pair and, among them, one that needs the pairwise check or
// two that are compared by one name: no two particles of any other set
// overlap. It charges one step for each particle after the first.
func (c *contentModelCompiler) particleSetNeedsUPACheck(
	count int,
	particleAt func(index int) contentParticle,
) (bool, error) {
	if count < 2 {
		return false, nil
	}
	if err := c.work.spend(count - 1); err != nil {
		return false, err
	}
	wide := count > upaNameScanLimit
	if wide {
		c.names.reserve(count)
		defer c.names.reset()
	}
	var scanned [upaNameScanLimit]QName
	narrow := scanned[:0]
	for i := range count {
		name, comparison, err := c.particleUPAComparison(particleAt(i))
		switch {
		case err != nil || comparison == upaPairwise:
			return comparison == upaPairwise, err
		case comparison == upaUncompared:
		case wide:
			if c.names.add(name) {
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

func (s *particleNameSet) reserve(count int) {
	if s.held == nil {
		s.held = make(map[QName]struct{}, count)
	}
	s.added = slices.Grow(s.added, count)
}

// add records name and reports whether the set already held it.
func (s *particleNameSet) add(name QName) bool {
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
		return false, false, newBuildDefect("content model compiler references missing content model")
	}
	if model.Kind != modelChoice || len(model.Particles) != 0 {
		return false, false, nil
	}
	return true, p.Occurs.Min == 0 || model.Occurs.Min == 0, nil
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

func singleParticle(p contentParticle) contentParticle {
	p.Occurs = occurrence{Min: 1, Max: 1}
	return p
}

func (c *contentModelCompiler) compileAllModel(model contentModelNode) (compiledModel, error) {
	if err := c.checkPairwiseUPA(model.Particles); err != nil {
		return compiledModel{}, err
	}
	if err := c.retained.spend(len(model.Particles)); err != nil {
		return compiledModel{}, err
	}
	terms := make([]compiledAllTerm, 0, len(model.Particles))
	required := false
	for _, p := range model.Particles {
		if p.Kind == particleModel {
			return compiledModel{}, xsderrors.InternalInvariant("xs:all content model holds a model group particle", nil)
		}
		if p.Occurs.Min > 0 {
			required = true
		}
		terms = append(terms, compiledAllTerm{
			Particle: p,
			Required: p.Occurs.Min > 0,
		})
	}
	allBitLen, err := checkedSchemaUint32((len(terms)+63)/64, "xs:all term limit exceeded")
	if err != nil {
		return compiledModel{}, err
	}
	return compiledModel{
		Kind:      compiledModelAll,
		All:       terms,
		AllBitLen: allBitLen,
		Empty:     model.Occurs.Min == 0 || !required,
	}, nil
}

func (c *contentModelCompiler) checkPairwiseUPA(particles []contentParticle) error {
	needsCheck, err := c.particlesNeedUPACheck(particles)
	if err != nil {
		return err
	}
	if !needsCheck {
		return nil
	}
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
	return upaViolation(c.rt, c.typeLabel, c.analysis.declaredNameOverlap(overlap))
}

// compile builds the automaton of model, the execution model of id.
func (b *dfaBuilder) compile(id contentModelID, model contentModelNode) (compiledModel, error) {
	if err := b.c.work.spend(1); err != nil {
		return compiledModel{}, err
	}
	root, err := b.groupNode(id, model)
	if err != nil {
		return compiledModel{}, err
	}
	start, err := b.rootStartEntries(root)
	if err != nil {
		return compiledModel{}, err
	}
	if followErr := b.appendRootEndFollows(root.Last); followErr != nil {
		return compiledModel{}, followErr
	}
	if normalizeErr := b.normalizeFollows(); normalizeErr != nil {
		return compiledModel{}, normalizeErr
	}
	startID, err := b.stateID(start)
	if err != nil {
		return compiledModel{}, err
	}
	if err := b.compileSourceRows(); err != nil {
		return compiledModel{}, err
	}
	if err := b.checkUPA(); err != nil {
		return compiledModel{}, err
	}
	return b.compileDeterministicModel(startID)
}

func (b *dfaBuilder) rootStartEntries(root dfaNode) ([]dfaStateEntry, error) {
	start := make([]dfaStateEntry, 0, len(root.First)+1)
	for _, pos := range root.First {
		start = append(start, dfaStateEntry{Pos: pos})
	}
	if !root.Nullable {
		return start, nil
	}
	if err := b.c.work.spend(1); err != nil {
		return nil, err
	}
	return append(start, dfaStateEntry{Pos: dfaEndPos}), nil
}

func (b *dfaBuilder) appendRootEndFollows(last []dfaEntry) error {
	if len(last) == 0 {
		return nil
	}
	end, err := b.follow.rootEndSet()
	if err != nil {
		return err
	}
	for _, tail := range last {
		if err := b.c.work.spend(len(tail.Guards) + len(tail.Actions) + 1); err != nil {
			return err
		}
		if err := b.follow.add(tail.Pos, tail.Guards, tail.Actions, end); err != nil {
			return err
		}
	}
	return nil
}

// compileSourceRows admits the states the row of each admitted state leads
// to, charging each row, and builds the rows once every state is admitted. A
// content model that stops at a limit while its states are admitted has
// therefore allocated no row.
func (b *dfaBuilder) compileSourceRows() error {
	edges, accepts := 0, 0
	// row appends the key of each state it admits, so keys grows under the
	// loop.
	state := 0
	for state < len(b.keys) {
		if err := b.c.work.spend(1); err != nil {
			return err
		}
		b.rowEntries = decodeDFAStateKey(b.rowEntries[:0], b.keys[state])
		rowEdges, err := b.row(b.rowEntries)
		if err != nil {
			return err
		}
		edges += rowEdges
		accepts += len(b.rowEntries) - rowEdges
		state++
	}
	return b.buildSourceRows(edges, accepts)
}

// row charges the row of a state with entries, a step and its prefix
// for each entry and for each edge what followStateID charges, admits the
// state each edge leads to, and returns the number of edges. entries must not
// be the follow table's storage: admitting a state materializes into it.
func (b *dfaBuilder) row(entries []dfaStateEntry) (int, error) {
	edges := 0
	for _, e := range entries {
		if err := b.c.work.spend(b.follow.prefixes[e.Prefix].len() + 1); err != nil {
			return 0, err
		}
		if e.Pos == dfaEndPos {
			continue
		}
		if e.Pos < 0 || e.Pos >= len(b.positions) {
			return 0, xsderrors.InternalInvariant("content model DFA references invalid position", nil)
		}
		if _, err := b.followStateID(e.Pos); err != nil {
			return 0, err
		}
		edges++
	}
	return edges, nil
}

// buildSourceRows builds the row of every state from its key: an accept for
// each entry at dfaEndPos and an edge for each other entry, to the follow
// state row admitted for its position. The rows share one array of the given
// number of edges and one of the given number of accepts.
func (b *dfaBuilder) buildSourceRows(edges, accepts int) error {
	b.rows = make([]dfaSourceRow, len(b.keys))
	rowEdges := make([]dfaSourceEdge, 0, edges)
	rowAccepts := make([]dfaAccept, 0, accepts)
	for state, key := range b.keys {
		firstEdge, firstAccept := len(rowEdges), len(rowAccepts)
		b.rowEntries = decodeDFAStateKey(b.rowEntries[:0], key)
		for _, e := range b.rowEntries {
			p := b.follow.prefixes[e.Prefix]
			if e.Pos == dfaEndPos {
				rowAccepts = append(rowAccepts, dfaAccept{Guards: p.guards})
				continue
			}
			to, ok := b.follow.state(e.Pos)
			if !ok {
				return xsderrors.InternalInvariant("content model DFA position has no follow state", nil)
			}
			rowEdges = append(rowEdges, dfaSourceEdge{
				Particle: b.positions[e.Pos],
				Guards:   p.guards,
				Actions:  p.actions,
				To:       to,
				Pos:      e.Pos,
			})
		}
		b.rows[state] = dfaSourceRow{
			Edges:  rowEdges[firstEdge:len(rowEdges):len(rowEdges)],
			Accept: rowAccepts[firstAccept:len(rowAccepts):len(rowAccepts)],
		}
	}
	return nil
}

func (b *dfaBuilder) stateID(entries []dfaStateEntry) (uint32, error) {
	if err := b.spendDFAEntries(entries); err != nil {
		return 0, err
	}
	return b.internState(b.follow.normalize(slices.Clone(entries)))
}

// followStateID returns the state of the follow set of pos. The reference
// that creates the follow class admits the set as a state and is charged the
// whole set. A later reference reads the state from the class and costs its
// row one edge, so it is charged the set up to dfaSourceEdgeSteps. Rows are
// built in state order, so which reference creates a class, and the step at
// which a limit is met, depend on the model alone.
//
//nolint:unparam // row admits the state and reads only the error; buildSourceRows reads the state from its class once every state is admitted.
func (b *dfaBuilder) followStateID(pos int) (uint32, error) {
	ref, err := b.follow.class(pos)
	if err != nil {
		return 0, err
	}
	if !ref.created {
		if spendErr := b.c.work.spend(min(ref.class.charge, dfaSourceEdgeSteps)); spendErr != nil {
			return 0, spendErr
		}
		if !ref.class.state.known {
			return 0, xsderrors.InternalInvariant("content model follow class has no state", nil)
		}
		return ref.class.state.id, nil
	}
	if spendErr := b.c.work.spend(ref.class.charge); spendErr != nil {
		return 0, spendErr
	}
	id, err := b.internState(ref.entries)
	if err != nil {
		return 0, err
	}
	ref.class.state = cachedID{id: id, known: true}
	return id, nil
}

// internState returns the state of entries, which must be normalized,
// admitting it if it is new. A queued state keeps only its key.
func (b *dfaBuilder) internState(entries []dfaStateEntry) (uint32, error) {
	b.key = appendDFAStateKey(b.key[:0], entries)
	if id, ok := b.states[string(b.key)]; ok {
		return id, nil
	}
	if len(b.states) >= b.limit {
		return 0, errContentModelStateLimit
	}
	id, err := checkedSchemaUint32(len(b.states), "content model DFA state limit exceeded")
	if err != nil {
		return 0, err
	}
	key := string(b.key)
	b.states[key] = id
	b.keys = append(b.keys, key)
	return id, nil
}

func (b *dfaBuilder) spendDFAEntries(entries []dfaStateEntry) error {
	if err := b.c.work.spend(len(entries) + 1); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := b.c.work.spend(b.follow.prefixes[entry.Prefix].len()); err != nil {
			return err
		}
	}
	return nil
}

func (b *dfaBuilder) modelNode(id contentModelID) (dfaNode, error) {
	if err := b.c.work.spend(1); err != nil {
		return dfaNode{}, err
	}
	model, ok := contentModelByID(b.c.rt.Models, id)
	if !ok {
		return dfaNode{}, xsderrors.InternalInvariant("content model DFA references missing content model", nil)
	}
	return b.groupNode(id, model)
}

func (b *dfaBuilder) groupNode(id contentModelID, model contentModelNode) (dfaNode, error) {
	var (
		node dfaNode
		err  error
	)
	if model.Occurs.Repeats() {
		b.repeatedGroups++
		defer func() { b.repeatedGroups-- }()
	}
	switch model.Kind {
	case modelEmpty:
		node.Nullable = true
	case modelSequence:
		node, err = b.sequenceNode(model.Particles)
		if err != nil {
			return dfaNode{}, err
		}
	case modelChoice:
		node, err = b.choiceNode(id, model.Particles)
		if err != nil {
			return dfaNode{}, err
		}
	case modelAll:
		return dfaNode{}, xsderrors.InternalInvariant("xs:all content model is nested in a model group", nil)
	default:
		return dfaNode{}, xsderrors.InternalInvariant("content model has unknown kind", nil)
	}
	return b.repeat(node, model.Occurs)
}

// sequenceNode and choiceNode charge each child the lengths of the
// accumulated and child entry sets and of the child's counter set. Leaves
// take positions in particle order, so a child's entries follow every earlier
// sibling's and the union of sibling sets is their concatenation. A repeat
// takes its counter slot after its child is built (repeatMultiple), so a
// child's counters follow every earlier sibling's too and counter sets
// concatenate the same way.
func (b *dfaBuilder) sequenceNode(particles []contentParticle) (dfaNode, error) {
	node := dfaNode{Nullable: true}
	var first dfaSetUnion[int]
	var last dfaSetUnion[dfaEntry]
	var counters dfaSetUnion[uint32]
	for i, particle := range particles {
		leaves := 0
		for b.leafSetsFull() && leaves < leafSetChunk && i+leaves < len(particles) && particles[i+leaves].leaf() {
			leaves++
		}
		child, err := b.particleNode(particle, leaves)
		if err != nil {
			return dfaNode{}, err
		}
		if spendErr := b.c.work.spend(len(node.First) + len(node.Last) + len(child.First) + len(child.Last) + len(child.Counters)); spendErr != nil {
			return dfaNode{}, spendErr
		}
		if err := b.addFollows(node.Last, child.First); err != nil {
			return dfaNode{}, err
		}
		node = concatNode(node, child, &first, &last)
		node.Counters = counters.add(child.Counters)
	}
	return node, nil
}

// concatNode returns the entry sets and nullability of node followed by
// child; first and last accumulate node's entry sets.
func concatNode(node, child dfaNode, first *dfaSetUnion[int], last *dfaSetUnion[dfaEntry]) dfaNode {
	if node.Nullable {
		node.First = first.add(child.First)
	}
	if child.Nullable {
		node.Last = last.add(child.Last)
	} else {
		node.Last = last.reset(child.Last)
	}
	node.Nullable = node.Nullable && child.Nullable
	return node
}

//nolint:gocognit // The run of leaves is counted here, where particleNode charges each particle read; a helper would read the list uncharged.
func (b *dfaBuilder) choiceNode(id contentModelID, particles []contentParticle) (dfaNode, error) {
	var node dfaNode
	var first dfaSetUnion[int]
	var last dfaSetUnion[dfaEntry]
	var counters dfaSetUnion[uint32]
	for i, particle := range particles {
		leaves := 0
		for b.leafSetsFull() && leaves < leafSetChunk && i+leaves < len(particles) && particles[i+leaves].leaf() {
			leaves++
		}
		child, err := b.particleNode(particle, leaves)
		if err != nil {
			return dfaNode{}, err
		}
		if err := b.c.work.spend(len(node.First) + len(node.Last) + len(child.First) + len(child.Last) + len(child.Counters)); err != nil {
			return dfaNode{}, err
		}
		node.First = first.add(child.First)
		node.Last = last.add(child.Last)
		node.Counters = counters.add(child.Counters)
		node.Nullable = node.Nullable || child.Nullable
	}
	if node.Nullable || len(node.First) != 0 {
		return node, nil
	}
	return b.choiceWithoutBranchesNode(id)
}

// choiceWithoutBranchesNode gives a choice without branches a position of its
// own (I-052 of docs/spec/INTERPRETATIONS.md) with a transition of its own
// (dfaTransitionKey). compileDeterministicModel removes its edges before
// validation can take them.
func (b *dfaBuilder) choiceWithoutBranchesNode(id contentModelID) (dfaNode, error) {
	if err := b.c.work.spend(2); err != nil {
		return dfaNode{}, err
	}
	b.emptyChoices = true
	return b.leaf(modelParticle(id, occurrence{Min: 1, Max: 1}), 1), nil
}

// dfaSetUnion accumulates the union of normalized position, entry or counter
// sets, each holding only positions or slots above those of the sets before
// it. It shares the first set until a second joins it, then appends to a
// buffer it owns, so a shared set is never modified. The sets it returns have
// no spare capacity, so appending to one copies it instead of writing into
// the buffer.
type dfaSetUnion[E any] struct {
	elems []E
	owned bool
}

func (u *dfaSetUnion[E]) add(elems []E) []E {
	switch {
	case len(elems) == 0:
	case len(u.elems) == 0:
		u.elems = elems
		u.owned = false
	case !u.owned:
		u.elems = append(make([]E, 0, len(u.elems)+len(elems)), u.elems...)
		u.elems = append(u.elems, elems...)
		u.owned = true
	default:
		u.elems = append(u.elems, elems...)
	}
	return slices.Clip(u.elems)
}

func (u *dfaSetUnion[E]) reset(elems []E) []E {
	u.elems = elems
	u.owned = false
	return slices.Clip(elems)
}

// particleNode builds the node of p. leaves is how many leaves, p first, its
// group makes next, up to leafSetChunk; it is read when p is a leaf that
// finds leafSets full.
func (b *dfaBuilder) particleNode(p contentParticle, leaves int) (dfaNode, error) {
	if err := b.c.work.spend(1); err != nil {
		return dfaNode{}, err
	}
	var node dfaNode
	switch p.Kind {
	case particleElement, particleWildcard:
		if err := b.c.work.spend(2); err != nil {
			return dfaNode{}, err
		}
		node = b.leaf(p, leaves)
	case particleModel:
		child, positioned, err := b.groupParticleNode(p)
		if err != nil || !positioned {
			return child, err
		}
		node = child
	default:
		return dfaNode{}, xsderrors.InternalInvariant("content model particle has unknown kind", nil)
	}
	return b.repeat(node, p.Occurs)
}

// groupParticleNode returns the node of the group p names, before p's
// occurrence applies, and whether that occurrence still applies: a group
// that matches only the empty sequence, and a choice without branches outside
// every repeated group, are complete nodes.
func (b *dfaBuilder) groupParticleNode(p contentParticle) (dfaNode, bool, error) {
	empty, optional, err := b.c.choiceWithoutBranches(p)
	if err != nil {
		return dfaNode{}, false, err
	}
	termless := false
	if !empty {
		termless, err = b.c.groupTermless(p.Model)
	}
	switch {
	case err != nil:
		return dfaNode{}, false, err
	case optional, termless:
		return dfaNode{Nullable: true}, false, nil
	case empty && b.repeatedGroups == 0:
		node, nodeErr := b.choiceWithoutBranchesNode(p.Model)
		return node, false, nodeErr
	}
	node, err := b.particleModelNode(p)
	return node, true, err
}

func (b *dfaBuilder) particleModelNode(p contentParticle) (dfaNode, error) {
	if p.Occurs.Repeats() {
		b.repeatedGroups++
		defer func() { b.repeatedGroups-- }()
	}
	return b.modelNode(p.Model)
}

// leaf gives p a position. When leafSets is full it starts a chunk for
// leaves leaves, this one first.
func (b *dfaBuilder) leaf(p contentParticle, leaves int) dfaNode {
	pos := len(b.positions)
	b.positions = appendDoubling(b.positions, p)
	b.follow.addPosition()
	if b.leafSetsFull() {
		b.leafSets = make([]dfaLeafSets, 0, leaves)
	}
	b.leafSets = append(b.leafSets, dfaLeafSets{last: [1]dfaEntry{{Pos: pos}}, first: [1]int{pos}})
	sets := &b.leafSets[len(b.leafSets)-1]
	return dfaNode{First: sets.first[:], Last: sets.last[:]}
}

func (b *dfaBuilder) leafSetsFull() bool { return len(b.leafSets) == cap(b.leafSets) }

// dfaLeafSets holds the one-entry first and last sets of a leaf.
type dfaLeafSets struct {
	last  [1]dfaEntry
	first [1]int
}

// leafSetChunk is the most leaves whose sets share one allocation. A chunk
// is as long as the run of leaf particles that starts at its first leaf, up
// to this many, and every number of dfaLeafSets up to eight fills an
// allocator size class on 32-bit and 64-bit platforms, so the chunks
// allocate the bytes their leaves would one by one.
const leafSetChunk = 8

// leaf reports whether particleNode makes a leaf of p.
func (p contentParticle) leaf() bool {
	return p.Kind == particleElement || p.Kind == particleWildcard
}

// addFollows makes every tail followed by every position of first.
func (b *dfaBuilder) addFollows(tails []dfaEntry, first []int) error {
	if len(tails) == 0 || len(first) == 0 {
		return nil
	}
	set, err := b.follow.addSet(first)
	if err != nil {
		return err
	}
	for _, tail := range tails {
		if err := b.spendFollowPairs(len(tail.Guards)+len(tail.Actions), set); err != nil {
			return err
		}
		if err := b.follow.add(tail.Pos, tail.Guards, tail.Actions, set); err != nil {
			return err
		}
	}
	return nil
}

// spendFollowPairs charges, for each position of set, one step plus prefix,
// the number of guards and actions the tail adds to that follow entry.
func (b *dfaBuilder) spendFollowPairs(prefix int, set uint32) error {
	return b.c.work.spendProduct(b.follow.setLen(set), prefix+1)
}

func (b *dfaBuilder) repeat(child dfaNode, occurs occurrence) (dfaNode, error) {
	if err := b.c.work.spend(1); err != nil {
		return dfaNode{}, err
	}
	if occurs.IsAbsent() {
		return dfaNode{Nullable: true}, nil
	}
	if occurs.IsExactlyOne() {
		return child, nil
	}
	return b.repeatMultiple(child, occurs)
}

func (b *dfaBuilder) repeatMultiple(child dfaNode, occurs occurrence) (dfaNode, error) {
	if err := b.c.work.spend(len(child.First) + len(child.Last) + len(child.Counters)); err != nil {
		return dfaNode{}, err
	}
	counter, err := b.repeatCounter(occurs)
	if err != nil {
		return dfaNode{}, err
	}
	last, err := b.repeatLastEntries(child, occurs, counter)
	if err != nil {
		return dfaNode{}, err
	}
	if occurs.Repeats() {
		if err := b.addRepeatLoopFollows(child, occurs, counter); err != nil {
			return dfaNode{}, err
		}
	}
	return dfaNode{
		First:    child.First,
		Last:     normalizeDFAEntries(last),
		Counters: repeatCounterSet(child.Counters, counter),
		Nullable: occurs.Min == 0 || child.Nullable,
	}, nil
}

type dfaRepeatCounter struct {
	slot   uint32
	active bool
}

func (b *dfaBuilder) repeatCounter(occurs occurrence) (dfaRepeatCounter, error) {
	slot := -1
	if repeatNeedsCounter(occurs) {
		slot = int(b.newCounter())
	}
	if slot < 0 {
		return dfaRepeatCounter{slot: ^uint32(0)}, nil
	}
	self, err := checkedSchemaUint32(slot, "content model counter limit exceeded")
	return dfaRepeatCounter{slot: self, active: true}, err
}

// repeatCounterSet returns child with the repeat's own counter, whose slot
// is above every slot of child because the repeat takes it after child is
// built.
func repeatCounterSet(child []uint32, counter dfaRepeatCounter) []uint32 {
	if !counter.active {
		return child
	}
	return append(slices.Clip(child), counter.slot)
}

func (b *dfaBuilder) repeatLastEntries(child dfaNode, occurs occurrence, counter dfaRepeatCounter) ([]dfaEntry, error) {
	var exitGuards []compiledGuard
	var exitActions []compiledAction
	if counter.active {
		if occurs.Min > 0 && !child.Nullable {
			exitGuards = append(exitGuards, compiledGuard{Slot: counter.slot, N: occurs.Min, Kind: compiledGuardExitMin})
		}
		exitActions = append(exitActions, compiledAction{Slot: counter.slot, Kind: compiledActionInc})
	}
	var last []dfaEntry
	for _, tail := range child.Last {
		if err := b.c.work.spend(len(tail.Guards) + len(exitGuards) + len(tail.Actions) + len(exitActions) + 1); err != nil {
			return nil, err
		}
		last = append(last, dfaEntry{
			Pos:     tail.Pos,
			Guards:  appendGuards(tail.Guards, exitGuards),
			Actions: appendActions(tail.Actions, exitActions),
		})
	}
	return last, nil
}

func (b *dfaBuilder) addRepeatLoopFollows(child dfaNode, occurs occurrence, counter dfaRepeatCounter) error {
	if len(child.Last) == 0 || len(child.First) == 0 {
		return nil
	}
	set, err := b.follow.addSet(child.First)
	if err != nil {
		return err
	}
	for _, tail := range child.Last {
		if err := b.addRepeatLoopFollow(tail, set, child.Counters, occurs, counter); err != nil {
			return err
		}
	}
	return nil
}

func (b *dfaBuilder) addRepeatLoopFollow(tail dfaEntry, set uint32, childCounters []uint32, occurs occurrence, counter dfaRepeatCounter) error {
	extraGuards := 0
	if counter.active && !occurs.Unbounded {
		extraGuards = 1
	}
	extraActions := len(childCounters)
	if counter.active {
		extraActions++
		if slices.Contains(childCounters, counter.slot) {
			extraActions--
		}
	}
	if err := b.spendFollowPairs(len(tail.Guards)+extraGuards+len(tail.Actions)+extraActions, set); err != nil {
		return err
	}
	guards := tail.Guards
	if counter.active && !occurs.Unbounded {
		guards = appendGuards(guards, []compiledGuard{{Slot: counter.slot, N: occurs.Max, Kind: compiledGuardLoopMax}})
	}
	actions := slices.Clone(tail.Actions)
	if counter.active {
		actions = append(actions, compiledAction{Slot: counter.slot, Kind: compiledActionInc})
	}
	actions = append(actions, resetActions(childCounters, counter.slot)...)
	return b.follow.add(tail.Pos, guards, actions, set)
}

func repeatNeedsCounter(occurs occurrence) bool {
	if occurs.Min > 1 {
		return true
	}
	return !occurs.Unbounded && occurs.Max > 1
}

func (b *dfaBuilder) newCounter() uint32 {
	slot := b.counters
	b.counters++
	return slot
}

// normalizeFollows charges normalizing every follow set; followStateID
// materializes each set when a row first reaches it.
func (b *dfaBuilder) normalizeFollows() error {
	return b.follow.chargeNormalization(b.c.work.spend)
}

func (b *dfaBuilder) checkUPA() error {
	for _, row := range b.rows {
		needsCheck, err := b.c.sourceRowNeedsUPACheck(row)
		if err != nil {
			return err
		}
		if !needsCheck {
			continue
		}
		if err := b.checkSourceRowUPA(row); err != nil {
			return err
		}
	}
	return nil
}

func (b *dfaBuilder) checkSourceRowUPA(row dfaSourceRow) error {
	edges, err := withoutEmptyChoices(b.c, row.Edges, func(edge dfaSourceEdge) contentParticle { return edge.Particle })
	if err != nil {
		return err
	}
	for i, edge := range edges {
		for j := i + 1; j < len(edges); j++ {
			if err := b.checkSourceEdgePairUPA(edge, edges[j]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *dfaBuilder) checkSourceEdgePairUPA(a, next dfaSourceEdge) error {
	if err := b.c.work.spend(1); err != nil {
		return err
	}
	if a.Pos == next.Pos {
		return nil
	}
	particles, overlap, err := b.c.analysis.Overlap(a.Particle, next.Particle)
	if err != nil || !overlap {
		return err
	}
	if err := b.c.work.spendProduct(len(a.Guards), len(next.Guards)); err != nil {
		return err
	}
	if err := b.c.work.spendProduct(len(next.Guards), len(a.Guards)); err != nil {
		return err
	}
	if countingException(a, next) {
		return nil
	}
	return b.c.upaError(particles)
}

func (c *contentModelCompiler) sourceRowNeedsUPACheck(row dfaSourceRow) (bool, error) {
	return c.particleSetNeedsUPACheck(len(row.Edges), func(index int) contentParticle {
		return row.Edges[index].Particle
	})
}

func canFlattenSingleParticleModel(modelOccurs, particleOccurs occurrence) bool {
	return occurrenceProductRepresentable(modelOccurs, particleOccurs) &&
		(modelOccurs.IsExactlyOne() ||
			particleOccurs.Min == 0 ||
			particleOccurs.IsExactlyOne() ||
			(particleOccurs.Unbounded && (modelOccurs.Min > 0 || particleOccurs.Min == 1)) ||
			(!modelOccurs.Unbounded && modelOccurs.Min == modelOccurs.Max))
}

func occurrenceProductRepresentable(a, b occurrence) bool {
	const maxUint32 = ^uint32(0)
	if a.Min != 0 && b.Min > maxUint32/a.Min {
		return false
	}
	if a.Unbounded || b.Unbounded {
		return true
	}
	return a.Max == 0 || b.Max <= maxUint32/a.Max
}
