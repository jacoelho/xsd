package value

import (
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/uriref"
)

// equalTextValues reports whether two xs:string or xs:anyURI values have the
// same characters.
func equalTextValues(a, b *lexicalValue) bool {
	return a.canonical == b.canonical
}

// appendTextEnumerationKey appends the characters equalTextValues compares.
func appendTextEnumerationKey(b []byte, v *lexicalValue) []byte {
	return appendKeyText(b, v.canonical)
}

func parseStringValue(normalized string, needs primitiveValueNeed) (lexicalValue, error) {
	value := lexicalValue{canonical: normalized}
	if needs.has(primitiveNeedLength) {
		length, err := checkedUint32(utf8.RuneCountInString(normalized), errStringLengthLimit)
		if err != nil {
			return lexicalValue{}, err
		}
		value.length = length
	}
	return value, nil
}

func parseAnyURIValue(normalized string, needs primitiveValueNeed) (lexicalValue, error) {
	characters, err := uriref.Check(normalized)
	if err != nil {
		return lexicalValue{}, err
	}
	value := lexicalValue{canonical: normalized}
	if !needs.has(primitiveNeedLength) {
		return value, nil
	}
	length, err := checkedUint32(characters, errAnyURILengthLimit)
	if err != nil {
		return lexicalValue{}, err
	}
	value.length = length
	return value, nil
}
