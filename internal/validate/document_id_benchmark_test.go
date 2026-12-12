package validate

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/value"
)

func BenchmarkRecordIdentityValueIDREFS(b *testing.B) {
	for _, refs := range []int{1, 10, 100, 1000} {
		b.Run(fmt.Sprintf("refs_%d", refs), func(b *testing.B) {
			program, err := sealAll(value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
			if err != nil {
				b.Fatal(err)
			}
			id, ok := builtinTypeID("IDREFS")
			if !ok {
				b.Fatal("builtinTypeID(IDREFS) failed")
			}
			validated, err := program.Validate(id, benchmarkIDREFS(refs), value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: defaultMaxInstanceValueWork, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
			if err != nil {
				b.Fatal(err)
			}
			recorder := newIdentityRecorderForTest(b)
			recorder.pushPath("root")
			recorder.pushPath("refs")
			if path := recorder.session.doc.pathString(); path != "/root/refs" {
				b.Fatalf("pathString() = %q, want /root/refs", path)
			}
			if recordErr := recorder.recordIdentityValue(validated, 1, 1); recordErr != nil {
				b.Fatal(recordErr)
			}
			identity := &recorder.session.doc.identity
			if identity.entries != refs || identity.idrefs.count() != refs {
				b.Fatalf("recorded entries/refs = %d/%d, want %d/%d", identity.entries, identity.idrefs.count(), refs, refs)
			}
			i := 0
			for ref := range identity.idrefs.all {
				if ref.value != "id"+strconv.Itoa(i) || recorder.session.doc.retainedPathString(ref.path) != "/root/refs" || ref.line != 1 || ref.col != 1 {
					b.Fatalf("reference %d = %q at %s:%d:%d", i, ref.value, recorder.session.doc.retainedPathString(ref.path), ref.line, ref.col)
				}
				i++
			}
			recorder.resetIdentity()
			b.ReportAllocs()
			for b.Loop() {
				recorder.resetIdentity()
				if err := recorder.recordIdentityValue(validated, 1, 1); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func benchmarkIDREFS(refs int) string {
	var b strings.Builder
	for i := range refs {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString("id")
		b.WriteString(strconv.Itoa(i))
	}
	return b.String()
}

// identityRecorderForTest records identity values in one session without a
// document reader, for benchmarks of the recording hot path.
type identityRecorderForTest struct {
	session session
}

func newIdentityRecorderForTest(tb testing.TB) *identityRecorderForTest {
	tb.Helper()
	rt, err := compileSources([]source.Source{source.Bytes("recorder.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`))})
	if err != nil {
		tb.Fatal(err)
	}
	recorder := &identityRecorderForTest{}
	recorder.session.rt = rt
	recorder.session.doc.identity.limits = identityLimits{
		entries:    defaultMaxIdentityEntries,
		tupleBytes: defaultMaxIdentityTupleBytes,
	}
	return recorder
}

// pushPath opens an element named local and its identity frame.
func (r *identityRecorderForTest) pushPath(local string) {
	start := preparedXMLStart{name: xml.Name{Local: local}}
	r.session.doc.commitStart(start)
	if err := r.session.doc.identity.startElement(identityElementStart{
		context: r.session.doc.context(1, 1),
		name:    r.session.rt.ResolveName("", local),
		element: schema.NoElement,
		mode:    elementAssessed,
	}); err != nil {
		panic(err)
	}
}

func (r *identityRecorderForTest) resetIdentity() {
	// Keep the active document fixture in place while resetting only the
	// retained identity values measured by the benchmark.
	r.session.doc.identity.identityState = r.session.doc.identity.recycled()
}

func (r *identityRecorderForTest) recordIdentityValue(v value.Value, line, col int) error {
	return r.session.doc.identity.recordIdentityFields(r.session.doc.context(line, col), r.session.doc.depth(), v.IDs(), v.IDRefs())
}
