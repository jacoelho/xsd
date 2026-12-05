package xsderrors

// Flatten returns an owned top-level diagnostic list for presentation. It
// expands [Errors] aggregates and joined errors recursively and keeps each
// [*Error] intact with its causes. A wrapper around an aggregate is replaced by
// the aggregate's flattened children; any other error is kept as one entry.
// Flatten does not classify diagnostics; use [IsConclusiveValidation] for that.
func Flatten(err error) []error {
	flat, _ := appendFlattened(nil, err)
	return flat
}

// appendFlattened reports whether err contains an aggregate that replaced its
// wrapper in the presentation projection.
func appendFlattened(dst []error, err error) ([]error, bool) {
	if isNilDiagnostic(err) {
		return dst, false
	}
	switch direct := err.(type) { //nolint:errorlint // Projection policy depends on direct public shapes.
	case *Error:
		return append(dst, direct), false
	case *Errors:
		return appendFlattenedChildren(dst, direct.children), true
	case interface{ Unwrap() []error }:
		return appendFlattenedChildren(dst, direct.Unwrap()), true
	case interface{ Unwrap() error }:
		return appendFlattenedWrapper(dst, err, direct.Unwrap())
	default:
		return append(dst, err), false
	}
}

func appendFlattenedChildren(dst, children []error) []error {
	for _, child := range children {
		dst, _ = appendFlattened(dst, child)
	}
	return dst
}

func appendFlattenedWrapper(dst []error, wrapper, child error) ([]error, bool) {
	mark := len(dst)
	dst, expanded := appendFlattened(dst, child)
	if expanded {
		return dst, true
	}
	return append(dst[:mark], wrapper), false
}
