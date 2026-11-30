package validate

import (
	"encoding/xml"
	"testing"

	xsdSchema "github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/value"
)

func compileSources(sources []source.Source) (*xsdSchema.Schema, error) {
	return xsdSchema.CompileMappedSources(xsdSchema.Options{}, sources, func(src source.Source) source.Source { return src })
}

func newSessionForTest(rt *xsdSchema.Schema, opts Options) (*Session, error) {
	return NewSessionPool(rt).NewSession(opts)
}

func initializeSessionForTest(s *session, rt *xsdSchema.Schema, opts Options) error {
	limits, err := NormalizeOptions(opts)
	if err != nil {
		return err
	}
	initializeSession(s, rt, limits)
	// Tests drive start/end handlers directly, bypassing the validate entry
	// that normally resets the document account.
	s.patternTotal.Reset(limits.InstanceTotalPatternWork)
	return nil
}

// MaxRetainedBufferCapForTest exposes the retained byte-buffer cap to tests.
func MaxRetainedBufferCapForTest() int {
	return maxRetainedBufferCap
}

// MaxRetainedMapLenForTest exposes the retained map cap to benchmarks.
func MaxRetainedMapLenForTest() int {
	return maxRetainedMapLen
}

// MaxRetainedSliceCapForTest exposes the retained slice cap to benchmarks.
func MaxRetainedSliceCapForTest() int {
	return maxRetainedSliceCap
}

// SessionTextCapForTest returns the retained text buffer capacity.
func SessionTextCapForTest(s *Session) int {
	if s == nil {
		return 0
	}
	return cap(s.session.doc.text)
}

// IdentityRecorderForTest exposes identity recording hot-path helpers to benchmarks.
type IdentityRecorderForTest struct {
	session session
}

// NewIdentityRecorderForTest creates a benchmark identity recorder.
func NewIdentityRecorderForTest(tb testing.TB) *IdentityRecorderForTest {
	tb.Helper()
	rt, err := compileSources([]source.Source{source.Bytes("recorder.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`))})
	if err != nil {
		tb.Fatal(err)
	}
	recorder := &IdentityRecorderForTest{}
	recorder.session.rt = rt
	recorder.session.doc.identity.limits = identityLimits{
		Entries:    defaultMaxIdentityEntries,
		TupleBytes: defaultMaxIdentityTupleBytes,
	}
	return recorder
}

// PushPath appends a path segment and its active identity frame.
func (r *IdentityRecorderForTest) PushPath(local string) {
	start := preparedXMLStart{name: xml.Name{Local: local}}
	r.session.doc.CommitStart(start, frame{})
	if err := r.session.doc.identity.startElement(identityElementStart{
		Context: r.session.startContext(1, 1),
		Name:    r.session.rt.ResolveName("", local),
		Element: xsdSchema.NoElement,
		Mode:    elementAssessed,
	}); err != nil {
		panic(err)
	}
}

// PathString returns the current validation path.
func (r *IdentityRecorderForTest) PathString() string {
	return r.session.doc.PathString()
}

// ResetIdentity resets retained identity state.
func (r *IdentityRecorderForTest) ResetIdentity() {
	// Keep the active document fixture in place while resetting only the
	// retained identity values measured by the benchmark.
	r.session.doc.identity.identityState = r.session.doc.identity.recycled(maxRetainedMapLen, maxRetainedSliceCap)
}

// RecordIdentityValue records one simple value identity payload.
func (r *IdentityRecorderForTest) RecordIdentityValue(v value.Value, line, col int) error {
	return r.session.doc.identity.recordIdentityFields(r.session.startContext(line, col), r.session.doc.Depth(), v.IDs(), v.IDRefs())
}

// testIdentityLimits admits everything the identity unit tests build.
var testIdentityLimits = identityLimits{Entries: defaultMaxIdentityEntries, TupleBytes: defaultMaxIdentityTupleBytes}

func newIdentityEvaluationForTest(rt *xsdSchema.Schema) identityEvaluation {
	evaluation := newIdentityEvaluation(rt)
	evaluation.limits = testIdentityLimits
	evaluation.maxScopes = defaultMaxIdentityScopes
	return evaluation
}
