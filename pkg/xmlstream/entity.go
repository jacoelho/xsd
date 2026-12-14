package xmlstream

import (
	"bytes"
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
func decodeReferenceBytes(body []byte) (rune, error) {
	var scan referenceScan
	for _, b := range body {
		if err := scan.admit(b); err != nil {
			return 0, err
		}
	}
	return scan.end(body)
}

// readEntity reads a reference after its '&' and appends the decoded
// character to dst, or only checks and charges it when dst is nil, as for a
// skipped attribute value.
func (p *parser) readEntity(dst *[]byte) error {
	r, size, ok := p.readWindowReference()
	if !ok {
		var err error
		if r, err = p.readReferenceBody(); err != nil {
			return err
		}
		size = len(p.entityBuf)
	}
	var buf [utf8.UTFMax]byte
	n := utf8.EncodeRune(buf[:], r)
	// The decoded bytes are charged at the peak they reach beside the
	// reference name, which the token held until it was decoded.
	if err := p.checkRetainedPeak(size + n); err != nil {
		return err
	}
	return p.appendTokenBytes(dst, buf[:n])
}

// readWindowReference decodes a reference that the read window holds up to its
// ';' and returns the length of its body. ok is false, with nothing consumed,
// when the window does not hold it, it is malformed or unsupported, or its body
// exceeds the token limit; readReferenceBody then decides and positions the
// failure.
func (p *parser) readWindowReference() (r rune, size int, ok bool) {
	window := p.br.buf[p.br.off:p.br.end]
	size = bytes.IndexByte(window[:min(len(window), maxWindowReference)], ';')
	if size < 0 || p.checkRetainedPeak(size) != nil {
		return 0, 0, false
	}
	body := window[:size]
	if value, predefined := predefinedEntityBytes(body); predefined {
		r = rune(value)
	} else {
		var err error
		if r, err = decodeReferenceBytes(body); err != nil {
			return 0, 0, false
		}
	}
	p.br.consumeBuffered(size + 1)
	return r, size, true
}

// maxWindowReference covers "#x10FFFF;", the longest reference without leading
// zeros.
const maxWindowReference = 9

// readReferenceBody reads the body of a reference and its ';' into entityBuf
// and decodes it, failing at the first byte its reference state does not
// admit.
func (p *parser) readReferenceBody() (rune, error) {
	p.entityBuf = p.entityBuf[:0]
	var scan referenceScan
	for {
		b, err := p.br.readByte()
		if err != nil {
			return 0, streamSyntaxError("unexpected EOF in entity reference", err)
		}
		if b == ';' {
			return scan.end(p.entityBuf)
		}
		if err := scan.admit(b); err != nil {
			return 0, err
		}
		if err := p.checkRetainedPeak(len(p.entityBuf) + 1); err != nil {
			return 0, err
		}
		p.entityBuf = append(p.entityBuf, b)
	}
}

type referenceState uint8

const (
	referenceStart referenceState = iota
	referenceHash
	referenceDecimal
	referenceHexStart
	referenceHex
	referenceName
)

// referenceScan judges a reference body byte by byte (XML 1.0 [66], [68]):
// after '&', '#' or a name start; after "&#", 'x' or a decimal digit; then
// digits of the reference's base, or name characters, until ';'. A body that
// is already complete fails as unterminated; one that is not fails as an
// invalid reference. Non-ASCII name bytes and the predefined or unsupported
// verdict of a name are judged at ';'.
type referenceScan struct {
	value rune
	state referenceState
}

func (s *referenceScan) admit(b byte) error {
	switch s.state {
	case referenceStart:
		switch {
		case b == '#':
			s.state = referenceHash
		case b >= utf8.RuneSelf || nameByteClasses[b]&nameByteStart != 0:
			s.state = referenceName
		default:
			return errInvalidCharacterEntity
		}
		return nil
	case referenceHash:
		if b == 'x' {
			s.state = referenceHexStart
			return nil
		}
		return s.digit(b, 10, errInvalidCharacterEntity)
	case referenceDecimal:
		return s.digit(b, 10, errUnterminatedReference)
	case referenceHexStart:
		return s.digit(b, 16, errInvalidCharacterEntity)
	case referenceHex:
		return s.digit(b, 16, errUnterminatedReference)
	case referenceName:
	}
	switch {
	case b == ':':
		return errInvalidCharacterEntity
	case !continuesName(b):
		return errUnterminatedReference
	}
	return nil
}

// digit adds b to the character reference value, failing with notDigit when b
// is not a digit of base and as invalid once the value passes the last
// character.
func (s *referenceScan) digit(b, base byte, notDigit error) error {
	d, ok := charRefDigit(b, base)
	if !ok {
		return notDigit
	}
	s.value = s.value*rune(base) + rune(d)
	if s.value > utf8.MaxRune {
		return errInvalidCharacterEntity
	}
	if base == 10 {
		s.state = referenceDecimal
	} else {
		s.state = referenceHex
	}
	return nil
}

// end decodes the reference at its ';', given the body bytes admit accepted.
func (s *referenceScan) end(body []byte) (rune, error) {
	switch s.state {
	case referenceDecimal, referenceHex:
		if !utf8.ValidRune(s.value) || !lex.IsXMLChar(s.value) {
			return 0, errInvalidCharacterEntity
		}
		return s.value, nil
	case referenceName:
		if value, ok := predefinedEntityBytes(body); ok {
			return rune(value), nil
		}
		return 0, namedEntityError(body)
	case referenceStart, referenceHash, referenceHexStart:
	}
	return 0, errInvalidCharacterEntity
}

// namedEntityError classifies a non-character entity reference. Entity names
// follow Namespaces in XML §7 and contain no colon. A well-formed general
// entity name is reported as unsupported; anything else is malformed.
func namedEntityError(entity []byte) error {
	if lex.IsNCName(entity) {
		return errUnsupportedEntityReference
	}
	return errInvalidCharacterEntity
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
