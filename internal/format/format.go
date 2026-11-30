// Package format writes consistently indented XML documents for repository-owned tools.
package format

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/internal/xmlstream"
)

const (
	maxFormatDepth              = 4096
	defaultMaxFormatNodes       = 1_000_000
	defaultMaxFormatInputBytes  = int64(64 << 20)
	defaultMaxFormatOutputBytes = int64(64 << 20)
	defaultMaxFormatTokenBytes  = int64(4 << 20)
	xmlEscapeAmp                = "&amp;"
	xmlEscapeLT                 = "&lt;"
	xmlEscapeLF                 = "&#xA;"
)

var (
	errFormatOutputLimit = errors.New("XML formatted output byte limit exceeded")
)

// Options controls XML formatting resource limits.
type Options struct {
	// MaxDepth limits nested XML elements. Zero uses the default formatter limit.
	MaxDepth int
	// MaxNodes limits logical XML items processed by the formatter. Zero uses
	// the default formatter limit.
	MaxNodes int
	// MaxInputBytes limits bytes read from input. Zero uses the default formatter limit.
	MaxInputBytes int64
	// MaxOutputBytes limits bytes written to w. Zero uses the default formatter limit.
	MaxOutputBytes int64
	// MaxTokenBytes limits retained XML token payload bytes. Zero uses the default formatter limit.
	MaxTokenBytes int64
}

// ErrorKind classifies a formatting failure.
type ErrorKind string

// Formatting failure kinds.
const (
	// Malformed reports input that is not a well-formed XML 1.0 document.
	Malformed ErrorKind = "malformed"
	// Unsupported reports input that uses an XML feature the reader does not
	// support: a DTD, an encoding other than UTF-8, a version other than 1.0,
	// or a reference to an undeclared entity.
	Unsupported ErrorKind = "unsupported"
	// InvalidOption reports a nil writer or a negative limit.
	InvalidOption ErrorKind = "option"
	// LimitExceeded reports input or output beyond a limit of [Options].
	LimitExceeded ErrorKind = "limit"
	// Internal reports a defect of this package.
	Internal ErrorKind = "internal"
)

// Error is the failure [XMLWithOptions] returns for everything except a
// failure of the caller's writer.
type Error struct {
	err error
	// Kind classifies the failure.
	Kind ErrorKind
	// Line and Column are the one-based input position of the failure. Both
	// are zero for a failure that has none: an invalid option, the output
	// limit or an internal failure.
	Line, Column int
}

// Error returns the failure text without its kind or position.
func (e *Error) Error() string { return e.err.Error() }

// Unwrap returns the reader or limit failure the text comes from.
func (e *Error) Unwrap() error { return e.err }

func newError(kind ErrorKind, line, col int, err error) error {
	return &Error{err: err, Kind: kind, Line: line, Column: col}
}

func internalError(msg string, cause error) error {
	if cause == nil {
		return newError(Internal, 0, 0, errors.New(msg))
	}
	return newError(Internal, 0, 0, fmt.Errorf("%s: %w", msg, cause))
}

// XMLWithOptions writes a consistently indented XML document from the
// caller-owned input, within the resource limits opts sets.
//
// It validates the complete input into a flat source-span tape before writing,
// then replays the spans through a streaming renderer with only depth-bounded
// layout frames. The tape retains offsets and layout directives, while payloads
// remain in the caller-owned input string; no generic XML tree or decoded
// document representation is retained. Malformed input therefore writes
// nothing. A nil result means the complete document was written; on a writer
// failure or output limit, w may hold partial output. A writer failure is
// returned as the writer returned it, or as [io.ErrShortWrite] for an
// incomplete write; every other failure is an [*Error].
func XMLWithOptions(w io.Writer, input string, opts Options) error {
	if w == nil {
		return newError(InvalidOption, 0, 0, errors.New("nil writer"))
	}
	limits, err := normalizeFormatOptions(opts)
	if err != nil {
		return newError(InvalidOption, 0, 0, err)
	}
	tape, err := analyze(input, limits)
	if err != nil {
		return err
	}
	writer := newMaxBytesWriter(w, limits.MaxOutputBytes, errFormatOutputLimit)
	f := xmlFormatter{
		w:     writer,
		input: input,
		tape:  tape,
	}
	if err := f.format(); err != nil {
		if errors.Is(err, errFormatOutputLimit) {
			return newError(LimitExceeded, 0, 0, err)
		}
		return err
	}
	return nil
}

func newReader(input string, limits Options) (*xmlstream.Reader, error) {
	reader := new(xmlstream.Reader)
	if err := resetReader(reader, input, limits); err != nil {
		reader.Detach()
		return nil, err
	}
	return reader, nil
}

func resetReader(reader *xmlstream.Reader, input string, limits Options) error {
	err := reader.Reset(strings.NewReader(input), xmlstream.Config{
		Limits: xmlstream.Limits{
			MaxInputBytes: limits.MaxInputBytes,
			MaxTokenBytes: limits.MaxTokenBytes,
			MaxDepth:      limits.MaxDepth,
		},
		CommentPI: xmlstream.CommentPIEmit,
		// Ordinary attribute values are decoded from their source spans only
		// during rendering. Namespace declarations and xml:space remain retained
		// for namespace admission and layout decisions.
		SkipOrdinaryAttrValues: true,
	})
	if err != nil {
		return readerError(reader, err, limits)
	}
	return nil
}

// readerError is the one mapping of xmlstream reader failures, on both the
// Reset and token paths.
func readerError(reader *xmlstream.Reader, err error, limits Options) error {
	if xmlstream.IsMisuse(err) {
		return internalError("xml reader lifecycle misuse", err)
	}
	line, col := reader.ErrorPos(err)
	if _, ok := xmlstream.UnsupportedFeatureOf(err); ok {
		return newError(Unsupported, line, col, err)
	}
	boundary, isBoundary := errors.AsType[*xmlstream.Error](err)
	if !isBoundary {
		return xmlFormatErr(line, col, err, limits)
	}
	if failure, ok := xmlstream.DocumentFailureOf(boundary); ok {
		return xmlFormatErr(line, col, documentFailureError(failure, boundary), limits)
	}
	return xmlFormatErr(line, col, boundary, limits)
}

func documentFailureError(failure xmlstream.DocumentFailure, err error) error {
	switch failure {
	case xmlstream.DocumentNoRoot:
		return errors.New("XML document has no root element")
	case xmlstream.DocumentCDATAOutsideRoot:
		return errors.New("CDATA section outside root element")
	case xmlstream.DocumentReferenceOutsideRoot:
		return errors.New("reference outside root element")
	case xmlstream.DocumentTextOutsideRoot:
		return errors.New("text outside root element")
	case xmlstream.DocumentMultipleRoots, xmlstream.DocumentUnclosedElements:
		return err
	}
	return err
}

func normalizeFormatOptions(opts Options) (Options, error) {
	if opts.MaxDepth < 0 {
		return Options{}, errors.New("MaxDepth cannot be negative")
	}
	if opts.MaxNodes < 0 {
		return Options{}, errors.New("MaxNodes cannot be negative")
	}
	if opts.MaxInputBytes < 0 {
		return Options{}, errors.New("MaxInputBytes cannot be negative")
	}
	if opts.MaxOutputBytes < 0 {
		return Options{}, errors.New("MaxOutputBytes cannot be negative")
	}
	if opts.MaxTokenBytes < 0 {
		return Options{}, errors.New("MaxTokenBytes cannot be negative")
	}
	if opts.MaxDepth == 0 {
		opts.MaxDepth = maxFormatDepth
	}
	if opts.MaxNodes == 0 {
		opts.MaxNodes = defaultMaxFormatNodes
	}
	if opts.MaxInputBytes == 0 {
		opts.MaxInputBytes = defaultMaxFormatInputBytes
	}
	if opts.MaxOutputBytes == 0 {
		opts.MaxOutputBytes = defaultMaxFormatOutputBytes
	}
	if opts.MaxTokenBytes == 0 {
		opts.MaxTokenBytes = defaultMaxFormatTokenBytes
	}
	return opts, nil
}

// maxBytesWriter is the single owner of output accounting. It reports every
// incomplete delegated write as an error, including one whose writer returned
// a nil error, so formatter success implies complete output.
type maxBytesWriter struct {
	w   io.Writer
	err error
	max int64
	n   int64
}

func newMaxBytesWriter(w io.Writer, maxBytes int64, err error) *maxBytesWriter {
	return &maxBytesWriter{w: w, max: maxBytes, err: err}
}

func (w *maxBytesWriter) WriteByte(value byte) error {
	_, err := w.Write([]byte{value})
	return err
}

func (w *maxBytesWriter) Write(p []byte) (int, error) {
	allowed, limitErr := w.admit(len(p))
	if allowed == 0 && limitErr != nil {
		return 0, limitErr
	}
	n, err := w.w.Write(p[:allowed])
	return w.record(allowed, n, err, limitErr)
}

func (w *maxBytesWriter) WriteString(s string) (int, error) {
	allowed, limitErr := w.admit(len(s))
	if allowed == 0 && limitErr != nil {
		return 0, limitErr
	}
	n, err := io.WriteString(w.w, s[:allowed])
	return w.record(allowed, n, err, limitErr)
}

// admit returns how many of want bytes fit under the limit, and the limit
// error when not all of them do.
func (w *maxBytesWriter) admit(want int) (int, error) {
	remaining := w.max - w.n
	if int64(want) <= remaining {
		return want, nil
	}
	return int(remaining), w.err
}

// record accounts the n bytes a delegated write of want bytes reported. The
// delegate's own failure takes precedence over limitErr.
func (w *maxBytesWriter) record(want, n int, err, limitErr error) (int, error) {
	if n < 0 || n > want {
		if err != nil {
			return 0, errors.Join(io.ErrShortWrite, err)
		}
		return 0, io.ErrShortWrite
	}
	w.n += int64(n)
	if n != want && err == nil {
		return n, io.ErrShortWrite
	}
	if err != nil {
		return n, err
	}
	return n, limitErr
}

// formatAnalysis is the only formatter stage that counts processed nodes and
// drives Reader admission. Rendering consumes only its complete tape.
type formatAnalysis struct {
	reader   *xmlstream.Reader
	stack    []analysisFrame
	tape     []formatEvent
	nodes    int
	maxNodes int
	limits   Options
}

type formatEvent struct {
	start    int
	end      int
	kind     xmlstream.TokenKind
	textKind xmlstream.CharacterDataKind
	// layout marks character data that only lays out its block parent.
	layout bool
	// inline is meaningful on start events only, and is final only after the
	// matching end commits, because later content can change the decision.
	inline bool
}

type analysisFrame struct {
	handle              xmlstream.Handle
	name                xml.Name
	startEvent          int
	preserve            bool
	hasElement          bool
	hasNonElementLayout bool
	hasInlineContent    bool
}

type xmlFormatter struct {
	w             io.Writer
	input         string
	tape          []formatEvent
	stack         []formatFrame
	topLevelItems int
}

type formatFrame struct {
	inline     bool
	wroteChild bool
}

func analyze(input string, limits Options) ([]formatEvent, error) {
	reader, err := newReader(input, limits)
	if err != nil {
		return nil, err
	}
	a := formatAnalysis{reader: reader, limits: limits, maxNodes: limits.MaxNodes}
	if err := a.format(); err != nil {
		reader.Detach()
		return nil, err
	}
	reader.Detach()
	return a.tape, nil
}

func (a *formatAnalysis) format() error {
	for {
		tok, err := a.reader.Next()
		if xmlstream.IsEOF(err) {
			return a.finishEOF()
		}
		if err != nil {
			return a.readerError(err)
		}
		if err := a.collectToken(tok); err != nil {
			return err
		}
	}
}

func (a *formatAnalysis) finishEOF() error {
	err := a.reader.Complete()
	if err == nil {
		return nil
	}
	if failure, _ := xmlstream.DocumentFailureOf(err); failure == xmlstream.DocumentUnclosedElements && len(a.stack) > 0 {
		line, col := a.reader.ErrorPos(err)
		return xmlFormatErr(line, col, fmt.Errorf("unexpected EOF before end element </%s>", xmlQName(a.stack[len(a.stack)-1].name)), a.limits)
	}
	return a.readerError(err)
}

//nolint:gocognit // This dispatch owns one state transition per validated XML token.
func (a *formatAnalysis) collectToken(tok *xmlstream.Token) error {
	layout := false
	switch tok.Kind {
	case xmlstream.KindStart:
		if err := a.collectStart(tok); err != nil {
			return err
		}
	case xmlstream.KindEnd:
		if err := a.collectEnd(); err != nil {
			return err
		}
	case xmlstream.KindCharData:
		var err error
		if layout, err = a.collectChars(tok); err != nil {
			return err
		}
	case xmlstream.KindComment, xmlstream.KindPI:
		if err := a.appendNode(tok.Line, tok.Column); err != nil {
			return err
		}
		if len(a.stack) != 0 {
			a.stack[len(a.stack)-1].hasNonElementLayout = true
		}
	default:
		return xmlFormatErr(tok.Line, tok.Column, errors.New("unknown XML token"), a.limits)
	}
	a.tape = append(a.tape, formatEvent{
		start:    tok.StartOffset,
		end:      tok.EndOffset,
		kind:     tok.Kind,
		textKind: tok.TextKind,
		layout:   layout,
	})
	return nil
}

func (a *formatAnalysis) collectStart(tok *xmlstream.Token) error {
	inherited := xmlSpaceDefault
	if len(a.stack) != 0 {
		inherited = a.stack[len(a.stack)-1].preserve
	}
	preserve, err := a.xmlSpacePreserve(tok.Start.Attr, inherited)
	if err != nil {
		return err
	}
	handle, _, err := a.reader.Start()
	if err != nil {
		return a.readerError(err)
	}
	if err := a.appendNode(tok.Line, tok.Column); err != nil {
		return err
	}
	startEvent := len(a.tape)
	if len(a.stack) != 0 {
		a.stack[len(a.stack)-1].hasElement = true
	}
	a.stack = append(a.stack, analysisFrame{
		handle:     handle,
		name:       tok.Start.Name,
		startEvent: startEvent,
		preserve:   preserve,
	})
	return nil
}

func (a *formatAnalysis) collectEnd() error {
	frame := &a.stack[len(a.stack)-1]
	if err := a.reader.MatchEnd(frame.handle); err != nil {
		return a.readerError(err)
	}
	if err := a.reader.CommitEnd(frame.handle); err != nil {
		return a.readerError(err)
	}
	a.tape[frame.startEvent].inline = frame.inline()
	a.stack = a.stack[:len(a.stack)-1]
	return nil
}

// collectChars reports whether tok only lays out its parent element.
func (a *formatAnalysis) collectChars(tok *xmlstream.Token) (layout bool, err error) {
	if len(a.stack) == 0 {
		// Reader.Next rejects non-whitespace text, references, and CDATA
		// outside the document element; literal whitespace is the only token
		// admitted here.
		return true, nil
	}
	if err := a.appendNode(tok.Line, tok.Column); err != nil {
		return false, err
	}
	frame := &a.stack[len(a.stack)-1]
	if tokenIsInlineContent(tok) {
		frame.hasInlineContent = true
		return false, nil
	}
	frame.hasNonElementLayout = true
	return true, nil
}

func (a *formatAnalysis) appendNode(line, col int) error {
	if a.maxNodes > 0 && a.nodes+1 > a.maxNodes {
		return newError(LimitExceeded, line, col, errors.New("XML node limit exceeded"))
	}
	a.nodes++
	return nil
}

func (f *xmlFormatter) format() error {
	for _, event := range f.tape {
		if err := f.renderEvent(event); err != nil {
			return err
		}
	}
	return nil
}

func (f *xmlFormatter) renderEvent(event formatEvent) error {
	switch event.kind {
	case xmlstream.KindStart:
		return f.renderStart(event)
	case xmlstream.KindEnd:
		return f.renderEnd(event)
	case xmlstream.KindCharData:
		return f.renderChars(event)
	case xmlstream.KindComment, xmlstream.KindPI:
		return f.renderMisc(event)
	default:
		return internalError("format tape holds an unknown XML token", nil)
	}
}

func (f *xmlFormatter) renderMisc(event formatEvent) error {
	if err := f.prepareItem(); err != nil {
		return err
	}
	if event.kind == xmlstream.KindComment {
		return writeSourceComment(f.w, f.input, event.start, event.end)
	}
	return writeSourcePI(f.w, f.input, event.start, event.end)
}

func (f *xmlFormatter) renderStart(event formatEvent) error {
	parentInline := len(f.stack) != 0 && f.stack[len(f.stack)-1].inline
	if err := f.prepareItem(); err != nil {
		return err
	}
	nameStart, nameEnd := sourceNameSpan(f.input, event.start, event.end)
	if err := writeSourceStart(f.w, f.input, event.end, nameStart, nameEnd); err != nil {
		return err
	}
	f.stack = append(f.stack, formatFrame{
		inline: parentInline || event.inline,
	})
	return nil
}

func (f *xmlFormatter) renderEnd(event formatEvent) error {
	frame := &f.stack[len(f.stack)-1]
	if !frame.inline && frame.wroteChild {
		if err := writeXMLIndent(f.w, len(f.stack)-1); err != nil {
			return err
		}
	}
	if err := writeSourceEnd(f.w, f.input, event.start, event.end); err != nil {
		return err
	}
	f.stack = f.stack[:len(f.stack)-1]
	return nil
}

func (f *xmlFormatter) renderChars(event formatEvent) error {
	if len(f.stack) == 0 {
		return nil
	}
	if !f.stack[len(f.stack)-1].inline {
		if !event.layout {
			return internalError("format tape holds content character data in a block element", nil)
		}
		return nil
	}
	if err := f.prepareItem(); err != nil {
		return err
	}
	return writeSourceText(f.w, f.input, event)
}

func (f *xmlFormatter) prepareItem() error {
	if len(f.stack) == 0 {
		if f.topLevelItems > 0 {
			if err := writeXMLIndent(f.w, 0); err != nil {
				return err
			}
		}
		f.topLevelItems++
		return nil
	}
	parent := &f.stack[len(f.stack)-1]
	if parent.inline {
		return nil
	}
	if err := writeXMLIndent(f.w, len(f.stack)); err != nil {
		return err
	}
	parent.wroteChild = true
	return nil
}

func tokenIsInlineContent(tok *xmlstream.Token) bool {
	return tok.TextKind == xmlstream.CharacterDataCDATA || !lex.IsXMLWhitespaceBytes(tok.Data) || !hasXMLLineBreak(tok.Data)
}

func (a *formatAnalysis) readerError(err error) error {
	return readerError(a.reader, err, a.limits)
}

func (f analysisFrame) inline() bool {
	if f.preserve || f.hasInlineContent {
		return true
	}
	return !f.hasElement && f.hasNonElementLayout
}

const xmlSpaceDefault = false

func (a *formatAnalysis) xmlSpacePreserve(attrs []xmlstream.Attr, inherited bool) (bool, error) {
	for i := range attrs {
		attr := &attrs[i]
		if !xmlstream.IsLexicalXMLSpaceName(attr.Name) {
			continue
		}
		value, err := a.reader.AttrValue(attr)
		if err != nil {
			return false, internalError("format reader skipped xml:space value", err)
		}
		switch value {
		case vocab.XMLValuePreserve:
			return true, nil
		case vocab.XMLValueDefault:
			return false, nil
		}
	}
	return inherited, nil
}

func hasXMLLineBreak(data []byte) bool {
	for _, b := range data {
		if b == '\n' || b == '\r' {
			return true
		}
	}
	return false
}

// xmlFormatErr reports a reader limit as LimitExceeded and any other failure
// of the input as Malformed.
func xmlFormatErr(line, col int, err error, opts Options) error {
	if limit, ok := xmlstream.LimitOf(err); ok {
		return formatReaderLimitErr(limit, line, col, err, opts)
	}
	return newError(Malformed, line, col, err)
}

// formatReaderLimitErr names the formatter option behind every reader limit.
// The formatter configures no attribute limit, so LimitAttrs is an invariant
// violation.
func formatReaderLimitErr(limit xmlstream.Limit, line, col int, err error, opts Options) error {
	var option string
	var configured int64
	switch limit {
	case xmlstream.LimitInputBytes:
		option, configured = "MaxInputBytes", opts.MaxInputBytes
	case xmlstream.LimitTokenBytes:
		option, configured = "MaxTokenBytes", opts.MaxTokenBytes
	case xmlstream.LimitDepth:
		option, configured = "MaxDepth", int64(opts.MaxDepth)
	case xmlstream.LimitAttrs:
		return internalError("format reader has no attribute limit", err)
	}
	return newError(LimitExceeded, line, col, fmt.Errorf("%s=%d exceeded: %w", option, configured, err))
}

func writeXMLIndent(w io.Writer, depth int) error {
	if _, err := io.WriteString(w, "\n"); err != nil {
		return err
	}
	for range depth {
		if _, err := io.WriteString(w, "  "); err != nil {
			return err
		}
	}
	return nil
}

func xmlAttributeEscape(b byte) string {
	switch b {
	case '&':
		return xmlEscapeAmp
	case '<':
		return xmlEscapeLT
	case '"':
		return "&quot;"
	case '\n':
		return "&#10;"
	case '\r':
		return "&#13;"
	case '\t':
		return "&#9;"
	default:
		return ""
	}
}

func xmlQName(name xml.Name) string {
	if name.Space == "" {
		return name.Local
	}
	return name.Space + ":" + name.Local
}
