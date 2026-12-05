package schema

import (
	"errors"

	"github.com/jacoelho/xsd/xsderrors"
)

// validateComplexRestrictionModels checks each complexContent restriction
// against its base in the scope of the derived type's definition. A
// simpleContent restriction is not checked here: its base is decided while it
// compiles (checkSimpleContentDerivationBase). The content models
// may be shared groups declared in other documents, so the derived type, not
// a model, names the violation.
func (c *compiler) validateComplexRestrictionModels() error {
	for id := range len(c.rt.ComplexTypes) {
		if err := c.validateComplexRestrictionModel(complexTypeID(id)); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) validateComplexRestrictionModel(id complexTypeID) (err error) {
	ct := c.rt.complexType(id)
	if ct.Derivation != derivationKindRestriction || ct.ContentKind.Simple() || baseIsUrType(&c.rt, ct) {
		return nil
	}
	baseID, ok := ct.Base.complexID()
	if !ok {
		return xsderrors.InternalInvariant("restricted complex type has a simple base", nil)
	}
	n := c.complexDefinitions[id].source.sourceNode()
	if n == nil {
		return xsderrors.InternalInvariant("restricted complex type has no source", nil)
	}
	scope, err := c.enterComponent(n)
	if err != nil {
		return err
	}
	defer scope.leave(&err)
	base := c.rt.complexType(baseID)
	return contentRestrictionCompileError(validateContentRestriction(
		&c.rt,
		base.Content,
		ct.Content,
		c.contentWork.spend,
		c.contentAnalysis,
	))
}

// contentRestrictionCompileError translates a content restriction check's
// failure. Only a contentRestrictionMismatchError is a violation of the
// schema: the check tries another mapping of a particle only on a mismatch,
// so any other plain failure would have cut that search short and is an
// internal invariant.
func contentRestrictionCompileError(err error) error {
	var diagnostic *xsderrors.Error
	switch {
	case err == nil:
		return nil
	case isContentRestrictionMismatch(err):
		return xsderrors.New(xsderrors.CodeSchemaContentModel, err.Error(), nil)
	case errors.As(err, &diagnostic):
		return err
	default:
		return xsderrors.InternalInvariant("", err)
	}
}

// contentRestrictionMismatchError reports a restriction relation that is valid
// to evaluate but not a subset of its base.
type contentRestrictionMismatchError struct {
	message string
}

func (e *contentRestrictionMismatchError) Error() string { return e.message }

func contentRestrictionMismatch(message string) error {
	return &contentRestrictionMismatchError{message: message}
}

func isContentRestrictionMismatch(err error) bool {
	_, ok := errors.AsType[*contentRestrictionMismatchError](err)
	return ok
}

type contentRestrictionValidator struct {
	rt        *schemaBuild
	analysis  *contentModelAnalysis
	wildcards map[contentModelID]bool
	work      *contentModelWorkState
}

type contentModelWorkState struct {
	spend contentModelWork
	err   error
}

// validateContentRestriction validates content-model restriction while
// charging every graph traversal and particle comparison to work.
//
// An empty derived {content type} is decided by Derivation Valid
// (Restriction, Complex) clause 5.3. Otherwise both operands have their actual substitution groups expanded
// and prescribed pointless groups removed before structural dispatch, and each
// case of the Particle Valid (Restriction) table applies its own occurrence
// range rule; no rule compares aggregate ranges. RecurseLax waives
// order only inside generated substitution choices or their flattened spans
// (I-005); explicit siblings keep their order. Matching is bounded and
// functional, with no permutation search. Comparison writes no replacement ID
// into build models or the caller's analysis caches, and a failure discards
// the temporary comparison view. Restriction never rewrites the derived
// particle; runtime cardinality comes from the admitted occurrence ranges.
func validateContentRestriction(
	rt *schemaBuild,
	baseID, derivedID contentModelID,
	work contentModelWork,
	analysis *contentModelAnalysis,
) error {
	validator := newContentRestrictionValidator(rt, work, analysis)
	err := validator.validateContentRestriction(baseID, derivedID)
	return validator.finish(err)
}

func newContentRestrictionValidator(
	rt *schemaBuild,
	work contentModelWork,
	analysis *contentModelAnalysis,
) contentRestrictionValidator {
	return contentRestrictionValidator{
		rt:        rt,
		analysis:  analysis,
		wildcards: make(map[contentModelID]bool),
		work:      &contentModelWorkState{spend: work},
	}
}

func (v contentRestrictionValidator) charge() error {
	return v.spend(1)
}

func (v contentRestrictionValidator) spend(steps int) error {
	if v.work.err == nil {
		v.work.err = v.work.spend(steps)
	}
	return v.work.err
}

func (v contentRestrictionValidator) finish(err error) error {
	if v.work.err != nil {
		return v.work.err
	}
	return err
}

func (v contentRestrictionValidator) validateContentRestriction(baseID, derivedID contentModelID) error {
	if baseID == noContentModel || derivedID == noContentModel {
		return newBuildDefect("content restriction references absent content model")
	}
	derived, err := v.requireContentModel(derivedID)
	if err != nil {
		return err
	}
	if derived.Kind == modelEmpty {
		return v.validateEmptyContentRestriction(baseID)
	}
	if baseID == derivedID {
		return nil
	}
	one := occurrence{Min: 1, Max: 1}
	return v.compareNormalizedRestriction(modelParticle(baseID, one), modelParticle(derivedID, one))
}

// validateEmptyContentRestriction decides an empty derived {content type} by
// Derivation Valid (Restriction, Complex) clause 5.3: the base content is
// empty or its particle is emptiable, read as declared.
func (v contentRestrictionValidator) validateEmptyContentRestriction(baseID contentModelID) error {
	emptiable, err := v.analysis.ModelEmptiable(baseID)
	if err != nil {
		return err
	}
	if !emptiable {
		return contentRestrictionMismatch("empty content restriction of base that is not emptiable")
	}
	return nil
}

func (v contentRestrictionValidator) validateFallbackContentRestriction(base, derived restrictionGroup) error {
	for _, kind := range [...]modelKind{base.model.Kind, derived.model.Kind} {
		switch kind {
		case modelEmpty, modelSequence, modelChoice, modelAll:
		default:
			return newBuildDefect("content restriction references invalid model kind")
		}
	}
	derivedContainsWildcard, err := v.modelContainsWildcard(derived.model)
	if err != nil {
		return err
	}
	baseContainsWildcard, err := v.modelContainsWildcard(base.model)
	if err != nil {
		return err
	}
	if derivedContainsWildcard && !baseContainsWildcard {
		return contentRestrictionMismatch("wildcard restriction is not subset of base")
	}
	return contentRestrictionMismatch("content restriction is not subset of base")
}

func (v contentRestrictionValidator) validateKnownGroupRestriction(base, derived restrictionGroup, baseOrder, derivedOrder restrictionChoiceOrder) (bool, error) {
	switch {
	case base.model.Kind == modelChoice && derived.model.Kind == modelChoice:
		return true, v.validateChoiceRestriction(base, derived, baseOrder, derivedOrder)
	case base.model.Kind == modelSequence && derived.model.Kind == modelSequence:
		return true, v.validateOrderedGroupRestriction(base, derived, "sequence restriction is not subset of base")
	case base.model.Kind == modelSequence && derived.model.Kind == modelChoice:
		return true, contentRestrictionMismatch("choice restriction of sequence is forbidden")
	case base.model.Kind == modelAll && derived.model.Kind == modelAll:
		return true, v.validateOrderedGroupRestriction(base, derived, "all restriction is not subset of base")
	case base.model.Kind == modelAll && derived.model.Kind == modelSequence:
		return true, v.validateSequenceRestrictsAll(base, derived)
	case base.model.Kind == modelChoice && derived.model.Kind == modelSequence:
		return true, v.validateSequenceRestrictsChoice(base, derived)
	case base.model.Kind == modelSequence && derived.model.Kind == modelAll:
		return true, contentRestrictionMismatch("all restriction of sequence is forbidden")
	default:
		return false, nil
	}
}

func (v contentRestrictionValidator) validateChoiceRestriction(base, derived restrictionGroup, baseOrder, derivedOrder restrictionChoiceOrder) error {
	if !derived.occurs.subsetOf(base.occurs) {
		return contentRestrictionMismatch("choice restriction occurrence is not subset of base")
	}
	if !baseOrder.ordered() || !derivedOrder.ordered() {
		return v.validateChoiceSpans(base.model.Particles, derived.model.Particles, baseOrder, derivedOrder)
	}
	// RecurseLax requires each target to follow the preceding target.
	start := 0
	for _, derivedParticle := range derived.model.Particles {
		target, matched, err := v.firstRestrictedBranch(base.model.Particles, start, derivedParticle)
		if err != nil {
			return err
		}
		if !matched {
			return contentRestrictionMismatch("choice restriction branch is not subset of base")
		}
		start = target + 1
	}
	return nil
}

// firstRestrictedBranch returns the first branch of base at or after start
// that derived restricts: the RecurseLax mapping of one derived particle.
func (v contentRestrictionValidator) firstRestrictedBranch(base []contentParticle, start int, derived contentParticle) (int, bool, error) {
	for i := start; i < len(base); i++ {
		restricts, err := v.choiceBranchRestricts(base[i], derived)
		if err != nil {
			return 0, false, err
		}
		if restricts {
			return i, true, nil
		}
	}
	return 0, false, nil
}

func (v contentRestrictionValidator) choiceBranchRestricts(base, derived contentParticle) (bool, error) {
	err := v.compareParticleRestriction(base, derived)
	if err == nil {
		return true, nil
	}
	if isContentRestrictionMismatch(err) {
		return false, nil
	}
	return false, err
}

func (v contentRestrictionValidator) validateOrderedGroupRestriction(base, derived restrictionGroup, msg string) error {
	if !derived.occurs.subsetOf(base.occurs) {
		return contentRestrictionMismatch(msg)
	}
	matcher := orderedGroupRestrictionMatcher{validator: v, base: base.model.Particles, message: msg}
	for _, derivedParticle := range derived.model.Particles {
		if err := matcher.match(derivedParticle); err != nil {
			return err
		}
	}
	return matcher.validateRemainder()
}

type orderedGroupRestrictionMatcher struct {
	validator contentRestrictionValidator
	message   string
	base      []contentParticle
	next      int
}

func (m *orderedGroupRestrictionMatcher) match(derived contentParticle) error {
	for m.next < len(m.base) {
		err := m.validator.compareParticleRestriction(m.base[m.next], derived)
		if err == nil {
			m.next++
			return nil
		}
		if !isContentRestrictionMismatch(err) {
			return err
		}
		emptiable, err := m.validator.analysis.ParticleEmptiable(m.base[m.next])
		if err != nil {
			return err
		}
		if !emptiable {
			return contentRestrictionMismatch(m.message)
		}
		m.next++
	}
	return contentRestrictionMismatch(m.message)
}

func (m *orderedGroupRestrictionMatcher) validateRemainder() error {
	for ; m.next < len(m.base); m.next++ {
		emptiable, err := m.validator.analysis.ParticleEmptiable(m.base[m.next])
		if err != nil {
			return err
		}
		if !emptiable {
			return contentRestrictionMismatch(m.message)
		}
	}
	return nil
}

func (v contentRestrictionValidator) validateSequenceRestrictsAll(base, derived restrictionGroup) error {
	if !derived.occurs.subsetOf(base.occurs) {
		return contentRestrictionMismatch("sequence restriction occurrence is not subset of all")
	}
	return v.validateMappedGroupRestriction(base, derived)
}

func (v contentRestrictionValidator) validateMappedGroupRestriction(base, derived restrictionGroup) error {
	unmapped := newUnmappedParticles(len(base.model.Particles))
	for _, derivedParticle := range derived.model.Particles {
		before, found, err := v.findMappedGroupParticle(base.model.Particles, unmapped, derivedParticle)
		if err != nil {
			return err
		}
		if !found {
			return contentRestrictionMismatch("sequence restriction particle is not subset of all")
		}
		unmapped.removeAfter(before)
	}
	return v.validateUnmappedGroupParticles(base.model.Particles, unmapped)
}

// unmappedParticles lists, in base order, the indexes of the base particles
// that no derived particle has mapped to yet, so each search reads only those
// particles and every particle it reads is charged by its comparison. Each
// entry links to the next unmapped index; the last entry, the head, is the
// sentinel the list starts after and ends at.
type unmappedParticles []int

func newUnmappedParticles(count int) unmappedParticles {
	l := make(unmappedParticles, count+1)
	for i := range l {
		l[i] = (i + 1) % len(l)
	}
	return l
}

func (l unmappedParticles) head() int { return len(l) - 1 }

func (l unmappedParticles) removeAfter(before int) {
	l[before] = l[l[before]]
}

// findMappedGroupParticle returns the unmapped index before the first
// unmapped base particle that derived restricts, and whether there is one.
func (v contentRestrictionValidator) findMappedGroupParticle(
	base []contentParticle,
	unmapped unmappedParticles,
	derived contentParticle,
) (int, bool, error) {
	for before, i := unmapped.head(), unmapped[unmapped.head()]; i != unmapped.head(); before, i = i, unmapped[i] {
		err := v.compareParticleRestriction(base[i], derived)
		if err == nil {
			return before, true, nil
		}
		if !isContentRestrictionMismatch(err) {
			return 0, false, err
		}
	}
	return 0, false, nil
}

func (v contentRestrictionValidator) validateUnmappedGroupParticles(
	base []contentParticle,
	unmapped unmappedParticles,
) error {
	for i := unmapped[unmapped.head()]; i != unmapped.head(); i = unmapped[i] {
		emptiable, err := v.analysis.ParticleEmptiable(base[i])
		if err != nil {
			return err
		}
		if !emptiable {
			return contentRestrictionMismatch("sequence restriction omits required all particle")
		}
	}
	return nil
}

func (v contentRestrictionValidator) validateSequenceRestrictsChoice(base, derived restrictionGroup) error {
	if !mapAndSumRange(derived).subsetOf(base.occurs) {
		return contentRestrictionMismatch("sequence restriction occurrence is not subset of choice")
	}
	for _, derivedParticle := range derived.model.Particles {
		_, allowed, err := v.firstRestrictedBranch(base.model.Particles, 0, derivedParticle)
		if err != nil {
			return err
		}
		if !allowed {
			return contentRestrictionMismatch("sequence restriction particle is not subset of choice")
		}
	}
	return nil
}

func (v contentRestrictionValidator) modelContainsWildcard(model contentModelNode) (bool, error) {
	for _, particle := range model.Particles {
		contains, err := v.particleContainsWildcard(particle)
		if err != nil {
			return false, err
		}
		if contains {
			return true, nil
		}
	}
	return false, nil
}

func (v contentRestrictionValidator) particleContainsWildcard(p contentParticle) (bool, error) {
	if err := v.charge(); err != nil {
		return false, err
	}
	switch p.Kind {
	case particleWildcard:
		return true, nil
	case particleModel:
		return v.modelIDContainsWildcard(p.Model)
	case particleElement:
		return false, nil
	default:
		return false, newBuildDefect("content restriction references invalid particle kind")
	}
}

func (v contentRestrictionValidator) modelIDContainsWildcard(id contentModelID) (bool, error) {
	if result, ok := v.wildcards[id]; ok {
		return result, nil
	}
	model, err := v.requireContentModel(id)
	if err != nil {
		return false, err
	}
	result, err := v.modelContainsWildcard(model)
	if err != nil {
		return false, err
	}
	v.wildcards[id] = result
	return result, nil
}

func (v contentRestrictionValidator) compareParticleRestriction(base, derived contentParticle) error {
	if err := v.charge(); err != nil {
		return err
	}
	switch base.Kind {
	case particleWildcard:
		return v.validateParticleRestrictsWildcard(base, derived)
	case particleElement:
		return v.validateParticleRestrictsElement(base, derived)
	case particleModel:
		return v.validateParticleRestrictsModel(base, derived)
	default:
		return newBuildDefect("content restriction references invalid particle kind")
	}
}

func (v contentRestrictionValidator) validateParticleRestrictsElement(base, derived contentParticle) error {
	if derived.Kind != particleElement {
		return contentRestrictionMismatch("particle restriction is not subset of element")
	}
	// NameAndTypeOK clause 2.
	if !declaredRange(derived.Occurs).subsetOf(declaredRange(base.Occurs)) {
		return contentRestrictionMismatch("element restriction occurrence is not subset of base")
	}
	if err := v.requireSameElementName(base.Element, derived.Element); err != nil {
		return err
	}
	baseDecl, derivedDecl, err := v.restrictedElementDeclarations(base.Element, derived.Element)
	if err != nil {
		return err
	}
	if base.Element == derived.Element {
		return nil
	}
	if err := v.validateRestrictedElementType(baseDecl, derivedDecl); err != nil {
		return err
	}
	return validateRestrictedElementProperties(baseDecl, derivedDecl, v.spend)
}

func (v contentRestrictionValidator) requireSameElementName(base, derived ElementID) error {
	baseName, err := v.requireElementName(base)
	if err != nil {
		return err
	}
	derivedName, err := v.requireElementName(derived)
	if err != nil {
		return err
	}
	if baseName != derivedName {
		return contentRestrictionMismatch("element restriction name is not subset of base")
	}
	return nil
}

func (v contentRestrictionValidator) restrictedElementDeclarations(
	base, derived ElementID,
) (baseDecl, derivedDecl particleRestrictionElement, err error) {
	baseDecl, err = v.elementRestriction(base)
	if err != nil {
		return particleRestrictionElement{}, particleRestrictionElement{}, err
	}
	derivedDecl, err = v.elementRestriction(derived)
	if err != nil {
		return particleRestrictionElement{}, particleRestrictionElement{}, err
	}
	if baseDecl.Scope == declarationScopeInvalid || derivedDecl.Scope == declarationScopeInvalid {
		return particleRestrictionElement{}, particleRestrictionElement{}, newBuildDefect("content restriction references element declaration with invalid scope")
	}
	return baseDecl, derivedDecl, nil
}

func (v contentRestrictionValidator) validateRestrictedElementType(
	base, derived particleRestrictionElement,
) error {
	const excluded = DerivationExtension | derivationList | derivationUnion
	mask, ok, err := deriveTypeMask(v.rt, derived.Type, base.Type, v.spend)
	if err != nil {
		return err
	}
	if !ok || mask&excluded != 0 {
		return contentRestrictionMismatch("element restriction type is not derived from base")
	}
	return nil
}

func validateRestrictedElementProperties(base, derived particleRestrictionElement, spend contentModelWork) error {
	if derived.Nillable && !base.Nillable {
		return contentRestrictionMismatch("element restriction nillable is not subset of base")
	}
	if derived.Block&base.Block != base.Block {
		return contentRestrictionMismatch("element restriction block is not subset of base")
	}
	// Each identity constraint has one declarer
	// (validateIdentityConstraintOwnership), so a declaration other than base
	// holds none of base's constraints.
	if derived.Identities.Len() != 0 {
		return contentRestrictionMismatch("element restriction identity constraints are not subset of base")
	}
	if base.Fixed == nil {
		return nil
	}
	preserved, err := fixedValueConstraintEqual(base.Fixed, derived.Fixed, spend)
	if err != nil {
		return err
	}
	if !preserved {
		return contentRestrictionMismatch("element restriction fixed value is not subset of base")
	}
	return nil
}

// restrictionGroup is a model group as the particle that holds it presents it
// to Particle Valid (Restriction): occurs is the product of the group's
// occurrence range with the particle's, and replaces model.Occurs.
type restrictionGroup struct {
	model  contentModelNode
	occurs occurrenceRange
}

func (v contentRestrictionValidator) heldGroup(p contentParticle) (restrictionGroup, error) {
	model, err := v.requireContentModel(p.Model)
	if err != nil {
		return restrictionGroup{}, err
	}
	return restrictionGroup{model: model, occurs: declaredRange(model.Occurs).times(p.Occurs)}, nil
}

func (v contentRestrictionValidator) validateParticleRestrictsModel(base, derived contentParticle) error {
	group, err := v.heldGroup(base)
	if err != nil {
		return err
	}
	var restricted restrictionGroup
	switch derived.Kind {
	case particleWildcard:
		return contentRestrictionMismatch("wildcard restriction is not subset of model group")
	case particleElement:
		// RecurseAsIfGroup preserves the element's bounds inside a unit group.
		restricted = restrictionGroup{
			model:  contentModelNode{Kind: group.model.Kind, Occurs: occurrence{Min: 1, Max: 1}, Particles: []contentParticle{derived}},
			occurs: occurrenceRange{Min: 1, Max: 1},
		}
	case particleModel:
		restricted, err = v.heldGroup(derived)
		if err != nil {
			return err
		}
	default:
		return newBuildDefect("content restriction references invalid particle kind")
	}
	var derivedOrder restrictionChoiceOrder
	if derived.Kind == particleModel {
		derivedOrder = v.choiceOrder(derived.Model)
	}
	if handled, err := v.validateKnownGroupRestriction(group, restricted, v.choiceOrder(base.Model), derivedOrder); handled || err != nil {
		return err
	}
	return v.validateFallbackContentRestriction(group, restricted)
}

func (v contentRestrictionValidator) validateParticleRestrictsWildcard(base, derived contentParticle) error {
	if err := v.charge(); err != nil {
		return err
	}
	switch derived.Kind {
	case particleElement:
		return v.validateElementRestrictsWildcard(base, derived)
	case particleWildcard:
		return v.validateWildcardRestrictsWildcard(base, derived)
	case particleModel:
		return v.validateModelRestrictsWildcard(base, derived)
	default:
		return newBuildDefect("content restriction references invalid particle kind")
	}
}

// validateElementRestrictsWildcard applies NSCompat.
func (v contentRestrictionValidator) validateElementRestrictsWildcard(base, derived contentParticle) error {
	if !declaredRange(derived.Occurs).subsetOf(declaredRange(base.Occurs)) {
		return contentRestrictionMismatch("element restriction occurrence is not subset of wildcard")
	}
	baseWildcard, err := v.requireWildcard(base.Wildcard)
	if err != nil {
		return err
	}
	derivedName, err := v.requireElementName(derived.Element)
	if err != nil {
		return err
	}
	if !wildcardAllowsNamespace(baseWildcard, derivedName.namespace) {
		return contentRestrictionMismatch("element restriction is not allowed by wildcard")
	}
	return nil
}

// validateWildcardRestrictsWildcard applies NSSubset.
func (v contentRestrictionValidator) validateWildcardRestrictsWildcard(base, derived contentParticle) error {
	if !declaredRange(derived.Occurs).subsetOf(declaredRange(base.Occurs)) {
		return contentRestrictionMismatch("wildcard restriction occurrence is not subset of base")
	}
	derivedWildcard, err := v.requireWildcard(derived.Wildcard)
	if err != nil {
		return err
	}
	baseWildcard, err := v.requireWildcard(base.Wildcard)
	if err != nil {
		return err
	}
	subset, err := wildcardSubset(derivedWildcard, baseWildcard, v.spend)
	if err != nil {
		return err
	}
	if !subset {
		return contentRestrictionMismatch("wildcard restriction is not subset of base")
	}
	return nil
}

// validateModelRestrictsWildcard applies NSRecurseCheckCardinality. Clause 2
// compares the effective total range of the group as declared with the
// wildcard's own range. Clause 1 compares each member with a copy of the
// wildcard whose minimum is zero, the R-240 repair that
// docs/spec/INTERPRETATIONS.md adopts.
func (v contentRestrictionValidator) validateModelRestrictsWildcard(base, derived contentParticle) error {
	total, err := v.analysis.ParticleCountRange(derived)
	if err != nil {
		return err
	}
	if !total.subsetOf(declaredRange(base.Occurs)) {
		return contentRestrictionMismatch("group restriction effective total range is not subset of wildcard")
	}
	model, err := v.requireContentModel(derived.Model)
	if err != nil {
		return err
	}
	base.Occurs.Min = 0
	for _, child := range model.Particles {
		if err := v.compareParticleRestriction(base, child); err != nil {
			return err
		}
	}
	return nil
}

func (v contentRestrictionValidator) requireContentModel(id contentModelID) (contentModelNode, error) {
	if err := v.charge(); err != nil {
		return contentModelNode{}, err
	}
	model, ok := v.analysis.contentModel(id)
	if !ok {
		return contentModelNode{}, newBuildDefect("content restriction references missing content model")
	}
	return model, nil
}

func (v contentRestrictionValidator) requireElementName(id ElementID) (QName, error) {
	if err := v.charge(); err != nil {
		return QName{}, err
	}
	name, ok := v.rt.ElementName(id)
	if !ok {
		return QName{}, newBuildDefect("content restriction references missing element name")
	}
	return name, nil
}

func (v contentRestrictionValidator) elementRestriction(id ElementID) (particleRestrictionElement, error) {
	if err := v.charge(); err != nil {
		return particleRestrictionElement{}, err
	}
	decl, ok := v.rt.ElementRestriction(id)
	if !ok {
		return particleRestrictionElement{}, newBuildDefect("content restriction references missing element declaration")
	}
	return decl, nil
}

func (v contentRestrictionValidator) requireWildcard(id WildcardID) (wildcardComponent, error) {
	if err := v.charge(); err != nil {
		return wildcardComponent{}, err
	}
	wildcard, ok := wildcardByID(v.rt.Wildcards, id)
	if !ok {
		return wildcardComponent{}, newBuildDefect("content restriction references missing wildcard")
	}
	return wildcard, nil
}

// particleRestrictionElement is the element-declaration projection needed to
// evaluate particle restriction.
type particleRestrictionElement struct {
	Fixed      *valueConstraint
	Identities IdentityConstraintIDs
	Type       TypeID
	Block      DerivationMask
	Scope      declarationScope
	Nillable   bool
}
