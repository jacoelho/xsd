package validate

import (
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"sync/atomic"

	"github.com/jacoelho/xsd/internal/lex"
	xsdSchema "github.com/jacoelho/xsd/internal/schema"
	xsdValue "github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

// Session high-water retention policy. Every reset, for explicit sessions and
// the pool's idle session alike, drops any slice, buffer, or map larger than
// these bounds instead of clearing it, so one large document cannot pin its
// peak memory across later validations.
const (
	maxRetainedSliceCap  = 4096
	maxRetainedBufferCap = 1 << 20
	maxRetainedMapLen    = 4096
)

var errSemanticStop = errors.New("semantic validation stopped after reaching MaxErrors")

// Session validates XML instance documents against one compiled runtime.
//
// Concurrent use of one Session is rejected. Use separate sessions for
// concurrent validation.
type Session struct {
	session session
	inUse   atomic.Bool
}

// initializeSession populates a newly allocated zero session. Assigning only
// admitted configuration avoids clearing the embedded input buffer a second time.
func initializeSession(s *session, rt *xsdSchema.Schema, limits Limits) {
	s.rt = rt
	s.reader.SetNameSymbols(rt)
	s.doc.identity = newIdentityEvaluation(rt)
	s.setLimits(limits)
}

// Validate validates one XML instance document. It clears document-local state
// before returning and may retain bounded scratch buffers and string caches for
// reuse.
func (s *Session) Validate(r io.Reader) error {
	if s == nil {
		return xsderrors.Validation(xsderrors.CodeValidationSession, msgSessionNotCreated, nil)
	}
	if !s.inUse.CompareAndSwap(false, true) {
		return xsderrors.Validation(xsderrors.CodeValidationSession, msgSessionInUse, nil)
	}
	// Defers run in LIFO order: cleanup must finish before copies can enter.
	defer s.inUse.Store(false)
	defer s.session.reset()
	return s.session.validate(r)
}

// session holds the state for validating documents against one Engine.
// Per-document state lives in doc; everything else is retained across
// documents: options, the reader buffer and parser.
//
// Validation work buffers (derivation and value scratch) live here, never in the
// immutable schema, so one sealed schema serves concurrent sessions.
type session struct {
	rt                *xsdSchema.Schema
	valueResolver     xsdValue.Resolver
	doc               documentState
	derivationScratch xsdSchema.TypeDerivationScratch
	valueScratch      xsdValue.Scratch
	attributeSeen     []bool
	reader            xmlstream.Reader
	limits            Limits
	// patternTotal is the pattern-work account of the document in progress; it
	// is reset at every validate entry and passed by pointer at each call.
	patternTotal xsdValue.PatternAccount
}

// documentState is the mutable state of one document validation. XML syntax
// and content-model frames live in one xmlDocument stack; identity constraint
// selector matching is owned by session_identity.go; attribute validation by
// session_attributes.go.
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
	Index             int
	BitBase           int
	BitLen            int
	TextStart         int
	Content           xsdSchema.ContentState
	Type              xsdSchema.TypeID
	SimpleContent     xsdSchema.SimpleTypeID
	Element           xsdSchema.ElementID
	TextContent       xsdSchema.ElementTextContent
	Nilled            bool
	Mode              elementMode
	HasChild          bool
	HasText           bool
	AssessmentInvalid bool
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
	if s.rt == nil {
		return xsderrors.InternalInvariant("validation session has no schema", nil)
	}
	// Every entry starts a fresh document account, including after a document
	// that failed mid-stream.
	s.patternTotal.Reset(s.limits.InstanceTotalPatternWork)
	if err := s.resetParser(r); err != nil {
		return err
	}
	return s.validateTokens()
}

func (s *session) resetParser(r io.Reader) error {
	return resetInstanceReader(&s.reader, r, s.limits)
}

func (s *session) validateTokens() error {
	for {
		tok, err := s.reader.Next()
		if err != nil {
			return s.finishTokenStream(err)
		}
		mode := tokenValidationSemantic
		if s.doc.syntaxOnly {
			mode = tokenValidationSyntaxOnly
		}
		if err := s.validateToken(tok, mode); err != nil {
			return s.locateCurrent(err, tok.Line, tok.Column)
		}
		if mode == tokenValidationSemantic && s.doc.syntaxOnly {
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

type tokenValidationMode uint8

const (
	tokenValidationSemantic tokenValidationMode = iota
	tokenValidationSyntaxOnly
)

func (s *session) validateToken(tok *xmlstream.Token, mode tokenValidationMode) error {
	switch tok.Kind {
	case xmlstream.KindStart:
		return s.start(tok.Line, tok.Column, tok.Start.Attr)
	case xmlstream.KindEnd:
		return s.end(tok.Line, tok.Column)
	case xmlstream.KindCharData:
		return s.validateCharacterToken(tok, mode)
	case xmlstream.KindComment, xmlstream.KindPI:
		return nil
	}
	return nil
}

func (s *session) validateCharacterToken(tok *xmlstream.Token, mode tokenValidationMode) error {
	err := s.chars(tok)
	if err == nil || mode == tokenValidationSyntaxOnly {
		return err
	}
	err = s.recoverAssessment(err)
	if errors.Is(err, errSemanticStop) {
		return nil
	}
	return err
}

func (s *session) parseError(err error) error {
	line, col := s.reader.ErrorPos(err)
	return streamError(s.startContext(line, col), err, s.limits)
}

func (s *session) finishValidation() error {
	if err := s.doc.Complete(&s.reader); err != nil {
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

// reset rebuilds document state after validate detaches the XML reader.
// Fields named in the literal recycle bounded capacity; every other documentState
// field is zeroed by the literal itself, so omitting a field can never leak
// state across documents.
func (s *session) reset() {
	s.derivationScratch.Reset(maxRetainedMapLen)
	s.valueScratch.Reset(maxRetainedSliceCap)
	// Identity values point into the document-owned retained-path store.
	// Clear them before resetting that store.
	identity := s.doc.identity
	identity.reset(maxRetainedMapLen, maxRetainedSliceCap)
	xmlDocument := s.doc.xmlDocument
	xmlDocument.Reset(maxRetainedSliceCap)
	s.doc = documentState{
		xmlDocument: xmlDocument,
		errors:      resetRetainedReferences(s.doc.errors, maxRetainedSliceCap),
		text:        resetRetainedBytes(s.doc.text),
		allBits:     resetRetainedValues(s.doc.allBits, maxRetainedSliceCap),
		identity:    identity,
	}
}

func resetRetainedReferences[T any](s []T, maxRetainedCap int) []T {
	if cap(s) > maxRetainedCap {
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
	switch len(s.doc.errors) {
	case 0:
		return nil
	case 1:
		return s.doc.errors[0]
	default:
		return xsderrors.NewErrors(s.doc.errors...)
	}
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
	if !recoveryLimitReached(len(s.doc.errors), s.limits.Errors) {
		s.doc.errors = append(s.doc.errors, err)
		if recoveryLimitReached(len(s.doc.errors), s.limits.Errors) {
			s.doc.syntaxOnly = true
			return errSemanticStop
		}
	}
	return nil
}

func (s *session) recoverAssessment(err error) error {
	if err == nil {
		return nil
	}
	if assessmentFailure(err) {
		if current, ok := s.doc.Current(); ok && current.Mode == elementAssessed {
			current.AssessmentInvalid = true
		}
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
	s.attributeSeen = nil
}

// start assesses one element start. An error ends the document: the session
// is reset before it validates again, so no owner restores what the start
// changed. A semantic stop (MaxErrors reached) keeps the element on the XML
// stack for the syntax-only remainder; validateTokens then discards semantic
// state. A failure that still lacks a location is located on the admitted
// start before the element joins the XML stack and on the current element
// afterwards.
func (s *session) start(line, col int, attrs []xmlstream.Attr) error {
	if s.doc.syntaxOnly {
		return s.syntaxStart(line, col)
	}
	se, err := s.doc.PrepareStart(&s.reader, s.limits, line, col)
	if err != nil {
		return err
	}
	xsiFlags := xsiStartAttributeFlagsFor(attrs)
	// Resolved here: a helper around ResolveSymbols is too large to inline
	// and costs every element start a call.
	namespace, local := s.reader.StartSymbols()
	rn := s.rt.ResolveSymbols(namespace, local, se.name.Space, se.name.Local)
	var start schemaStart
	if err = s.startType(rn, attrs, xsiFlags, line, col, &start); err != nil {
		return s.failPendingStart(se, elementWildcardSkipped, err)
	}
	nilled, err := s.assessElementStart(&start, attrs, xsiFlags)
	if err != nil {
		return s.failPendingStart(se, start.mode, err)
	}
	schemaFrame := s.newSchemaFrame(&start, nilled)
	if expandedInstancePath(start.mode, rn) == xmlPathExpanded {
		s.doc.CommitExpandedStart(se, schemaFrame)
	} else {
		s.doc.CommitStart(se, schemaFrame)
	}
	if err = s.startFrameIdentity(rn, &schemaFrame, line, col); err != nil {
		return s.failCommittedStart(line, col, err)
	}
	if err = s.validateStartAttributes(&start, attrs, line, col); err != nil {
		return s.failCommittedStart(line, col, err)
	}
	return nil
}

// failPendingStart handles a failure before the element joins the XML stack.
// mode is the assessment mode selected for the start; before selection
// callers pass elementWildcardSkipped.
func (s *session) failPendingStart(se preparedXMLStart, mode elementMode, err error) error {
	if errors.Is(err, errSemanticStop) {
		s.doc.CommitStart(se, frame{})
		return nil
	}
	return s.locatePendingStart(err, mode)
}

func (s *session) failCommittedStart(line, col int, err error) error {
	if errors.Is(err, errSemanticStop) {
		return nil
	}
	return s.locateCurrent(err, line, col)
}

func (s *session) assessElementStart(
	start *schemaStart,
	attrs []xmlstream.Attr,
	flags xsiStartAttributeFlags,
) (bool, error) {
	if start.mode != elementAssessed {
		return false, nil
	}
	if err := s.initialElementAssessment(start); err != nil {
		return false, err
	}
	// Initial assessment may replace the start, so read it after.
	selected := &start.selected
	if !flags.Nil && !flags.Type {
		issue := elementEffectiveTypeIssue(selected.Type, selected.Info)
		if !issue.valid() {
			return false, nil
		}
		err := validationFromIssue(startContext{}, elementStartDiagnosticIssue(s.rt, start, issue))
		return false, s.recoverElementStartAssessment(start, err)
	}
	state := elementEffectiveState{declaration: start.declaration, typeID: selected.Type, typeInfo: selected.Info}
	return s.assessXSIElementStart(start, attrs, flags, state)
}

// assessXSIElementStart assesses xsi:nil, then xsi:type. Each keeps its
// successful result when the other fails, and each owns its own diagnostic;
// identity capture of the same attributes never repeats them.
func (s *session) assessXSIElementStart(
	start *schemaStart,
	attrs []xmlstream.Attr,
	flags xsiStartAttributeFlags,
	state elementEffectiveState,
) (bool, error) {
	nilValue, typeValue, err := s.xsiStartValues(attrs)
	if err != nil {
		return false, err
	}
	if flags.Nil {
		var nilValid bool
		state.nil.value, nilValid = parseXSINil(nilValue)
		state.nil.specified = true
		if !nilValid {
			err := xsderrors.Validation(xsderrors.CodeValidationNil, invalidNilMessage(nilValue), nil)
			if err = s.recoverElementStartAssessment(start, err); err != nil {
				return false, err
			}
		}
	}
	if flags.Type {
		info, complete, err := s.assessXSIType(start, xsiTypeAssessment{
			declaration: state.declaration,
			lexical:     typeValue,
			typeInfo:    state.typeInfo,
		})
		if complete {
			return state.nilled(), err
		}
		state.typeID = start.selected.Type
		state.typeInfo = info
	}
	return s.completeElementStartAssessment(start, state)
}

// xsiStartValues materializes the xsi:nil and xsi:type lexical values.
func (s *session) xsiStartValues(attrs []xmlstream.Attr) (nilValue, typeValue string, err error) {
	for i := range attrs {
		a := &attrs[i]
		kind := xsiStartValueFor(a.Name)
		if kind == xsiStartNoValue {
			continue
		}
		value, err := s.attributeValue(a)
		if err != nil {
			return "", "", err
		}
		if kind == xsiStartNilValue {
			nilValue = value
		} else {
			typeValue = value
		}
	}
	return nilValue, typeValue, nil
}

func (s *session) completeElementStartAssessment(start *schemaStart, state elementEffectiveState) (bool, error) {
	issue := state.issue()
	if !issue.valid() {
		return state.nilled(), nil
	}
	err := validationFromIssue(startContext{}, elementStartDiagnosticIssue(s.rt, start, issue))
	return state.nilled(), s.recoverElementStartAssessment(start, err)
}

// expandedInstancePath selects an expanded {namespace}local path segment for an
// assessed element whose namespaced name the schema does not know, so its own
// and its descendants' diagnostics stay unambiguous without prefixes. Known
// names and skipped wildcard content keep lexical segments.
func expandedInstancePath(mode elementMode, rn xsdSchema.RuntimeName) xmlPathMode {
	_, known := rn.QName()
	if mode == elementAssessed && !known && rn.Namespace() != "" {
		return xmlPathExpanded
	}
	return xmlPathLexical
}

func (s *session) startFrameIdentity(rn xsdSchema.RuntimeName, f *frame, line, col int) error {
	if !s.doc.identity.active() {
		return nil
	}
	return s.doc.identity.startElement(identityElementStart{
		Name:          rn,
		Element:       f.Element,
		Mode:          f.Mode,
		Context:       s.startContext(line, col),
		Nilled:        f.Nilled,
		SimpleContent: f.SimpleContent != xsdSchema.NoSimpleType,
	})
}

func (s *session) validateStartAttributes(start *schemaStart, attrs []xmlstream.Attr, line, col int) error {
	switch start.mode {
	case elementAssessed:
		if len(attrs) == 0 && start.selected.EmptyAttributesComplete {
			return nil
		}
		return s.validateAttributes(start.selected.Type, attrs, line, col)
	case elementWildcardSkipped:
		return nil
	default:
		return xsderrors.InternalInvariant("element assessment mode is invalid", nil)
	}
}

func (s *session) syntaxStart(line, col int) error {
	start, err := s.doc.PrepareStart(&s.reader, s.limits, line, col)
	if err != nil {
		return err
	}
	s.doc.CommitStart(start, frame{})
	return nil
}

func (s *session) initialElementAssessment(start *schemaStart) error {
	if !start.selected.Info.Unavailable {
		if start.declaration.present && start.declaration.abstract {
			// An abstract declaration still governs: its type assesses the content.
			err := xsderrors.Validation(xsderrors.CodeValidationElement, abstractElementMessage(s.rt, start.element), nil)
			return s.recoverElementStartAssessment(start, err)
		}
		return nil
	}
	// An unavailable type acts as if the declaration were absent (Structures
	// §5.3, cvc-elt clause 1), so its abstract flag, nillability, value
	// constraint, and identity constraints no longer apply and the element is
	// assessed laxly as anyType. A present xsi:type is then resolved against
	// anyType and assesses the element when it resolves. The type origin is
	// kept so a root xsi:type is not resolved again.
	message := unavailableElementTypeMessage(s.rt, start.selected.Type)
	*start = schemaStart{element: xsdSchema.NoElement, selected: s.rt.AnyTypeStart(), mode: elementAssessed, typeOrigin: start.typeOrigin}
	err := xsderrors.Validation(xsderrors.CodeValidationElement, message, nil)
	return s.recoverElementStartAssessment(start, err)
}

type xsiStartValue uint8

const (
	xsiStartNoValue xsiStartValue = iota
	xsiStartNilValue
	xsiStartTypeValue
)

func xsiStartValueFor(name xml.Name) xsiStartValue {
	if name.Space != vocab.XSINamespaceURI {
		return xsiStartNoValue
	}
	switch name.Local {
	case vocab.XSIAttrNil:
		return xsiStartNilValue
	case vocab.XSIAttrType:
		return xsiStartTypeValue
	default:
		return xsiStartNoValue
	}
}

type xsiTypeAssessment struct {
	lexical     string
	declaration startDeclaration
	typeInfo    xsdSchema.TypeInfo
}

func (s *session) assessXSIType(start *schemaStart, assessment xsiTypeAssessment) (xsdSchema.TypeInfo, bool, error) {
	var override xsdSchema.TypeStart
	if start.typeOrigin == selectedTypeRootXSI {
		start.typeOrigin = selectedTypeDefault
		override = start.selected
	} else {
		typ, err := resolveXSIType(s.rt, assessment.lexical, s.qnameResolver())
		if err != nil {
			return s.recoverXSITypeError(start, assessment.typeInfo, err)
		}
		if !s.rt.TypeStart(typ, start.element, &override) {
			return assessment.typeInfo, true, xsderrors.InternalInvariant("start type metadata is invalid", nil)
		}
	}
	if override.Info.Unavailable {
		// Like any rejected override, the governing type remains selected.
		err := xsderrors.Validation(xsderrors.CodeValidationElement, unavailableElementTypeMessage(s.rt, override.Type), nil)
		return s.recoverXSITypeError(start, assessment.typeInfo, err)
	}
	if err := validateXSITypeOverride(s.rt, &s.derivationScratch, xsiTypeOverrideInput{
		declaration:   assessment.declaration,
		declared:      start.selected.Type,
		declaredBlock: assessment.typeInfo.Block,
		override:      override.Type,
	}); err != nil {
		return s.recoverXSITypeError(start, assessment.typeInfo, err)
	}
	start.selected = override
	return override.Info, false, nil
}

func (s *session) recoverXSITypeError(start *schemaStart, info xsdSchema.TypeInfo, err error) (xsdSchema.TypeInfo, bool, error) {
	err = s.recoverElementStartAssessment(start, err)
	return info, err != nil, err
}

// recoverElementStartAssessment is the location boundary for start assessment,
// which returns unlocated failures: it attaches the admitted start's path and
// token position, marks the start invalid, and records the diagnostic.
func (s *session) recoverElementStartAssessment(start *schemaStart, err error) error {
	err = s.locatePendingStart(err, start.mode)
	if assessmentFailure(err) {
		start.invalid = true
	}
	return s.recover(err)
}

// selectedTypeOrigin is a transient origin on the canonical selected start
// state, so root selection does not resolve xsi:type twice. Rejected: a
// separate root-start flag result, because its sole consumer immediately
// translated it into the selected state; and resolving all XSI types eagerly,
// because undeclared-root selection and declared-start nil/type assessment
// have different diagnostic precedence.
type selectedTypeOrigin uint8

const (
	selectedTypeDefault selectedTypeOrigin = iota
	selectedTypeRootXSI
)

// schemaStart is the assessment selected for one element start. selected is
// the type that assesses the element together with its start data, so a type
// selection replaces both at once.
type schemaStart struct {
	selected    xsdSchema.TypeStart
	element     xsdSchema.ElementID
	declaration startDeclaration
	mode        elementMode
	typeOrigin  selectedTypeOrigin
	invalid     bool
}

func undeclaredSchemaStart(anyType xsdSchema.TypeStart) schemaStart {
	return schemaStart{element: xsdSchema.NoElement, selected: anyType, mode: elementAssessed}
}

// declareStart makes start the assessed start of an element governed by
// declaration element at its declared type. It reports false, leaving start
// unspecified, when the schema publishes no start for element.
func (s *session) declareStart(start *schemaStart, element xsdSchema.ElementID) bool {
	declaration, ok := s.rt.ElementStart(element, &start.selected)
	start.element = element
	start.declaration = startDeclaration{
		present:  true,
		block:    declaration.Block,
		abstract: declaration.Abstract,
		nillable: declaration.Nillable,
		fixed:    declaration.Fixed,
	}
	start.mode = elementAssessed
	start.typeOrigin = selectedTypeDefault
	start.invalid = false
	return ok
}

// Root selection must resolve xsi:type before common nil/type assessment.
// Its origin is consumed during that start and never retained in a frame.
func rootXSITypeStart(selected xsdSchema.TypeStart) schemaStart {
	return schemaStart{element: xsdSchema.NoElement, selected: selected, mode: elementAssessed, typeOrigin: selectedTypeRootXSI}
}

func wildcardSkippedSchemaStart() schemaStart {
	return schemaStart{element: xsdSchema.NoElement, mode: elementWildcardSkipped}
}

// startType selects the assessment of the start into the caller-owned start
// and, for a child, advances the parent: its content model takes the child and
// a recovered content failure invalidates its assessment.
func (s *session) startType(rn xsdSchema.RuntimeName, attrs []xmlstream.Attr, flags xsiStartAttributeFlags, line, col int, start *schemaStart) error {
	parent, ok := s.doc.Current()
	if !ok {
		return s.rootStartType(rn, attrs, line, col, start)
	}
	if err := s.acceptChild(parent, rn, flags, line, col, start); err != nil {
		invalidatesParent := assessmentFailure(err)
		if recoverErr := s.recover(err); recoverErr != nil {
			return recoverErr
		}
		if invalidatesParent {
			parent.AssessmentInvalid = true
		}
	}
	parent.HasChild = true
	return nil
}

// xsiTypeIndex returns the index of the xsi:type attribute, or -1.
func xsiTypeIndex(attrs []xmlstream.Attr) int {
	for i := range attrs {
		if isXSITypeName(attrs[i].Name) {
			return i
		}
	}
	return -1
}

func (s *session) rootStartType(rn xsdSchema.RuntimeName, attrs []xmlstream.Attr, line, col int, start *schemaStart) error {
	if id, ok := s.rt.GlobalElement(rn); ok {
		if !s.declareStart(start, id) {
			return xsderrors.InternalInvariant("global element declaration metadata is invalid", nil)
		}
		return nil
	}
	if i := xsiTypeIndex(attrs); i >= 0 {
		return s.selectRootXSIType(&attrs[i], start)
	}
	err := validation(s.startContext(line, col), xsderrors.CodeValidationRoot, undeclaredRootMessage(xml.Name{Space: rn.Namespace(), Local: rn.Local()}))
	if recoverErr := s.recover(err); recoverErr != nil {
		return recoverErr
	}
	*start = undeclaredSchemaStart(s.rt.AnyTypeStart())
	start.invalid = true
	return nil
}

func (s *session) selectRootXSIType(attr *xmlstream.Attr, start *schemaStart) error {
	value, err := s.attributeValue(attr)
	if err != nil {
		return err
	}
	typ, err := resolveXSIType(s.rt, value, s.qnameResolver())
	if err != nil {
		// The failed hint is consumed here; anyType assesses the root laxly.
		*start = rootXSITypeStart(s.rt.AnyTypeStart())
		return s.recoverElementStartAssessment(start, err)
	}
	var selected xsdSchema.TypeStart
	if !s.rt.TypeStart(typ, xsdSchema.NoElement, &selected) {
		return xsderrors.InternalInvariant("start type metadata is invalid", nil)
	}
	*start = rootXSITypeStart(selected)
	return nil
}

func (s *session) startContext(line, col int) startContext {
	return s.doc.context(line, col)
}

func (s *session) newSchemaFrame(start *schemaStart, nilled bool) frame {
	if start.mode != elementAssessed {
		return frame{
			Element:       xsdSchema.NoElement,
			SimpleContent: xsdSchema.NoSimpleType,
			BitBase:       len(s.doc.allBits),
			TextStart:     len(s.doc.text),
			Mode:          start.mode,
		}
	}
	read := &start.selected.Frame
	bitLen := read.Content.AllBitLen()
	bitBase := len(s.doc.allBits)
	if bitLen > 0 {
		s.doc.allBits = slices.Grow(s.doc.allBits, bitLen)
		s.doc.allBits = s.doc.allBits[:bitBase+bitLen]
		clear(s.doc.allBits[bitBase:])
	}
	return frame{
		Element:           start.element,
		Type:              start.selected.Type,
		BitBase:           bitBase,
		BitLen:            bitLen,
		Content:           read.Content.ContentState(),
		TextContent:       read.TextContent,
		SimpleContent:     read.SimpleContent,
		TextStart:         len(s.doc.text),
		Nilled:            nilled,
		Mode:              elementAssessed,
		AssessmentInvalid: start.invalid,
	}
}

func (s *session) chars(tok *xmlstream.Token) error {
	if s.doc.syntaxOnly && s.doc.Depth() != 0 {
		return nil
	}
	f, ok := s.doc.Current()
	if !ok {
		// Reader.Next admits only literal whitespace outside the document
		// element; all other outside-root data is returned as a translated
		// stream boundary error before this consumer sees a token.
		return nil
	}
	if len(tok.Data) == 0 || f.Mode != elementAssessed {
		return nil
	}
	if f.Nilled {
		return validation(s.startContext(tok.Line, tok.Column), xsderrors.CodeValidationNil, msgNilledContent)
	}
	elementOnlyText, err := s.validateAssessedCharacterData(f, tok.Data, tok.Line, tok.Column)
	if elementOnlyText {
		return validation(s.startContext(s.reader.ContentPos()), xsderrors.CodeValidationText, msgElementOnlyText)
	}
	return err
}

// validateAssessedCharacterData applies the content type's character policy.
// Empty content rejects any nonempty character data, including XML
// whitespace; element-only content permits whitespace only. Comments, PIs and
// zero-length CDATA never reach here, so they add no character content. It
// reports text that element-only content forbids as elementOnlyText, for the
// caller to locate at the token's content position.
func (s *session) validateAssessedCharacterData(f *frame, data []byte, line, col int) (elementOnlyText bool, err error) {
	if f.SimpleContent != xsdSchema.NoSimpleType {
		return false, s.appendText(data, line, col)
	}
	content := f.TextContent
	if content.IsEmptyContent() {
		return false, validation(s.startContext(line, col), xsderrors.CodeValidationText, msgEmptyText)
	}
	whitespace := lex.IsXMLWhitespaceBytes(data)
	if !whitespace {
		f.HasText = true
	}
	if content.AllowsMixedContent() {
		return false, s.captureMixedCharacterData(content, data, line, col)
	}
	return !whitespace, nil
}

func (s *session) captureMixedCharacterData(content xsdSchema.ElementTextContent, data []byte, line, col int) error {
	if content.HasFixedElementValue() {
		return s.appendText(data, line, col)
	}
	return nil
}

func (s *session) appendText(data []byte, line, col int) error {
	if s.limits.InstanceTextBytes > 0 && int64(len(s.doc.text)) > s.limits.InstanceTextBytes-int64(len(data)) {
		return validation(s.startContext(line, col), xsderrors.CodeValidationLimit, limitMessage("instance text byte", "MaxInstanceTextBytes", int64(len(s.doc.text))+int64(len(data)), s.limits.InstanceTextBytes))
	}
	s.doc.text = append(s.doc.text, data...)
	return nil
}
