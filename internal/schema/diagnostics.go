package schema

import (
	"cmp"
	"slices"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/xsderrors"
)

// diagnosticNames retains names needed only when assessment fails. These
// columns do not enlarge the component reads copied by successful validation.
type diagnosticNames struct {
	locals       []string
	identities   []QName
	simpleTypes  []QName
	complexTypes []QName
	wildcards    []wildcardExpectation
}

func newDiagnosticNames(build *schemaBuild, published nameReadView) diagnosticNames {
	names := diagnosticNames{locals: slices.Clone(build.Names.locals), identities: make([]QName, len(build.Identities)), simpleTypes: make([]QName, len(build.SimpleTypes)), complexTypes: make([]QName, len(build.ComplexTypes)), wildcards: make([]wildcardExpectation, len(build.Wildcards))}
	for i, wildcard := range build.Wildcards {
		names.wildcards[i] = newWildcardExpectation(published, wildcard)
	}
	for i, identity := range build.Identities {
		names.identities[i] = identity.Name
	}
	for i, typ := range build.SimpleTypes {
		names.simpleTypes[i] = noQName()
		if typ.Scope == declarationScopeGlobal {
			names.simpleTypes[i] = typ.Name
		}
	}
	for i, typ := range build.ComplexTypes {
		names.complexTypes[i] = noQName()
		if typ.Scope == declarationScopeGlobal {
			names.complexTypes[i] = typ.Name
		}
	}
	return names
}

// DiagnosticName returns the expanded form of the published name on failure,
// such as the name of a declared attribute use. A name outside the published
// name table is an internal invariant.
func (rt *Schema) DiagnosticName(name QName) (ExpandedName, error) {
	if !validRuntimeID(uint32(name.local), len(rt.program.DiagnosticNames.locals)) || !validRuntimeID(uint32(name.namespace), len(rt.program.Names.namespaces)) {
		return ExpandedName{}, xsderrors.InternalInvariant("diagnostic name is not published", nil)
	}
	return ExpandedName{Namespace: rt.program.Names.Namespace(name.namespace), Local: rt.program.DiagnosticNames.locals[name.local]}, nil
}

// DiagnosticElementName returns the expanded name of the published element
// declaration id on failure.
func (rt *Schema) DiagnosticElementName(id ElementID) (ExpandedName, error) {
	if !validElementID(id, len(rt.program.Elements.names)) {
		return ExpandedName{}, xsderrors.InternalInvariant("diagnostic element declaration is not published", nil)
	}
	return rt.DiagnosticName(rt.program.Elements.name(id))
}

// DiagnosticIdentityName returns the expanded name of the identity
// constraint id on failure.
func (rt *Schema) DiagnosticIdentityName(id IdentityConstraintID) (ExpandedName, error) {
	if !validIdentityConstraintID(id, len(rt.program.DiagnosticNames.identities)) {
		return ExpandedName{}, xsderrors.InternalInvariant("diagnostic identity constraint is not published", nil)
	}
	return rt.DiagnosticName(rt.program.DiagnosticNames.identities[id])
}

// TypeDiagnosticName names a type in a diagnostic: the expanded name of a
// global type, or Anonymous for a non-global type, anonymous or intrinsic,
// which has no name.
type TypeDiagnosticName struct {
	Name      ExpandedName
	Anonymous bool
}

// DiagnosticTypeName returns the diagnostic name of the published type id.
func (rt *Schema) DiagnosticTypeName(id TypeID) (TypeDiagnosticName, error) {
	name, err := rt.typeDiagnosticQName(id)
	if err != nil {
		return TypeDiagnosticName{}, err
	}
	if name == noQName() {
		return TypeDiagnosticName{Anonymous: true}, nil
	}
	expanded, err := rt.DiagnosticName(name)
	if err != nil {
		return TypeDiagnosticName{}, err
	}
	return TypeDiagnosticName{Name: expanded}, nil
}

func (rt *Schema) typeDiagnosticQName(id TypeID) (QName, error) {
	names := &rt.program.DiagnosticNames
	if simple, ok := id.simpleID(); ok && validSimpleTypeID(simple, len(names.simpleTypes)) {
		return names.simpleTypes[simple], nil
	}
	if complexID, ok := id.complexID(); ok && validComplexTypeID(complexID, len(names.complexTypes)) {
		return names.complexTypes[complexID], nil
	}
	return QName{}, xsderrors.InternalInvariant("diagnostic type is not published", nil)
}

// ContentExpectation is one currently admissible particle's diagnostic facts.
type ContentExpectation struct {
	Name     ExpandedName
	wildcard wildcardExpectation
	// namespace is the namespace of Name.
	namespace  namespaceID
	IsWildcard bool
}

// wildcardExpectation is what a diagnostic says of the elements a wildcard
// admits.
type wildcardExpectation struct {
	// namespaces holds the first namespaces of a list wildcard in the order
	// of their names. It is shared with the published schema: nothing
	// writes it after newWildcardExpectation builds it.
	namespaces []namespaceID
	// excluded is the namespace a wildcard of mode other does not admit.
	excluded       namespaceID
	mode           wildcardMode
	moreNamespaces bool
}

// ContentExpectations is a bounded error-only projection of the authoritative
// content state. It holds the first alternatives in diagnostic order:
// wildcards, then element names by namespace URI, then local name, each listed
// once however many particles render it. Wildcards take at most half of the
// displayed alternatives while element names remain to show, and at least
// that half while wildcards remain, so neither kind hides the other. More
// means alternatives or traversal work were truncated.
type ContentExpectations struct {
	values [diagnostictext.MaxAlternatives]ContentExpectation
	count  int
	More   bool
}

// Len returns the number of displayed alternatives.
func (e ContentExpectations) Len() int { return e.count }

// At returns the displayed alternative i, which is below Len.
func (e ContentExpectations) At(i int) ContentExpectation {
	return e.values[:e.count][i]
}

type contentExpectationProjection struct {
	schema    *Schema
	wildcards contentExpectationRanking
	elements  contentExpectationRanking
	remaining int
	more      bool
}

// contentExpectationRanking keeps the first distinct alternatives of one kind
// in diagnostic order, enough to fill every displayed slot. Its methods take
// the names of the schema, which order the namespaces of the alternatives.
type contentExpectationRanking struct {
	values  [diagnostictext.MaxAlternatives]ContentExpectation
	count   int
	dropped bool
}

// insert keeps item unless an alternative that renders the same is kept or
// the ranking is full of alternatives that precede it. The ranking therefore
// does not depend on traversal order once every alternative is inspected.
func (r *contentExpectationRanking) insert(names nameReadView, item ContentExpectation) {
	at := r.count
	for ; at > 0; at-- {
		order := compareContentExpectation(names, item, r.values[at-1])
		if order == 0 {
			return
		}
		if order > 0 {
			break
		}
	}
	if r.count == len(r.values) {
		r.dropped = true
		if at == r.count {
			return
		}
		r.count--
	}
	copy(r.values[at+1:r.count+1], r.values[at:r.count])
	r.values[at] = item
	r.count++
}

// sortsAfterFull reports whether the ranking is full and item sorts after
// every alternative it keeps, so insert would drop it.
func (r *contentExpectationRanking) sortsAfterFull(names nameReadView, item ContentExpectation) bool {
	return r.count == len(r.values) && compareContentExpectation(names, item, r.values[r.count-1]) > 0
}

// result applies the display rule of ContentExpectations to the rankings.
func (p *contentExpectationProjection) result() ContentExpectations {
	const slots = diagnostictext.MaxAlternatives
	wildcards := min(p.wildcards.count, max(slots/2, slots-p.elements.count))
	elements := min(p.elements.count, slots-wildcards)
	out := ContentExpectations{
		More: p.more || p.wildcards.dropped || p.elements.dropped || wildcards < p.wildcards.count || elements < p.elements.count,
	}
	for _, item := range p.wildcards.values[:wildcards] {
		out.values[out.count] = item
		out.count++
	}
	for _, item := range p.elements.values[:elements] {
		out.values[out.count] = item
		out.count++
	}
	return out
}

// ContentExpectationPurpose selects the failure being explained.
type ContentExpectationPurpose uint8

const (
	// ExpectedNextChild explains an unexpected child at the current state.
	ExpectedNextChild ContentExpectationPurpose = iota
	// MissingRequiredContent explains why the current content cannot end.
	MissingRequiredContent
)

// ExpectedContent returns next-child alternatives without changing state or
// scratch. MissingRequiredContent omits optional, unseen all-group terms when explaining
// incomplete content. DFA alternatives retain their existing occurrence guards.
// At most 256 edges, all terms, and raw substitution entries are inspected.
// A state or metadata the published schema excludes is an internal invariant.
func (rt *Schema) ExpectedContent(state ContentState, scratch *ContentScratch, purpose ContentExpectationPurpose) (ContentExpectations, error) {
	if !state.hasModel() || !validContentModelID(state.model, len(rt.program.CompiledModels)) {
		return ContentExpectations{}, errInvalidContentExpectation()
	}
	if purpose != ExpectedNextChild && purpose != MissingRequiredContent {
		return ContentExpectations{}, xsderrors.InternalInvariant("content expectation purpose is unknown", nil)
	}
	projection := contentExpectationProjection{schema: rt, remaining: 256}
	model := &rt.program.CompiledModels[state.model]
	var err error
	switch model.Kind {
	case compiledModelEmpty:
		return ContentExpectations{}, nil
	case compiledModelAny:
		projection.add(ContentExpectation{IsWildcard: true, wildcard: wildcardExpectation{mode: wildcardAny}})
	case compiledModelAll:
		err = projection.allContent(model, scratch, purpose)
	case compiledModelDFA:
		err = projection.dfaContent(state, model)
	default:
		return ContentExpectations{}, errInvalidContentExpectation()
	}
	if err != nil {
		return ContentExpectations{}, err
	}
	return projection.result(), nil
}

func errInvalidContentExpectation() error {
	return xsderrors.InternalInvariant("content expectation metadata is invalid", nil)
}

func (p *contentExpectationProjection) allContent(model *compiledModelRead, scratch *ContentScratch, purpose ContentExpectationPurpose) error {
	for index, term := range model.All {
		if !p.spend() {
			return nil
		}
		if err := p.allTerm(term, index, scratch, purpose); err != nil {
			return err
		}
	}
	return nil
}

func (p *contentExpectationProjection) allTerm(term compiledAllTermRead, index int, scratch *ContentScratch, purpose ContentExpectationPurpose) error {
	seen, valid := scratch.allSeen(index)
	if !valid {
		return xsderrors.InternalInvariant("content expectation scratch is shorter than the all-group terms", nil)
	}
	if seen || purpose == MissingRequiredContent && !term.Required {
		return nil
	}
	return p.particle(term.Particle)
}

func (p *contentExpectationProjection) dfaContent(state ContentState, model *compiledModelRead) error {
	if !validUint32Index(state.state, len(model.Rows)) {
		return errInvalidContentExpectation()
	}
	for _, edge := range model.Rows[state.state].Edges {
		if !p.spend() {
			return nil
		}
		if err := p.dfaEdge(state, model, edge); err != nil {
			return err
		}
	}
	return nil
}

func (p *contentExpectationProjection) dfaEdge(state ContentState, model *compiledModelRead, edge compiledModelEdgeRead) error {
	if _, guardAdmits := nextPublishedDFAState(state, model, edge); guardAdmits {
		return p.particle(edge.Particle)
	}
	return nil
}

func (p *contentExpectationProjection) spend() bool {
	if p.remaining == 0 {
		p.more = true
		return false
	}
	p.remaining--
	return true
}

// add ranks item among the alternatives of its kind.
func (p *contentExpectationProjection) add(item ContentExpectation) {
	if item.IsWildcard {
		p.wildcards.insert(p.schema.program.Names, item)
		return
	}
	p.elements.insert(p.schema.program.Names, item)
}

// compareContentExpectation orders alternatives of one kind, the kind each
// contentExpectationRanking holds; result lists wildcards before element
// names. It orders element names by compareExpandedName and a namespace by
// its rank among names, so it reads no namespace name.
func compareContentExpectation(names nameReadView, a, b ContentExpectation) int {
	return cmp.Or(
		compareExpandedName(names.compareNamespaces(a.namespace, b.namespace), a.Name.Local, b.Name.Local),
		cmp.Compare(a.wildcard.mode, b.wildcard.mode),
		names.compareNamespaces(a.wildcard.excluded, b.wildcard.excluded),
		slices.CompareFunc(a.wildcard.namespaces, b.wildcard.namespaces, names.compareNamespaces),
		compareFalseFirst(a.wildcard.moreNamespaces, b.wildcard.moreNamespaces),
	)
}

func compareFalseFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

func (p *contentExpectationProjection) particle(particle compiledParticleRead) error {
	switch particle.Kind {
	case particleElement:
		return p.element(ElementID(particle.Element))
	case particleWildcard:
		if !validWildcardID(particle.Wildcard, len(p.schema.program.Wildcards)) || !validWildcardID(particle.Wildcard, len(p.schema.program.DiagnosticNames.wildcards)) {
			return xsderrors.InternalInvariant("content expectation wildcard is not published", nil)
		}
		p.add(ContentExpectation{IsWildcard: true, wildcard: p.schema.program.DiagnosticNames.wildcards[particle.Wildcard]})
		return nil
	case particleModel:
		return xsderrors.InternalInvariant("published content particle is a model group", nil)
	}
	return errInvalidContentExpectation()
}

func (p *contentExpectationProjection) element(id ElementID) error {
	if !validElementID(id, len(p.schema.program.Elements.names)) {
		return xsderrors.InternalInvariant("content expectation element declaration is not published", nil)
	}
	if !p.schema.program.Elements.start(id).Abstract {
		if err := p.namedElement(p.schema.program.Elements.name(id)); err != nil {
			return err
		}
	}
	return p.substitutionMembers(id)
}

func (p *contentExpectationProjection) namedElement(name QName) error {
	expanded, err := p.schema.DiagnosticName(name)
	if err != nil {
		return err
	}
	p.add(ContentExpectation{Name: expanded, namespace: name.namespace})
	return nil
}

// substitutionMembers adds the effective members of head id in expanded-name
// order. Once the element ranking is full and a member sorts after every kept
// element, so does each member after it: the ranking is marked as having
// dropped alternatives and the rest of the head is not inspected.
func (p *contentExpectationProjection) substitutionMembers(id ElementID) error {
	var err error
	p.schema.program.Substitutions.forEachEntryByName(id, func(entry rawSubstitutionEntry) bool {
		if !p.spend() {
			return false
		}
		if !entry.effective {
			return true
		}
		var name ExpandedName
		name, err = p.schema.DiagnosticName(entry.name)
		if err != nil {
			return false
		}
		item := ContentExpectation{Name: name, namespace: entry.name.namespace}
		if p.elements.sortsAfterFull(p.schema.program.Names, item) {
			p.elements.dropped = true
			return false
		}
		p.add(item)
		return true
	})
	return err
}
