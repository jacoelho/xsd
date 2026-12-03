package value

import (
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/uriref"
)

// textValue is the value-space projection for text primitive values.
type textValue struct {
	canonical string
	length    uint32
}

// equalTextValues reports whether two xs:string or xs:anyURI values have the
// same characters.
func equalTextValues(a, b *lexicalValue) bool {
	return a.canonical == b.canonical
}

// appendTextEnumerationKey appends the characters equalTextValues compares.
func appendTextEnumerationKey(b []byte, v *lexicalValue) []byte {
	return appendKeyText(b, v.canonical)
}

// parseTextValue parses normalized as an XML Schema string or anyURI primitive
// value.
func parseTextValue(kind primitiveKind, normalized string, needs primitiveValueNeed) (textValue, error) {
	switch kind {
	case primitiveString:
	case primitiveAnyURI:
		return parseAnyURITextValue(normalized, needs)
	case primitiveBoolean, primitiveDecimal, primitiveFloat, primitiveDouble, primitiveDuration,
		primitiveDateTime, primitiveTime, primitiveDate,
		primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth,
		primitiveHexBinary, primitiveBase64Binary, primitiveQName, primitiveNotation:
		return textValue{}, ErrMetadata
	default:
		err := ErrMetadata
		return textValue{}, err
	}
	value := textValue{canonical: normalized}
	if needs.has(primitiveNeedLength) {
		length, err := checkedUint32(utf8.RuneCountInString(normalized), errStringLengthLimit)
		if err != nil {
			return textValue{}, err
		}
		value.length = length
	}
	return value, nil
}

func parseAnyURITextValue(normalized string, needs primitiveValueNeed) (textValue, error) {
	characters, err := uriref.Check(normalized)
	if err != nil {
		return textValue{}, err
	}
	value := textValue{canonical: normalized}
	if !needs.has(primitiveNeedLength) {
		return value, nil
	}
	length, err := checkedUint32(characters, errAnyURILengthLimit)
	if err != nil {
		return textValue{}, err
	}
	value.length = length
	return value, nil
}
