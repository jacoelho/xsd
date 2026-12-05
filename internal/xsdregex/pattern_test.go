package xsdregex

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func mustCompile(tb testing.TB, source string) *Pattern {
	tb.Helper()
	pattern, err := Compile(source)
	if err != nil {
		tb.Fatalf("Compile(%q) error = %v", source, err)
	}
	return pattern
}

func withoutDFA() compileLimits {
	limits := fixedCompileLimits
	limits.dfaStates = 0
	return limits
}

// mustCompileWithoutDFA compiles source without the DFA attempt, so a test
// reaches the matcher a DFA would stand in for.
func mustCompileWithoutDFA(tb testing.TB, source string) *Pattern {
	tb.Helper()
	pattern, err := compileWithLimits(source, withoutDFA())
	if err != nil {
		tb.Fatalf("compileWithLimits(%q) without DFA error = %v", source, err)
	}
	if pattern.mode == modeDFA {
		tb.Fatalf("%q compiled to a DFA with the attempt disabled", source)
	}
	return pattern
}

// compilations returns source compiled as Compile does and, when that is a
// DFA, also compiled without one.
func compilations(tb testing.TB, source string) map[string]*Pattern {
	tb.Helper()
	patterns := map[string]*Pattern{"default": mustCompile(tb, source)}
	if patterns["default"].mode == modeDFA {
		patterns["without DFA"] = mustCompileWithoutDFA(tb, source)
	}
	return patterns
}

// matchAgreed matches input against each of patterns, which are compilations
// of source, through both entry points, with a fresh scratch and with one it
// reuses. It fails the test unless all agree, and returns their answer.
func matchAgreed(tb testing.TB, source, input string, patterns map[string]*Pattern) bool {
	tb.Helper()
	answers := map[bool][]string{}
	reused := new(Scratch)
	scratches := map[string]func() *Scratch{
		"fresh scratch":  func() *Scratch { return new(Scratch) },
		"reused scratch": func() *Scratch { return reused },
	}
	for label, pattern := range patterns {
		for name, match := range matchers() {
			for scratchName, scratch := range scratches {
				matched, _, err := match(pattern, input, unlimitedWork, scratch())
				if err != nil {
					tb.Fatalf("%q on %+q (%s, %s, %s, runner %s): %v", source, input, label, name, scratchName, modeName(pattern), err)
				}
				answers[matched] = append(answers[matched], label+" "+name+" "+scratchName)
			}
		}
	}
	if len(answers) != 1 {
		tb.Fatalf("%q on %+q: matched by %v, not matched by %v", source, input, answers[true], answers[false])
	}
	return len(answers[true]) != 0
}

// matchEvery matches input through every compilation of source, fails the
// test unless all agree, and returns their answer.
func matchEvery(tb testing.TB, source, input string) bool {
	tb.Helper()
	return matchAgreed(tb, source, input, compilations(tb, source))
}

func TestMatchLimits(t *testing.T) {
	t.Parallel()
	if _, _, err := mustCompile(t, `abc`).MatchString("abc", MatchOptions{MaxWork: 2}, new(Scratch)); !IsLimit(err) {
		t.Fatalf("literal work limit error = %v, want limit", err)
	}
	for label, p := range compilations(t, `(a|aa)*b`) {
		if _, _, err := p.MatchString(strings.Repeat("a", 2_000)+"b", MatchOptions{MaxWork: 10}, new(Scratch)); !IsLimit(err) {
			t.Fatalf("%s: bounded match error = %v, want limit", label, err)
		}
	}
}

func TestCompileRetainedRangeLimit(t *testing.T) {
	t.Parallel()
	limits := fixedCompileLimits
	limits.retainedRanges = 1
	for _, source := range []string{"a", "[a-z]"} {
		if _, err := compileWithLimits(source, limits); err != nil {
			t.Fatalf("compileWithLimits(%q) rejected at limit: %v", source, err)
		}
	}
	for _, source := range []string{"\\d", `\p{L}`, ".", "[a-zA-Z]"} {
		_, err := compileWithLimits(source, limits)
		var regexErr *patternError
		if !IsLimit(err) || !errors.As(err, &regexErr) || regexErr.what != "pattern retained character-range count exceeds limit" {
			t.Fatalf("compileWithLimits(%q) error = %v, want retained range limit", source, err)
		}
	}
}

func TestMatchLimitsBoundScratchAndAdversarialClosure(t *testing.T) {
	t.Parallel()
	p := mustCompileWithoutDFA(t, `(a|aa)*b`)
	var scratch Scratch
	if _, _, err := p.MatchString("", MatchOptions{MaxWork: 1}, &scratch); !IsLimit(err) {
		t.Fatalf("initial closure with tiny work budget = %v, want limit", err)
	}
}

func TestMatchBytes(t *testing.T) {
	t.Parallel()
	if !matchEvery(t, `\p{L}+`, "héllo") {
		t.Fatal("letters do not match a letter class")
	}
}

func TestShortRunLengthMatchesDoNotAllocate(t *testing.T) {
	pattern := mustCompileWithoutDFA(t, `[A-Z]{2}\d{4}`)
	if pattern.mode != modeRunLength {
		t.Fatalf("precondition: runner %s, want run-length", modeName(pattern))
	}
	for _, input := range []string{"AB1234", "AB12345"} {
		t.Run(input, func(t *testing.T) {
			raw := []byte(input)
			want := input == "AB1234"
			var matched bool
			var err error
			allocations := testing.AllocsPerRun(100, func() {
				var scratch Scratch
				matched, _, err = pattern.MatchString(input, unlimitedWork, &scratch)
			})
			if err != nil || matched != want {
				t.Fatalf("string match = %t, %v; want %t, nil", matched, err, want)
			}
			if allocations != 0 {
				t.Fatalf("short string match allocated %v times, want 0", allocations)
			}
			allocations = testing.AllocsPerRun(100, func() {
				var scratch Scratch
				matched, _, err = pattern.MatchBytes(raw, unlimitedWork, &scratch)
			})
			if err != nil || matched != want {
				t.Fatalf("byte match = %t, %v; want %t, nil", matched, err, want)
			}
			if allocations != 0 {
				t.Fatalf("short byte match allocated %v times, want 0", allocations)
			}
		})
	}
}

// FuzzXSDRegexSyntax exercises the complete parser/compiler contract. Any
// accepted source must produce a bounded immutable pattern; rejected sources
// must be reported as syntax or resource errors without panicking.
func FuzzXSDRegexSyntax(f *testing.F) {
	for _, seed := range []string{
		`[A-Z]{2}\d{4}`,
		`\p{Lu}+`,
		`\p{IsBasicLatin}+`,
		`\i\c*`,
		`[a-z-[aeiou]]+`,
		`a|b`,
		`([a-z]+)?`,
		`\p{}0`,
		`0{0002}`,
		`0{1001,}`,
		`0{1001,1000}`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, source string) {
		if len(source) > 512 || !utf8.ValidString(source) {
			return
		}
		pattern, err := Compile(source)
		if err != nil {
			diagnostic, ok := errors.AsType[*patternError](err)
			if !ok || (diagnostic.kind != errorSyntax && diagnostic.kind != errorLimit) {
				t.Fatalf("Compile(%q) returned unclassified error %T: %v", source, err, err)
			}
			return
		}
		if pattern == nil {
			t.Fatal("Compile returned nil pattern without error")
		}
		if _, _, err := pattern.MatchString("", unlimitedWork, new(Scratch)); err != nil && !IsLimit(err) {
			t.Fatalf("MatchString(%q) returned unclassified error %T: %v", source, err, err)
		}
	})
}
