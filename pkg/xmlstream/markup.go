package xmlstream

import (
	"errors"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
)

// readMarkup reads the markup after '<!' as the document region admits it
// (XML 1.0 [1], [22], [43]): a CDATA section only in content and a document
// type declaration only in the prolog. Any other byte after '<!' is invalid
// markup located at that byte.
func (p *parser) readMarkup(dst *Token, region documentRegion, line, col int64) (bool, error) {
	b, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF after <!", err)
	}
	switch {
	case b == '-':
		return p.readCommentMarkup(dst, line, col)
	case b == '[' && region == regionElement:
		return p.readCDATAMarkup(dst, line, col)
	case b == '[':
		return false, errCDATAOutsideRoot
	case b == doctypeKeyword[0] && region == regionProlog:
		return false, p.rejectDOCTYPE(line, col)
	default:
		return false, errInvalidMarkupDeclaration
	}
}

func (p *parser) readCommentMarkup(dst *Token, line, col int64) (bool, error) {
	next, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF in comment", err)
	}
	if next != '-' {
		return false, errInvalidComment
	}
	if err := p.scanMarkupContent('-', '-', "unexpected EOF in comment"); err != nil {
		return false, err
	}
	if err := p.finishCommentAfterDoubleDash(); err != nil {
		return false, err
	}
	if !p.emitCommentPI {
		return true, nil
	}
	dst.begin(KindComment, line, col)
	return false, nil
}

// scanMarkupContent reads through the first "--" of a comment or "?>" of a
// processing instruction. A delimiter can straddle two input windows.
//
//nolint:gocognit // The line-break read stays inline because indented comments reach it on every line.
func (p *parser) scanMarkupContent(first, second byte, eof string) error {
	matched := 0
	for {
		chunk, err := p.br.buffered()
		if err != nil {
			return streamSyntaxError(eof, err)
		}
		var n int
		n, matched = scanMarkupChunk(chunk, first, second, matched == 1)
		p.br.consumeBuffered(n)
		if matched == 2 {
			return nil
		}
		if n == len(chunk) {
			continue
		}
		b, err := p.br.readByte()
		if err != nil {
			return err
		}
		if lex.IsXMLWhitespaceByte(b) {
			continue
		}
		if err := p.consumeXMLRune(b); err != nil {
			return err
		}
	}
}

// scanMarkupChunk scans the printable ASCII and multibyte characters that start
// chunk, through the delimiter first second when they hold it, and returns how
// many bytes it scanned and how many delimiter bytes end them. pending tells
// that first directly precedes chunk.
//
//nolint:gocognit,revive // One pass keeps delimiter state local; pending is scan state carried between windows, not a mode.
func scanMarkupChunk(chunk []byte, first, second byte, pending bool) (n, matched int) {
	for n < len(chunk) {
		if !pending {
			n += printableRun(chunk[n:], first, first, first)
		}
		stop := len(chunk)
		for i, b := range chunk[n:] {
			if b-0x20 >= utf8.RuneSelf-0x20 {
				stop = n + i
				break
			}
			if pending && b == second {
				return n + i + 1, 2
			}
			pending = b == first
		}
		if n = stop; n == len(chunk) {
			break
		}
		pending = false
		run := multibyteRun(chunk[n:])
		if run == 0 {
			return n, 0
		}
		n += run
	}
	if pending {
		return n, 1
	}
	return n, 0
}

func (p *parser) finishCommentAfterDoubleDash() error {
	next, err := p.br.readByte()
	if err != nil {
		return streamSyntaxError("unexpected EOF in comment", err)
	}
	if next != '>' {
		return errInvalidComment
	}
	return nil
}

// rejectDOCTYPE reads the rest of the DOCTYPE keyword and the whitespace
// after it, whose first byte the caller has consumed, and rejects the
// declaration at its '<'. The reader holds none of the keyword, so the token
// limit cannot outrank the unsupported DTD.
func (p *parser) rejectDOCTYPE(line, col int64) error {
	if err := p.expectMarkupKeyword(doctypeKeyword[1:]); err != nil {
		return err
	}
	b, err := p.br.readByte()
	if err != nil {
		return streamSyntaxError("unexpected EOF in markup declaration", err)
	}
	if !lex.IsXMLWhitespaceByte(b) {
		return errInvalidMarkupDeclaration
	}
	return positionedParserError(errUnsupportedDTD, line, col)
}

// expectMarkupKeyword reads keyword, failing at the first byte that differs.
func (p *parser) expectMarkupKeyword(keyword string) error {
	for i := range len(keyword) {
		b, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF in markup declaration", err)
		}
		if b != keyword[i] {
			return errInvalidMarkupDeclaration
		}
	}
	return nil
}

const (
	doctypeKeyword = "DOCTYPE"
	cdataKeyword   = "CDATA["
)

var (
	errInvalidComment           = errors.New("invalid XML comment")
	errInvalidMarkupDeclaration = errors.New("invalid markup declaration")
)
