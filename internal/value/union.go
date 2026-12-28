package value

import "errors"

func (p *Program) evalUnion(id TypeID, t *typeDef, normalized string, options evalOptions, out *parsedValue) (string, error) {
	if t.facets.enumItemLimit > options.listItemLimit {
		// Union enumeration compares the selected member's typed value. Carry
		// only the largest list cardinality any effective literal can require;
		// nested unions inherit this demand through the copied options.
		options.listItemLimit = t.facets.enumItemLimit
	}
	var first error
	var unsupported error
	childOptions := options
	// Literal construction may skip the containing union's own facets, but
	// member selection always evaluates each member's complete value space.
	childOptions.enforceFacets = true
	for _, member := range t.union {
		memberNormalized, err := p.eval(member, p.recordedTypeDef(member), normalized, childOptions, out)
		if err == nil {
			out.typeID = id
			return memberNormalized, nil
		}
		if terminalEvaluationError(err) {
			return "", err
		}
		first, unsupported = rememberUnionError(err, first, unsupported)
	}
	return "", unionFailure(first, unsupported)
}

func terminalEvaluationError(err error) bool {
	switch err.(type) { //nolint:errorlint // Evaluation returns these three error kinds unwrapped.
	case lexicalError, facetError:
		return false
	case *NamespaceError:
		return true
	default:
		return errors.Is(err, ErrLimit) || errors.Is(err, ErrMetadata)
	}
}

func rememberUnionError(err, first, unsupported error) (firstErr, unsupportedErr error) {
	if err == errUnsupportedEntity { //nolint:errorlint // Evaluation returns the diagnostic unwrapped (errUnsupportedEntity).
		unsupported = err
	}
	if first == nil {
		first = err
	}
	return first, unsupported
}

func unionFailure(first, unsupported error) error {
	if unsupported != nil {
		return unsupported
	}
	if first != nil {
		return first
	}
	return ErrMetadata
}
