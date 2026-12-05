package xmlstream

import (
	"fmt"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
)

func validXMLPrefix(data []byte) (int, error) {
	for i := 0; i < len(data); {
		size, err := validXMLRunePrefix(data[i:])
		if err != nil {
			return i, err
		}
		if size == 0 {
			return i, nil
		}
		i += size
	}
	return len(data), nil
}

func validXMLRunePrefix(data []byte) (int, error) {
	if data[0] < utf8.RuneSelf {
		if !lex.IsXMLChar(rune(data[0])) {
			return 0, fmt.Errorf("invalid XML character")
		}
		return 1, nil
	}
	if !utf8.FullRune(data) {
		return 0, nil
	}
	r, size := utf8.DecodeRune(data)
	if r == utf8.RuneError && size == 1 {
		return 0, fmt.Errorf("invalid UTF-8")
	}
	if !lex.IsXMLChar(r) {
		return 0, fmt.Errorf("invalid XML character")
	}
	return size, nil
}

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
			return 0, fmt.Errorf("invalid XML character")
		}
		return 1, nil
	}
	return p.readMultibyteXMLRune(buf)
}

func (p *parser) readMultibyteXMLRune(buf *[utf8.UTFMax]byte) (int, error) {
	n := 1
	for !utf8.FullRune(buf[:n]) {
		if n == len(buf) {
			return 0, fmt.Errorf("invalid UTF-8")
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
		return 0, fmt.Errorf("invalid UTF-8")
	}
	if !lex.IsXMLChar(r) {
		return 0, fmt.Errorf("invalid XML character")
	}
	return size, nil
}

func (p *parser) consumeXMLRune(first byte) error {
	var buf [utf8.UTFMax]byte
	_, err := p.readXMLRune(first, &buf)
	return err
}
