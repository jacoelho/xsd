package validate

import (
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

func compileSources(sources []source.Source) (*schema.Schema, error) {
	return schema.Compile(schema.Options{}, sources)
}

func newSessionForTest(rt *schema.Schema, opts Options) (*Session, error) {
	return NewSessionPool(rt).NewSession(opts)
}

func initializeSessionForTest(s *session, rt *schema.Schema, opts Options) error {
	limits, err := normalizeOptions(opts)
	if err != nil {
		return err
	}
	initializeSession(s, rt, limits)
	// Tests drive start/end handlers directly, bypassing the validate entry
	// that normally resets the document account.
	s.patternTotal.Reset(limits.MaxInstanceTotalPatternWork)
	return nil
}

// testIdentityLimits admits everything the identity unit tests build.
var testIdentityLimits = identityLimits{entries: defaultMaxIdentityEntries, tupleBytes: defaultMaxIdentityTupleBytes, scopes: defaultMaxIdentityScopes}

func newIdentityEvaluationForTest(rt *schema.Schema) identityEvaluation {
	evaluation := newIdentityEvaluation(rt)
	evaluation.limits = testIdentityLimits
	return evaluation
}
