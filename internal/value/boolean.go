package value

const (
	booleanCanonicalFalse = "false"
	booleanCanonicalTrue  = "true"
)

// ParseBooleanValue parses raw as an XML Schema boolean value.
func ParseBooleanValue[T byteText](raw T) (bool, error) {
	switch len(raw) {
	case 1:
		switch raw[0] {
		case '1':
			return true, nil
		case '0':
			return false, nil
		}
	case len(booleanCanonicalTrue):
		if string(raw) == booleanCanonicalTrue {
			return true, nil
		}
	case len(booleanCanonicalFalse):
		if string(raw) == booleanCanonicalFalse {
			return false, nil
		}
	}
	return false, errInvalidBoolean
}
