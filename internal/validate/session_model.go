package validate

import (
	"errors"

	xsdSchema "github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

// acceptChild selects the assessment of a child into the caller-owned start
// and advances the parent's content model past it. A recoverable content
// failure is returned after start holds the lax assessment that recovers it.
func (s *session) acceptChild(parent *frame, rn xsdSchema.RuntimeName, flags xsiStartAttributeFlags, line, col int, start *schemaStart) error {
	if parent.Mode != elementAssessed {
		*start = wildcardSkippedSchemaStart()
		return nil
	}
	policy := childFramePolicy(parent)
	if policy.issue.valid() {
		return s.recoverableChildIssue(rn, line, col, policy.issue, start)
	}
	if issue := childContentPolicy(parent.Type, parent.SimpleContent, parent.Content, rn); issue.valid() {
		return s.recoverableChildIssue(rn, line, col, issue, start)
	}
	scratch := s.contentScratch(parent)
	transition, status := s.rt.NextContent(parent.Content, xsdSchema.ContentInput{
		Name:       rn,
		HasXSIType: flags.Type,
	}, &scratch)
	if status == xsdSchema.ContentTransitionInvalid {
		return xsderrors.InternalInvariant("content model state is invalid", nil)
	}
	if status == xsdSchema.ContentTransitionNoMatch {
		return s.recoverableChildIssue(rn, line, col, s.unexpectedContentIssue(parent, rn), start)
	}
	if !transition.Commit(&parent.Content, &scratch) {
		return xsderrors.InternalInvariant("parent content transition commit failed", nil)
	}
	kind, element := transition.Match()
	switch kind {
	case xsdSchema.ContentMatchStrictMissing:
		return s.recoverableChildIssue(rn, line, col, strictMissingChildIssue(rn), start)
	case xsdSchema.ContentMatchSkip:
		*start = wildcardSkippedSchemaStart()
		return nil
	case xsdSchema.ContentMatchAssessUndeclared:
		*start = undeclaredSchemaStart(s.rt.AnyTypeStart())
		return nil
	case xsdSchema.ContentMatchDeclared:
		if !s.declareStart(start, element) {
			return xsderrors.InternalInvariant("content model matched invalid element declaration", nil)
		}
		return nil
	case xsdSchema.ContentMatchInvalid:
		return xsderrors.InternalInvariant("planned content transition has invalid match kind", nil)
	default:
	}
	return xsderrors.InternalInvariant("planned content transition has invalid match kind", nil)
}

// recoverableChildIssue reports a parent content failure and assesses the
// child laxly, so the child's own subtree still reports its diagnostics.
func (s *session) recoverableChildIssue(rn xsdSchema.RuntimeName, line, col int, issue validationIssue, start *schemaStart) error {
	if err := s.laxSchemaStart(rn, start); err != nil {
		return err
	}
	return validationFromIssue(s.startContext(line, col), issue)
}

// laxSchemaStart selects lax assessment (cvc-assess-elt) for an element no
// particle governs: its global declaration when one exists, otherwise anyType.
func (s *session) laxSchemaStart(rn xsdSchema.RuntimeName, start *schemaStart) error {
	id, ok := s.rt.GlobalElement(rn)
	if !ok {
		*start = undeclaredSchemaStart(s.rt.AnyTypeStart())
		return nil
	}
	if !s.declareStart(start, id) {
		return xsderrors.InternalInvariant("global element declaration metadata is invalid", nil)
	}
	return nil
}

func (s *session) end(line, col int) error {
	if err := s.doc.ValidateEnd(&s.reader); err != nil {
		return s.doc.EndError(err, line, col, s.limits)
	}
	if s.doc.syntaxOnly {
		return s.doc.CommitEnd(&s.reader)
	}
	f, ok := s.doc.Current()
	if !ok {
		return xsderrors.InternalInvariant("end element has no schema frame", nil)
	}
	contentCaptured, stop := s.validateFrameEnd(f, line, col)
	if errors.Is(stop, errSemanticStop) {
		stop = nil
	} else if stop == nil && s.doc.identity.hasConstraints() {
		result, identityErr := s.doc.identity.endElement(identityElementEnd{
			Context:           s.startContext(line, col),
			Element:           f.Element,
			Mode:              f.Mode,
			Nilled:            f.Nilled,
			SimpleContent:     f.SimpleContent != xsdSchema.NoSimpleType,
			ContentCaptured:   contentCaptured,
			AssessmentInvalid: f.AssessmentInvalid,
		}, s.recover)
		f.AssessmentInvalid = result.AssessmentInvalid
		stop = identityErr
		if errors.Is(stop, errSemanticStop) {
			stop = nil
		}
	}
	s.doc.allBits = s.doc.allBits[:f.BitBase]
	s.doc.text = s.doc.text[:f.TextStart]
	if err := s.doc.CommitEnd(&s.reader); err != nil {
		return err
	}
	return stop
}

func (s *session) validateFrameEnd(f *frame, line, col int) (bool, error) {
	switch f.Mode {
	case elementWildcardSkipped:
		return false, nil
	case elementAssessed:
	default:
		return false, xsderrors.InternalInvariant("element assessment mode is invalid", nil)
	}
	if !f.Nilled {
		if err := s.completeFrame(f, line, col); err != nil {
			if recoverErr := s.recoverAssessment(err); recoverErr != nil {
				return false, recoverErr
			}
		}
	}
	if !s.doc.identity.hasConstraints() &&
		f.SimpleContent == xsdSchema.NoSimpleType && !f.TextContent.HasValueConstraint() {
		return false, nil
	}
	contentCaptured, err := s.validateSimpleContent(f, line, col)
	if err != nil {
		return false, s.recoverAssessment(err)
	}
	return contentCaptured, nil
}

func (s *session) completeFrame(f *frame, line, col int) error {
	if !contentCompletionRequired(f.Nilled, f.Type, f.Content) {
		return nil
	}
	scratch := s.contentScratch(f)
	status := s.rt.CompleteContent(f.Content, &scratch)
	if status == xsdSchema.ContentCompletionInvalid {
		return xsderrors.InternalInvariant("content model state is invalid", nil)
	}
	if status == xsdSchema.ContentCompletionComplete {
		return nil
	}
	return validationFromIssue(s.startContext(line, col), s.incompleteContentIssue(f))
}

func (s *session) contentScratch(f *frame) xsdSchema.ContentScratch {
	return xsdSchema.NewContentScratch(s.doc.allBits, f.BitBase, f.BitLen)
}
