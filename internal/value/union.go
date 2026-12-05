package value

import "errors"

func (p *Program) evalUnion(id TypeID, t *typeDef, normalized string, options evalOptions, out *parsedValue) (string, error) {
	if t.facets.enumItemLimit > options.listItemLimit {
		// Union enumeration compares the selected member's typed value. Carry
		// only the largest list cardinality any effective literal can require;
		// nested unions inherit this demand through the copied options.
		options.listItemLimit = t.facets.enumItemLimit
	}
	var last error
	var unsupported error
	childOptions := options
	// Literal construction may skip the containing union's own facets, but
	// member selection always evaluates each member's complete value space.
	childOptions.enforceFacets = true
	for _, member := range t.union {
		memberNormalized, err := p.eval(member, normalized, childOptions, out)
		if err == nil {
			out.typeID = id
			return memberNormalized, nil
		}
		if unionTerminalError(err) {
			return "", err
		}
		last, unsupported = rememberUnionError(err, last, unsupported)
	}
	return "", unionFailure(last, unsupported)
}

func unionTerminalError(err error) bool {
	return errors.Is(err, ErrLimit) || errors.Is(err, ErrMetadata)
}

func rememberUnionError(err, last, unsupported error) (lastErr, unsupportedErr error) {
	if err == errUnsupportedEntity { //nolint:errorlint // Evaluation returns the diagnostic unwrapped (errUnsupportedEntity).
		unsupported = err
	}
	if last == nil {
		last = err
	}
	return last, unsupported
}

func unionFailure(last, unsupported error) error {
	if unsupported != nil {
		return unsupported
	}
	if last != nil {
		return last
	}
	return errNoUnionMember
}
