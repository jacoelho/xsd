package lex

import (
	"bytes"
	"strings"
)

// QName is a lexical XML QName split at its colon. Prefix is empty exactly
// when the name has no prefix.
type QName struct {
	Prefix string
	Local  string
}

// SplitQName splits s into its prefix and local part and reports whether s is
// an XML QName. The result is the zero QName when it is not.
func SplitQName(s string) (QName, bool) {
	prefix, local, ok := splitQNameAt(s, strings.IndexByte(s, ':'))
	if !ok {
		return QName{}, false
	}
	return QName{Prefix: prefix, Local: local}, true
}

// SplitQNameParts splits s into its prefix and local part and reports whether
// s is an XML QName. The prefix is nil exactly when s has no colon.
func SplitQNameParts(s []byte) (prefix, local []byte, ok bool) {
	return splitQNameAt(s, bytes.IndexByte(s, ':'))
}

// splitQNameAt splits s at its first colon, which callers find with the
// IndexByte of their representation so the search runs vectorized.
func splitQNameAt[T ~string | ~[]byte](s T, colon int) (prefix, local T, ok bool) {
	if colon < 0 {
		return prefix, s, isNameBytes([]byte(s), ncName)
	}
	prefix, local = s[:colon], s[colon+1:]
	return prefix, local, isNameBytes([]byte(prefix), ncName) && isNameBytes([]byte(local), ncName)
}
