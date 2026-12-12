package validate

import (
	"errors"
	"io"
	"sync/atomic"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

// Session high-water retention policy. Every reset, for explicit sessions and
// the pool's idle sessions alike, drops any slice, buffer, or map larger than
// these bounds instead of clearing it, so one large document cannot pin its
// peak memory across later validations.
const (
	maxRetainedSliceCap  = 4096
	maxRetainedBufferCap = 1 << 20
	maxRetainedMapLen    = 4096
)

var errSemanticStop = errors.New("semantic validation stopped after reaching " + optionMaxErrors)

// Session validates XML instance documents against one sealed validation schema.
//
// Concurrent use of one Session is rejected. Use separate sessions for
// concurrent validation.
type Session struct {
	session session
	inUse   atomic.Bool
}

// initializeSession populates a newly allocated zero session. Assigning only
// admitted configuration fills it in place; a composite literal would clear
// the allocated session a second time.
func initializeSession(s *session, rt *schema.Schema, limits validationLimits) {
	s.rt = rt
	s.reader.SetNameSymbols(rt)
	s.doc.identity = newIdentityEvaluation(rt)
	s.setLimits(limits)
}

// setLimits is the only writer of a session's limits and of the identity
// limits derived from them, so a pooled session reused with new options and a
// fresh session enforce the same configuration.
func (s *session) setLimits(limits validationLimits) {
	s.limits = limits
	s.doc.identity.limits = identityLimits{
		entries:    limits.MaxIdentityEntries,
		tupleBytes: limits.MaxIdentityTupleBytes,
		scopes:     limits.MaxIdentityScopes,
	}
}

// Validate validates one XML instance document. It clears document-local state
// before returning and may retain bounded scratch buffers and string caches for
// reuse.
func (s *Session) Validate(r io.Reader) error {
	if s == nil {
		return xsderrors.New(xsderrors.CodeValidationSession, msgSessionNotCreated, nil)
	}
	if !s.inUse.CompareAndSwap(false, true) {
		return xsderrors.New(xsderrors.CodeValidationSession, msgSessionInUse, nil)
	}
	// Defers run in LIFO order: cleanup must finish before copies can enter.
	defer s.inUse.Store(false)
	defer s.session.reset()
	return s.session.validate(r)
}

// session holds the state for validating documents against one sealed validation schema.
// Per-document state lives in doc; everything else is retained across
// documents: options, the reader buffer and parser.
//
// Validation work buffers (the value scratch and attribute presence) live
// here, never in the immutable schema, so one sealed schema serves concurrent
// sessions.
type session struct {
	rt                *schema.Schema
	valueResolver     value.Resolver
	doc               documentState
	valueScratch      value.Scratch
	attributePresence attributePresence
	reader            xmlstream.Reader
	limits            validationLimits
	// patternTotal is the pattern-work account of the document in progress; it
	// is reset at every validate entry and passed by pointer at each call.
	patternTotal value.PatternAccount
}

// documentState is the mutable state of one document validation. XML syntax
// and content-model frames live in one xmlDocument stack; identityEvaluation
// owns the identity state.
//
// session.reset rebuilds the whole struct with a composite literal, so any
// field not named there is zeroed between documents; listing a field in
// reset only opts it into capacity reuse, never into surviving a reset.
//
//nolint:govet // Field order groups retained validation state by owning subsystem.
type documentState struct {
	xmlDocument[frame]

	identity   identityEvaluation
	allBits    []uint64
	errors     []error
	text       []byte
	syntaxOnly bool
}

type frame struct {
	textContent       schema.ElementTextContent
	bitBase           int
	allWords          int
	textStart         int
	content           schema.ContentState
	typ               schema.TypeID
	simpleContent     schema.SimpleTypeID
	element           schema.ElementID
	nilled            bool
	nillable          bool
	mode              elementMode
	hasChild          bool
	assessmentInvalid bool
}

type elementMode uint8

// The zero mode is skipped, so an unselected start is never assessed.
const (
	elementWildcardSkipped elementMode = iota
	elementAssessed
)

func (s *session) validate(r io.Reader) error {
	// The reader owns borrowed token lifetimes; detach before any caller guard is released.
	defer s.reader.Detach()
	// Every entry starts a fresh document account, including after a document
	// that failed mid-stream.
	s.patternTotal.Reset(s.limits.MaxInstanceTotalPatternWork)
	if err := resetInstanceReader(&s.reader, r, &s.doc.xmlDocument, s.limits); err != nil {
		return err
	}
	return s.validateTokens()
}

// validateTokens is where a semantic stop (MaxErrors reached) ends: the
// token that reached the limit is complete, semantic state is discarded, and
// the remaining tokens are read for XML admission only.
func (s *session) validateTokens() error {
	for {
		tok, err := s.reader.Next()
		if err != nil {
			return s.finishTokenStream(err)
		}
		semantic := !s.doc.syntaxOnly
		line, column := tok.Line, tok.Column
		if err := s.validateToken(tok); err != nil && !errors.Is(err, errSemanticStop) {
			return s.locateCurrent(err, line, column)
		}
		if semantic && s.doc.syntaxOnly {
			s.discardSemanticState()
		}
	}
}

func (s *session) finishTokenStream(err error) error {
	if xmlstream.IsEOF(err) {
		return s.finishValidation()
	}
	return s.parseError(err)
}

func (s *session) validateToken(tok *xmlstream.Token) error {
	switch tok.Kind {
	case xmlstream.KindStart:
		return s.start(tok.Line, tok.Column, tok.Start.Attr)
	case xmlstream.KindEnd:
		return s.end(tok.Line, tok.Column)
	case xmlstream.KindCharData:
		return s.recoverAssessment(s.chars(tok))
	case xmlstream.KindComment, xmlstream.KindPI:
		return nil
	}
	return xsderrors.InternalInvariant("unknown xmlstream token kind", nil)
}

func (s *session) parseError(err error) error {
	return streamError(&s.reader, err, &s.doc.xmlDocument, s.limits)
}

func (s *session) finishValidation() error {
	if err := s.reader.Complete(); err != nil {
		return s.parseError(err)
	}
	if !s.doc.syntaxOnly {
		if err := s.checkIDRefs(); err != nil {
			if errors.Is(err, errSemanticStop) {
				s.discardSemanticState()
				return s.result()
			}
			line, col := s.reader.DiagnosticPos()
			return s.locateCurrent(err, line, col)
		}
	}
	// Recorded diagnostics were located where they were recorded; locating
	// them here would move an unlocated one to the end of the document.
	return s.result()
}

func (s *session) checkIDRefs() error {
	return s.doc.identity.checkIDRefs(&s.doc.xmlDocument, s.recover)
}

// reset rebuilds document state after validate detaches the XML reader.
// Fields named in the literal recycle bounded capacity; every other documentState
// field is zeroed by the literal itself, so omitting a field can never leak
// state across documents.
func (s *session) reset() {
	// Matcher storage sized by the schema's patterns stays; the bound applies
	// to storage sized by a value.
	s.valueScratch.Reset(maxRetainedSliceCap)
	s.attributePresence.release()
	// Identity values point into the document-owned retained-path store.
	// Clear them before resetting that store.
	identity := s.doc.identity
	identity.reset()
	xmlDocument := s.doc.xmlDocument
	xmlDocument.reset()
	s.doc = documentState{
		xmlDocument: xmlDocument,
		errors:      resetRetainedReferences(s.doc.errors),
		text:        resetRetainedBytes(s.doc.text),
		allBits:     resetRetainedValues(s.doc.allBits, maxRetainedSliceCap),
		identity:    identity,
	}
}

func resetRetainedReferences[T any](s []T) []T {
	if cap(s) > maxRetainedSliceCap {
		return nil
	}
	clear(s)
	return s[:0]
}

func resetRetainedValues[T any](s []T, maxRetainedCap int) []T {
	if cap(s) > maxRetainedCap {
		return nil
	}
	return s[:0]
}

func resetRetainedBytes(s []byte) []byte {
	if cap(s) > maxRetainedBufferCap {
		return nil
	}
	return s[:0]
}

func (s *session) result() error {
	return xsderrors.NewErrors(s.doc.errors...)
}

// recover records a recoverable diagnostic. Collected diagnostics form the
// invalid result, so recoverable means exactly conclusive as xsderrors
// assesses it; any other failure aborts the document. Reaching MaxErrors
// switches the document to syntax-only processing: semantic assessment stops,
// but XML admission continues to EOF so a later fatal XML or limit failure
// still takes precedence over the collected diagnostics.
func (s *session) recover(err error) error {
	if err == nil {
		return nil
	}
	if !xsderrors.IsConclusiveValidation(err) {
		return err
	}
	if len(s.doc.errors) >= s.limits.MaxErrors {
		return xsderrors.InternalInvariant("diagnostic recorded after the error limit stopped semantic assessment", err)
	}
	s.doc.errors = append(s.doc.errors, err)
	if len(s.doc.errors) >= s.limits.MaxErrors {
		s.doc.syntaxOnly = true
		return errSemanticStop
	}
	return nil
}

// recoverAssessment records a failed assessment of the current element and
// reports whether validation continues, as recover does. It fits the
// inlining budget, so an assessment that succeeds costs no call.
func (s *session) recoverAssessment(err error) error {
	if err == nil {
		return nil
	}
	return s.recoverFailedAssessment(err)
}

// recoverFailedAssessment marks the current element invalid for an
// assessment failure. Every caller assesses an open element: its character
// data, its attributes after the start is committed, or its end before it is
// popped.
func (s *session) recoverFailedAssessment(err error) error {
	if assessmentFailure(err) {
		current, ok := s.doc.current()
		if !ok {
			return xsderrors.InternalInvariant("element assessment failed with no open element", nil)
		}
		current.assessmentInvalid = true
	}
	return s.recover(err)
}

// assessmentFailure reports whether err makes the current element's own
// assessment invalid. Identity failures belong to the constraint's scope
// owner, not to the element whose field or selector produced them.
func assessmentFailure(err error) bool {
	if !xsderrors.IsConclusiveValidation(err) {
		return false
	}
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	return ok && diagnostic.Code() != xsderrors.CodeValidationIdentity
}

func (s *session) discardSemanticState() {
	s.doc.clearPayloads()
	s.doc.identity.discard()
	s.doc.discardRetainedPaths()
	s.doc.allBits = nil
	s.doc.text = nil
	s.attributePresence = attributePresence{}
}
