package valuebench

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

var temporalBenchmarkInputs = [...]struct{ builtin, lexical string }{
	{"date", "12026-05-18+14:00"},
	{"dateTime", "-12026-05-18T23:59:59.123456789123+14:00"},
	{"time", "23:59:59.123456789123-14:00"},
	{"gYearMonth", "12026-05+14:00"},
	{"gYear", "-12026Z"},
	{"gMonthDay", "--02-29-14:00"},
	{"gDay", "---31+05:30"},
	{"gMonth", "--12Z"},
	{"duration", "-P12Y5M18DT23H59M59.123456789S"},
}

func BenchmarkRawTemporal(b *testing.B) {
	program := temporalBenchmarkProgram(b)
	for _, input := range temporalBenchmarkInputs {
		b.Run(input.builtin, func(b *testing.B) {
			id, ok := builtinTypeID(input.builtin)
			if !ok {
				b.Fatalf("missing %s builtin", input.builtin)
			}
			raw := []byte(input.lexical)
			var last value.Value
			var err error
			b.ReportAllocs()
			for b.Loop() {
				last, err = program.ValidateBytes(id, raw, value.Resolver{}, 0, temporalBenchmarkLimits(), benchScratch)
				if err != nil {
					b.Fatal(err)
				}
			}
			checkRawPlanResult(b, last, id)
		})
	}
}

func BenchmarkTypedTemporal(b *testing.B) {
	program := temporalBenchmarkProgram(b)
	for _, input := range temporalBenchmarkInputs {
		b.Run(input.builtin, func(b *testing.B) {
			id, ok := builtinTypeID(input.builtin)
			if !ok {
				b.Fatalf("missing %s builtin", input.builtin)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := program.Validate(id, input.lexical, value.Resolver{}, 0, temporalBenchmarkLimits(), benchScratch); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func temporalBenchmarkProgram(b *testing.B) *value.Program {
	b.Helper()
	program, err := sealAll(value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		b.Fatal(err)
	}
	return program
}

func temporalBenchmarkLimits() value.EvaluationLimits {
	return value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: benchPatternTotal}
}

func BenchmarkExtendedLeapYear(b *testing.B) {
	program := temporalBenchmarkProgram(b)
	benchmarkProgramValidate(b, program, value.BuiltinDate, strings.Repeat("7", 1024)+"2000-02-29", 0)
}
