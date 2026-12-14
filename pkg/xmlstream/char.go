package xmlstream

import (
	"encoding/binary"
	"errors"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
)

var (
	errInvalidUTF8    = errors.New("invalid UTF-8")
	errInvalidXMLChar = errors.New("invalid XML character")
)

func printableRun(data []byte, stop1, stop2, stop3 byte) int {
	i := 0
	for len(data)-i >= 8 {
		x := binary.LittleEndian.Uint64(data[i:])
		if x&asciiHighBits != 0 || hasControlByte(x) || hasByte(x, stop1) || hasByte(x, stop2) || hasByte(x, stop3) {
			break
		}
		i += 8
	}
	for ; i < len(data); i++ {
		b := data[i]
		if b-0x20 >= utf8.RuneSelf-0x20 || b == stop1 || b == stop2 || b == stop3 {
			return i
		}
	}
	return i
}

// multibyteRun ends before a character that data holds only in part, as it does
// before an invalid one.
func multibyteRun(data []byte) int {
	i := 0
	for i < len(data) && data[i] >= utf8.RuneSelf {
		r, size := utf8.DecodeRune(data[i:])
		if size == 1 || !lex.IsXMLChar(r) {
			break
		}
		i += size
	}
	return i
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
