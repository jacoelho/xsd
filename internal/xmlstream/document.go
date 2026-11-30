package xmlstream

import (
	"encoding/xml"
	"errors"
	"io"
)

// IsMisuse reports whether err is a reader lifecycle or configuration misuse:
// a call out of sequence, on an inactive Reader, or with an invalid
// configuration. It is a defect of the calling code, never of the document.
// An error returned by the caller's reader is never classified, whatever its
// chain contains.
func IsMisuse(err error) bool {
	boundary, ok := ownError(err)
	return ok && boundary.misuse
}

// Error is a positioned XML boundary failure. Cause retains the tokenizer or
// namespace failure so errors.Is/errors.As continue to expose its details.
// [Reader.ErrorPos] reports its position.
type Error struct {
	Cause  error
	line   int
	column int
	misuse bool
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Cause == nil {
		return "invalid XML stream"
	}
	return e.Cause.Error()
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// The exported sentinels are stable causes for document-level state errors.
// They are deliberately neutral; consumers choose their public error codes.
var (
	ErrNoRoot               = errors.New("XML document has no root element")
	ErrMultipleRoots        = errors.New("XML document has multiple root elements")
	errUnexpectedEnd        = errors.New("unexpected end element")
	ErrUnclosedElements     = errors.New("XML document has unclosed elements")
	ErrTextOutsideRoot      = errors.New("character data outside the document element")
	ErrCDATOutsideRoot      = errors.New("CDATA outside the document element")
	ErrReferenceOutsideRoot = errors.New("character reference outside the document element")
	errUnsupportedDTD       = errors.New("DTD declarations are not supported")
	errInvalidFrame         = errors.New("XML frame is not owned by this reader")
	errReaderState          = errors.New("XML reader is not active")
	errPendingStart         = errors.New("XML start token must be admitted before advancing")
	errPendingEnd           = errors.New("XML end token must be matched and committed before advancing")
)

const defaultMaxRetained = 4096

type rootPhase uint8

const (
	rootNotSeen rootPhase = iota
	rootOpen
	rootClosed
)

// readerPhase is the lifecycle of a Reader's input. A document error from
// Next, Start or MatchEnd ends the input: the failed reader keeps its token
// and position for the diagnostic and accepts no further token transition,
// only Reset and Detach.
type readerPhase uint8

const (
	readerDetached readerPhase = iota
	readerActive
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
// Start or MatchEnd ends the input: the token and position stay readable for
// the diagnostic, and every later token transition is misuse until Reset or
// Detach. The pointer returned by Next and
// its fields are borrowed and must be treated as read-only. They remain valid
// through Start, MatchEnd, and CommitEnd; the next Next, Reset, or
// Detach invalidates them. Start and end operations use the current token
// owned by the Reader rather than caller-supplied token copies.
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
	return r.resetInput(input, config)
}

func (r *Reader) resetInput(input io.Reader, config Config) error {
	r.phase = readerDetached
	r.resetDocument(config.Limits.MaxRetained)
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

// AttrSymbols returns the namespace and local symbols of an attribute of the
// admitted element, zero where the reader holds no symbol. It holds a
// namespace symbol only for an attribute in no namespace.
func (r *Reader) AttrSymbols(attr *Attr) (namespace, local uint32) {
	if attr.Name.Space == "" {
		namespace = r.ns.noNamespace
	}
	return namespace, attr.localSymbol
}

// Detach stops the current input and invalidates all borrowed tokens and
// frames while retaining bounded parser and namespace storage.
func (r *Reader) Detach() {
	r.parser.detach()
	r.resetDocument(r.limits.MaxRetained)
	r.phase = readerDetached
}

func (r *Reader) resetError(err error) error {
	r.parser.detach()
	r.token = Token{}
	r.phase = readerDetached
	return err
}

func (r *Reader) resetDocument(maxRetained int) {
	if maxRetained <= 0 {
		maxRetained = defaultMaxRetained
	}
	r.ns.Reset(maxRetained)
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
	if limits.MaxInputBytes < 0 || limits.MaxTokenBytes < 0 || limits.MaxAttrs < 0 || limits.MaxDepth < 0 || limits.MaxRetained < 0 {
		return &Error{misuse: true, Cause: errXMLNegativeLimit}
	}
	if config.CommentPI > CommentPIEmit {
		return &Error{misuse: true, Cause: errXMLCommentPIMode}
	}
	return nil
}

// Next returns the reader-owned borrowed token. The pointer and all byte
// fields remain valid until the next Next, Reset, or Detach. A start token must
// be admitted with Start, and an end token must pass MatchEnd followed by
// CommitEnd, before the next token can be acquired. On error or EOF, Next
// returns a nil token. A rejected Next while a start or end admission is
// pending leaves the current token available for the required retry. io.EOF itself is
// returned only at a token boundary; call Complete after EOF to validate root
// state.
func (r *Reader) Next() (*Token, error) {
	if r.phase != readerActive {
		r.token = Token{}
		return nil, &Error{misuse: true, Cause: errReaderState}
	}
	if r.pending.kind == pendingStart {
		return nil, &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errPendingStart}
	}
	if r.pending.kind == pendingEnd {
		return nil, &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errPendingEnd}
	}
	r.lastStartSerial = 0
	r.parser.expectedEnd = r.ns.currentLexical()
	err := r.parser.next(&r.token)
	if err != nil {
		// EOF and parser errors leave no borrowed token or parser-owned slices
		// reachable through the Reader.
		r.token = Token{}
		if IsEOF(err) {
			return nil, io.EOF
		}
		r.phase = readerFailed
		if boundary, ok := ownError(err); ok {
			return nil, boundary
		}
		line, column := r.parser.pos()
		return nil, positionedParserError(err, line, column)
	}
	r.lastLine, r.lastColumn = r.token.Line, r.token.Column
	if err := r.acceptToken(&r.token); err != nil {
		r.phase = readerFailed
		r.token = Token{}
		return nil, err
	}
	return &r.token, nil
}

func (r *Reader) acceptToken(tok *Token) error {
	switch tok.Kind {
	case KindStart:
		r.pending = pendingEvent{kind: pendingStart}
	case KindEnd:
		r.pending = pendingEvent{kind: pendingEnd}
		if r.ns.depth() == 0 {
			return &Error{line: tok.Line, column: tok.Column, Cause: errUnexpectedEnd}
		}
	case KindComment, KindPI:
		// Comments and processing instructions do not affect document state.
	case KindCharData:
		if r.ns.depth() == 0 {
			if line, column, textErr := r.parser.outsideRootFailure(tok); textErr != nil {
				return &Error{line: line, column: column, Cause: textErr}
			}
		}
	}
	return nil
}

func positionedParserError(err error, line, column int) error {
	return &Error{line: line, column: column, Cause: err}
}

// Start admits the current borrowed start token, expands its names in place,
// and adds one frame to the namespace stack. The frame stays open until its
// end tag, whatever the consumer decides about the element.
func (r *Reader) Start() (Handle, xml.Name, error) {
	if r.phase != readerActive {
		return Handle{}, xml.Name{}, &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errReaderState}
	}
	if r.pending.kind != pendingStart {
		return Handle{}, xml.Name{}, &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errPendingStart}
	}
	if r.root == rootClosed && r.ns.depth() == 0 {
		return Handle{}, xml.Name{}, r.failStart(ErrMultipleRoots)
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
	r.phase = readerFailed
	return &Error{line: r.lastLine, column: r.lastColumn, Cause: cause}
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
		return StartLocation{}, &Error{misuse: true, Cause: errReaderState}
	}
	if r.lastStartSerial == 0 || r.token.Kind != KindStart {
		return StartLocation{}, &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errPendingStart}
	}
	element, err := r.ns.resolveElement(lexicalOf(r.token.Start.Name))
	if err != nil {
		return StartLocation{}, &Error{line: r.lastLine, column: r.lastColumn, Cause: err}
	}
	return StartLocation{Name: element, Line: r.token.Line, Column: r.token.Column}, nil
}

// MatchEnd validates the current borrowed end token without changing document
// state. CommitEnd must be called after this succeeds. The current token is
// owned by the Reader; callers must not replace or mutate it between Next and
// this call.
func (r *Reader) MatchEnd(opaque Handle) error {
	if r.phase != readerActive {
		return &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errReaderState}
	}
	if r.pending.kind != pendingEnd {
		return &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errPendingEnd}
	}
	f := opaque.frame
	current, err := r.ns.ownedTop(f)
	if err != nil {
		return &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errInvalidFrame}
	}
	if err := r.ns.matchClosingName(current, lexicalOf(r.token.End.Name)); err != nil {
		r.phase = readerFailed
		return &Error{line: r.lastLine, column: r.lastColumn, Cause: err}
	}
	r.pending.matchedSerial = f.serial
	return nil
}

// CommitEnd releases the current end token's frame after MatchEnd has
// succeeded. Calling CommitEnd without a successful match cannot mutate the
// namespace stack.
func (r *Reader) CommitEnd(opaque Handle) error {
	if r.phase != readerActive {
		return &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errReaderState}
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
		return &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errInvalidFrame}
	}
	return &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errPendingEnd}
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

func (r *Reader) position() (line, column int) {
	if r.phase == readerDetached {
		return r.lastLine, r.lastColumn
	}
	return r.parser.pos()
}

// DiagnosticPos reports the tokenizer's current line and byte column for a
// diagnostic. The tokenizer is at column 0 before the first byte of a line and
// line 0 before Reset succeeds, while a diagnostic reads 0 as unknown, so both
// start at 1.
func (r *Reader) DiagnosticPos() (line, column int) {
	line, column = r.position()
	return max(line, 1), max(column, 1)
}

// ErrorPos reports the diagnostic position of err from r: the position this
// reader's own [Error] carries, otherwise DiagnosticPos. Both start at 1.
func (r *Reader) ErrorPos(err error) (line, column int) {
	if boundary, ok := ownError(err); ok && boundary.line > 0 {
		return boundary.line, max(boundary.column, 1)
	}
	return r.DiagnosticPos()
}

// Lookup resolves a namespace prefix in the current namespace frame.
func (r *Reader) Lookup(prefix string) (string, bool) { return r.ns.Lookup(prefix) }

// Complete validates document topology at token-boundary EOF.
func (r *Reader) Complete() error {
	if r.phase != readerActive {
		return &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errReaderState}
	}
	if r.pending.kind != pendingNone || r.lastStartSerial != 0 {
		return &Error{misuse: true, line: r.lastLine, column: r.lastColumn, Cause: errPendingEnd}
	}
	line, column := r.position()
	switch r.root {
	case rootNotSeen:
		return &Error{line: line, column: column, Cause: ErrNoRoot}
	case rootOpen:
		return &Error{line: line, column: column, Cause: ErrUnclosedElements}
	case rootClosed:
		return nil
	}
	return nil
}

// AttrValue returns the decoded, owned value of attr. It must be called while
// attr's token is current. It fails for an ordinary attribute when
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
	if attr.rawStart == attr.rawEnd {
		return nil, false
	}
	return r.parser.attrValueBuf[attr.rawStart:attr.rawEnd], true
}

// InternBytes returns a session-owned string for borrowed bytes. Short values
// are interned in the reader's bounded value cache so repeated projections can
// reuse their storage across Reset calls; larger values are copied once.
func (r *Reader) InternBytes(raw []byte) string {
	if r == nil {
		return string(raw)
	}
	return r.values.Intern(raw)
}
