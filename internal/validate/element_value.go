package validate

import (
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

// validateSimpleContent assesses an element's simple content at its end. Only
// empty text takes the declaration's value constraint; whitespace-only text is
// instance text. A constraint owned by the element's actual type supplies its
// stored value directly. When xsi:type changed the type, the constraint's
// application text is revalidated against the actual type with the
// constraint's schema namespace projection and the instance value-work limit,
// and that supplied value needs no second fixed-value comparison. Instance
// text uses instance namespaces and is compared to a fixed value by typed
// equality.
//
//nolint:gocognit // Keeping the raw fast-path gate here avoids copying full constraints into a helper.
func (s *session) validateSimpleContent(f *frame, line, col int64) (bool, error) {
	typeID := f.simpleContent
	rawText := s.doc.text[f.textStart:]
	identityTarget, identityErr := s.doc.identity.prepareElementValue(s.doc.depth())
	if identityErr != nil {
		return false, identityErr
	}
	unread := !identityTarget.needsIdentity() && !f.textContent.HasValueConstraint()
	if unread {
		decided, err := s.rt.ValueProgram().AdmitBytes(typeID, rawText, s.limits.evaluation(&s.patternTotal), &s.valueScratch)
		if err != nil {
			return false, simpleValueError(s.doc.context(line, col), msgInvalidSimpleContent, err, s.limits.evaluation(&s.patternTotal))
		}
		if decided {
			return true, nil
		}
	}
	ctx := s.doc.context(line, col)
	input, ok := s.rt.ValueProgram().InputRequirements(typeID)
	if !ok {
		return false, xsderrors.InternalInvariant("simple content input metadata is invalid", nil)
	}
	if unread {
		v, err := s.validateSimpleValueBytes(typeID, rawText, input, valueUse{target: identityTarget, input: input}.elementRequest())
		if err != nil {
			return false, simpleValueError(ctx, msgInvalidSimpleContent, err, s.limits.evaluation(&s.patternTotal))
		}
		return true, s.doc.identity.assessValue(ctx, identityTarget, v, nil)
	}
	constraint, constrained := f.textContent.ValueConstraint()
	if len(rawText) == 0 && constrained {
		// cvc-elt clause 5.1.2 validates the constraint against the actual
		// type in the element's namespace scope, the reading recorded in
		// docs/spec/INTERPRETATIONS.md. Only a value whose lexical mapping
		// reads no namespace bindings can reuse the value compiled against
		// the same type.
		if constraint.OwnerType() == f.typ && !input.NeedsQName {
			return true, s.doc.identity.assessValue(ctx, identityTarget, constraint.Value().Value(), nil)
		}
		return s.applyElementValueConstraint(ctx, typeID, constraint.Value(), identityTarget, input)
	}
	return s.validateElementSimpleContentValue(ctx, typeID, rawText, constraint, identityTarget, input)
}

func (s *session) applyElementValueConstraint(ctx startContext, typeID schema.SimpleTypeID, constraint schema.ValueConstraintRead, target identityValueTarget, input value.InputRequirements) (bool, error) {
	result, err := s.validateOwnedSimpleValue(typeID, constraint.ApplicationText(), input, valueUse{target: target, input: input}.elementRequest().needs)
	if err != nil {
		return false, s.elementSimpleContentValueError(ctx, target, err)
	}
	// The constraint supplies this value. Its actual type must accept it, but
	// stronger normalization cannot make it disagree with its own source.
	return true, s.doc.identity.assessValue(ctx, target, result, nil)
}

func (s *session) validateElementSimpleContentValue(ctx startContext, typeID schema.SimpleTypeID, rawText []byte, constraint schema.ElementValueConstraint, target identityValueTarget, input value.InputRequirements) (bool, error) {
	result, err := s.validateSimpleValueBytes(typeID, rawText, input, valueUse{target: target, input: input, fixed: constraint.Fixed()}.elementRequest())
	if err != nil {
		return false, s.elementSimpleContentValueError(ctx, target, err)
	}
	return s.commitElementSimpleContentValue(ctx, result, constraint, target)
}

func (s *session) elementSimpleContentValueError(ctx startContext, target identityValueTarget, err error) error {
	if rejectErr := s.doc.identity.rejectValue(target); rejectErr != nil {
		return rejectErr
	}
	return simpleValueError(ctx, msgInvalidSimpleContent, err, s.limits.evaluation(&s.patternTotal))
}

func (s *session) commitElementSimpleContentValue(ctx startContext, result value.Value, constraint schema.ElementValueConstraint, target identityValueTarget) (bool, error) {
	var mismatch error
	if constraint.Fixed() {
		mismatch = fixedElementMismatch(ctx, result, constraint.Value())
	}
	return true, s.doc.identity.assessValue(ctx, target, result, mismatch)
}

// fixedElementMismatch returns the diagnostic of an element value that
// differs from its fixed value in value space, or nil when they agree.
func fixedElementMismatch(ctx startContext, result value.Value, fixed schema.ValueConstraintRead) error {
	equal, valid := fixedValueEqual(result, fixed.Value())
	if equal {
		return nil
	}
	if !valid {
		return xsderrors.InternalInvariant("fixed element value-space identity is missing", nil)
	}
	return validation(ctx, xsderrors.CodeValidationElement, fixedElementMessage(result.DiagnosticText(), fixed.DiagnosticText()))
}

// validateNonSimpleFixedContent checks a fixed value on untyped mixed content
// by lexical equality with the constraint's application text; element
// children always conflict and empty text takes the constraint.
func validateNonSimpleFixedContent(
	ctx startContext, f *frame,
	fixed schema.ValueConstraintRead,
	rawText []byte,
) error {
	if f.hasChild {
		return validation(ctx, xsderrors.CodeValidationElement, fixedChildContentMessage(fixed.DiagnosticText()))
	}
	if len(rawText) != 0 && string(rawText) != fixed.ApplicationText() {
		return validation(ctx, xsderrors.CodeValidationElement, fixedElementMessage(rawText, fixed.ApplicationText()))
	}
	return nil
}
