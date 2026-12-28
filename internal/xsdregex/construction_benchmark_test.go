package xsdregex

import (
	"strconv"
	"strings"
	"testing"
)

func BenchmarkCompileRepeatedCategoryTerms(b *testing.B) {
	for _, count := range []int{1, 16, 128} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			source := `[` + strings.Repeat(`\p{L}`, count) + `]`
			var scratch Scratch
			b.ReportAllocs()
			for b.Loop() {
				pattern, err := Compile(source)
				if err != nil {
					b.Fatal(err)
				}
				matched, _, err := pattern.Match([]byte("A"), unlimitedWork, &scratch)
				if err != nil || !matched {
					b.Fatalf("Match(A) = %v, %v", matched, err)
				}
			}
		})
	}
}

// BenchmarkCompileSetConstruction compiles patterns that spend most of the
// set-step bound, one per kind of step, and reports the steps so that the time
// of one step can be read from the result.
func BenchmarkCompileSetConstruction(b *testing.B) {
	for _, test := range []struct{ name, source string }{
		{name: "union of two escapes", source: strings.Repeat(`[\w\W]`, 800)},
		{name: "union of single characters", source: "[" + strings.Repeat("a", 200_000) + "]"},
		{name: "subtraction", source: strings.Repeat(`[a-[\w]]`, 2_400)},
		{name: "repeated escape", source: "[" + strings.Repeat(`\w`, 500_000) + "]"},
	} {
		b.Run(test.name, func(b *testing.B) {
			limits := withoutDFA()
			var steps uint64
			b.ReportAllocs()
			for b.Loop() {
				pattern, err := compileWithLimits(test.source, limits)
				if err != nil {
					b.Fatal(err)
				}
				steps = pattern.AnalysisSteps()
			}
			b.ReportMetric(float64(steps), "steps/op")
		})
	}
}

func BenchmarkCompileBitsetWhitespace(b *testing.B) {
	const source = `(\s*[^\s]\s*)+`
	pattern := mustCompileWithoutDFA(b, source)
	if pattern.mode != modeBitset {
		b.Fatal("benchmark requires the general bitset NFA")
	}
	if matched, _, err := pattern.Match([]byte(" a "), unlimitedWork, new(Scratch)); err != nil || !matched {
		b.Fatalf("fixture match = %v, %v", matched, err)
	}
	limits := withoutDFA()
	b.ReportAllocs()
	for b.Loop() {
		var err error
		pattern, err = compileWithLimits(source, limits)
		if err != nil || pattern == nil {
			b.Fatalf("compile = %v, %v", pattern, err)
		}
	}
	if matched, _, err := pattern.Match([]byte(" a "), unlimitedWork, new(Scratch)); err != nil || !matched {
		b.Fatalf("compiled match = %v, %v", matched, err)
	}
}

func BenchmarkParseNodeAdmissionPrebuilt(b *testing.B) {
	options := compileLimits{nodes: 8}.withDefaults()
	for _, test := range []struct {
		name string
		size int
	}{
		{name: "64", size: 64},
		{name: "65536", size: 65_536},
		{name: "1MiB", size: 1 << 20},
	} {
		source := []rune(strings.Repeat("a", test.size))
		b.Run(test.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				p := newParser(source, options)
				root, err := p.parse()
				if root != nil || !IsLimit(err) {
					b.Fatalf("parse() = (%v, %v), want nil and limit", root, err)
				}
			}
		})
	}
}

func BenchmarkCompileNodeAdmission(b *testing.B) {
	large := strings.Repeat("a", 1<<20)
	for _, test := range []struct {
		name      string
		source    string
		options   compileLimits
		wantLimit bool
	}{
		{name: "admitted/literal", source: "abc", options: fixedCompileLimits},
		{name: "admitted/class", source: "[a-z]", options: fixedCompileLimits},
		{name: "admitted/repeat", source: "a*", options: fixedCompileLimits},
		{name: "rejected/low-cap", source: large, options: compileLimits{nodes: 8}.withDefaults(), wantLimit: true},
		{name: "rejected/default-cap", source: large, options: fixedCompileLimits, wantLimit: true},
	} {
		b.Run(test.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(test.source)))
			for b.Loop() {
				pattern, err := compileWithLimits(test.source, test.options)
				if test.wantLimit {
					if pattern != nil || !IsLimit(err) {
						b.Fatalf("Compile() = (%v, %v), want nil and limit", pattern, err)
					}
					continue
				}
				if err != nil || pattern == nil {
					b.Fatalf("Compile() = (%v, %v), want pattern and nil error", pattern, err)
				}
			}
		})
	}
}

func BenchmarkUnionManyRepeatedRanges(b *testing.B) {
	base := makeRangeSetForTest(128)
	sets := make([]rangeSet, 512)
	for i := range sets {
		sets[i] = base
	}
	budget := unboundedSets()
	b.ReportAllocs()
	for b.Loop() {
		got := mustSet(unionMany(sets, budget))
		if len(got.ranges) != len(base.ranges) {
			b.Fatalf("unionMany() = %d ranges, want %d", len(got.ranges), len(base.ranges))
		}
	}
}

func BenchmarkCompileFallbackPatterns(b *testing.B) {
	for _, tc := range []struct{ name, source string }{
		{"bitset", `(a|b)*a(a|b){12}`},
		{"general", `(a|b)*a(a|b){400}`},
		{"counted", `(a|aa){1,19000}`},
		{"nested", `((a|aa){1,20}){1,500}`},
		{"many", strings.Repeat(`(a|aa){1,100}`, 100)},
		{"table", `(a|ab){1,60}x`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			var p *Pattern
			var err error
			for b.Loop() {
				p, err = Compile(tc.source)
				if err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(p.AnalysisSteps()), "steps/op")
			b.ReportMetric(float64(p.RetainedBytes()), "retained-B/op")
		})
	}
}
