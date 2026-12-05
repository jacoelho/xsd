package validate

import (
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

func (s *session) validateAttributes(typ schema.TypeID, attrs []xmlstream.Attr, line, col int) error {
	set, isComplex, ok := s.rt.AttributeUseSetForType(typ)
	if !isComplex {
		return s.validateSimpleTypeAttributes(attrs, line, col)
	}
	if !ok {
		return xsderrors.InternalInvariant("complex attribute use set is invalid", nil)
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

func (s *session) validateAttributeSet(set *schema.AttributeUseSetRead, attrs []xmlstream.Attr, line, col int) error {
	seen := s.attributePresence.begin(set)
	ctx := s.startContext(line, col)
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

func (s *session) validateAttribute(ctx startContext, set *schema.AttributeUseSetRead, seen *attributeSeen, attr *xmlstream.Attr, line, col int) error {
	if attr.Name.Space != "" {
		handled, err := s.validateReservedAttribute(attr, line, col)
		if err != nil || handled {
			if handled && set.RequiredSlots().Len() != 0 {
				s.markIntrinsicAttributePresent(set, seen, attr)
			}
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
// presence still satisfies required uses.
func (s *session) markIntrinsicAttributePresent(set *schema.AttributeUseSetRead, seen *attributeSeen, attr *xmlstream.Attr) {
	if xsiAttributeOf(attr.Name) == notXSIAttribute {
		return
	}
	namespace, local := attr.Symbols()
	q, known := s.rt.ResolveSymbols(namespace, local, attr.Name.Space, attr.Name.Local).QName()
	if !known {
		return
	}
	if _, slot, ok := set.DeclaredUse(q); ok {
		seen.mark(slot)
	}
}

func (s *session) validateDeclaredAttribute(ctx startContext, set *schema.AttributeUseSetRead, seen *attributeSeen, rn schema.RuntimeName, attr *xmlstream.Attr) (bool, error) {
	q, known := rn.QName()
	if !known {
		return false, nil
	}
	use, slot, ok := set.DeclaredUse(q)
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
	input := use.InputRequirements()
	plan := attributeValuePlan{
		typeID: use.TypeID(), target: identityTarget, input: input,
		request: valueUse{target: identityTarget, input: input, fixed: use.HasFixedValue()}.attributeRequest(),
	}
	if use.HasFixedValue() {
		fixed, _ := set.FixedValue(slot)
		plan.fixed = &fixed
	}
	return true, s.recoverAssessment(s.assessAttributeValue(ctx, &plan, attr, rn))
}

func (s *session) validateSimpleTypeAttributes(attrs []xmlstream.Attr, line, col int) error {
	if len(attrs) == 0 {
		return nil
	}
	ctx := s.startContext(line, col)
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
func (s *session) validateReservedAttribute(attr *xmlstream.Attr, line, col int) (bool, error) {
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
		ctx:      s.startContext(line, col),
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
	// fixed is the fixed value request.fixed compares with. It is read only
	// when request.fixed selects a comparison.
	fixed   *schema.ValueConstraintRead
	target  identityValueTarget
	typeID  schema.SimpleTypeID
	input   value.InputRequirements
	request valueRequest
	// wildcard reports that an attribute wildcard admitted the attribute.
	wildcard bool
}

func (s *session) assessAttributeValue(ctx startContext, plan *attributeValuePlan, attr *xmlstream.Attr, rn schema.RuntimeName) error {
	if !plan.request.owned {
		if raw, ok := s.reader.AttrRawValue(attr); ok {
			v, err := s.rt.ValueProgram().ValidateBytes(plan.typeID, raw, value.Resolver{}, plan.request.needs, s.limits.evaluation(&s.patternTotal), &s.valueScratch)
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
	v, err := s.validateOwnedSimpleValue(plan.typeID, lexical, plan.input, plan.request.needs)
	if err != nil {
		return s.attributeValueError(ctx, plan, rn, err)
	}
	return s.doc.identity.assessValue(ctx, plan.target, v, plan.fixedMismatch(ctx, v, rn, lexical))
}

// fixedMismatch returns the diagnostic of an attribute value that differs
// from its fixed value, or nil when they agree or no value is fixed.
func (p *attributeValuePlan) fixedMismatch(ctx startContext, actual value.Value, rn schema.RuntimeName, lexical string) error {
	switch p.request.fixed {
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
	return simpleValueError(ctx, xsderrors.CodeValidationFacet, message, err, s.limits.evaluation(&s.patternTotal))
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
		decl, ok := s.rt.AttributeDecl(match.attribute)
		if !ok {
			return xsderrors.InternalInvariant("attribute wildcard matched invalid declaration", nil)
		}
		return s.validateKnownWildcardAttribute(ctx, set, decl, rn, attr)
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
	w, ok := rt.WildcardView(wildcard)
	if !ok {
		return attributeWildcardMatch{}, false
	}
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
	if q, known := name.QName(); known {
		attribute, found, valid := rt.GlobalAttribute(q)
		if !valid {
			return attributeWildcardMatch{}, false
		}
		if found {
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
// that use is absent from the instance, and the conflict is reported before
// any value is recorded.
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
	if set.HasIDUse() && input.CarriesID {
		return s.rejectAttributeIdentityValue(identityTarget, attributeValidation(ctx, msgWildcardIDDeclaredUse))
	}
	fixed, hasFixed := decl.FixedValue()
	return s.assessAttributeValue(ctx, &attributeValuePlan{
		typeID: decl.TypeID(), target: identityTarget, input: input, fixed: &fixed, wildcard: true,
		request: valueUse{target: identityTarget, input: input, fixed: hasFixed}.attributeRequest(),
	}, attr, rn)
}

func (s *session) validateAttributeTypeAvailable(ctx startContext, id schema.SimpleTypeID, rn schema.RuntimeName) error {
	unavailable, ok := s.rt.SimpleTypeUnavailable(id)
	if !ok {
		return xsderrors.InternalInvariant("attribute type metadata is invalid", nil)
	}
	if unavailable {
		return attributeValidation(ctx, unavailableAttributeTypeMessage(rn))
	}
	return nil
}

func (s *session) validateRequiredAttributes(ctx startContext, set *schema.AttributeUseSetRead, seen attributeSeen) error {
	required := set.RequiredSlots()
	for slotIndex := range required.Len() {
		if err := s.recoverAssessment(requiredAttributeError(s.rt, ctx, set, seen, required, slotIndex)); err != nil {
			return err
		}
	}
	return nil
}

func requiredAttributeError(rt *schema.Schema, ctx startContext, set *schema.AttributeUseSetRead, seen attributeSeen, required schema.AttributeUseSlots, slotIndex int) error {
	slot, ok := required.At(slotIndex)
	if !ok {
		return xsderrors.InternalInvariant("required attribute slot is invalid", nil)
	}
	if seen.has(int(slot)) {
		return nil
	}
	use, ok := set.UseAt(int(slot))
	if !ok {
		return xsderrors.InternalInvariant("required attribute slot is invalid", nil)
	}
	name, ok := rt.DiagnosticAttributeName(use.Name())
	if !ok {
		return xsderrors.InternalInvariant("required attribute name is invalid", nil)
	}
	return attributeValidation(ctx, requiredAttributeMessage(name))
}

func (s *session) validateDefaultAttributes(ctx startContext, set *schema.AttributeUseSetRead, seen attributeSeen) error {
	// The pending selections are read as a field, and the evaluator is asked
	// only for a type with a default a field observes: a call here would cost
	// every element start that reaches its attributes.
	fieldsPending := len(s.doc.identity.selections) != 0 && set.FieldsObserveAbsentValues() && s.doc.identity.awaitsAttributeFields()
	absent := set.AbsentValueSlots(fieldsPending)
	for slotIndex := range absent.Len() {
		if err := s.recoverAssessment(s.validateDefaultAttribute(ctx, set, seen, absent, slotIndex)); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) validateDefaultAttribute(ctx startContext, set *schema.AttributeUseSetRead, seen attributeSeen, absent schema.AttributeUseSlots, slotIndex int) error {
	slot, ok := absent.At(slotIndex)
	if !ok {
		return xsderrors.InternalInvariant("absent-value attribute slot is invalid", nil)
	}
	if seen.has(int(slot)) {
		return nil
	}
	use, ok := set.UseAt(int(slot))
	if !ok {
		return xsderrors.InternalInvariant("absent-value attribute slot is invalid", nil)
	}
	vc, ok := use.AbsentValueConstraint()
	if !ok {
		return xsderrors.InternalInvariant("absent-value attribute slot has no value", nil)
	}
	return s.applyDefaultAttributeValue(ctx, use, vc.Value())
}

func (s *session) applyDefaultAttributeValue(ctx startContext, use schema.AttributeUseRead, v value.Value) error {
	target, err := s.doc.identity.prepareDeclaredAttributeValue(use.Name(), s.doc.depth())
	if err != nil {
		return err
	}
	return s.doc.identity.assessValue(ctx, target, v, nil)
}

func (s *session) captureXSIAttributeIdentity(evaluation *xsiEvaluation, lexical string) error {
	rn := s.rt.ResolveName(evaluation.name.Space, evaluation.name.Local)
	target, err := s.doc.identity.prepareAttributeValue(rn, s.doc.depth())
	if err != nil {
		return err
	}
	return s.recover(s.doc.identity.captureXSIAttribute(target, evaluation, lexical))
}
