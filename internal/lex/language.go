package lex

// IsLanguage reports whether s matches the lexical space of xs:language.
func IsLanguage[T ~string | ~[]byte](s T) bool {
	start := 0
	for i := range len(s) {
		c := s[i]
		switch {
		case c == '-' && start == i:
			return false
		case c == '-':
			start = i + 1
		case i-start >= 8:
			return false
		case isASCIILetter(c), start != 0 && isASCIIDigit(c):
		default:
			return false
		}
	}
	return start < len(s)
}

func isASCIILetter(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}
