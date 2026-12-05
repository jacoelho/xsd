package xmlstream

import (
	"errors"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
)

// validateXMLChars reports the first byte sequence of data that is not
// UTF-8 or not an XML character.
func validateXMLChars(data []byte) error {
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size == 1 {
			return errInvalidUTF8
		}
		if !lex.IsXMLChar(r) {
			return errInvalidXMLChar
		}
		data = data[size:]
	}
	return nil
}

var (
	errInvalidUTF8    = errors.New("invalid UTF-8")
	errInvalidXMLChar = errors.New("invalid XML character")
)

func (p *parser) consumeLineFeed() error {
	b, err := p.br.peekByte()
	if err != nil {
		if IsEOF(err) {
			return nil
		}
		return err
	}
	if b == '\n' {
		_, err = p.br.readByte()
		return err
	}
	return nil
}

func (p *parser) appendNormalizedLineFeed(dst *[]byte) error {
	if err := p.consumeLineFeed(); err != nil {
		return err
	}
	return p.appendTokenByte(dst, '\n')
}

func (p *parser) appendXMLRune(dst *[]byte, first byte) error {
	var buf [utf8.UTFMax]byte
	n, err := p.readXMLRune(first, &buf)
	if err != nil {
		return err
	}
	if n == 1 {
		return p.appendTokenByte(dst, first)
	}
	return p.appendTokenBytes(dst, buf[:n])
}

func (p *parser) readXMLRune(first byte, buf *[utf8.UTFMax]byte) (int, error) {
	buf[0] = first
	if first < utf8.RuneSelf {
		if !lex.IsXMLChar(rune(first)) {
			return 0, errInvalidXMLChar
		}
		return 1, nil
	}
	return p.readMultibyteXMLRune(buf)
}

func (p *parser) readMultibyteXMLRune(buf *[utf8.UTFMax]byte) (int, error) {
	n := 1
	for !utf8.FullRune(buf[:n]) {
		if n == len(buf) {
			return 0, errInvalidUTF8
		}
		b, err := p.br.readByte()
		if err != nil {
			return 0, streamSyntaxError("unexpected EOF in UTF-8 sequence", err)
		}
		buf[n] = b
		n++
	}
	r, size := utf8.DecodeRune(buf[:n])
	if r == utf8.RuneError && size == 1 {
		return 0, errInvalidUTF8
	}
	if !lex.IsXMLChar(r) {
		return 0, errInvalidXMLChar
	}
	return size, nil
}

func (p *parser) consumeXMLRune(first byte) error {
	var buf [utf8.UTFMax]byte
	_, err := p.readXMLRune(first, &buf)
	return err
}
