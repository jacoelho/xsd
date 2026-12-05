package xmlstream

import (
	"errors"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
)

// DecodeEntityReferenceString validates and decodes one XML entity body.
func DecodeEntityReferenceString(entity string) (rune, error) {
	// The rules below only read body, so the compiler converts without
	// copying and the string is decoded by the reader's own byte rules.
	body := []byte(entity)
	if value, ok := predefinedEntityBytes(body); ok {
		return rune(value), nil
	}
	return characterReference(body)
}

// characterReference decodes the body of a reference that names no
// predefined entity: a character reference, or an error that classifies the
// body as an undeclared entity or a malformed reference.
func characterReference(entity []byte) (rune, error) {
	if len(entity) == 0 || entity[0] != '#' {
		return 0, namedEntityError(entity)
	}
	r, ok := parseCharRef(entity[1:])
	if !ok {
		return 0, errInvalidCharacterEntity
	}
	return r, nil
}

func (p *parser) appendEntityReference(dst *[]byte) error {
	if value, ok := predefinedEntityBytes(p.entityBuf); ok {
		return p.appendEntityByte(dst, value)
	}
	return p.appendOtherEntityReference(dst)
}

func (p *parser) readEntity(dst *[]byte) error {
	p.entityBuf = p.entityBuf[:0]
	for {
		b, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF in entity reference", err)
		}
		if b == ';' {
			break
		}
		if err := p.checkRetainedPeak(len(p.entityBuf) + 1); err != nil {
			return err
		}
		p.entityBuf = append(p.entityBuf, b)
	}
	if dst == nil {
		return p.validateEntityReference()
	}
	return p.appendEntityReference(dst)
}

// validateEntityReference checks a reference whose decoded bytes are not
// retained. The analysis pass still needs the same lexical and token-limit
// guarantees as the rendering pass, but does not need to construct a decoded
// byte slice or compare against temporary entity byte strings.
func (p *parser) validateEntityReference() error {
	decodedLen := predefinedEntityLength(p.entityBuf)
	if decodedLen == 0 {
		var err error
		decodedLen, err = validateCharacterEntity(p.entityBuf)
		if err != nil {
			return err
		}
	}
	return p.reserveEntityBytes(decodedLen)
}

func predefinedEntityLength(entity []byte) int {
	if _, ok := predefinedEntityBytes(entity); ok {
		return 1
	}
	return 0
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

var errInvalidCharacterEntity = errors.New("invalid character entity")

func validateCharacterEntity(entity []byte) (int, error) {
	r, err := characterReference(entity)
	if err != nil {
		return 0, err
	}
	return utf8.RuneLen(r), nil
}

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

func (p *parser) appendOtherEntityReference(dst *[]byte) error {
	r, err := characterReference(p.entityBuf)
	if err != nil {
		return err
	}
	var buf [utf8.UTFMax]byte
	n := utf8.EncodeRune(buf[:], r)
	return p.appendEntityBytes(dst, buf[:n])
}

func (p *parser) appendEntityBytes(dst *[]byte, data []byte) error {
	if p.maxTokenBytes <= 0 {
		if dst != nil {
			*dst = append(*dst, data...)
		}
		return nil
	}
	if err := p.checkRetainedPeak(len(p.entityBuf) + len(data)); err != nil {
		return err
	}
	if err := p.reserveRetainedBytes(len(data)); err != nil {
		return err
	}
	if dst != nil {
		*dst = append(*dst, data...)
	}
	return nil
}

func (p *parser) appendEntityByte(dst *[]byte, value byte) error {
	if p.maxTokenBytes <= 0 {
		if dst != nil {
			*dst = append(*dst, value)
		}
		return nil
	}
	if err := p.checkRetainedPeak(len(p.entityBuf) + 1); err != nil {
		return err
	}
	if err := p.reserveRetainedBytes(1); err != nil {
		return err
	}
	if dst != nil {
		*dst = append(*dst, value)
	}
	return nil
}

func (p *parser) reserveEntityBytes(n int) error {
	if err := p.checkRetainedPeak(len(p.entityBuf) + n); err != nil {
		return err
	}
	if p.maxTokenBytes > 0 {
		return p.reserveRetainedBytes(n)
	}
	return nil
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
