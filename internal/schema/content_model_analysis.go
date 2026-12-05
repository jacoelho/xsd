package schema

import (
	"github.com/jacoelho/xsd/xsderrors"
)

// contentModelAnalysis is the bounded owner of content-model emptiability,
// count-range, continuation, start-set, termless, substitution-name, and
// particle-overlap facts.
// Facts are memoized per model and shared by every root that reads them;
// verdicts are not.
type contentModelAnalysis struct {
	rt        *schemaBuild
	models    *restrictionModelView
	work      contentModelWork
	names     map[ElementID]particleAcceptedNames
	emptiable map[contentModelID]bool
	ranges    map[contentModelID]countRange
	emptyPath map[contentModelID]bool
	rangePath map[contentModelID]bool

	continuations     map[contentModelID][]contentParticle
	continuationPath  map[contentModelID]bool
	continuationIndex map[contentParticle]struct{}

	starts   map[contentModelID]modelStartSet
	termless map[contentModelID]termlessFact

	wildcards map[contentModelID]modelWildcards

	// heads holds, by element, the charged name of each element without
	// substitution members; such elements get no names entry.
	heads []acceptedHead
}

func (a *contentModelAnalysis) contentModel(id contentModelID) (contentModelNode, bool) {
	if a.models != nil {
		return a.models.model(id)
	}
	if !validContentModelID(id, len(a.rt.Models)) {
		return contentModelNode{}, false
	}
	// Analysis borrows model children without mutation, just like its private
	// restriction view; defensive copies belong to component read boundaries.
	return a.rt.Models[id], true
}

// particleAcceptedNames holds the names an element particle accepts: its own
// and those of its effective substitution members. An element without
// substitution members has the head-only form: it accepts head and holds no
// set. Otherwise ordered is sorted by expanded name, so the name a Unique
// Particle Attribution diagnostic reports is the first overlapping name in
// that order.
type particleAcceptedNames struct {
	byName   map[QName]struct{}
	ordered  []QName
	head     QName
	headOnly bool
}

func headOnlyAcceptedNames(name QName) particleAcceptedNames {
	return particleAcceptedNames{head: name, headOnly: true}
}

type acceptedHead struct {
	name    QName
	charged bool
}

func (n *particleAcceptedNames) accepts(name QName) bool {
	if n.headOnly {
		return name == n.head
	}
	_, ok := n.byName[name]
	return ok
}

// list returns the accepted names in order, using one for an element that
// accepts head alone.
func (n *particleAcceptedNames) list(one *[1]QName) []QName {
	if n.headOnly {
		one[0] = n.head
		return one[:]
	}
	return n.ordered
}

// newContentModelAnalysis creates a reusable bounded analysis context.
func newContentModelAnalysis(rt *schemaBuild, work contentModelWork) *contentModelAnalysis {
	return &contentModelAnalysis{
		rt:        rt,
		work:      work,
		names:     make(map[ElementID]particleAcceptedNames),
		emptiable: make(map[contentModelID]bool),
		ranges:    make(map[contentModelID]countRange),
		emptyPath: make(map[contentModelID]bool),
		rangePath: make(map[contentModelID]bool),

		continuations:     make(map[contentModelID][]contentParticle),
		continuationPath:  make(map[contentModelID]bool),
		continuationIndex: make(map[contentParticle]struct{}),
	}
}

// ModelEmptiable reports whether a model accepts an empty sequence, charging
// and memoizing every nested-model derivation.
func (a *contentModelAnalysis) ModelEmptiable(id contentModelID) (bool, error) {
	if id == noContentModel {
		return true, nil
	}
	return a.cachedModelEmptiable(id)
}

// countRange is the number of elements in the sequences a term matches. A
// term that matches no sequence, such as a choice that must occur and has no
// member that matches one (I-042 in docs/spec/INTERPRETATIONS.md), has no
// count: it adds no alternative to a choice, and a sequence that must hold it
// matches nothing.
type countRange struct {
	counts  occurrence
	nothing bool
}

// subsetOf reports whether every count of r is a count of base.
func (r countRange) subsetOf(base countRange) bool {
	if r.nothing {
		return true
	}
	return !base.nothing && occurrenceRangeSubset(r.counts, base.counts)
}

func (r countRange) emptiable() bool {
	return !r.nothing && r.counts.Min == 0
}

func (r countRange) repeated(occurs occurrence) countRange {
	if r.nothing {
		if occurs.Min != 0 {
			return countRange{nothing: true}
		}
		occurs = occurrence{}
	}
	return countRange{counts: multiplyOccurrence(r.counts, occurs)}
}

// ModelCountRange derives the number of elements a model can consume,
// charging and memoizing every nested-model derivation.
func (a *contentModelAnalysis) ModelCountRange(id contentModelID) (countRange, error) {
	if id == noContentModel {
		return countRange{}, nil
	}
	return a.cachedModelCountRange(id)
}

// ParticleCountRange derives the number of elements p can consume, charging
// and memoizing every nested-model derivation.
func (a *contentModelAnalysis) ParticleCountRange(p contentParticle) (countRange, error) {
	if err := a.work(1); err != nil {
		return countRange{}, err
	}
	var term countRange
	switch p.Kind {
	case particleElement, particleWildcard:
		term = countRange{counts: occurrence{Min: 1, Max: 1}}
	case particleModel:
		var err error
		term, err = a.ModelCountRange(p.Model)
		if err != nil {
			return countRange{}, err
		}
	default:
		return countRange{}, xsderrors.InternalInvariant("content model count analysis references invalid particle kind", nil)
	}
	return term.repeated(p.Occurs), nil
}

func (a *contentModelAnalysis) cachedModelCountRange(id contentModelID) (countRange, error) {
	if result, ok := a.ranges[id]; ok {
		return result, nil
	}
	if a.rangePath[id] {
		return countRange{}, xsderrors.InternalInvariant("content model count analysis contains a cycle", nil)
	}
	if err := a.work(1); err != nil {
		return countRange{}, err
	}
	model, ok := a.contentModel(id)
	if !ok {
		return countRange{}, xsderrors.InternalInvariant("content model count analysis references missing content model", nil)
	}
	a.rangePath[id] = true
	defer delete(a.rangePath, id)
	term, err := a.modelTerm(id, model)
	if err != nil {
		return countRange{}, err
	}
	result := term.repeated(model.Occurs)
	a.ranges[id] = result
	return result, nil
}

func (a *contentModelAnalysis) modelTerm(id contentModelID, model contentModelNode) (countRange, error) {
	if a.models != nil {
		if term, ok := a.models.term(id); ok {
			return term, nil
		}
	}
	return a.modelTermCountRange(model)
}

func (a *contentModelAnalysis) modelTermCountRange(model contentModelNode) (countRange, error) {
	switch model.Kind {
	case modelEmpty:
		return countRange{}, nil
	case modelSequence, modelAll:
		return a.sequenceCountRange(model.Particles)
	case modelChoice:
		return a.choiceCountRange(model.Particles)
	default:
		return countRange{}, xsderrors.InternalInvariant("content model count analysis references invalid model kind", nil)
	}
}

func (a *contentModelAnalysis) sequenceCountRange(particles []contentParticle) (countRange, error) {
	var result countRange
	for _, particle := range particles {
		child, err := a.ParticleCountRange(particle)
		if err != nil {
			return countRange{}, err
		}
		result.nothing = result.nothing || child.nothing
		result.counts = addOccurrenceRanges(result.counts, child.counts)
	}
	return result, nil
}

func (a *contentModelAnalysis) choiceCountRange(particles []contentParticle) (countRange, error) {
	result := countRange{nothing: true}
	for _, particle := range particles {
		child, err := a.ParticleCountRange(particle)
		if err != nil {
			return countRange{}, err
		}
		switch {
		case child.nothing:
		case result.nothing:
			result = child
		default:
			result.counts = unionOccurrenceRanges(result.counts, child.counts)
		}
	}
	return result, nil
}

// particleOverlap is a pair of element or wildcard particles that accept a
// common element name: left and right are the terms the compared particles
// start with, in the order they were compared, and name is the first common
// name in expanded-name order, the zero QName when both are wildcards.
type particleOverlap struct {
	left  contentParticle
	right contentParticle
	name  QName
}

func (o particleOverlap) swapped() particleOverlap {
	return particleOverlap{left: o.right, right: o.left, name: o.name}
}

// Overlap reports the element or wildcard terms that left and right start
// with and that accept a common element name.
func (a *contentModelAnalysis) Overlap(left, right contentParticle) (particleOverlap, bool, error) {
	if err := a.work(1); err != nil {
		return particleOverlap{}, false, err
	}
	switch {
	case left.Kind == particleModel:
		return a.modelStartOverlap(left.Model, right)
	case right.Kind == particleModel:
		overlap, ok, err := a.modelStartOverlap(right.Model, left)
		return overlap.swapped(), ok, err
	case left.Kind == particleWildcard && right.Kind == particleWildcard:
		return a.wildcardOverlap(left, right)
	default:
		return a.elementParticleOverlap(left, right)
	}
}

// declaredNameOverlap returns overlap reported by the declaration name of one
// of its element particles when the other particle accepts that name, so a
// diagnostic names a substitution-group member only when the two particles
// share no declaration name. It reads only the accepted names Overlap cached
// for the pair and spends no work, so reporting a violation cannot turn it
// into a limit failure.
func (a *contentModelAnalysis) declaredNameOverlap(overlap particleOverlap) particleOverlap {
	for _, pair := range [2][2]contentParticle{{overlap.left, overlap.right}, {overlap.right, overlap.left}} {
		if pair[0].Kind != particleElement {
			continue
		}
		name, ok := a.rt.ElementName(pair[0].Element)
		if ok && a.cachedParticleAccepts(pair[1], name) {
			overlap.name = name
			return overlap
		}
	}
	return overlap
}

// cachedParticleAccepts reports whether particle, one of a pair Overlap found
// to overlap, accepts name. Overlap resolved the pair, so the accepted names
// of an element are cached and a wildcard is in its table; it returned a build
// defect for a pair it could not resolve, which is why a miss here is not one.
func (a *contentModelAnalysis) cachedParticleAccepts(particle contentParticle, name QName) bool {
	switch particle.Kind {
	case particleElement:
		accepted, ok := a.cachedAcceptedNames(particle.Element)
		return ok && accepted.accepts(name)
	case particleWildcard:
		wildcard, ok := wildcardByID(a.rt.Wildcards, particle.Wildcard)
		return ok && wildcardAllowsNamespace(wildcard, name.namespace)
	case particleModel:
	}
	return false
}

func (a *contentModelAnalysis) wildcardOverlap(left, right contentParticle) (particleOverlap, bool, error) {
	leftWildcard, leftOK := wildcardByID(a.rt.Wildcards, left.Wildcard)
	rightWildcard, rightOK := wildcardByID(a.rt.Wildcards, right.Wildcard)
	if !leftOK || !rightOK {
		return particleOverlap{}, false, xsderrors.InternalInvariant("content model overlap analysis references missing wildcard", nil)
	}
	overlap, err := wildcardsOverlap(leftWildcard, rightWildcard, a.work)
	return particleOverlap{left: left, right: right}, overlap, err
}

func (a *contentModelAnalysis) elementParticleOverlap(left, right contentParticle) (particleOverlap, bool, error) {
	if left.Kind == particleElement {
		if name, ok, err := a.elementOverlap(left.Element, right); ok || err != nil {
			return particleOverlap{left: left, right: right, name: name}, ok, err
		}
	}
	if right.Kind == particleElement {
		name, ok, err := a.elementOverlap(right.Element, left)
		return particleOverlap{left: left, right: right, name: name}, ok, err
	}
	return particleOverlap{}, false, nil
}

func (a *contentModelAnalysis) modelStartOverlap(id contentModelID, particle contentParticle) (particleOverlap, bool, error) {
	model, ok := a.contentModel(id)
	if !ok {
		return particleOverlap{}, false, xsderrors.InternalInvariant("content model overlap analysis references missing content model", nil)
	}
	switch model.Kind {
	case modelAll, modelChoice, modelSequence:
	case modelEmpty:
		return particleOverlap{}, false, nil
	default:
		return particleOverlap{}, false, xsderrors.InternalInvariant("content model overlap analysis references invalid model kind", nil)
	}
	starts, err := a.modelStarts(id, model)
	if err != nil {
		return particleOverlap{}, false, err
	}
	for _, start := range starts {
		particles, overlap, err := a.Overlap(start, particle)
		if overlap || err != nil {
			return particles, overlap, err
		}
	}
	return particleOverlap{}, false, nil
}

func (a *contentModelAnalysis) elementOverlap(id ElementID, particle contentParticle) (QName, bool, error) {
	accepted, err := a.acceptedNames(id)
	if err != nil {
		return QName{}, false, err
	}
	switch particle.Kind {
	case particleElement:
		return a.acceptedElementOverlap(accepted, particle.Element)
	case particleWildcard:
		return a.acceptedWildcardOverlap(accepted, particle.Wildcard)
	case particleModel:
	}
	return QName{}, false, nil
}

func (a *contentModelAnalysis) acceptedElementOverlap(accepted particleAcceptedNames, id ElementID) (QName, bool, error) {
	other, err := a.acceptedNames(id)
	if err != nil {
		return QName{}, false, err
	}
	var one [1]QName
	for _, name := range accepted.list(&one) {
		if err := a.work(1); err != nil {
			return QName{}, false, err
		}
		if other.accepts(name) {
			return name, true, nil
		}
	}
	return QName{}, false, nil
}

func (a *contentModelAnalysis) acceptedWildcardOverlap(accepted particleAcceptedNames, id WildcardID) (QName, bool, error) {
	wildcard, ok := wildcardByID(a.rt.Wildcards, id)
	if !ok {
		return QName{}, false, xsderrors.InternalInvariant("content model overlap analysis references missing wildcard", nil)
	}
	var one [1]QName
	for _, name := range accepted.list(&one) {
		if err := a.work(1); err != nil {
			return QName{}, false, err
		}
		if wildcardAllowsNamespace(wildcard, name.namespace) {
			return name, true, nil
		}
	}
	return QName{}, false, nil
}

func (a *contentModelAnalysis) acceptedNames(id ElementID) (particleAcceptedNames, error) {
	if accepted, ok := a.cachedAcceptedNames(id); ok {
		return accepted, nil
	}
	name, ok := a.rt.ElementName(id)
	if !ok {
		return particleAcceptedNames{}, xsderrors.InternalInvariant("content model overlap analysis references missing element", nil)
	}
	if !a.rt.Substitutions.HasMembers(id) {
		return a.headAcceptedNames(id, name)
	}
	if err := a.work(1); err != nil {
		return particleAcceptedNames{}, err
	}
	accepted := particleAcceptedNames{
		ordered: []QName{name},
		byName:  map[QName]struct{}{name: {}},
	}
	collector := particleAcceptedNameCollector{analysis: a, accepted: &accepted, head: id}
	a.rt.Substitutions.forEachEntryByName(id, collector.collect)
	if collector.err != nil {
		return particleAcceptedNames{}, collector.err
	}
	copy(accepted.ordered, accepted.ordered[1:1+collector.before])
	accepted.ordered[collector.before] = name
	a.names[id] = accepted
	return accepted, nil
}

// headAcceptedNames returns the names of an element without substitution
// members, charging its one name on first use as a cached entry would be.
func (a *contentModelAnalysis) headAcceptedNames(id ElementID, name QName) (particleAcceptedNames, error) {
	if int(id) >= len(a.heads) {
		a.heads = append(a.heads, make([]acceptedHead, int(id)+1-len(a.heads))...)
	}
	if err := a.work(1); err != nil {
		return particleAcceptedNames{}, err
	}
	a.heads[id] = acceptedHead{name: name, charged: true}
	return headOnlyAcceptedNames(name), nil
}

// cachedAcceptedNames returns the accepted names of an element that
// acceptedNames has already resolved, without charging work.
func (a *contentModelAnalysis) cachedAcceptedNames(id ElementID) (particleAcceptedNames, bool) {
	if int(id) < len(a.heads) && a.heads[id].charged {
		return headOnlyAcceptedNames(a.heads[id].name), true
	}
	accepted, ok := a.names[id]
	return accepted, ok
}

type particleAcceptedNameCollector struct {
	err      error
	analysis *contentModelAnalysis
	accepted *particleAcceptedNames
	head     ElementID
	// before counts the collected members whose names sort before that of
	// head.
	before int
}

func (c *particleAcceptedNameCollector) collect(entry rawSubstitutionEntry) bool {
	c.err = c.analysis.work(1)
	if c.err != nil {
		return false
	}
	if !entry.effective {
		return true
	}
	if _, exists := c.accepted.byName[entry.name]; !exists {
		c.accepted.ordered = append(c.accepted.ordered, entry.name)
		c.accepted.byName[entry.name] = struct{}{}
		if !c.analysis.rt.Substitutions.namedBefore(c.head, entry.member) {
			c.before++
		}
	}
	return true
}

// ModelTermless reports whether model id holds no element, wildcard or choice
// without branches at any depth, so the empty sequence is the only one it
// matches and an automaton gives it no position. A model its own particles
// decide is cached nowhere; the answer for a model that holds only groups is
// cached, so a group shared by many paths is decided once.
func (a *contentModelAnalysis) ModelTermless(id contentModelID) (bool, error) {
	switch a.termless[id] {
	case modelTermless:
		return true, nil
	case modelHoldsTerms:
		return false, nil
	case termlessPending:
		return false, xsderrors.InternalInvariant("content model term analysis contains a cycle", nil)
	case termlessUnknown:
	}
	model, ok := a.contentModel(id)
	if !ok {
		return false, xsderrors.InternalInvariant("content model term analysis references missing content model", nil)
	}
	own, err := ownTerms(model)
	if err != nil {
		return false, err
	}
	if workErr := a.work(own.read + 1); workErr != nil || own.decided {
		return own.termless, workErr
	}
	if a.termless == nil {
		a.termless = make(map[contentModelID]termlessFact)
	}
	a.termless[id] = termlessPending
	result, err := a.allGroupsTermless(model.Particles)
	if err != nil {
		delete(a.termless, id)
		return false, err
	}
	a.termless[id] = modelHoldsTerms
	if result {
		a.termless[id] = modelTermless
	}
	return result, nil
}

// termlessFact is the cached ModelTermless answer for one model of groups;
// termlessPending marks a model whose answer is being derived.
type termlessFact uint8

const (
	termlessUnknown termlessFact = iota
	termlessPending
	modelTermless
	modelHoldsTerms
)

// ownTermsVerdict is what the particles of one model decide about
// ModelTermless: whether they decide it, its answer if they do, and the number
// of particles read, which the caller charges.
type ownTermsVerdict struct {
	termless bool
	decided  bool
	read     int
}

// ownTerms decides ModelTermless from the particles of model alone: a model
// without particles is termless unless it is a choice without branches, and a
// model holding an element or wildcard is not. A model of groups only is left
// undecided.
func ownTerms(model contentModelNode) (ownTermsVerdict, error) {
	switch model.Kind {
	case modelEmpty:
		return ownTermsVerdict{termless: true, decided: true}, nil
	case modelSequence, modelAll, modelChoice:
	default:
		return ownTermsVerdict{}, xsderrors.InternalInvariant("content model term analysis references invalid model kind", nil)
	}
	if len(model.Particles) == 0 {
		return ownTermsVerdict{termless: model.Kind != modelChoice, decided: true}, nil
	}
	for i, p := range model.Particles {
		if p.Kind != particleModel {
			return ownTermsVerdict{decided: true, read: i + 1}, nil
		}
	}
	return ownTermsVerdict{read: len(model.Particles)}, nil
}

func (a *contentModelAnalysis) allGroupsTermless(groups []contentParticle) (bool, error) {
	for _, group := range groups {
		termless, err := a.ModelTermless(group.Model)
		if err != nil || !termless {
			return false, err
		}
	}
	return true, nil
}

// ParticleEmptiable reports whether particle accepts an empty sequence,
// charging and memoizing every nested-model derivation.
func (a *contentModelAnalysis) ParticleEmptiable(particle contentParticle) (bool, error) {
	if err := a.work(1); err != nil {
		return false, err
	}
	switch particle.Kind {
	case particleElement, particleWildcard:
		return particle.Occurs.Min == 0, nil
	case particleModel:
		if particle.Occurs.Min == 0 {
			return true, nil
		}
		return a.ModelEmptiable(particle.Model)
	default:
		return false, xsderrors.InternalInvariant("content model emptiability analysis references invalid particle kind", nil)
	}
}

func (a *contentModelAnalysis) cachedModelEmptiable(id contentModelID) (bool, error) {
	if result, ok := a.emptiable[id]; ok {
		return result, nil
	}
	if a.emptyPath[id] {
		return false, xsderrors.InternalInvariant("content model emptiability analysis contains a cycle", nil)
	}
	model, ok := a.contentModel(id)
	if !ok {
		return false, xsderrors.InternalInvariant("content model emptiability analysis references missing content model", nil)
	}
	if err := a.work(1); err != nil {
		return false, err
	}
	a.emptyPath[id] = true
	defer delete(a.emptyPath, id)
	result, err := a.emptiableModel(id, model)
	if err != nil {
		return false, err
	}
	a.emptiable[id] = result
	return result, nil
}

func (a *contentModelAnalysis) emptiableModel(id contentModelID, model contentModelNode) (bool, error) {
	if a.models != nil {
		if term, ok := a.models.term(id); ok {
			return term.repeated(model.Occurs).emptiable(), nil
		}
	}
	return a.modelEmptiableValue(model)
}

func (a *contentModelAnalysis) modelEmptiableValue(model contentModelNode) (bool, error) {
	switch model.Kind {
	case modelEmpty:
		return true, nil
	case modelSequence, modelAll, modelChoice:
	default:
		return false, xsderrors.InternalInvariant("content model emptiability analysis references invalid model kind", nil)
	}
	if model.Occurs.Min == 0 {
		return true, nil
	}
	if model.Kind == modelChoice {
		return a.anyParticleEmptiable(model.Particles)
	}
	return a.allParticlesEmptiable(model.Particles)
}

func (a *contentModelAnalysis) allParticlesEmptiable(particles []contentParticle) (bool, error) {
	for _, particle := range particles {
		emptiable, err := a.ParticleEmptiable(particle)
		if err != nil {
			return false, err
		}
		if !emptiable {
			return false, nil
		}
	}
	return true, nil
}

func (a *contentModelAnalysis) anyParticleEmptiable(particles []contentParticle) (bool, error) {
	for _, particle := range particles {
		emptiable, err := a.ParticleEmptiable(particle)
		if err != nil {
			return false, err
		}
		if emptiable {
			return true, nil
		}
	}
	return false, nil
}
