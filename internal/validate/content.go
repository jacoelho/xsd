package validate

import (
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

type validationIssue struct {
	code    xsderrors.Code
	message string
}

func (i validationIssue) present() bool {
	return i.code != ""
}

func childContentPolicy(typ schema.TypeID, simpleContent schema.SimpleTypeID) validationIssue {
	if !typ.IsComplex() {
		return validationIssue{code: xsderrors.CodeValidationContent, message: msgSimpleTypeChild}
	}
	if simpleContent != schema.NoSimpleType {
		return validationIssue{code: xsderrors.CodeValidationContent, message: msgSimpleContentChild}
	}
	return validationIssue{}
}

// acceptChild selects the assessment of a child into the caller-owned start
// and advances the parent's content model past it. A recoverable content
// failure is returned after start holds the lax assessment that recovers it.
func (s *session) acceptChild(parent *frame, rn schema.RuntimeName, flags xsiStartAttributeFlags, line, col int, start *schemaStart) error {
	if parent.mode != elementAssessed {
		*start = wildcardSkippedSchemaStart()
		return nil
	}
	if parent.nilled {
		return s.recoverableChildIssue(rn, line, col, nilledContentIssue(), start)
	}
	if issue := childContentPolicy(parent.typ, parent.simpleContent); issue.present() {
		return s.recoverableChildIssue(rn, line, col, issue, start)
	}
	scratch := s.contentScratch(parent)
	kind, element := s.rt.NextContent(&parent.content, schema.ContentInput{
		Name:       rn,
		HasXSIType: flags.xsiType,
	}, &scratch)
	switch kind {
	case schema.ContentMatchNone:
		issue, err := s.unexpectedContentIssue(parent, rn)
		if err != nil {
			return err
		}
		return s.recoverableChildIssue(rn, line, col, issue, start)
	case schema.ContentMatchStrictMissing:
		return s.recoverableChildIssue(rn, line, col, strictMissingChildIssue(rn), start)
	case schema.ContentMatchSkip:
		*start = wildcardSkippedSchemaStart()
		return nil
	case schema.ContentMatchAssessUndeclared:
		*start = undeclaredSchemaStart(s.rt.AnyTypeStart())
		return nil
	case schema.ContentMatchDeclared:
		if !s.declareStart(start, element) {
			return xsderrors.InternalInvariant("content model matched invalid element declaration", nil)
		}
		return nil
	case schema.ContentMatchInvalid:
	}
	return xsderrors.InternalInvariant("content model state is invalid", nil)
}

// recoverableChildIssue reports a parent content failure and assesses the
// child laxly, so the child's own subtree still reports its diagnostics.
func (s *session) recoverableChildIssue(rn schema.RuntimeName, line, col int, issue validationIssue, start *schemaStart) error {
	if err := s.laxSchemaStart(rn, start); err != nil {
		return err
	}
	return validation(s.startContext(line, col), issue.code, issue.message)
}

func (s *session) unexpectedContentIssue(parent *frame, name schema.RuntimeName) (validationIssue, error) {
	scratch := s.contentScratch(parent)
	expected, valid := s.rt.ExpectedContent(parent.content, &scratch, schema.ExpectedNextChild)
	if !valid {
		return validationIssue{}, xsderrors.InternalInvariant(msgContentExpectationMetadata, nil)
	}
	if expected.Len() == 0 && !expected.More {
		return unexpectedChildIssue(name), nil
	}
	return validationIssue{code: xsderrors.CodeValidationElement, message: "unexpected child element " + name.Quoted() + "; expected next child " + contentExpectationMessage(s.rt, expected)}, nil
}

// laxSchemaStart selects lax assessment (cvc-assess-elt) for an element no
// particle governs: its global declaration when one exists, otherwise anyType.
func (s *session) laxSchemaStart(rn schema.RuntimeName, start *schemaStart) error {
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

func (s *session) chars(tok *xmlstream.Token) error {
	f, ok := s.doc.current()
	if !ok {
		// Reader.Next admits only literal whitespace outside the document
		// element; all other outside-root data is returned as a translated
		// stream boundary error before this consumer sees a token.
		return nil
	}
	if s.doc.syntaxOnly || len(tok.Data) == 0 || f.mode != elementAssessed {
		return nil
	}
	if f.nilled {
		return validation(s.startContext(tok.Line, tok.Column), xsderrors.CodeValidationNil, msgNilledContent)
	}
	if f.simpleContent == schema.NoSimpleType {
		keep, err := s.validateComplexCharacterData(f.textContent, tok)
		if err != nil || !keep {
			return err
		}
	}
	if int64(len(s.doc.text)) > s.limits.InstanceTextBytes-int64(len(tok.Data)) {
		return validation(s.startContext(tok.Line, tok.Column), xsderrors.CodeValidationLimit, limitMessage("instance text byte", optionMaxInstanceTextBytes, int64(len(s.doc.text))+int64(len(tok.Data)), s.limits.InstanceTextBytes))
	}
	s.doc.text = append(s.doc.text, tok.Data...)
	return nil
}

// validateComplexCharacterData applies the character policy of a complex
// content type to tok and reports whether the element keeps the text. Empty
// content rejects any nonempty character data, including XML whitespace;
// element-only content permits whitespace only; mixed content keeps its text
// when the element has a fixed value to compare it with. Comments, PIs and
// zero-length CDATA never reach here, so they add no character content.
func (s *session) validateComplexCharacterData(content schema.ElementTextContent, tok *xmlstream.Token) (keep bool, err error) {
	if content.IsEmptyContent() {
		return false, validation(s.startContext(tok.Line, tok.Column), xsderrors.CodeValidationText, msgEmptyText)
	}
	if content.AllowsMixedContent() {
		return content.HasFixedElementValue(), nil
	}
	if !lex.IsXMLWhitespaceBytes(tok.Data) {
		return false, validation(s.startContext(s.reader.ContentPos()), xsderrors.CodeValidationText, msgElementOnlyText)
	}
	return false, nil
}

func (s *session) end(line, col int) error {
	if s.doc.syntaxOnly {
		return s.doc.syntaxEnd(&s.reader, s.limits)
	}
	if err := s.doc.validateEnd(&s.reader); err != nil {
		return s.parseError(err)
	}
	f, ok := s.doc.current()
	if !ok {
		return xsderrors.InternalInvariant("end element has no schema frame", nil)
	}
	contentCaptured, stop := s.validateFrameEnd(f, line, col)
	if stop == nil && s.doc.identity.hasConstraints() {
		stop = s.doc.identity.endElement(identityElementEnd{
			context:           s.startContext(line, col),
			element:           f.element,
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
	if err := s.doc.commitEnd(&s.reader); err != nil {
		return err
	}
	return stop
}

func (s *session) validateFrameEnd(f *frame, line, col int) (bool, error) {
	switch f.mode {
	case elementWildcardSkipped:
		return false, nil
	case elementAssessed:
	default:
		return false, xsderrors.InternalInvariant("element assessment mode is invalid", nil)
	}
	if !f.nilled {
		if err := s.completeFrame(f, line, col); err != nil {
			if recoverErr := s.recoverAssessment(err); recoverErr != nil {
				return false, recoverErr
			}
		}
	}
	if !s.doc.identity.hasConstraints() &&
		f.simpleContent == schema.NoSimpleType && !f.textContent.HasValueConstraint() {
		return false, nil
	}
	contentCaptured, err := s.validateSimpleContent(f, line, col)
	if err != nil {
		return false, s.recoverAssessment(err)
	}
	return contentCaptured, nil
}

func (s *session) incompleteContentError(ctx startContext, parent *frame) error {
	scratch := s.contentScratch(parent)
	expected, valid := s.rt.ExpectedContent(parent.content, &scratch, schema.MissingRequiredContent)
	if !valid {
		return xsderrors.InternalInvariant(msgContentExpectationMetadata, nil)
	}
	return validation(ctx, xsderrors.CodeValidationContent, "content is incomplete; expected next child "+contentExpectationMessage(s.rt, expected))
}

func (s *session) completeFrame(f *frame, line, col int) error {
	if !f.typ.IsComplex() {
		return nil
	}
	switch s.rt.CompleteContent(f.content) {
	case schema.ContentCompletionComplete:
		return nil
	case schema.ContentCompletionIncomplete:
		return s.incompleteContentError(s.startContext(line, col), f)
	case schema.ContentCompletionInvalid:
	}
	return xsderrors.InternalInvariant("content model state is invalid", nil)
}

func (s *session) contentScratch(f *frame) schema.ContentScratch {
	return schema.NewContentScratch(s.doc.allBits, f.bitBase, f.bitLen)
}
