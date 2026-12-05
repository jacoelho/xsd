package validate

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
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

func BenchmarkCheckXMLWellFormedNested(b *testing.B) {
	for _, depth := range []int{10, 100, 1000} {
		b.Run(fmt.Sprintf("depth_%d", depth), func(b *testing.B) {
			xml := strings.Repeat("<a>", depth) + strings.Repeat("</a>", depth)
			opts := Options{MaxInstanceDepth: depth}
			b.ReportAllocs()
			b.SetBytes(int64(len(xml)))
			for b.Loop() {
				if err := CheckXMLWellFormed(strings.NewReader(xml), opts); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkCheckXMLWellFormedLarge checks a flat document larger than the
// 64 KiB input window, so one-shot checks pay for every buffer refill.
func BenchmarkCheckXMLWellFormedLarge(b *testing.B) {
	xml := "<r>" + strings.Repeat("<a>x</a>", 256<<10/len("<a>x</a>")) + "</r>"
	opts := Options{MaxInstanceBytes: int64(len(xml))}
	for _, chunk := range []int{len(xml), 1 << 10} {
		r := &chunkCountingReader{s: xml, chunk: chunk}
		if err := CheckXMLWellFormed(r, opts); err != nil {
			b.Fatalf("%d-byte reads: %v", chunk, err)
		}
		if r.off != len(xml) {
			b.Fatalf("%d-byte reads consumed %d bytes, want %d", chunk, r.off, len(xml))
		}
	}
	if err := CheckXMLWellFormed(strings.NewReader(xml[:len(xml)-1]), opts); err == nil {
		b.Fatal("truncated document is well-formed")
	}
	b.Run("256KiB", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(xml)))
		for b.Loop() {
			if err := CheckXMLWellFormed(strings.NewReader(xml), opts); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// chunkCountingReader serves at most chunk bytes per Read and records how
// many bytes it served.
type chunkCountingReader struct {
	s     string
	off   int
	chunk int
}

func (r *chunkCountingReader) Read(p []byte) (int, error) {
	if r.off == len(r.s) {
		return 0, io.EOF
	}
	n := copy(p[:min(len(p), r.chunk)], r.s[r.off:])
	r.off += n
	return n, nil
}

func BenchmarkNestedIdentityTablePropagation(b *testing.B) {
	const constraint schema.IdentityConstraintID = 1
	for _, depth := range []int{16, 64, 256} {
		b.Run(fmt.Sprintf("depth_%d", depth), func(b *testing.B) {
			keys := make([]string, depth)
			for i := range keys {
				keys[i] = strconv.Itoa(i)
			}
			b.ReportAllocs()
			for b.Loop() {
				scopes := make([]identityScope, depth)
				for i := range scopes {
					scopeDepth := i + 1
					scopes[i].depth = scopeDepth
					scopes[i].tables = map[schema.IdentityConstraintID]map[string]identityTableEntry{
						constraint: {keys[i]: {node: uint64(scopeDepth), originDepth: scopeDepth}},
					}
				}
				var evaluation identityEvaluation
				evaluation.scopes = scopes
				for len(evaluation.scopes) > 1 {
					last := len(evaluation.scopes) - 1
					if _, err := evaluation.closeScopes(evaluation.scopes[last].depth, identityTestPaths, func(err error) error { return err }); err != nil {
						b.Fatal(err)
					}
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
