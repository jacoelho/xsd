package valuebench

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

// auditStringEnumerationSizes are the enumeration sizes
// BenchmarkAuditStringEnumerationValidation measures; at these
// BenchmarkEnumerationKindValidation leaves the same shape to it.
var auditStringEnumerationSizes = []int{8, 32, 64, 512, 1024}

func BenchmarkAuditStringEnumerationValidation(b *testing.B) {
	for _, size := range auditStringEnumerationSizes {
		for _, shape := range []string{"short", "commonprefix"} {
			program, id, values := auditStringEnumerationProgram(b, size, shape)
			for _, position := range []string{"first", "last", "miss"} {
				input := auditEnumerationInput(values, position, shape)
				raw := []byte(input)
				wantFacet := position == "miss"
				b.Run(fmt.Sprintf("n=%d/%s/%s", size, shape, position), func(b *testing.B) {
					b.Helper()
					b.ReportAllocs()
					b.SetBytes(int64(len(input)))
					for b.Loop() {
						_, err := program.ValidateBytes(id, raw, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, benchScratch)
						if (err != nil) != wantFacet || (wantFacet && !errors.Is(err, value.ErrFacet)) {
							b.Fatalf("ValidateBytes(%q) error = %v, want facet=%t", input, err, wantFacet)
						}
					}
				})
			}
		}
	}
}

func BenchmarkAuditBase64EnumerationValidation(b *testing.B) {
	for _, payloadSize := range []int{8, 64, 512} {
		for _, groupSize := range []int{8, 64, 512} {
			program, id, values := auditBase64EnumerationProgram(b, payloadSize, groupSize)
			for _, position := range []string{"first", "last", "miss"} {
				canonical := auditBase64EnumerationInput(payloadSize, groupSize, values, position)
				wantFacet := position == "miss"
				for _, spelling := range []string{"clean", "whitespace"} {
					input := canonical
					if spelling == "whitespace" {
						input = auditBase64Whitespace(canonical)
					}
					raw := []byte(input)
					for _, api := range []string{"string", "bytes"} {
						b.Run(fmt.Sprintf("bytes=%d/group=%d/%s/%s/%s", payloadSize, groupSize, spelling, api, position), func(b *testing.B) {
							b.Helper()
							b.ReportAllocs()
							b.SetBytes(int64(len(input)))
							for b.Loop() {
								var err error
								if api == "bytes" {
									_, err = program.ValidateBytes(id, raw, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, benchScratch)
								} else {
									_, err = program.Validate(id, input, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, benchScratch)
								}
								if (err != nil) != wantFacet || (wantFacet && !errors.Is(err, value.ErrFacet)) {
									b.Fatalf("validation(%q) error = %v, want facet=%t", input, err, wantFacet)
								}
							}
						})
					}
				}
			}
		}
	}
}

func BenchmarkAuditBase64NonEnumeration(b *testing.B) {
	program, err := sealAll(value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		b.Fatal(err)
	}
	id, ok := builtinTypeID("base64Binary")
	if !ok {
		b.Fatal("missing base64Binary builtin")
	}
	for _, payloadSize := range []int{8, 64, 512} {
		canonical := auditBase64Value(payloadSize, 7)
		for _, spelling := range []string{"clean", "whitespace"} {
			input := canonical
			if spelling == "whitespace" {
				input = auditBase64Whitespace(canonical)
			}
			raw := []byte(input)
			// The none rows measure the raw no-output control; canonical rows
			// force the parsed binary path changed by the candidate.
			for _, needs := range []struct {
				name  string
				value value.Needs
			}{
				{name: "none", value: 0},
				{name: "canonical", value: value.NeedCanonical},
			} {
				for _, api := range []string{"string", "bytes"} {
					b.Run(fmt.Sprintf("bytes=%d/%s/%s/%s", payloadSize, spelling, needs.name, api), func(b *testing.B) {
						b.Helper()
						b.ReportAllocs()
						b.SetBytes(int64(len(input)))
						for b.Loop() {
							var err error
							if api == "bytes" {
								_, err = program.ValidateBytes(id, raw, value.Resolver{}, needs.value, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, benchScratch)
							} else {
								_, err = program.Validate(id, input, value.Resolver{}, needs.value, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, benchScratch)
							}
							if err != nil {
								b.Fatal(err)
							}
						}
					})
				}
			}
		}
	}
}

func BenchmarkAuditStringEnumerationCompile(b *testing.B) {
	for _, size := range []int{32, 512, 1024} {
		for _, shape := range []string{"short", "commonprefix"} {
			literals := auditStringLiteralTexts(auditStringEnumerationLiterals(size, shape))
			b.Run(fmt.Sprintf("n=%d/%s", size, shape), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
					reservedID, reserveErr := builder.Reserve()
					if reserveErr != nil {
						b.Fatalf("Reserve() error = %v", reserveErr)
					}
					if err := completeText(builder, reservedID, typeText{
						Base: value.BuiltinType(value.PrimitiveString), ListItem: value.NoType,
						Facets: facetText{Enumeration: literals},
					}); err != nil {
						b.Fatal(err)
					}
					if _, err := sealAll(builder); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func auditStringEnumerationProgram(tb testing.TB, size int, shape string) (*value.Program, value.TypeID, []string) {
	tb.Helper()
	values := auditStringEnumerationLiterals(size, shape)
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := builder.Reserve()
	if err != nil {
		tb.Fatalf("Reserve() error = %v", err)
	}
	err = completeText(builder, id, typeText{
		Base: value.BuiltinType(value.PrimitiveString), ListItem: value.NoType,
		Facets: facetText{Enumeration: auditStringLiteralTexts(values)},
	})
	if err != nil {
		tb.Fatal(err)
	}
	program, err := sealAll(builder)
	if err != nil {
		tb.Fatal(err)
	}
	return program, id, values
}

func auditBase64EnumerationProgram(tb testing.TB, payloadSize, groupSize int) (*value.Program, value.TypeID, []string) {
	tb.Helper()
	values := make([]string, groupSize)
	literals := make([]literalText, groupSize)
	for i := range values {
		values[i] = auditBase64Value(payloadSize, i)
		literals[i] = literalText{Lexical: values[i]}
	}
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := builder.Reserve()
	if err != nil {
		tb.Fatalf("Reserve() error = %v", err)
	}
	err = completeText(builder, id, typeText{
		Base: value.BuiltinType(value.PrimitiveBase64Binary), ListItem: value.NoType,
		Facets: facetText{Enumeration: literals},
	})
	if err != nil {
		tb.Fatal(err)
	}
	program, err := sealAll(builder)
	if err != nil {
		tb.Fatal(err)
	}
	return program, id, values
}

func auditStringEnumerationLiterals(size int, shape string) []string {
	values := make([]string, size)
	for i := range values {
		switch shape {
		case "short":
			values[i] = fmt.Sprintf("v%04d", i)
		case "commonprefix":
			values[i] = fmt.Sprintf("%s%04d", strings.Repeat("prefix-", 8), i)
		default:
			panic("unknown enumeration shape")
		}
	}
	return values
}

func auditStringLiteralTexts(values []string) []literalText {
	literals := make([]literalText, len(values))
	for i, lexical := range values {
		literals[i] = literalText{Lexical: lexical}
	}
	return literals
}

func auditBase64Value(size, index int) string {
	data := make([]byte, size)
	if len(data) > 0 {
		data[0] = byte(index & 0xff)
	}
	if len(data) > 1 {
		data[1] = byte((index >> 8) & 0xff)
	}
	for i := 2; i < len(data); i++ {
		data[i] = byte((index*37 + i*17) & 0xff)
	}
	return base64.StdEncoding.EncodeToString(data)
}

func auditEnumerationInput(values []string, position, shape string) string {
	switch position {
	case "first":
		return values[0]
	case "last":
		return values[len(values)-1]
	case "miss":
		if shape == "commonprefix" {
			return fmt.Sprintf("%s9999", strings.Repeat("prefix-", 8))
		}
		if strings.HasPrefix(values[0], "v") {
			return "missing"
		}
		return values[len(values)-1] + "-miss"
	default:
		panic("unknown enumeration position")
	}
}

func auditBase64EnumerationInput(payloadSize, groupSize int, values []string, position string) string {
	switch position {
	case "first":
		return values[0]
	case "last":
		return values[len(values)-1]
	case "miss":
		return auditBase64Value(payloadSize, groupSize+1)
	default:
		panic("unknown enumeration position")
	}
}

func auditBase64Whitespace(input string) string {
	if len(input) < 2 {
		return " " + input + " "
	}
	mid := len(input) / 2
	return input[:mid] + " \n\t" + input[mid:]
}
