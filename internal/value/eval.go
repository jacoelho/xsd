package value

import (
	"github.com/jacoelho/xsd/internal/lex"
)

// Validate validates lexical against an immutable type program. lexical is
// UTF-8 XML 1.0 character data from a reader (internal/xmlstream); no entry of
// this package checks XML characters. limits bound this value evaluation;
// every field must be positive. Returned canonical or identity projections may
// retain lexical.
func (p *Program) Validate(id TypeID, lexical string, resolver Resolver, needs Needs, limits EvaluationLimits, scratch *Scratch) (Value, error) {
	budget, err := newEvaluationBudget(limits)
	if err != nil {
		return Value{}, err
	}
	return p.validateValueWithBudget(id, lexical, &evaluationRequest{
		resolver: resolver, needs: needs, scratch: scratch, budget: &budget,
	})
}

// Evaluation helpers borrow one request to avoid copying resolver and scratch fields.
type evaluationRequest struct {
	resolver Resolver
	scratch  *Scratch
	budget   *evaluationBudget
	needs    Needs
}

// validateValueWithBudget names its result so that projectValue builds it
// where it is returned from.
func (p *Program) validateValueWithBudget(id TypeID, lexical string, request *evaluationRequest) (out Value, _ error) {
	if id == NoType {
		return Value{}, ErrMetadata
	}
	t, ok := p.typeDef(id)
	if !ok {
		return Value{}, ErrMetadata
	}
	if t.inputs.UnconstrainedString {
		return validatePlainString(id, lexical, request)
	}
	if canValidateUnprojectedName(t, request.needs) {
		return p.validateUnprojectedName(id, t, lexical, request)
	}
	var v parsedValue
	_, err := p.eval(id, lexical, evalOptions{
		resolver:      request.resolver,
		needs:         request.needs,
		enforceFacets: true,
		scratch:       request.scratch,
		work:          request.budget,
	}, &v)
	if err != nil {
		return Value{}, describeValueFailure(p, id, lexical, &v, err)
	}
	projectValue(&out, &v, request.needs)
	// A carrier-free type has no document-identity projection; skipping it
	// keeps the common path cheap.
	if t.carriers == 0 {
		return out, nil
	}
	if err := projectDocumentIdentity(&out, &v, t); err != nil {
		return Value{}, err
	}
	return out, nil
}

func projectDocumentIdentity(out *Value, value *parsedValue, t *typeDef) error {
	if t.carriers&carriesID != 0 {
		out.facts = out.facts.with(valueIDTyped)
	}
	ids, idrefs := value.ids, value.idrefs
	idsLength, err := checkedUint32(len(ids), ErrLimit)
	if err != nil {
		return err
	}
	// Concatenation returns the non-empty operand without allocating.
	out.projection = ids + idrefs
	out.idsLength = idsLength
	return nil
}

// validatePlainString validates lexical against a type whose value space is
// every string (InputRequirements.UnconstrainedString).
func validatePlainString(id TypeID, lexical string, request *evaluationRequest) (Value, error) {
	if err := request.budget.charge(lexicalLength(len(lexical))); err != nil {
		return Value{}, err
	}
	out := Value{typeID: id}
	if request.needs.Has(NeedCanonical) {
		out.canonical = lexical
	}
	if request.needs.Has(NeedIdentity) {
		out.identity = lexical
		out.facts = out.facts.withIdentity(primitiveString, len(lexical))
	}
	return out, nil
}

func canValidateUnprojectedName(t *typeDef, needs Needs) bool {
	return needs == 0 && t.variety == Atomic && t.builtin == builtinNoLexical &&
		t.carriers == 0 && t.facets.present == 0 &&
		(t.primitive == primitiveQName || t.primitive == primitiveNotation)
}

func (p *Program) validateUnprojectedName(id TypeID, t *typeDef, lexical string, request *evaluationRequest) (Value, error) {
	if err := admitEvaluation(id, lexical, request.budget); err != nil {
		return Value{}, describeValueFailure(p, id, lexical, nil, err)
	}
	var (
		name        atomName
		namespaceID uint32
	)
	if err := parseNameAtomic(&name, &namespaceID, t.primitive, normalize(lexical, t.whitespace), request.resolver); err != nil {
		return Value{}, describeValueFailure(p, id, lexical, nil, err)
	}
	return Value{typeID: id, facts: valueFacts(valueQualifiedNames)}, nil
}

// projectValue fills out, which must be the zero Value, with what needs
// requests of v. It writes the caller's result in place because a Value is
// built in memory: returning one from here copies it again for every
// validation, and with that copy a short atomic value measured 10 to 25%
// slower on arm64 (BenchmarkPaddedValue, BenchmarkAuditBase64NonEnumeration).
func projectValue(out *Value, v *parsedValue, needs Needs) {
	out.typeID = v.typeID
	if needs.Has(NeedCanonical) {
		out.canonical = v.canonical
	}
	if needs.Has(NeedIdentity) {
		out.identity = v.identity
		// A list's atom is the zero value, so a list has no identity kind.
		out.facts = out.facts.withIdentity(v.atom.kind, v.textBytes())
	}
	if v.isList {
		out.facts = out.facts.with(valueList)
	}
	if v.hasQualifiedNames() {
		out.facts = out.facts.with(valueQualifiedNames)
		if needs&(NeedCanonical|NeedIdentity) != 0 {
			v.projectNamespaces(out, needs)
		}
	}
}

// projectNamespaces gives out, the projection of v with a requested text,
// the namespace names of v, which has QName or NOTATION values: those the
// list builder linked, or the one of an atom.
func (v *parsedValue) projectNamespaces(out *Value, needs Needs) {
	if v.isList {
		if v.namespaces != nil {
			out.namespaces = v.namespaces
			out.facts = out.facts.with(valueListNamespaces)
		}
		return
	}
	namespace := v.atom.expandedName.Namespace
	if namespace == "" {
		return
	}
	out.canonical, out.identity = namespace, v.canonical
	out.facts = out.facts.with(valueNamespacedAtom)
	if needs.Has(NeedCanonical) {
		out.facts = out.facts.with(valueAtomCanonical)
	}
}

// textBytes is the byte length Value.IdentityTextBytes returns: a QName or
// NOTATION in a namespace counts as "{namespace}local", and a list counts
// such an item so when no earlier item has its namespace, and as "local"
// otherwise. A list's canonical text is built only on request, so the
// list builder keeps its length.
func (v *parsedValue) textBytes() int {
	if v.isList {
		return v.canonicalTextBytes
	}
	if namespace := v.atom.expandedName.Namespace; namespace != "" {
		return len(namespace) + 2 + len(v.canonical)
	}
	return len(v.canonical)
}

func (v *parsedValue) hasQualifiedNames() bool {
	return v.listQualifiedNames || v.atom.kind == primitiveQName || v.atom.kind == primitiveNotation
}

type evalOptions struct {
	resolver      Resolver
	scratch       *Scratch
	work          *evaluationBudget
	listItemLimit uint32
	needs         Needs
	keyEveryList  bool
	enforceFacets bool
	// admitting marks the evaluation of an enumeration literal
	// (Builder.AdmitEnumeration), which interns the namespace names of its
	// QName and NOTATION values and writes their text by reference.
	admitting bool
}

func (p *Program) eval(id TypeID, lexical string, options evalOptions, out *parsedValue) (string, error) {
	if err := admitEvaluation(id, lexical, options.work); err != nil {
		return "", err
	}
	t, ok := p.typeDef(id)
	if !ok {
		return "", ErrMetadata
	}
	normalized := lexical
	if t.variety != Union {
		normalized = normalize(lexical, t.whitespace)
	}
	var err error
	switch t.variety { //nolint:exhaustive // default rejects varietyDiscarded.
	case Atomic:
		err = evalAtomic(id, t, normalized, options, out)
	case List:
		*out, err = p.evalList(id, t, normalized, options)
	case Union:
		// The union's own facets, including patterns, then apply to the
		// selected member's normalized spelling. A failure there rejects the
		// value; it does not resume member selection.
		normalized, err = p.evalUnion(id, t, normalized, options, out)
	default:
		return "", ErrMetadata
	}
	if err != nil {
		return "", err
	}
	if err := finishEvaluation(t, out, normalized, options); err != nil {
		return "", err
	}
	return normalized, nil
}

func admitEvaluation(id TypeID, lexical string, work *evaluationBudget) error {
	if id == NoType {
		return ErrMetadata
	}
	return work.charge(lexicalLength(len(lexical)))
}

func finishEvaluation(t *typeDef, value *parsedValue, normalized string, options evalOptions) error {
	if options.enforceFacets && t.facets.present != 0 {
		if err := applyFacets(t, value, normalized, options.scratch, options.work); err != nil {
			return err
		}
	}
	finalizeParsedValue(t, value, normalized, options.needs)
	return nil
}

func evalAtomic(id TypeID, t *typeDef, normalized string, options evalOptions, value *parsedValue) error {
	parseNeeds := primitiveNeeds(t, options.needs)
	// Reset the whole result: unions reuse one parsedValue across member
	// attempts, and a failed member must leave no payload behind.
	*value = parsedValue{typeID: id}
	if err := parseAtomic(value, t, normalized, options.resolver, parseNeeds); err != nil {
		return err
	}
	if parseNeeds.has(primitiveNeedCanonical) && (value.canonical == "" || t.builtin == builtinIntegerLexical) {
		value.canonical = atomicCanonical(t.builtin, &value.atom, normalized)
	}
	return nil
}

func finalizeParsedValue(t *typeDef, value *parsedValue, normalized string, needs Needs) {
	if needs.Has(NeedIdentity) && !value.identityReady {
		value.identity = valueIdentityCanonical(value)
		value.identityReady = true
	}
	// Lists and unions project what their items and selected members carry.
	if t.variety != Atomic || t.carriers == 0 {
		return
	}
	if value.canonical == "" {
		value.canonical = atomicCanonical(t.builtin, &value.atom, normalized)
	}
	// An atomic type carries exactly one kind, inherited from xs:ID or
	// xs:IDREF through its base chain (enforced by Builder.Complete).
	if t.carriers&carriesID != 0 {
		value.ids = value.canonical
	} else {
		value.idrefs = value.canonical
	}
}

func primitiveNeeds(t *typeDef, needs Needs) primitiveValueNeed {
	var out primitiveValueNeed
	if needs.Has(NeedCanonical) || needs.Has(NeedIdentity) || t.carriers != 0 {
		out |= primitiveNeedCanonical
	}
	if needs.Has(NeedIdentity) {
		out |= primitiveNeedIdentity
	}
	if t.facets.length.Present || t.facets.minLength.Present || t.facets.maxLength.Present {
		out |= primitiveNeedLength
	}
	return out
}

func normalize(s string, mode WhitespaceMode) string {
	if mode == WhitespaceReplace {
		return lex.ReplaceXMLWhitespace(s)
	}
	if mode == WhitespaceCollapse {
		return lex.CollapseXMLWhitespace(s)
	}
	return s
}

func valueIdentityCanonical(v *parsedValue) string {
	if v.atom.kind == primitiveDuration {
		return durationIdentityCanonical(v.atom.duration)
	}
	if v.atom.kind == primitiveDecimal {
		// Integer-derived builtins share the decimal value space; their
		// integer presentation must not change equality with xs:decimal.
		return v.atom.decimal.canonicalText()
	}
	//nolint:exhaustive // Only g* values need a separate value-space identity projection.
	switch v.atom.kind {
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return v.atom.g.identityCanonical()
	}
	return v.canonical
}

func applyFacets(t *typeDef, value *parsedValue, normalized string, scratch *Scratch, budget *evaluationBudget) error {
	f := &t.facets
	if err := applyLengthFacet(f, value); err != nil {
		return err
	}
	if err := applyDigitFacets(f, value); err != nil {
		return err
	}
	if err := applyBounds(f.lower.effective, f.upper.effective, value); err != nil {
		return err
	}
	if err := applyPatternFacets(f.patterns, normalized, scratch, budget); err != nil {
		return err
	}
	return applyEnumerationFacets(f, value)
}

// applyNonBoundFacets applies the facets of f other than its ordered bounds,
// in the order applyFacets applies them.
func applyNonBoundFacets(f *facetProgram, value *parsedValue, normalized string, scratch *Scratch, budget *evaluationBudget) error {
	if err := applyLengthFacet(f, value); err != nil {
		return err
	}
	if err := applyDigitFacets(f, value); err != nil {
		return err
	}
	if err := applyPatternFacets(f.patterns, normalized, scratch, budget); err != nil {
		return err
	}
	return applyEnumerationFacets(f, value)
}

func applyLengthFacet(f *facetProgram, value *parsedValue) error {
	if !f.length.Present && !f.minLength.Present && !f.maxLength.Present {
		return nil
	}
	// XSD 1.0 treats QName and NOTATION length facets as always satisfied;
	// their lexical namespace spelling is schema-owned.
	if !value.isList && (value.atom.kind == primitiveQName || value.atom.kind == primitiveNotation) {
		return nil
	}
	length := value.count
	if !value.isList {
		length = value.atom.lexical.length
	}
	if lengthFacetViolation(f, length) {
		return errLengthFacet
	}
	return nil
}

func lengthFacetViolation(f *facetProgram, length uint32) bool {
	return f.length.Present && length != f.length.Value ||
		f.minLength.Present && length < f.minLength.Value ||
		f.maxLength.Present && length > f.maxLength.Value
}

func applyDigitFacets(f *facetProgram, value *parsedValue) error {
	if !f.totalDigits.Present && !f.fractionDigits.Present {
		return nil
	}
	if value.atom.kind != primitiveDecimal {
		return ErrMetadata
	}
	if digitFacetViolation(f, value.atom.decimal.totalDigits, value.atom.decimal.fractionDigits) {
		return errDigitFacet
	}
	return nil
}

func digitFacetViolation(f *facetProgram, total, fraction uint32) bool {
	return f.totalDigits.Present && total > f.totalDigits.Value ||
		f.fractionDigits.Present && fraction > f.fractionDigits.Value
}

func applyEnumerationFacets(f *facetProgram, value *parsedValue) error {
	if f.enumeration == nil {
		return nil
	}
	if f.enumBase64 {
		prepareBase64EnumerationValue(value)
	}
	if !f.enumeration.contains(value) {
		return errEnumerationFacet
	}
	return nil
}

// prepareBase64EnumerationValue compacts a base64Binary value. A list needs
// none: an item's text holds no whitespace.
func prepareBase64EnumerationValue(value *parsedValue) {
	if !value.isList && value.atom.kind == primitiveBase64Binary {
		prepareBase64Canonical(&value.atom.lexical)
	}
}

// applyBounds orders value against the effective bound of each side of a
// type (sideBounds); a nil bound leaves its side open.
func applyBounds(lower, upper *boundValue, value *parsedValue) error {
	if lower != nil {
		relation, ok := compareAtomic(&value.atom, &lower.value)
		if !ok || !orderedFacetLowerBoundAccepts(lower.exclusive, relation) {
			return errLowerBoundFacet
		}
	}
	if upper != nil {
		relation, ok := compareAtomic(&value.atom, &upper.value)
		if !ok || !orderedFacetUpperBoundAccepts(upper.exclusive, relation) {
			return errUpperBoundFacet
		}
	}
	return nil
}
