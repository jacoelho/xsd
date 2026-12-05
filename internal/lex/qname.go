package lex

import (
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
	prefix, local, prefixed := strings.Cut(s, ":")
	if !prefixed {
		prefix, local = "", s
	} else if !IsNCName(prefix) {
		return QName{}, false
	}
	if !IsNCName(local) {
		return QName{}, false
	}
	return QName{Prefix: prefix, Local: local}, true
}
