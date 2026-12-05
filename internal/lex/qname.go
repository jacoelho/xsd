package lex

// QName is a lexical XML QName split at its colon. Prefix is empty exactly
// when the name has no prefix.
type QName struct {
	Prefix string
	Local  string
}

// SplitQName splits s into its prefix and local part and reports whether s is
// an XML QName. The result is the zero QName when it is not.
func SplitQName(s string) (QName, bool) {
	prefix, local, ok := SplitQNameParts(s)
	if !ok {
		return QName{}, false
	}
	return QName{Prefix: prefix, Local: local}, true
}

// SplitQNameParts splits s into its prefix and local part and reports whether
// s is an XML QName. The prefix is the zero value of T exactly when s has no
// colon.
func SplitQNameParts[T ~string | ~[]byte](s T) (prefix, local T, ok bool) {
	for i := range len(s) {
		if s[i] == ':' {
			prefix, local = s[:i], s[i+1:]
			return prefix, local, isNameBytes([]byte(prefix), ncName) && isNameBytes([]byte(local), ncName)
		}
	}
	return prefix, s, isNameBytes([]byte(s), ncName)
}
