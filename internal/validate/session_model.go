package validate

import (
	"errors"

	xsdSchema "github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

type acceptedChild struct {
	transition        xsdSchema.ContentTransition
	start             schemaStart
	invalidatesParent bool
}

// accepted is caller-owned and borrowed for this call. Successful and
// recoverable branches replace the complete result; fatal errors leave it unused.
func (s *session) acceptChild(parent *frame, rn xsdSchema.RuntimeName, flags xsiStartAttributeFlags, line, col int, accepted *acceptedChild) error {
	if parent.Mode != elementAssessed {
		*accepted = acceptedChild{start: wildcardSkippedSchemaStart()}
		return nil
	}
	policy := childFramePolicy(parent)
	if policy.issue.valid() {
		return s.recoverableChildIssue(rn, line, col, policy.issue, accepted)
	}
	if issue := childContentPolicy(parent.Type, parent.SimpleContent, parent.Content, rn); issue.valid() {
		return s.recoverableChildIssue(rn, line, col, issue, accepted)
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
		return s.recoverableChildIssue(rn, line, col, s.unexpectedContentIssue(parent, rn), accepted)
	}
	return s.acceptMatchedChild(transition, rn, line, col, accepted)
}

func (s *session) acceptMatchedChild(transition xsdSchema.ContentTransition, rn xsdSchema.RuntimeName, line, col int, accepted *acceptedChild) error {
	kind, element := transition.Match()
	switch kind {
	case xsdSchema.ContentMatchStrictMissing:
		return s.acceptStrictMissingChild(transition, rn, line, col, accepted)
	case xsdSchema.ContentMatchSkip:
		*accepted = acceptedChild{start: wildcardSkippedSchemaStart(), transition: transition}
		return nil
	case xsdSchema.ContentMatchAssessUndeclared:
		*accepted = acceptedChild{start: undeclaredSchemaStart(s.rt.AnyTypeStart()), transition: transition}
		return nil
	case xsdSchema.ContentMatchDeclared:
		accepted.transition = transition
		accepted.invalidatesParent = false
		if !s.declareStart(&accepted.start, element) {
			return xsderrors.InternalInvariant("content model matched invalid element declaration", nil)
		}
		return nil
	case xsdSchema.ContentMatchInvalid:
		return xsderrors.InternalInvariant("planned content transition has invalid match kind", nil)
	default:
	}
	return xsderrors.InternalInvariant("planned content transition has invalid match kind", nil)
}

func (s *session) acceptStrictMissingChild(transition xsdSchema.ContentTransition, rn xsdSchema.RuntimeName, line, col int, accepted *acceptedChild) error {
	err := s.recoverableChildIssue(rn, line, col, strictMissingChildIssue(rn), accepted)
	accepted.transition = transition
	return err
}

// recoverableChildIssue reports a parent content failure and assesses the
// child laxly, so the child's own subtree still reports its diagnostics.
func (s *session) recoverableChildIssue(rn xsdSchema.RuntimeName, line, col int, issue validationIssue, accepted *acceptedChild) error {
	*accepted = acceptedChild{}
	if err := s.laxSchemaStart(rn, &accepted.start); err != nil {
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
	if err := s.doc.ValidateEnd(&s.reader, line, col); err != nil {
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
	} else if stop == nil && s.doc.identity.active() {
		result, identityErr := s.doc.identity.endElement(identityElementEnd{
			Context:           s.startContext(line, col),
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
