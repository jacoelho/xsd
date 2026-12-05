package valuebench

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func BenchmarkProgramListRetention(b *testing.B) {
	for _, size := range []int{64 << 10, 1 << 20, 4 << 20} {
		b.Run(fmt.Sprintf("%dKiB", size>>10), func(b *testing.B) {
			input := strings.Repeat("a ", size/2)
			b.Run("plain", func(b *testing.B) {
				program, id := benchmarkListProgram(b, facetText{})
				benchmarkListRetention(b, program, id, input, false)
			})
			b.Run("direct-singleton-enum", func(b *testing.B) {
				program, id := benchmarkListProgram(b, facetText{
					Enumeration: []literalText{{Lexical: "a"}},
				})
				benchmarkListRetention(b, program, id, input, true)
			})
			b.Run("nested-union-enum", func(b *testing.B) {
				program, id := benchmarkNestedListEnumerationProgram(b)
				benchmarkListRetention(b, program, id, input, true)
			})
		})
	}
}

func benchmarkListProgram(b *testing.B, facets facetText) (*value.Program, value.TypeID) {
	b.Helper()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	spec := typeText{
		Base:     value.NoType,
		ListItem: value.BuiltinString,
		Facets:   facets,
	}
	id, err := builder.Reserve()
	if err != nil {
		b.Fatalf("Reserve() error = %v", err)
	}
	err = completeText(builder, id, spec)
	if err != nil {
		b.Fatal(err)
	}
	program, err := sealAll(builder)
	if err != nil {
		b.Fatal(err)
	}
	return program, id
}

func benchmarkNestedListEnumerationProgram(b *testing.B) (*value.Program, value.TypeID) {
	b.Helper()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	listID, err := builder.Reserve()
	if err != nil {
		b.Fatalf("Reserve() error = %v", err)
	}
	err = completeText(builder, listID, typeText{
		Base:     value.NoType,
		ListItem: value.BuiltinString,
	})
	if err != nil {
		b.Fatal(err)
	}
	innerID, err := builder.Reserve()
	if err != nil {
		b.Fatalf("Reserve() error = %v", err)
	}
	err = completeText(builder, innerID, typeText{
		Base:     value.NoType,
		ListItem: value.NoType,
		Union:    []value.TypeID{listID, value.BuiltinString},
	})
	if err != nil {
		b.Fatal(err)
	}
	outerID, err := builder.Reserve()
	if err != nil {
		b.Fatalf("Reserve() error = %v", err)
	}
	err = completeText(builder, outerID, typeText{
		Base:     value.NoType,
		ListItem: value.NoType,
		Union:    []value.TypeID{innerID},
		Facets: facetText{Enumeration: []literalText{{
			Lexical: "a",
		}}},
	})
	if err != nil {
		b.Fatal(err)
	}
	program, err := sealAll(builder)
	if err != nil {
		b.Fatal(err)
	}
	return program, outerID
}

func benchmarkListRetention(b *testing.B, program *value.Program, id value.TypeID, input string, wantRejection bool) {
	b.Helper()
	if _, err := program.Validate(id, input, value.Resolver{}, 0, value.EvaluationLimits{Work: 1 << 40, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, benchScratch); (err != nil) != wantRejection || wantRejection && !rejectedBy(err, enumerationRejection) {
		b.Fatalf("Validate() error = %v, want enumeration rejection %t", err, wantRejection)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(input)))
	failures := 0
	for b.Loop() {
		if _, err := program.Validate(id, input, value.Resolver{}, 0, value.EvaluationLimits{Work: 1 << 40, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, benchScratch); err != nil {
			failures++
		}
	}
	b.ReportMetric(float64(failures)/float64(b.N), "errors/op")
}
