package lex

import (
	"strings"
)

// IsLanguage reports whether s matches the lexical space of xs:language.
func IsLanguage(s string) bool {
	kind := primaryLanguageSubtag
	for part := range strings.SplitSeq(s, "-") {
		if !kind.valid(part) {
			return false
		}
		kind = subsequentLanguageSubtag
	}
	return true
}

type languageSubtagKind uint8

const (
	primaryLanguageSubtag languageSubtagKind = iota
	subsequentLanguageSubtag
)

func (k languageSubtagKind) valid(part string) bool {
	if part == "" || len(part) > 8 {
		return false
	}
	for i := range len(part) {
		if !k.accepts(part[i]) {
			return false
		}
	}
	return true
}

func (k languageSubtagKind) accepts(c byte) bool {
	return isASCIILetter(c) || k == subsequentLanguageSubtag && isASCIIDigit(c)
}

func isASCIILetter(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}
