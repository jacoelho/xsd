package xmlstream

import (
	"bytes"
	"errors"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
)

func (p *parser) readMarkup(dst *Token, line, col int) (bool, error) {
	b, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF after <!", err)
	}
	switch b {
	case '-':
		return p.readCommentMarkup(dst, line, col)
	case '[':
		return p.readCDATAMarkup(dst, line, col)
	default:
		return p.readMarkupDeclaration(b, line, col)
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

func (p *parser) readMarkupDeclaration(first byte, line, col int) (bool, error) {
	p.declaration = p.declaration[:0]
	if err := p.appendTokenByte(&p.declaration, first); err != nil {
		return false, err
	}
	if err := p.readMarkupDeclarationPrefix(); err != nil {
		return false, err
	}
	if !isDOCTYPEDeclaration(p.declaration) {
		return false, errInvalidMarkupDeclaration
	}
	return false, positionedParserError(errUnsupportedDTD, line, col)
}

func (p *parser) readMarkupDeclarationPrefix() error {
	for len(p.declaration) <= len(doctypeKeyword) {
		next, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF in markup declaration", err)
		}
		if err := p.appendTokenByte(&p.declaration, next); err != nil {
			return err
		}
	}
	return nil
}

// expectCDATAKeyword reads the "CDATA[" that follows "<![" in a CDATA section.
func (p *parser) expectCDATAKeyword() error {
	const s = "CDATA["
	for i := range len(s) {
		b, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF", err)
		}
		if b != s[i] {
			return errInvalidMarkupDeclaration
		}
	}
	return nil
}

var doctypeKeyword = []byte("DOCTYPE")

var (
	errInvalidComment           = errors.New("invalid XML comment")
	errInvalidMarkupDeclaration = errors.New("invalid markup declaration")
)

// isDOCTYPEDeclaration reports whether b is a DOCTYPE declaration body.
func isDOCTYPEDeclaration(b []byte) bool {
	if len(b) <= len(doctypeKeyword) {
		return false
	}
	return bytes.HasPrefix(b, doctypeKeyword) && lex.IsXMLWhitespaceByte(b[len(doctypeKeyword)])
}
