package format

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/internal/xmlstream"
)

func analyze(input string, within limits) ([]formatEvent, error) {
	reader := new(xmlstream.Reader)
	defer reader.Detach()
	err := reader.Reset(strings.NewReader(input), xmlstream.Config{
		Limits: xmlstream.Limits{
			MaxInputBytes: within.inputBytes,
			MaxTokenBytes: within.tokenBytes,
			MaxDepth:      within.depth,
		},
		EmitCommentPI: true,
		// Ordinary attribute values are decoded from their source spans only
		// during rendering. Namespace declarations and xml:space remain retained
		// for namespace admission and layout decisions.
		SkipOrdinaryAttrValues: true,
	})
	if err != nil {
		return nil, readerError(err, within)
	}
	a := formatAnalysis{reader: reader, limits: within}
	if err := a.collect(); err != nil {
		return nil, err
	}
	return a.tape, nil
}

// formatAnalysis reads the whole document into a tape of source spans and
// layout decisions before anything is written. Payloads stay in the input
// string: no tree or decoded document is kept. It is the only stage that
// counts nodes and drives the reader; rendering replays its complete tape.
type formatAnalysis struct {
	reader *xmlstream.Reader
	stack  []analysisFrame
	tape   []formatEvent
	nodes  int
	limits limits
}

type formatEvent struct {
	start int
	end   int
	kind  xmlstream.TokenKind
	cdata bool
	// layout marks character data that only lays out its block parent.
	layout bool
	// inline is meaningful on start events only, and is final only after the
	// matching end commits, because later content can change the decision.
	inline bool
}

type analysisFrame struct {
	handle              xmlstream.Handle
	startEvent          int
	preserve            bool
	hasElement          bool
	hasNonElementLayout bool
	hasInlineContent    bool
}

func (a *formatAnalysis) collect() error {
	for {
		tok, err := a.reader.Next()
		if xmlstream.IsEOF(err) {
			if completeErr := a.reader.Complete(); completeErr != nil {
				return a.readerError(completeErr)
			}
			return nil
		}
		if err != nil {
			return a.readerError(err)
		}
		if err := a.collectToken(tok); err != nil {
			return err
		}
	}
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
		if err := a.appendNode(); err != nil {
			return err
		}
		if len(a.stack) != 0 {
			a.stack[len(a.stack)-1].hasNonElementLayout = true
		}
	default:
		return errors.New("unknown XML token")
	}
	a.tape = append(a.tape, formatEvent{
		start:  tok.StartOffset,
		end:    tok.EndOffset,
		kind:   tok.Kind,
		cdata:  tok.IsCDATA(),
		layout: layout,
	})
	return nil
}

func (a *formatAnalysis) collectStart(tok *xmlstream.Token) error {
	preserve, err := a.xmlSpacePreserve(tok.Start.Attr)
	if err != nil {
		return err
	}
	handle, _, err := a.reader.Start()
	if err != nil {
		return a.readerError(err)
	}
	if err := a.appendNode(); err != nil {
		return err
	}
	startEvent := len(a.tape)
	if len(a.stack) != 0 {
		a.stack[len(a.stack)-1].hasElement = true
	}
	a.stack = append(a.stack, analysisFrame{
		handle:     handle,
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
	if err := a.appendNode(); err != nil {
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

func (a *formatAnalysis) appendNode() error {
	if a.nodes+1 > a.limits.nodes {
		return fmt.Errorf("MaxNodes=%d exceeded: XML node limit exceeded", a.limits.nodes)
	}
	a.nodes++
	return nil
}

// xmlSpacePreserve reports whether the start tag itself says
// xml:space="preserve". Descendants inherit the layout through renderStart,
// which alone decides what a parent passes down.
func (a *formatAnalysis) xmlSpacePreserve(attrs []xmlstream.Attr) (bool, error) {
	for i := range attrs {
		attr := &attrs[i]
		if !xmlstream.IsLexicalXMLSpaceName(attr.Name) {
			continue
		}
		value, err := a.reader.AttrValue(attr)
		if err != nil {
			return false, a.readerError(err)
		}
		return value == vocab.XMLValuePreserve, nil
	}
	return false, nil
}

func (a *formatAnalysis) readerError(err error) error {
	return readerError(err, a.limits)
}

// readerError is the one mapping of xmlstream reader failures, on both the
// Reset and token paths.
func readerError(err error, within limits) error {
	if xmlstream.IsMisuse(err) {
		return fmt.Errorf("xml reader lifecycle misuse: %w", err)
	}
	if limit, ok := xmlstream.LimitOf(err); ok {
		return formatReaderLimitErr(limit, err, within)
	}
	return err
}

// formatReaderLimitErr names each reader limit by the xmlstream.Limits field
// the formatter sets it through, with the bound it set. The formatter sets no
// attribute limit, so LimitAttrs is an invariant violation.
func formatReaderLimitErr(limit xmlstream.Limit, err error, within limits) error {
	var option string
	var configured int64
	switch limit {
	case xmlstream.LimitInputBytes:
		option, configured = "MaxInputBytes", within.inputBytes
	case xmlstream.LimitTokenBytes:
		option, configured = "MaxTokenBytes", within.tokenBytes
	case xmlstream.LimitDepth:
		option, configured = "MaxDepth", int64(within.depth)
	case xmlstream.LimitAttrs:
		return fmt.Errorf("format reader has no attribute limit: %w", err)
	}
	return fmt.Errorf("%s=%d exceeded: %w", option, configured, err)
}

func (f analysisFrame) inline() bool {
	if f.preserve || f.hasInlineContent {
		return true
	}
	return !f.hasElement && f.hasNonElementLayout
}

func tokenIsInlineContent(tok *xmlstream.Token) bool {
	return tok.IsCDATA() || !lex.IsXMLWhitespaceBytes(tok.Data) || !hasXMLLineBreak(tok.Data)
}

func hasXMLLineBreak(data []byte) bool {
	for _, b := range data {
		if b == '\n' || b == '\r' {
			return true
		}
	}
	return false
}
