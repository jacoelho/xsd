package value

import (
	"errors"
	"testing"
)

func TestFacetDiagnosticOfAFacetTheTypeLacksIsMetadata(t *testing.T) {
	t.Parallel()
	for _, cause := range []error{errEnumerationFacet, errPatternFacet, errLowerBoundFacet, errUpperBoundFacet} {
		parsed := parsedValue{}
		for _, borrowed := range []*parsedValue{&parsed, nil} {
			message, err := facetDiagnostic(&typeDef{variety: Atomic}, "v", borrowed, cause)
			if !errors.Is(err, ErrMetadata) || message != "" {
				t.Errorf("facetDiagnostic(%v, parsed=%t) = %q, %v; want ErrMetadata", cause, borrowed != nil, message, err)
			}
		}
	}
}
