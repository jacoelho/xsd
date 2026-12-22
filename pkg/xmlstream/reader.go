package xmlstream

import (
	"encoding/xml"
	"errors"
	"io"
	"slices"
)

// Reader reads one XML document at a time. Call Reset before the first Next.
// A Reader must not be copied after first use or used concurrently. Reset or
// Detach releases the input even if the caller stopped before the end.
type Reader struct {
	names    nameCache
	values   cache
	token    Token
	ns       stack
	parser   parser
	maxDepth int
	region   documentRegion
	phase    readerPhase
}

// Config defines one parser input lifecycle. Modes cannot change after reset.
type Config struct {
	Limits Limits
	// EmitCommentPI returns a token for each comment and each processing
	// instruction other than the XML declaration. Without it the reader
	// checks their syntax and characters and returns nothing for them.
	// Either way it holds none of their text, so only the target of a
	// processing instruction counts against Limits.MaxTokenBytes.
	EmitCommentPI bool
	// SkipOrdinaryAttrValues validates ordinary attribute values but does not
	// retain their decoded bytes. Namespace declarations and xml:space remain
	// retained for namespace admission and formatting decisions.
	SkipOrdinaryAttrValues bool
}

// Reset starts a new XML input with the supplied configuration. It invalidates
// the current borrowed token and all namespace bindings. Invalid input and
// configuration leave the reader detached but retain bounded scratch storage
// for a later Reset.
func (r *Reader) Reset(input io.Reader, config Config) error {
	r.phase = readerDetached
	r.resetDocument()
	return r.resetParser(input, config)
}

func (r *Reader) resetParser(input io.Reader, config Config) error {
	r.maxDepth = config.Limits.MaxDepth
	if err := validateConfig(config); err != nil {
		return r.resetError(err)
	}
	if err := r.parser.reset(input, &r.names, config); err != nil {
		line, column := r.parser.br.pos()
		return r.resetError(positionedParserError(err, line, column))
	}
	r.phase = readerActive
	return nil
}

// validateConfig reports a configuration no caller may pass as misuse. It is
// the only check of a Config: the parser trusts what it is reset with.
func validateConfig(config Config) error {
	limits := config.Limits
	if limits.MaxInputBytes < 0 || limits.MaxTokenBytes < 0 || limits.MaxAttrs < 0 || limits.MaxDepth < 0 {
		return misuseError(errXMLNegativeLimit, 0, 0)
	}
	return nil
}

// SetNameSymbols attaches symbols to the names the reader reads from its
// next input, or removes them when symbols is nil. It stops the current input
// like Detach and discards the name spellings the reader has cached.
// The attachment and cached symbols survive Reset and Detach. Mappings
// must stay stable until the next SetNameSymbols call. Symbol methods
// must not call back into the reader.
func (r *Reader) SetNameSymbols(symbols NameSymbols) {
	if r.phase != readerDetached {
		r.Detach()
	}
	r.names = nameCache{symbols: symbols}
	r.ns.setSymbols(symbols)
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

func (r *Reader) resetDocument() {
	r.ns.reset()
	r.token = Token{}
	r.region = regionProlog
}

// Next returns the next admitted token, or a nil token and an error. The
// token, its attributes and their byte slices are read-only and borrowed
// until the next Next, Reset or Detach. Strings may be kept.
//
// An empty element produces both a start and an end. Namespace bindings
// remain in scope through the end token. Only a complete document ends
// with io.EOF, repeated on subsequent calls. Any other error ends the input
// and invalidates all bindings. Call Reset to read another document.
func (r *Reader) Next() (*Token, error) {
	if r.phase != readerActive {
		if r.phase == readerEnded {
			return nil, io.EOF
		}
		return nil, misuseError(errReaderState, 0, 0)
	}
	if r.token.Kind == KindEnd {
		r.ns.pop()
		if r.ns.depth() == 0 {
			r.region = regionEpilogue
		}
	}
	if err := r.parser.next(&r.token, r.region, r.ns.currentLexical()); err != nil {
		return nil, r.finish(err)
	}
	var err error
	switch r.token.Kind {
	case KindStart:
		err = r.admitStart()
	case KindEnd:
		err = r.admitEnd(r.token.end.name)
	case KindCharData:
		r.token.Data = slices.Clip(r.token.Data)
	case KindComment, KindPI:
	}
	if err != nil {
		return nil, r.failToken(err)
	}
	return &r.token, nil
}

func (r *Reader) admitStart() error {
	if r.maxDepth > 0 && r.ns.depth() >= r.maxDepth {
		return errXMLDepthLimit
	}
	name, err := r.ns.startStream(&r.token.Start, &r.values, r.parser.attrValueBuf)
	if err != nil {
		return err
	}
	r.token.Start.Name = name
	r.token.Start.Attr = slices.Clip(r.token.Start.Attr)
	r.region = regionElement
	return nil
}

func (r *Reader) admitEnd(name xml.Name) error {
	if r.parser.endMatched {
		return nil
	}
	return r.ns.matchClosingName(lexicalOf(name))
}

func (r *Reader) failToken(err error) error {
	line, column := r.token.Line, r.token.Column
	r.resetDocument()
	r.phase = readerFailed
	return positionedParserError(err, line, column)
}

func (r *Reader) finish(err error) error {
	if IsEOF(err) {
		switch r.region {
		case regionProlog:
			err = errNoRoot
		case regionElement:
			err = errUnclosedElements
		case regionEpilogue:
			r.token = Token{}
			r.phase = readerEnded
			return io.EOF
		}
	}
	r.resetDocument()
	r.phase = readerFailed
	if boundary, ok := ownError(err); ok {
		return boundary
	}
	line, column := r.parser.br.pos()
	return positionedParserError(err, line, column)
}

// StartSymbols returns the namespace and local symbols of the admitted
// element, while StartLocation is available. Either is zero when the reader
// holds no symbol for that part of the name, and both are zero at any other
// time.
func (r *Reader) StartSymbols() (namespace, local uint32) {
	if r.token.Start.Name.Local == "" {
		return 0, 0
	}
	return r.ns.elementNamespace, r.parser.startSymbol
}

// StartLocation identifies the current admitted element and its start position.
type StartLocation struct {
	Name   xml.Name
	Line   int64
	Column int64
}

// StartLocation returns the current start token's name and position.
// Calling it without a current start token is misuse.
func (r *Reader) StartLocation() (StartLocation, error) {
	t := &r.token
	if t.Start.Name.Local == "" {
		return StartLocation{}, misuseError(errNoStart, t.Line, t.Column)
	}
	return StartLocation{Name: t.Start.Name, Line: t.Line, Column: t.Column}, nil
}

// StartNamespaceDeclaration returns the number NamespaceDeclaration gives the
// declaration that binds the namespace of the admitted element, while
// StartLocation is available, and zero at any other time and for an element
// in no namespace.
func (r *Reader) StartNamespaceDeclaration() uint64 {
	if r.token.Start.Name.Local == "" {
		return 0
	}
	// The binding of the element is known from its admission, so a session,
	// which asks at every start whose path segment is written with its
	// namespace, looks no prefix up.
	_, declaration := r.ns.prefixDeclaration(r.ns.elementBinding)
	return declaration
}

// AttrValue returns the decoded, owned value of attr. It must be called while
// attr belongs to this reader's current start token. It fails as misuse for
// an ordinary attribute when Config.SkipOrdinaryAttrValues is set.
func (r *Reader) AttrValue(attr *Attr) (string, error) {
	return attr.attrValue(&r.values, r.parser.attrValueBuf)
}

// AttrRawValue returns the parser-owned decoded bytes of an attribute of the
// current token whose value was retained. It reports (nil, false) for a
// skipped or empty value. Both attr and the returned read-only bytes must
// belong to this reader's current start token. Use AttrValue for a string
// that can be retained.
func (r *Reader) AttrRawValue(attr *Attr) ([]byte, bool) {
	if attr.rawStart >= attr.rawEnd {
		return nil, false
	}
	return r.parser.attrValueBuf[attr.rawStart:attr.rawEnd:attr.rawEnd], true
}

// InternBytes returns an owned string with the bytes of raw, which may be
// borrowed. Short values are interned in the reader's bounded value cache so
// repeated projections can reuse their storage across Reset calls; larger
// values are copied once.
func (r *Reader) InternBytes(raw []byte) string {
	return r.values.intern(raw)
}

// ContentPos reports the source position of the current character-data
// token's first character that is not XML whitespace after decoding, the
// character a diagnostic about forbidden character content points at. A
// reference that decodes to such a character is located at its '&'; whitespace
// inside a CDATA section is skipped. A token of only whitespace, and any token
// that is not character data, reports its own position. It must be called
// while the token is current.
func (r *Reader) ContentPos() (line, column int64) {
	return r.parser.contentPos(&r.token)
}

// DiagnosticPos reports the tokenizer's current line and byte column for a
// diagnostic. The tokenizer is at column 0 before the first byte of a line and
// line 0 before Reset succeeds, while a diagnostic reads 0 as unknown, so both
// start at 1.
func (r *Reader) DiagnosticPos() (line, column int64) {
	line, column = r.parser.br.pos()
	return max(line, 1), max(column, 1)
}

// ErrorPos reports the diagnostic position of err from r: the position this
// reader's own error carries, otherwise DiagnosticPos. Both start at 1.
func (r *Reader) ErrorPos(err error) (line, column int64) {
	if boundary, ok := ownError(err); ok && boundary.Line > 0 {
		return boundary.Line, boundary.Column
	}
	return r.DiagnosticPos()
}

// Lookup resolves a namespace prefix in the current namespace frame. A
// detached or failed reader resolves no prefix that a document declared.
func (r *Reader) Lookup(prefix string) (string, bool) { return r.ns.lookup(prefix) }

// LookupNamespace resolves a namespace prefix as Lookup does and returns the
// symbol of its namespace too, zero when no symbols are attached
// (SetNameSymbols).
func (r *Reader) LookupNamespace(prefix string) (uri string, symbol uint32, ok bool) {
	uri, binding, ok := r.ns.resolvePrefix(prefix)
	return uri, binding.symbol, ok
}

// ScopedNamespace returns a number that tells the namespace bound to prefix
// from the namespaces of the other bindings in scope: two prefixes have one
// number exactly when their namespace names are equal, and a number holds
// only while its binding is in scope. It is zero for a prefix no binding in
// scope supplies, including the predefined xml prefix. The first call for
// a binding reads its namespace name, and later calls do not.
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

type readerPhase uint8

const (
	readerDetached readerPhase = iota
	readerActive
	readerEnded
	readerFailed
)

var (
	errUnexpectedEnd = errors.New("unexpected end element")
	errReaderState   = errors.New("XML reader is not active")
	errNoStart       = errors.New("no current XML start element")
)
