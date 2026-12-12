package lex

import "unicode/utf8"

// IsXMLChar reports whether r is an XML character.
func IsXMLChar(r rune) bool {
	return r == '\t' ||
		r == '\n' ||
		r == '\r' ||
		(r >= 0x20 && r <= 0xD7FF) ||
		(r >= 0xE000 && r <= 0xFFFD) ||
		(r >= 0x10000 && r <= 0x10FFFF)
}

// RuneCount counts characters in already validated UTF-8. Counting the
// leading bytes avoids the string copy utf8.RuneCount makes for non-ASCII.
func RuneCount(text []byte) int {
	count := 0
	for _, b := range text {
		if utf8.RuneStart(b) {
			count++
		}
	}
	return count
}
