package value

const (
	booleanCanonicalFalse = "false"
	booleanCanonicalTrue  = "true"
)

// ParseBooleanValue parses raw as an XML Schema boolean value.
func ParseBooleanValue[T byteText](raw T) (bool, error) {
	value, ok := parseBooleanLexical(raw)
	if !ok {
		return false, errInvalidBoolean
	}
	return value, nil
}

// validateBooleanLexical validates raw as an XML Schema boolean lexical value.
func validateBooleanLexical[T byteText](raw T) error {
	if _, ok := parseBooleanLexical(raw); ok {
		return nil
	}
	return errInvalidBoolean
}

func parseBooleanLexical[T byteText](v T) (value, valid bool) {
	switch len(v) {
	case 1:
		switch v[0] {
		case '1':
			return true, true
		case '0':
			return false, true
		}
	case len(booleanCanonicalTrue):
		if string(v) == booleanCanonicalTrue {
			return true, true
		}
	case len(booleanCanonicalFalse):
		if string(v) == booleanCanonicalFalse {
			return false, true
		}
	}
	return false, false
}
