package validate

import (
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/pkg/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

func (s *session) validateAttributes(typ schema.TypeID, attrs []xmlstream.Attr, line, col int64) error {
	set, isComplex := s.rt.AttributeUses(typ)
	if !isComplex {
		return s.validateSimpleTypeAttributes(attrs, line, col)
	}
	return s.validateAttributeSet(&set, attrs, line, col)
}

// attributeValue reads attr through the instance reader. The session never
// configures the reader to skip values, so the read fails only as reader
// misuse.
func (s *session) attributeValue(attr *xmlstream.Attr) (string, error) {
	lexical, err := s.reader.AttrValue(attr)
	if err != nil {
		return "", s.parseError(err)
	}
	return lexical, nil
}

func (s *session) validateAttributeSet(set *schema.AttributeUseSetRead, attrs []xmlstream.Attr, line, col int64) error {
	seen := s.attributePresence.begin(set)
	ctx := s.doc.context(line, col)
	for i := range attrs {
		if err := s.validateAttribute(ctx, set, &seen, &attrs[i], line, col); err != nil {
			return err
		}
	}
	if err := s.validateRequiredAttributes(ctx, set, seen); err != nil {
		return err
	}
	return s.validateDefaultAttributes(ctx, set, seen)
}

func (s *session) validateAttribute(ctx startContext, set *schema.AttributeUseSetRead, seen *attributeSeen, attr *xmlstream.Attr, line, col int64) error {
	if attr.Name.Space != "" {
		handled, err := s.validateReservedAttribute(attr, line, col)
		if err == nil && handled && set.RequiredSlots().Len() != 0 {
			err = s.markIntrinsicAttributePresent(set, seen, attr)
		}
		if err != nil || handled {
			return err
		}
	}
	// Resolved here, as in session.start: a helper would not inline.
	namespace, local := attr.Symbols()
	rn := s.rt.ResolveSymbols(namespace, local, attr.Name.Space, attr.Name.Local)
	handled, err := s.validateDeclaredAttribute(ctx, set, seen, rn, attr)
	if err != nil || handled {
		return err
	}
	return s.recoverAssessment(s.validateWildcardAttribute(ctx, set, rn, attr))
}

// Intrinsic XSI assessment bypasses declared value constraints, but physical
// presence still satisfies required uses. Every schema interns the XSI
// attribute names with their built-in declarations, so an unknown one is an
// internal invariant.
func (s *session) markIntrinsicAttributePresent(set *schema.AttributeUseSetRead, seen *attributeSeen, attr *xmlstream.Attr) error {
	if xsiAttributeOf(attr.Name) == notXSIAttribute {
		return nil
	}
	namespace, local := attr.Symbols()
	q, known := s.rt.ResolveSymbols(namespace, local, attr.Name.Space, attr.Name.Local).LookupQName()
	if !known {
		return xsderrors.InternalInvariant("XSI attribute name is missing", nil)
	}
	if _, slot, ok := set.LookupDeclaredUse(q); ok {
		seen.mark(slot)
	}
	return nil
}

func (s *session) validateDeclaredAttribute(ctx startContext, set *schema.AttributeUseSetRead, seen *attributeSeen, rn schema.RuntimeName, attr *xmlstream.Attr) (bool, error) {
	q, known := rn.LookupQName()
	if !known {
		return false, nil
	}
	use, slot, ok := set.LookupDeclaredUse(q)
	if !ok {
		return false, nil
	}
	seen.mark(slot)
	identityTarget, err := s.doc.identity.prepareAttributeValue(rn, s.doc.depth())
	if err != nil {
		return true, s.recoverAssessment(err)
	}
	if use.TypeUnavailable() {
		return true, s.recoverAssessment(s.rejectAttributeIdentityValue(identityTarget, attributeValidation(ctx, unavailableAttributeTypeMessage(rn))))
	}
	var fixed *schema.ValueConstraintRead
	if constraint, ok := use.FixedValue(); ok {
		fixed = &constraint
	}
	plan := attributeValuePlan{typeID: use.TypeID(), target: identityTarget, input: use.InputRequirements(), fixed: fixed}
	return true, s.recoverAssessment(s.assessAttributeValue(ctx, &plan, attr, rn))
}

func (s *session) validateSimpleTypeAttributes(attrs []xmlstream.Attr, line, col int64) error {
	if len(attrs) == 0 {
		return nil
	}
	ctx := s.doc.context(line, col)
	for i := range attrs {
		a := &attrs[i]
		if a.Name.Space != "" {
			if handled, err := s.validateReservedAttribute(a, line, col); err != nil {
				return err
			} else if handled {
				continue
			}
		}
		namespace, local := a.Symbols()
		rn := s.rt.ResolveSymbols(namespace, local, a.Name.Space, a.Name.Local)
		if err := s.recoverAssessment(s.rejectUnassessedAttribute(rn, attributeValidation(ctx, simpleTypeAttributeMessage(rn)))); err != nil {
			return err
		}
	}
	return nil
}

// validateReservedAttribute handles a namespace declaration and assesses an
// XSI attribute. Only an attribute in a namespace can be either, so callers
// skip the call for an unqualified one.
func (s *session) validateReservedAttribute(attr *xmlstream.Attr, line, col int64) (bool, error) {
	name := attr.Name
	if xmlstream.IsExpandedNamespaceName(name) {
		return true, nil
	}
	xsi := xsiAttributeOf(name)
	if xsi == notXSIAttribute {
		return false, nil
	}
	hint, constrained := xsi.schemaLocationHint(), s.doc.identity.hasConstraints()
	if !hint && !constrained {
		return true, nil
	}
	lexical, err := s.attributeValue(attr)
	if err != nil {
		return true, err
	}
	evaluation := xsiEvaluation{
		ctx:      s.doc.context(line, col),
		rt:       s.rt,
		name:     name,
		resolver: value.Resolver{QName: s.qnameResolver()},
		eval:     s.limits.evaluation(&s.patternTotal),
		scratch:  &s.valueScratch,
	}
	if hint {
		if err := s.recoverAssessment(evaluation.checkSchemaLocationHint(lexical)); err != nil {
			return true, err
		}
	}
	if !constrained {
		return true, nil
	}
	return true, s.captureXSIAttributeIdentity(&evaluation, lexical)
}

// attributeValuePlan is the assessment of one attribute value against its
// declaration, whether an attribute use or an attribute wildcard admitted it.
type attributeValuePlan struct {
	// fixed is the declaration's fixed value, nil when it has none.
	fixed  *schema.ValueConstraintRead
	target identityValueTarget
	typeID schema.SimpleTypeID
	input  value.InputRequirements
	// wildcard reports that an attribute wildcard admitted the attribute.
	wildcard bool
}

func (s *session) assessAttributeValue(ctx startContext, plan *attributeValuePlan, attr *xmlstream.Attr, rn schema.RuntimeName) error {
	request := valueUse{target: plan.target, input: plan.input, fixed: plan.fixed != nil}.attributeRequest()
	if !request.owned {
		if raw, ok := s.reader.AttrRawValue(attr); ok {
			v, err := s.rt.ValueProgram().ValidateBytes(plan.typeID, raw, value.Resolver{}, request.needs, s.limits.evaluation(&s.patternTotal), &s.valueScratch)
			if err != nil {
				return s.attributeValueError(ctx, plan, rn, err)
			}
			return s.doc.identity.assessValue(ctx, plan.target, v, nil)
		}
	}
	lexical, err := s.attributeValue(attr)
	if err != nil {
		return s.rejectAttributeIdentityValue(plan.target, err)
	}
	v, err := s.validateOwnedSimpleValue(plan.typeID, lexical, plan.input, request.needs)
	if err != nil {
		return s.attributeValueError(ctx, plan, rn, err)
	}
	return s.doc.identity.assessValue(ctx, plan.target, v, plan.fixedMismatch(ctx, request.fixed, v, rn, lexical))
}

// fixedMismatch returns the diagnostic of an attribute value that differs
// from its fixed value as comparison compares them, or nil when they agree or
// no value is fixed.
func (p *attributeValuePlan) fixedMismatch(ctx startContext, comparison fixedComparison, actual value.Value, rn schema.RuntimeName, lexical string) error {
	switch comparison {
	case fixedByText:
		if lexical != p.fixed.CanonicalText() {
			return attributeValidation(ctx, fixedAttributeMessage(rn, lexical, p.fixed.DiagnosticText()))
		}
	case fixedByValue:
		equal, valid := fixedValueEqual(actual, p.fixed.Value())
		if !equal && !valid {
			return xsderrors.InternalInvariant("fixed attribute value-space identity is missing", nil)
		}
		if !equal {
			return attributeValidation(ctx, fixedAttributeMessage(rn, lexical, p.fixed.DiagnosticText()))
		}
	case noFixedValue:
	}
	return nil
}

func (s *session) attributeValueError(ctx startContext, plan *attributeValuePlan, rn schema.RuntimeName, err error) error {
	if rejectErr := s.doc.identity.rejectValue(plan.target); rejectErr != nil {
		return rejectErr
	}
	message := invalidAttributeMessage(rn)
	if plan.wildcard {
		message = invalidWildcardAttributeMessage(rn)
	}
	return simpleValueError(ctx, message, err, s.limits.evaluation(&s.patternTotal))
}

func (s *session) rejectAttributeIdentityValue(target identityValueTarget, reason error) error {
	if err := s.doc.identity.rejectValue(target); err != nil {
		return err
	}
	return reason
}

// validateWildcardAttribute assesses an attribute that no attribute use of
// set declares. Every disposition leaves the attribute's identity target
// settled, so a caller neither rejects nor captures it.
func (s *session) validateWildcardAttribute(
	ctx startContext, set *schema.AttributeUseSetRead,
	rn schema.RuntimeName,
	attr *xmlstream.Attr,
) error {
	match, valid := matchAttributeWildcard(s.rt, set.Wildcard(), rn)
	if !valid {
		return xsderrors.InternalInvariant("attribute wildcard state is invalid", nil)
	}
	switch match.disposition {
	case attributeWildcardNoMatch:
		return s.rejectUnassessedAttribute(rn, attributeValidation(ctx, undeclaredAttributeMessage(rn)))
	case attributeWildcardStrictMissing:
		return s.rejectUnassessedAttribute(rn, attributeValidation(ctx, strictAttributeMessage(rn)))
	case attributeWildcardSkip:
		return nil
	case attributeWildcardLaxMissing:
		return s.captureUnknownIdentityAttribute(ctx, rn)
	case attributeWildcardDeclared:
		return s.validateKnownWildcardAttribute(ctx, set, s.rt.AttributeDecl(match.attribute), rn, attr)
	}
	return xsderrors.InternalInvariant("attribute wildcard match disposition is invalid", nil)
}

type attributeWildcardDisposition uint8

const (
	attributeWildcardNoMatch attributeWildcardDisposition = iota
	attributeWildcardSkip
	attributeWildcardDeclared
	attributeWildcardLaxMissing
	attributeWildcardStrictMissing
)

type attributeWildcardMatch struct {
	attribute   schema.AttributeID
	disposition attributeWildcardDisposition
}

func matchAttributeWildcard(rt *schema.Schema, wildcard schema.WildcardID, name schema.RuntimeName) (attributeWildcardMatch, bool) {
	if wildcard == schema.NoWildcard {
		return attributeWildcardMatch{}, true
	}
	w := rt.WildcardView(wildcard)
	if !w.Allows(name) {
		return attributeWildcardMatch{}, true
	}
	var missing attributeWildcardDisposition
	switch w.Process() {
	case schema.ProcessSkip:
		return attributeWildcardMatch{disposition: attributeWildcardSkip}, true
	case schema.ProcessStrict:
		missing = attributeWildcardStrictMissing
	case schema.ProcessLax:
		missing = attributeWildcardLaxMissing
	default:
		return attributeWildcardMatch{}, false
	}
	if q, known := name.LookupQName(); known {
		if attribute, found := rt.LookupGlobalAttribute(q); found {
			return attributeWildcardMatch{
				attribute:   attribute,
				disposition: attributeWildcardDeclared,
			}, true
		}
	}
	return attributeWildcardMatch{disposition: missing}, true
}

// captureUnknownIdentityAttribute records an attribute that a lax wildcard
// admitted without a declaration; identity fields see it as an unknown value.
func (s *session) captureUnknownIdentityAttribute(ctx startContext, rn schema.RuntimeName) error {
	target, err := s.doc.identity.prepareAttributeValue(rn, s.doc.depth())
	if err != nil {
		return err
	}
	return s.doc.identity.captureUnknownValue(ctx, target)
}

// rejectUnassessedAttribute invalidates the identity fields that select an
// attribute nothing assessed, and returns reason, the attribute's diagnostic.
func (s *session) rejectUnassessedAttribute(rn schema.RuntimeName, reason error) error {
	target, err := s.doc.identity.prepareAttributeValue(rn, s.doc.depth())
	if err != nil {
		return err
	}
	return s.rejectAttributeIdentityValue(target, reason)
}

// validateKnownWildcardAttribute assesses a wildcard-admitted attribute that
// has a global declaration. An unavailable declared type fails first. An
// ID-typed declaration conflicts with an ID attribute use of the set even when
// that use is absent from the instance.
func (s *session) validateKnownWildcardAttribute(
	ctx startContext, set *schema.AttributeUseSetRead,
	decl schema.AttributeDeclRead,
	rn schema.RuntimeName,
	attr *xmlstream.Attr,
) error {
	identityTarget, targetErr := s.doc.identity.prepareAttributeValue(rn, s.doc.depth())
	if targetErr != nil {
		return targetErr
	}
	if err := s.validateAttributeTypeAvailable(ctx, decl.TypeID(), rn); err != nil {
		return s.rejectAttributeIdentityValue(identityTarget, err)
	}
	input, ok := s.rt.ValueProgram().InputRequirements(decl.TypeID())
	if !ok {
		return s.rejectAttributeIdentityValue(identityTarget, xsderrors.InternalInvariant("attribute input metadata is invalid", nil))
	}
	plan := attributeValuePlan{typeID: decl.TypeID(), target: identityTarget, input: input, wildcard: true}
	if constraint, ok := decl.FixedValue(); ok {
		plan.fixed = &constraint
	}
	if set.HasIDUse() && input.CarriesID {
		return s.rejectWildcardIDAttribute(ctx, &plan, attr, rn)
	}
	return s.assessAttributeValue(ctx, &plan, attr, rn)
}

// rejectWildcardIDAttribute reports an ID attribute that conflicts with an ID
// attribute use of its element (cvc-complex-type 5.2). The conflict is the one
// diagnostic of the attribute, whether or not its value is valid.
func (s *session) rejectWildcardIDAttribute(ctx startContext, plan *attributeValuePlan, attr *xmlstream.Attr, rn schema.RuntimeName) error {
	conflict := attributeValidation(ctx, msgWildcardIDDeclaredUse)
	lexical, err := s.attributeValue(attr)
	if err != nil {
		return s.rejectAttributeIdentityValue(plan.target, err)
	}
	v, err := s.validateOwnedSimpleValue(plan.typeID, lexical, plan.input, 0)
	if err == nil {
		return s.doc.identity.rejectIDAttribute(ctx, plan.target, v, conflict)
	}
	if invalid := s.attributeValueError(ctx, plan, rn, err); !xsderrors.IsConclusiveValidation(invalid) {
		return invalid
	}
	return conflict
}

func (s *session) validateAttributeTypeAvailable(ctx startContext, id schema.SimpleTypeID, rn schema.RuntimeName) error {
	if s.rt.SimpleTypeUnavailable(id) {
		return attributeValidation(ctx, unavailableAttributeTypeMessage(rn))
	}
	return nil
}

func (s *session) validateRequiredAttributes(ctx startContext, set *schema.AttributeUseSetRead, seen attributeSeen) error {
	for slot := range set.RequiredSlots().All() {
		if err := s.recoverAssessment(requiredAttributeError(s.rt, ctx, set, seen, slot)); err != nil {
			return err
		}
	}
	return nil
}

func requiredAttributeError(rt *schema.Schema, ctx startContext, set *schema.AttributeUseSetRead, seen attributeSeen, slot uint32) error {
	if seen.has(int(slot)) {
		return nil
	}
	name, err := rt.DiagnosticName(set.NameAt(slot))
	if err != nil {
		return err
	}
	return attributeValidation(ctx, requiredAttributeMessage(name))
}

func (s *session) validateDefaultAttributes(ctx startContext, set *schema.AttributeUseSetRead, seen attributeSeen) error {
	// The pending selections are read as a field, and the evaluator is asked
	// only for a type with a default a field observes: a call here would cost
	// every element start that reaches its attributes.
	fieldsPending := len(s.doc.identity.selections) != 0 && set.FieldsObserveAbsentValues() && s.doc.identity.awaitsAttributeFields()
	for slot := range set.AbsentValueSlots(fieldsPending).All() {
		if err := s.recoverAssessment(s.validateDefaultAttribute(ctx, set, seen, slot)); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) validateDefaultAttribute(ctx startContext, set *schema.AttributeUseSetRead, seen attributeSeen, slot uint32) error {
	if seen.has(int(slot)) {
		return nil
	}
	target, err := s.doc.identity.prepareDeclaredAttributeValue(set.NameAt(slot), s.doc.depth())
	if err != nil {
		return err
	}
	return s.doc.identity.assessValue(ctx, target, set.AbsentValueAt(slot), nil)
}

func (s *session) captureXSIAttributeIdentity(evaluation *xsiEvaluation, lexical string) error {
	rn := s.rt.ResolveName(evaluation.name.Space, evaluation.name.Local)
	target, err := s.doc.identity.prepareAttributeValue(rn, s.doc.depth())
	if err != nil {
		return err
	}
	return s.recover(s.doc.identity.captureXSIAttribute(target, evaluation, lexical))
}
