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
func (p *parser) readMarkup(dst *Token, region documentRegion, line, col int) (bool, error) {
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

func (p *parser) readCommentMarkup(dst *Token, line, col int) (bool, error) {
	next, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF in comment", err)
	}
	if next != '-' {
		return false, errInvalidComment
	}
	if err := p.scanComment(); err != nil {
		return false, err
	}
	if !p.emitCommentPI {
		return true, nil
	}
	dst.begin(KindComment, line, col)
	return false, nil
}

// scanComment reads a comment after its opening delimiter.
func (p *parser) scanComment() error {
	prevDash := false
	for {
		b, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF in comment", err)
		}
		switch {
		case b == '-' && prevDash:
			return p.finishCommentAfterDoubleDash()
		case b == '-':
			prevDash = true
		default:
			prevDash = false
			if err := p.scanMarkupRune(b); err != nil {
				return err
			}
		}
	}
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

// scanMarkupRune admits the rune of a comment or processing instruction that
// starts with first, reading a line break as one line feed. A byte from 0x20
// to 0x7F is decided here, so that the scan loops call nothing for it: each is
// an XML character and none is a line break.
func (p *parser) scanMarkupRune(first byte) error {
	if first-0x20 < utf8.RuneSelf-0x20 {
		return nil
	}
	return p.scanMarkupRuneSlow(first)
}

func (p *parser) scanMarkupRuneSlow(first byte) error {
	if first == '\r' {
		return p.consumeLineFeed()
	}
	return p.consumeXMLRune(first)
}

// rejectDOCTYPE reads the rest of the DOCTYPE keyword and the whitespace
// after it, whose first byte the caller has consumed, and rejects the
// declaration at its '<'. The reader holds none of the keyword, so the token
// limit cannot outrank the unsupported DTD.
func (p *parser) rejectDOCTYPE(line, col int) error {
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
