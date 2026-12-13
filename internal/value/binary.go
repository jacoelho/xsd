package value

import (
	"encoding/binary"
	"strings"

	"github.com/jacoelho/xsd/internal/lex"
)

// equalHexBinaryValues reports whether two xs:hexBinary values hold the same
// octets; their digits may differ in letter case.
func equalHexBinaryValues(a, b *lexicalValue) bool {
	return strings.EqualFold(a.canonical, b.canonical)
}

// appendHexBinaryEnumerationKey appends v's digits in upper case, one
// spelling for the values equalHexBinaryValues equates.
func appendHexBinaryEnumerationKey(b []byte, v *lexicalValue) []byte {
	text := v.canonical
	b = binary.AppendUvarint(b, uint64(len(text)))
	for i := range len(text) {
		c := text[i]
		if 'a' <= c && c <= 'f' {
			c -= 'a' - 'A'
		}
		b = append(b, c)
	}
	return b
}

// equalBase64BinaryValues reports whether two xs:base64Binary values hold the
// same octets: admitted compact text has one spelling per octet sequence. It
// never compacts an operand in place.
func equalBase64BinaryValues(a, b *lexicalValue) bool {
	return removeXMLWhitespace(a.canonical) == removeXMLWhitespace(b.canonical)
}

// appendBase64BinaryEnumerationKey appends v's text, which must be compact:
// literals are, a list item's text holds no whitespace, and
// prepareBase64EnumerationValue compacts any other value before membership.
// Admitted compact text has one spelling per octet sequence.
func appendBase64BinaryEnumerationKey(b []byte, v *lexicalValue) []byte {
	return appendKeyText(b, v.canonical)
}

// parseBinaryValue parses normalized as an XML Schema binary primitive value.
func parseBinaryValue(kind primitiveKind, normalized string, needs primitiveValueNeed) (lexicalValue, error) {
	switch kind {
	case primitiveHexBinary:
		return parseHexBinaryValue(normalized, needs)
	case primitiveBase64Binary:
		return parseBase64BinaryValue(normalized, needs)
	case primitiveString, primitiveBoolean, primitiveDecimal, primitiveFloat, primitiveDouble,
		primitiveDuration, primitiveDateTime, primitiveTime, primitiveDate,
		primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth,
		primitiveAnyURI, primitiveQName, primitiveNotation:
		return lexicalValue{}, ErrMetadata
	}
	return lexicalValue{}, ErrMetadata
}

func hexBinaryLength[T byteText](raw T) (uint32, error) {
	if len(raw)%2 != 0 {
		return 0, errInvalidHexBinary
	}
	for i := range len(raw) {
		if !isHexDigit(raw[i]) {
			return 0, errInvalidHexBinary
		}
	}
	return checkedUint32(len(raw)/2, errHexBinaryLengthLimit)
}

func parseHexBinaryValue(normalized string, needs primitiveValueNeed) (lexicalValue, error) {
	length, err := hexBinaryLength(normalized)
	if err != nil {
		return lexicalValue{}, err
	}
	canonical := normalized
	if needs.has(primitiveNeedCanonical) {
		canonical = strings.ToUpper(normalized)
	}
	return lexicalValue{canonical: canonical, length: length}, nil
}

func parseBase64BinaryValue(normalized string, needs primitiveValueNeed) (lexicalValue, error) {
	length, err := base64BinaryLength(normalized)
	if err != nil {
		return lexicalValue{}, err
	}
	if needs.has(primitiveNeedCanonical) {
		return lexicalValue{
			canonical:      removeXMLWhitespace(normalized),
			length:         length,
			canonicalReady: true,
		}, nil
	}
	return lexicalValue{canonical: normalized, length: length}, nil
}

//nolint:gocognit // One scan owns alphabet admission, padding order, and final pad bits.
func base64BinaryLength[T byteText](raw T) (uint32, error) {
	var cleanLen, pads int
	var lastValue byte
	for i := range len(raw) {
		b := raw[i]
		if lex.IsXMLWhitespaceByte(b) {
			continue
		}
		if b == '=' {
			pads++
			cleanLen++
			continue
		}
		if pads > 0 {
			return 0, errInvalidBase64Binary
		}
		v, ok := base64Value(b)
		if !ok {
			return 0, errInvalidBase64Binary
		}
		cleanLen++
		lastValue = v
	}
	if cleanLen%4 != 0 || pads > 2 {
		return 0, errInvalidBase64Binary
	}
	if pads == 1 && lastValue&0x03 != 0 || pads == 2 && lastValue&0x0f != 0 {
		return 0, errInvalidBase64Binary
	}
	return checkedUint32(cleanLen/4*3-pads, errBase64BinaryLengthLimit)
}

func isHexDigit(b byte) bool {
	return '0' <= b && b <= '9' || 'a' <= b && b <= 'f' || 'A' <= b && b <= 'F'
}

func base64Value(b byte) (byte, bool) {
	switch {
	case 'A' <= b && b <= 'Z':
		return b - 'A', true
	case 'a' <= b && b <= 'z':
		return b - 'a' + 26, true
	case '0' <= b && b <= '9':
		return b - '0' + 52, true
	case b == '+':
		return 62, true
	case b == '/':
		return 63, true
	default:
		return 0, false
	}
}

func removeXMLWhitespace(s string) string {
	i := -1
	for pos := range len(s) {
		if lex.IsXMLWhitespaceByte(s[pos]) {
			i = pos
			break
		}
	}
	if i < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	b.WriteString(s[:i])
	for ; i < len(s); i++ {
		if !lex.IsXMLWhitespaceByte(s[i]) {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
