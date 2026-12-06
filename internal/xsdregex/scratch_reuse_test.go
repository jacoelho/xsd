package xsdregex

import (
	"math"
	"strings"
	"testing"
)

type scratchCase struct {
	name    string
	source  string
	input   string
	runner  string
	counted bool
}

var scratchCases = []scratchCase{
	{name: "general", source: `(a|b)*a(a|b){70}`, input: strings.Repeat("ab", 150), runner: "general"},
	{name: "counted", source: `(a|ab){1,60}x`, input: strings.Repeat("a", 30) + "x", runner: "general", counted: true},
	{name: "run-length", source: `[a-c]{1,9000}`, input: strings.Repeat("abc", 100), runner: "run-length"},
}

func (c scratchCase) compile(tb testing.TB) *Pattern {
	tb.Helper()
	pattern := mustCompileWithoutDFA(tb, c.source)
	if modeName(pattern) != c.runner || (pattern.counted != nil) != c.counted {
		tb.Fatalf("precondition: %s runs on %s (counted %t), want %s (counted %t)", c.source, modeName(pattern), pattern.counted != nil, c.runner, c.counted)
	}
	return pattern
}

func (c scratchCase) entryPoints(pattern *Pattern, scratch *Scratch) map[string]func() error {
	raw := []byte(c.input)
	return map[string]func() error{
		"string": func() error {
			_, _, err := pattern.MatchString(c.input, unlimitedWork, scratch)
			return err
		},
		"bytes": func() error {
			_, _, err := pattern.MatchBytes(raw, unlimitedWork, scratch)
			return err
		},
	}
}

func TestReusedScratchMatchesWithoutAllocating(t *testing.T) {
	for _, c := range scratchCases {
		var scratch Scratch
		for entry, match := range c.entryPoints(c.compile(t), &scratch) {
			var err error
			allocations := testing.AllocsPerRun(20, func() { err = match() })
			if err != nil || allocations != 0 {
				t.Errorf("%s %s: %v allocations per match, %v; want 0", c.name, entry, allocations, err)
			}
		}
	}
}

func TestScratchResetKeepsPatternSizedStorage(t *testing.T) {
	cases := append([]scratchCase{
		{name: "general above the rune bound", source: `(a|b)*a(a|b){2000}`, input: strings.Repeat("ab", 150), runner: "general"},
	}, scratchCases...)
	for _, c := range cases {
		if c.runner != "general" {
			continue
		}
		var scratch Scratch
		for entry, match := range c.entryPoints(c.compile(t), &scratch) {
			if err := match(); err != nil {
				t.Fatal(err)
			}
			for _, bound := range []int{4096, 0} {
				var err error
				allocations := testing.AllocsPerRun(20, func() {
					scratch.Reset(bound)
					err = match()
				})
				if err != nil || allocations != 0 {
					t.Errorf("%s %s: %v allocations after Reset(%d), %v; want 0", c.name, entry, allocations, bound, err)
				}
			}
		}
	}
}

func TestScratchResetReleasesInputSizedStorageAboveItsBound(t *testing.T) {
	for _, c := range scratchCases {
		if c.runner != "run-length" {
			continue
		}
		var scratch Scratch
		for entry, match := range c.entryPoints(c.compile(t), &scratch) {
			var err error
			unused := testing.AllocsPerRun(20, func() {
				scratch = Scratch{}
				err = match()
			})
			if err != nil || unused == 0 {
				t.Fatalf("%s %s: precondition: %v allocations on an unused Scratch, %v; want some", c.name, entry, unused, err)
			}
			for _, bound := range []int{1 << 20, math.MaxInt} {
				kept := testing.AllocsPerRun(20, func() {
					scratch.Reset(bound)
					err = match()
				})
				if err != nil || kept != 0 {
					t.Errorf("%s %s: %v allocations after Reset(%d), above the storage in use, %v; want 0", c.name, entry, kept, bound, err)
				}
			}
			for _, bound := range []int{0, -1} {
				released := testing.AllocsPerRun(20, func() {
					scratch.Reset(bound)
					err = match()
				})
				if err != nil || released != unused {
					t.Errorf("%s %s: %v allocations after Reset(%d), %v; want the %v of an unused Scratch", c.name, entry, released, bound, err, unused)
				}
			}
		}
	}
}

func TestMatchAfterExhaustedWorkEqualsMatchWithFreshScratch(t *testing.T) {
	t.Parallel()
	for _, c := range scratchCases {
		pattern := c.compile(t)
		for entry, match := range matchers() {
			wantMatched, wantWork, err := match(pattern, c.input, unlimitedWork, new(Scratch))
			if err != nil {
				t.Fatal(err)
			}
			scratch := new(Scratch)
			for limit := uint64(1); limit < wantWork; limit += wantWork/97 + 1 {
				if _, _, err := match(pattern, c.input, MatchOptions{MaxWork: limit}, scratch); !IsLimit(err) {
					t.Fatalf("%s %s: precondition: MaxWork %d of %d = %v, want a limit error", c.name, entry, limit, wantWork, err)
				}
				matched, work, err := match(pattern, c.input, unlimitedWork, scratch)
				if err != nil || matched != wantMatched || work != wantWork {
					t.Fatalf("%s %s: after a match stopped at work %d = %v, %d, %v; want %v, %d", c.name, entry, limit, matched, work, err, wantMatched, wantWork)
				}
			}
		}
	}
}

func TestCountedMatchAfterScratchResetIgnoresEarlierMatches(t *testing.T) {
	p := mustCompileWithoutDFA(t, `\d{1,5}\s([A-Z][a-z]{1,20}\s){4}Street\n([A-Z][a-z]{1,20}\s){2},\s[A-Z]{2}\s12848`)
	if p.counted == nil {
		t.Fatal("precondition: a counted machine")
	}
	inputs := []string{
		"27951 Frameworks Library Them Objects Street\nRegard As , DC 12848",
		"7 Of Typical To Original Street\nIn Prominent , AK 12848",
		"5367 Bandwidth To Oasis Based Street\nCommunication Popular , NM 12848",
		"4 Many Different Means Of Street\nFiles In , OR 12848",
		"64 Those Soc Full Software Street\nChain Is , MT 12848",
	}
	var scratch Scratch
	for i, input := range inputs {
		if i != 0 {
			scratch.Reset(4096)
		}
		matched, _, err := p.MatchString(input, unlimitedWork, &scratch)
		if err != nil || !matched {
			t.Fatalf("input %d match = %t, %v; want true, nil", i+1, matched, err)
		}
	}
}

func TestFixedRunLengthMatchBuildsNoRows(t *testing.T) {
	input := strings.Repeat("abc", 100)
	fixed := scratchCase{name: "fixed", source: `[a-c]{300}`, input: input, runner: "run-length"}
	variable := scratchCase{name: "variable", source: `[a-c]{1,300}`, input: input, runner: "run-length"}
	fixedPattern, variablePattern := fixed.compile(t), variable.compile(t)
	if !fixedPattern.runLength.fixed || variablePattern.runLength.fixed {
		t.Fatal("precondition: one fixed and one variable run-length pattern")
	}
	unusedScratchAllocations := func(c scratchCase, pattern *Pattern) map[string]float64 {
		var scratch Scratch
		allocations := make(map[string]float64)
		for entry, match := range c.entryPoints(pattern, &scratch) {
			var err error
			allocations[entry] = testing.AllocsPerRun(20, func() {
				scratch = Scratch{}
				err = match()
			})
			if err != nil {
				t.Fatalf("%s %s: %v", c.name, entry, err)
			}
		}
		return allocations
	}
	fixedAllocations := unusedScratchAllocations(fixed, fixedPattern)
	variableAllocations := unusedScratchAllocations(variable, variablePattern)
	for entry, want := range variableAllocations {
		if got := fixedAllocations[entry]; got != want-1 {
			t.Errorf("%s: fixed pattern %v allocations on an unused Scratch, want %v: the %v of the variable pattern less its rows", entry, got, want-1, want)
		}
	}
}
