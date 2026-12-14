package validate

import (
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

func (s *session) end(line, col int64) error {
	f, ok := s.doc.current()
	if !ok {
		return xsderrors.InternalInvariant("XML end element has no open element", nil)
	}
	contentCaptured, stop := s.validateFrameEnd(f, line, col)
	if stop == nil && s.doc.identity.hasConstraints() {
		stop = s.doc.identity.endElement(identityElementEnd{
			context:           s.doc.context(line, col),
			mode:              f.mode,
			nilled:            f.nilled,
			nillable:          f.nillable,
			simpleContent:     f.simpleContent != schema.NoSimpleType,
			contentCaptured:   contentCaptured,
			assessmentInvalid: f.assessmentInvalid,
		}, s.recover)
	}
	s.doc.allBits = s.doc.allBits[:f.bitBase]
	s.doc.text = s.doc.text[:f.textStart]
	s.doc.commitEnd()
	return stop
}

func (s *session) validateFrameEnd(f *frame, line, col int64) (bool, error) {
	switch f.mode {
	case elementWildcardSkipped:
		return false, nil
	case elementAssessed:
	default:
		return false, xsderrors.InternalInvariant("element assessment mode is invalid", nil)
	}
	if f.nilled {
		return false, nil
	}
	if f.typ.IsComplex() && !s.rt.CompleteContent(f.content) {
		err := s.incompleteContentError(s.doc.context(line, col), f)
		if stop := s.recoverAssessment(err); stop != nil {
			return false, stop
		}
	}
	if f.simpleContent == schema.NoSimpleType {
		if !f.textContent.HasFixedElementValue() {
			return false, nil
		}
		constraint, _ := f.textContent.ValueConstraint()
		err := validateNonSimpleFixedContent(s.doc.context(line, col), f, constraint.Value(), s.doc.text[f.textStart:])
		return false, s.recoverAssessment(err)
	}
	contentCaptured, err := s.validateSimpleContent(f, line, col)
	if err != nil {
		return false, s.recoverAssessment(err)
	}
	return contentCaptured, nil
}
