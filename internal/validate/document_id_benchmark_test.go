package validate

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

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
			recorder := NewIdentityRecorderForTest(b)
			recorder.PushPath("root")
			recorder.PushPath("refs")
			if path := recorder.PathString(); path != "/root/refs" {
				b.Fatalf("PathString() = %q, want /root/refs", path)
			}
			if recordErr := recorder.RecordIdentityValue(validated, 1, 1); recordErr != nil {
				b.Fatal(recordErr)
			}
			identity := &recorder.session.doc.identity
			if identity.entries != refs || len(identity.idrefs) != refs {
				b.Fatalf("recorded entries/refs = %d/%d, want %d/%d", identity.entries, len(identity.idrefs), refs, refs)
			}
			for i, ref := range identity.idrefs {
				if ref.value != "id"+strconv.Itoa(i) || recorder.session.doc.retainedPathString(ref.path) != "/root/refs" || ref.line != 1 || ref.col != 1 {
					b.Fatalf("reference %d = %q at %s:%d:%d", i, ref.value, recorder.session.doc.retainedPathString(ref.path), ref.line, ref.col)
				}
			}
			recorder.ResetIdentity()
			b.ReportAllocs()
			for b.Loop() {
				recorder.ResetIdentity()
				if err := recorder.RecordIdentityValue(validated, 1, 1); err != nil {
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
