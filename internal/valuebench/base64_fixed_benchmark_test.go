package valuebench

import (
	"fmt"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func BenchmarkAuditBase64FixedEquality(b *testing.B) {
	program, id := auditBase64BuiltinProgram(b)
	for _, payloadSize := range []int{8, 64, 512} {
		canonical := auditBase64Value(payloadSize, 7)
		for _, spelling := range []string{"clean", "whitespace"} {
			input := canonical
			if spelling == "whitespace" {
				input = auditBase64Whitespace(canonical)
			}
			inputBytes := []byte(input)
			literal, err := program.Validate(id, canonical, value.Resolver{}, value.NeedCanonical|value.NeedIdentity, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
			if err != nil {
				b.Fatalf("fixed literal validation bytes=%d/%s: %v", payloadSize, spelling, err)
			}
			for _, api := range []string{"string", "bytes"} {
				b.Run(fmt.Sprintf("bytes=%d/%s/%s", payloadSize, spelling, api), func(b *testing.B) {
					b.Helper()
					b.ReportAllocs()
					b.SetBytes(int64(len(input)))
					if got, err := validateBase64BenchmarkValue(program, id, input, inputBytes, api); err != nil {
						b.Fatalf("warmup validation bytes=%d/%s/%s: %v", payloadSize, spelling, api, err)
					} else if !got.Equal(literal) {
						b.Fatalf("warmup value bytes=%d/%s/%s did not equal fixed literal", payloadSize, spelling, api)
					}
					b.ResetTimer()
					for b.Loop() {
						got, err := validateBase64BenchmarkValue(program, id, input, inputBytes, api)
						if err != nil {
							b.Fatalf("validation bytes=%d/%s/%s: %v", payloadSize, spelling, api, err)
						}
						if !got.Equal(literal) {
							b.Fatalf("value bytes=%d/%s/%s did not equal fixed literal", payloadSize, spelling, api)
						}
					}
				})
			}
		}
	}
}

func BenchmarkAuditBase64EnumerationConstruction(b *testing.B) {
	for _, payloadSize := range []int{8, 512} {
		for _, groupSize := range []int{8, 512} {
			literals := auditBase64LiteralTexts(payloadSize, groupSize)
			b.Run(fmt.Sprintf("bytes=%d/group=%d", payloadSize, groupSize), func(b *testing.B) {
				b.Helper()
				b.ReportAllocs()
				b.SetBytes(int64(payloadSize * groupSize))
				warmupBuilder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
				warmupID, err := warmupBuilder.Reserve()
				if err != nil {
					b.Fatalf("Reserve() error = %v", err)
				}
				err = completeText(warmupBuilder, warmupID, typeText{
					Base: value.BuiltinType(value.PrimitiveBase64Binary), ListItem: value.NoType,
					Facets: facetText{Enumeration: literals},
				})
				if err != nil {
					b.Fatal(err)
				}
				warmupProgram, err := sealAll(warmupBuilder)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := warmupProgram.Validate(warmupID, literals[0].Lexical, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch)); err != nil {
					b.Fatalf("warmup validation: %v", err)
				}
				b.ResetTimer()
				for b.Loop() {
					builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
					id, err := builder.Reserve()
					if err != nil {
						b.Fatalf("Reserve() error = %v", err)
					}
					err = completeText(builder, id, typeText{
						Base: value.BuiltinType(value.PrimitiveBase64Binary), ListItem: value.NoType,
						Facets: facetText{Enumeration: literals},
					})
					if err != nil || id == value.NoType {
						b.Fatalf("enumeration construction: id=%d err=%v", id, err)
					}
					program, err := sealAll(builder)
					if err != nil || program == nil {
						b.Fatalf("enumeration sealing: program=%p err=%v", program, err)
					}
				}
			})
		}
	}
}

func auditBase64BuiltinProgram(tb testing.TB) (*value.Program, value.TypeID) {
	tb.Helper()
	program, err := sealAll(value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		tb.Fatal(err)
	}
	id, ok := builtinTypeID("base64Binary")
	if !ok {
		tb.Fatal("missing base64Binary builtin")
	}
	return program, id
}

func validateBase64BenchmarkValue(program *value.Program, id value.TypeID, input string, inputBytes []byte, api string) (value.Value, error) {
	const needs = value.NeedCanonical | value.NeedIdentity
	if api == "bytes" {
		return program.ValidateBytes(id, inputBytes, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
	}
	return program.Validate(id, input, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
}

func auditBase64LiteralTexts(payloadSize, groupSize int) []literalText {
	literals := make([]literalText, groupSize)
	for i := range literals {
		literals[i] = literalText{
			Lexical: auditBase64Value(payloadSize, i),
		}
	}
	return literals
}
