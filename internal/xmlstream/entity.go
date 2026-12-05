package xmlstream

import (
	"errors"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
)

// DecodeReference decodes the body of a reference, the text between its '&'
// and ';': a predefined entity name or a character reference. A well-formed
// name of any other entity fails as [UnsupportedEntityReference].
func DecodeReference(body string) (rune, error) {
	// decodeReferenceBytes only reads its argument, so the compiler converts
	// without copying and the string is decoded by the reader's own rules.
	return decodeReferenceBytes([]byte(body))
}

// decodeReferenceBytes decodes a reference body, as DecodeReference does.
func decodeReferenceBytes(entity []byte) (rune, error) {
	if value, ok := predefinedEntityBytes(entity); ok {
		return rune(value), nil
	}
	if len(entity) == 0 || entity[0] != '#' {
		return 0, namedEntityError(entity)
	}
	r, ok := parseCharRef(entity[1:])
	if !ok {
		return 0, errInvalidCharacterEntity
	}
	return r, nil
}

// readEntity reads a reference after its '&' and appends the decoded
// character to dst, or only checks and charges it when dst is nil, as for a
// skipped attribute value. It fails at the first byte that can be in no
// reference body, so a reference without its ';' is located where it ends and
// reads none of the markup after it.
func (p *parser) readEntity(dst *[]byte) error {
	if err := p.readReferenceBody(); err != nil {
		return err
	}
	r, err := decodeReferenceBytes(p.entityBuf)
	if err != nil {
		return err
	}
	var buf [utf8.UTFMax]byte
	n := utf8.EncodeRune(buf[:], r)
	// The decoded bytes are charged at the peak they reach beside the
	// reference name, which the token held until it was decoded.
	if err := p.checkRetainedPeak(len(p.entityBuf) + n); err != nil {
		return err
	}
	return p.appendTokenBytes(dst, buf[:n])
}

// namedEntityError classifies a non-character entity reference. Entity names
// follow Namespaces in XML §7 and contain no colon. A well-formed general
// entity name is reported as unsupported; anything else is malformed.
func namedEntityError(entity []byte) error {
	if lex.IsNCNameBytes(entity) {
		return errUnsupportedEntityReference
	}
	return errInvalidCharacterEntity
}

// readReferenceBody reads the body of a reference and its ';' into entityBuf.
func (p *parser) readReferenceBody() error {
	p.entityBuf = p.entityBuf[:0]
	for {
		b, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF in entity reference", err)
		}
		switch {
		case b == ';':
			return nil
		case !continuesReference(b):
			return errUnterminatedReference
		}
		if err := p.checkRetainedPeak(len(p.entityBuf) + 1); err != nil {
			return err
		}
		p.entityBuf = append(p.entityBuf, b)
	}
}

// continuesReference reports whether b can be a byte of a reference body: a
// name byte or the '#' of a character reference.
func continuesReference(b byte) bool {
	return b == '#' || continuesName(b)
}

var (
	errInvalidCharacterEntity = errors.New("invalid character entity")
	errUnterminatedReference  = errors.New("reference is not terminated by ';'")
)

const (
	predefinedLT   uint32 = 'l'<<8 | 't'
	predefinedGT   uint32 = 'g'<<8 | 't'
	predefinedAMP  uint32 = 'a'<<16 | 'm'<<8 | 'p'
	predefinedAPOS uint32 = 'a'<<24 | 'p'<<16 | 'o'<<8 | 's'
	predefinedQUOT uint32 = 'q'<<24 | 'u'<<16 | 'o'<<8 | 't'
)

func predefinedEntityBytes(entity []byte) (byte, bool) {
	n := len(entity)
	if n < 2 || n > 4 {
		return 0, false
	}
	var key uint32
	for i := range n {
		key = key<<8 | uint32(entity[i])
	}
	switch key {
	case predefinedLT:
		return '<', true
	case predefinedGT:
		return '>', true
	case predefinedAMP:
		return '&', true
	case predefinedAPOS:
		return '\'', true
	case predefinedQUOT:
		return '"', true
	default:
		return 0, false
	}
}

func parseCharRef(s []byte) (rune, bool) {
	s, base, ok := charRefDigits(s)
	if !ok {
		return 0, false
	}
	var v uint64
	for _, b := range s {
		d, ok := charRefDigit(b, base)
		if !ok {
			return 0, false
		}
		v = v*uint64(base) + uint64(d)
		if v > utf8.MaxRune {
			return 0, false
		}
	}
	r := rune(v)
	if !utf8.ValidRune(r) || !lex.IsXMLChar(r) {
		return 0, false
	}
	return r, true
}

func charRefDigits(s []byte) ([]byte, byte, bool) {
	if len(s) == 0 {
		return nil, 0, false
	}
	if s[0] != 'x' {
		return s, 10, true
	}
	if len(s) == 1 {
		return nil, 0, false
	}
	return s[1:], 16, true
}

func charRefDigit(b, base byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		d := b - '0'
		return d, d < base
	case base == 16 && b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case base == 16 && b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}
