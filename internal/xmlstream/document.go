package xmlstream

import (
	"encoding/xml"
	"errors"
	"io"
)

// IsMisuse reports whether err is a reader lifecycle or configuration misuse:
// a call out of sequence, on an inactive Reader, with an invalid
// configuration, or for an attribute value the configuration skips. It is a
// defect of the calling code, never of the document.
// An error returned by the caller's reader is never classified, whatever its
// chain contains.
func IsMisuse(err error) bool {
	boundary, ok := ownError(err)
	return ok && boundary.misuse
}

// boundaryError is a positioned XML boundary failure. It wraps the tokenizer or
// namespace failure so errors.Is/errors.As continue to expose its details.
// [Reader.ErrorPos] reports its position.
type boundaryError struct {
	cause  error
	line   int
	column int
	misuse bool
}

func (e *boundaryError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.cause == nil {
		return "invalid XML stream"
	}
	return e.cause.Error()
}

func (e *boundaryError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

var (
	errNoRoot               = errors.New("XML document has no root element")
	errMultipleRoots        = errors.New("XML document has multiple root elements")
	errUnexpectedEnd        = errors.New("unexpected end element")
	errUnclosedElements     = errors.New("XML document has unclosed elements")
	errTextOutsideRoot      = errors.New("character data outside the document element")
	errCDATAOutsideRoot     = errors.New("CDATA outside the document element")
	errReferenceOutsideRoot = errors.New("character reference outside the document element")
	errUnsupportedDTD       = errors.New("DTD declarations are not supported")
	errInvalidFrame         = errors.New("XML frame is not owned by this reader")
	errReaderState          = errors.New("XML reader is not active")
	errNotEnded             = errors.New("XML input has not reached its end")
	errPendingStart         = errors.New("XML start token must be admitted before advancing")
	errPendingEnd           = errors.New("XML end token must be matched and committed before advancing")
)

type rootPhase uint8

const (
	rootNotSeen rootPhase = iota
	rootOpen
	rootClosed
)

// readerPhase is the lifecycle of a Reader's input. Next ends an active input
// when it returns io.EOF, and Complete accepts only an ended one. A document
// error from Next, Start or MatchEnd ends the input through fail: the failed
// reader holds its position and nothing else of the document, and accepts no
// further token transition, only Reset and Detach.
type readerPhase uint8

const (
	readerDetached readerPhase = iota
	readerActive
	readerEnded
	readerFailed
)

type pendingKind uint8

const (
	pendingNone pendingKind = iota
	pendingStart
	pendingEnd
)

// Namespace serials are nonzero, so a zero matchedSerial records no match.
type pendingEvent struct {
	matchedSerial uint64
	kind          pendingKind
}

// Reader owns one XML tokenizer, namespace stack, document topology, and the
// current borrowed token. It is reusable only through Reset after the previous
// input has reached EOF or has been detached. A document error from Next,
// Start or MatchEnd ends the input: the reader then answers ErrorPos and
// DiagnosticPos, holds no token and no namespace binding, and every later
// token transition is misuse until Reset or Detach. The pointer returned by
// Next and its fields are borrowed and must be treated as read-only. They
// remain valid through Start, MatchEnd, and CommitEnd; the next Next, Reset,
// or Detach, or a document error, invalidates them. Start and end operations
// use the current token owned by the Reader rather than caller-supplied token
// copies.
type Reader struct {
	names           nameCache
	values          cache
	token           Token
	ns              stack
	parser          parser
	lastStartSerial uint64
	pending         pendingEvent
	limits          Limits
	lastLine        int
	lastColumn      int
	root            rootPhase
	phase           readerPhase
}

// Reset starts a new XML input with the supplied configuration. It invalidates
// the current borrowed token and all namespace handles. Invalid input and
// configuration leave the reader detached but retain bounded scratch storage
// for a later Reset.
func (r *Reader) Reset(input io.Reader, config Config) error {
	r.phase = readerDetached
	r.resetDocument()
	return r.resetParser(input, config)
}

func (r *Reader) resetParser(input io.Reader, config Config) error {
	r.limits = config.Limits
	if err := validateConfig(config); err != nil {
		return r.resetError(err)
	}
	if err := r.parser.reset(input, &r.names, config); err != nil {
		line, column := r.parser.pos()
		return r.resetError(positionedParserError(err, line, column))
	}
	r.phase = readerActive
	return nil
}

// SetNameSymbols attaches symbols to the names the reader reads from its
// next input, or removes them when symbols is nil. It stops the current input
// like Detach and discards the name spellings the reader has cached.
func (r *Reader) SetNameSymbols(symbols NameSymbols) {
	if r.phase != readerDetached {
		r.Detach()
	}
	r.names = nameCache{symbols: symbols}
	r.ns.setSymbols(symbols)
}

// StartSymbols returns the namespace and local symbols of the admitted
// element, while StartLocation is available. Either is zero when the reader
// holds no symbol for that part of the name, and both are zero at any other
// time.
func (r *Reader) StartSymbols() (namespace, local uint32) {
	if r.lastStartSerial == 0 {
		return 0, 0
	}
	return r.ns.elementNamespace, r.parser.startSymbol
}

// Detach stops the current input and invalidates all borrowed tokens and
// frames while retaining bounded parser and namespace storage.
func (r *Reader) Detach() {
	r.parser.detach()
	r.resetDocument()
	r.phase = readerDetached
}

func (r *Reader) resetError(err error) error {
	r.parser.detach()
	r.token = Token{}
	r.phase = readerDetached
	return err
}

// fail ends the input on a document error. It is the only transition into
// readerFailed, so a failed reader has one shape whichever call failed.
func (r *Reader) fail() {
	r.phase = readerFailed
	r.token = Token{}
	r.pending = pendingEvent{}
	r.lastStartSerial = 0
	r.ns.Reset()
}

func (r *Reader) resetDocument() {
	r.ns.Reset()
	r.token = Token{}
	r.pending = pendingEvent{}
	r.lastStartSerial = 0
	r.root = rootNotSeen
	r.lastLine = 0
	r.lastColumn = 0
}

// validateConfig reports a configuration no caller may pass as misuse. It is
// the only check of a Config: the parser trusts what it is reset with.
func validateConfig(config Config) error {
	limits := config.Limits
	if limits.MaxInputBytes < 0 || limits.MaxTokenBytes < 0 || limits.MaxAttrs < 0 || limits.MaxDepth < 0 {
		return &boundaryError{misuse: true, cause: errXMLNegativeLimit}
	}
	return nil
}

// Next returns the reader-owned borrowed token. The pointer and all byte
// fields remain valid until the next Next, Reset, or Detach. A start token must
// be admitted with Start, and an end token must pass MatchEnd followed by
// CommitEnd, before the next token can be acquired. On error or EOF, Next
// returns a nil token. A rejected Next while a start or end admission is
// pending leaves the current token available for the required retry. io.EOF itself is
// returned only at a token boundary, and by every Next after it; call Complete
// after EOF to validate root state.
func (r *Reader) Next() (*Token, error) {
	if r.phase != readerActive {
		return nil, r.inactiveNextError()
	}
	if r.pending.kind == pendingStart {
		return nil, &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errPendingStart}
	}
	if r.pending.kind == pendingEnd {
		return nil, &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errPendingEnd}
	}
	r.lastStartSerial = 0
	r.parser.expectedEnd = r.ns.currentLexical()
	err := r.parser.next(&r.token)
	if err != nil {
		if IsEOF(err) {
			// EOF leaves no borrowed token or parser-owned slices reachable
			// through the Reader.
			r.token = Token{}
			r.phase = readerEnded
			return nil, io.EOF
		}
		r.fail()
		if boundary, ok := ownError(err); ok {
			return nil, boundary
		}
		line, column := r.parser.pos()
		return nil, positionedParserError(err, line, column)
	}
	r.lastLine, r.lastColumn = r.token.Line, r.token.Column
	if err := r.acceptToken(&r.token); err != nil {
		r.fail()
		return nil, err
	}
	return &r.token, nil
}

func (r *Reader) inactiveNextError() error {
	if r.phase == readerEnded {
		return io.EOF
	}
	return &boundaryError{misuse: true, cause: errReaderState}
}

func (r *Reader) acceptToken(tok *Token) error {
	switch tok.Kind {
	case KindStart:
		r.pending = pendingEvent{kind: pendingStart}
	case KindEnd:
		r.pending = pendingEvent{kind: pendingEnd}
		if r.ns.depth() == 0 {
			return &boundaryError{line: tok.Line, column: tok.Column, cause: errUnexpectedEnd}
		}
	case KindComment, KindPI:
		// Comments and processing instructions do not affect document state.
	case KindCharData:
		if r.ns.depth() == 0 {
			if line, column, textErr := r.parser.outsideRootFailure(tok); textErr != nil {
				return &boundaryError{line: line, column: column, cause: textErr}
			}
		}
	}
	return nil
}

func positionedParserError(err error, line, column int) error {
	return &boundaryError{line: line, column: column, cause: err}
}

// Start admits the current borrowed start token, expands its names in place,
// and adds one frame to the namespace stack. The frame stays open until its
// end tag, whatever the consumer decides about the element.
func (r *Reader) Start() (Handle, xml.Name, error) {
	if r.phase != readerActive {
		return Handle{}, xml.Name{}, &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errReaderState}
	}
	if r.pending.kind != pendingStart {
		return Handle{}, xml.Name{}, &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errPendingStart}
	}
	if r.root == rootClosed && r.ns.depth() == 0 {
		return Handle{}, xml.Name{}, r.failStart(errMultipleRoots)
	}
	if r.limits.MaxDepth > 0 && r.ns.depth()+1 > r.limits.MaxDepth {
		return Handle{}, xml.Name{}, r.failStart(errXMLDepthLimit)
	}
	namespace, element, err := r.ns.StartStream(&r.token.Start, &r.values, r.parser.attrValueBuf)
	if err != nil {
		return Handle{}, xml.Name{}, r.failStart(err)
	}
	r.pending = pendingEvent{}
	r.lastStartSerial = namespace.serial
	if r.root == rootNotSeen {
		r.root = rootOpen
	}
	return Handle{frame: namespace}, element, nil
}

func (r *Reader) failStart(cause error) error {
	r.fail()
	return &boundaryError{line: r.lastLine, column: r.lastColumn, cause: cause}
}

// StartLocation identifies the current admitted element and its start position.
// Its name is borrowed until the reader advances, resets, or detaches.
type StartLocation struct {
	Name   xml.Name
	Line   int
	Column int
}

// StartLocation reads the current admitted start without changing reader state.
// It is available after Start succeeds and until Next, Reset, or Detach. Namespace expansion uses the still-active admitted frame.
func (r *Reader) StartLocation() (StartLocation, error) {
	if r.phase != readerActive {
		return StartLocation{}, &boundaryError{misuse: true, cause: errReaderState}
	}
	if r.lastStartSerial == 0 || r.token.Kind != KindStart {
		return StartLocation{}, &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errPendingStart}
	}
	element, err := r.ns.resolveElement(lexicalOf(r.token.Start.name))
	if err != nil {
		return StartLocation{}, &boundaryError{line: r.lastLine, column: r.lastColumn, cause: err}
	}
	return StartLocation{Name: element, Line: r.token.Line, Column: r.token.Column}, nil
}

// MatchEnd validates the current borrowed end token without changing document
// state. CommitEnd must be called after this succeeds. The current token is
// owned by the Reader; callers must not replace or mutate it between Next and
// this call.
func (r *Reader) MatchEnd(opaque Handle) error {
	if r.phase != readerActive {
		return &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errReaderState}
	}
	if r.pending.kind != pendingEnd {
		return &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errPendingEnd}
	}
	f := opaque.frame
	current, err := r.ns.ownedTop(f)
	if err != nil {
		return &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errInvalidFrame}
	}
	if err := r.ns.matchClosingName(current, lexicalOf(r.token.end.name)); err != nil {
		r.fail()
		return &boundaryError{line: r.lastLine, column: r.lastColumn, cause: err}
	}
	r.pending.matchedSerial = f.serial
	return nil
}

// CommitEnd releases the current end token's frame after MatchEnd has
// succeeded. Calling CommitEnd without a successful match cannot mutate the
// namespace stack.
func (r *Reader) CommitEnd(opaque Handle) error {
	if r.phase != readerActive {
		return &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errReaderState}
	}
	f := opaque.frame
	if r.pending.kind == pendingEnd && r.pending.matchedSerial != 0 &&
		r.pending.matchedSerial == f.serial && f.owner == &r.ns {
		// MatchEnd proved this exact top frame. Next and Start cannot mutate
		// it while an end is pending; Reset and Detach clear the
		// pending capability. Matching it therefore proves this pop is valid.
		r.ns.pop()
		r.pending = pendingEvent{}
		if r.ns.depth() == 0 {
			r.root = rootClosed
		}
		return nil
	}
	if _, err := r.ns.ownedTop(f); err != nil {
		return &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errInvalidFrame}
	}
	return &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errPendingEnd}
}

// ContentPos reports the source position of the current character-data
// token's first character that is not XML whitespace after decoding, the
// character a diagnostic about forbidden character content points at. A
// reference that decodes to such a character is located at its '&'; whitespace
// inside a CDATA section is skipped. A token of only whitespace, and any token
// that is not character data, reports its own position. It must be called
// while the token is current.
func (r *Reader) ContentPos() (line, column int) {
	return r.parser.contentPos(&r.token)
}

// DiagnosticPos reports the tokenizer's current line and byte column for a
// diagnostic. The tokenizer is at column 0 before the first byte of a line and
// line 0 before Reset succeeds, while a diagnostic reads 0 as unknown, so both
// start at 1.
func (r *Reader) DiagnosticPos() (line, column int) {
	line, column = r.parser.pos()
	return max(line, 1), max(column, 1)
}

// ErrorPos reports the diagnostic position of err from r: the position this
// reader's own error carries, otherwise DiagnosticPos. Both start at 1.
func (r *Reader) ErrorPos(err error) (line, column int) {
	if boundary, ok := ownError(err); ok && boundary.line > 0 {
		return boundary.line, max(boundary.column, 1)
	}
	return r.DiagnosticPos()
}

// Lookup resolves a namespace prefix in the current namespace frame. A
// detached or failed reader resolves no prefix that a document declared.
func (r *Reader) Lookup(prefix string) (string, bool) { return r.ns.Lookup(prefix) }

// LookupNamespace resolves a namespace prefix as Lookup does and returns the
// symbol of its namespace too, zero when the reader holds none: no symbols
// are attached (SetNameSymbols), or the prefix is xml, which no binding
// supplies.
func (r *Reader) LookupNamespace(prefix string) (uri string, symbol uint32, ok bool) {
	uri, binding, ok := r.ns.resolvePrefix(prefix)
	return uri, binding.symbol, ok
}

// ScopedNamespace returns a number that tells the namespace bound to prefix
// from the namespaces of the other bindings in scope: two prefixes have one
// number exactly when their namespace names are equal, and a number holds
// only while its binding is in scope. It is zero for a prefix no binding in
// scope supplies. The first call for a binding reads its namespace name, and
// later calls do not.
func (r *Reader) ScopedNamespace(prefix string) uint32 { return r.ns.scopedNamespace(prefix) }

// NamespaceDeclaration resolves a namespace prefix as Lookup does and returns
// the number of the namespace declaration that binds it. A declaration has
// one number for as long as it is in scope and no other declaration of the
// document has it, so equal numbers name one namespace; two declarations of
// one name have two. The xml prefix, which no declaration binds, has number
// 1, and no namespace has number 0. The declarations of the root element
// count up from 2 in document order, and those below it follow in the order
// they are first asked for, so no number exceeds one plus the declarations of
// the root element and the others asked for. No call reads a namespace name.
func (r *Reader) NamespaceDeclaration(prefix string) (uri string, declaration uint64, ok bool) {
	return r.ns.declaration(prefix)
}

// StartNamespaceDeclaration returns the number NamespaceDeclaration gives the
// declaration that binds the namespace of the admitted element, while
// StartLocation is available, and zero at any other time and for an element
// in no namespace.
func (r *Reader) StartNamespaceDeclaration() uint64 {
	if r.lastStartSerial == 0 {
		return 0
	}
	// The binding of the element is known from its admission, so a session,
	// which asks at every start whose path segment is written with its
	// namespace, looks no prefix up. No binding supplies the xml prefix or
	// the absence of a namespace.
	if head := r.ns.elementBinding; head != 0 {
		_, declaration := r.ns.bindingDeclaration(head)
		return declaration
	}
	_, declaration, bound := r.ns.declaration(r.ns.currentLexical().Prefix)
	if !bound {
		return 0
	}
	return declaration
}

// Complete validates document topology after Next has returned io.EOF. A call
// at any other time is misuse.
func (r *Reader) Complete() error {
	if r.phase != readerEnded {
		return &boundaryError{misuse: true, line: r.lastLine, column: r.lastColumn, cause: errNotEnded}
	}
	line, column := r.parser.pos()
	switch r.root {
	case rootNotSeen:
		return &boundaryError{line: line, column: column, cause: errNoRoot}
	case rootOpen:
		return &boundaryError{line: line, column: column, cause: errUnclosedElements}
	case rootClosed:
		return nil
	}
	return nil
}

// AttrValue returns the decoded, owned value of attr. It must be called while
// attr's token is current. It fails as misuse for an ordinary attribute when
// Config.SkipOrdinaryAttrValues is set. attr must be non-nil.
func (r *Reader) AttrValue(attr *Attr) (string, error) {
	return attr.attrValue(&r.values, r.parser.attrValueBuf)
}

// AttrRawValue returns the parser-owned decoded bytes of an attribute of the
// current token whose value was retained. It reports (nil, false) for a
// skipped or empty value. The result is valid only while the attribute's
// token is current and must not be retained; tests/stream_boundary_test.go
// (TestXMLStreamBorrowedValuesStayEphemeral) guards that boundary. Callers
// that need the value beyond the token use AttrValue. attr must be non-nil.
func (r *Reader) AttrRawValue(attr *Attr) ([]byte, bool) {
	if attr.rawStart >= attr.rawEnd {
		return nil, false
	}
	return r.parser.attrValueBuf[attr.rawStart:attr.rawEnd], true
}

// InternBytes returns a session-owned string for borrowed bytes. Short values
// are interned in the reader's bounded value cache so repeated projections can
// reuse their storage across Reset calls; larger values are copied once.
func (r *Reader) InternBytes(raw []byte) string {
	return r.values.Intern(raw)
}
