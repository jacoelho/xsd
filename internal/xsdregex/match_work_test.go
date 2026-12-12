package xsdregex

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// The unit definition is documented on MatchOptions: one unit per input byte,
// plus NFA transition, closure, and run-length row work. These tests state the
// observable contract of that definition; they do not pin exact NFA costs
// except where a derivation is given.

func match(p *Pattern, input string, options MatchOptions, scratch *Scratch) (bool, uint64, error) {
	return p.Match([]byte(input), options, scratch)
}

func TestZeroMaxWorkAdmitsNothing(t *testing.T) {
	t.Parallel()
	for _, source := range []string{`abc`, `[a-z]*`, `(a|aa)*b`, `a`, ``} {
		for label, pattern := range compilations(t, source) {
			t.Run(source+"/"+label, func(t *testing.T) {
				t.Parallel()
				for _, input := range []string{"", "abc"} {
					if _, _, err := match(pattern, input, MatchOptions{}, new(Scratch)); !IsLimit(err) {
						t.Errorf("%q on %q: error = %v, want limit", source, input, err)
					}
				}
			})
		}
	}
}

func TestSingleRunChargesEveryCharacterEvenOnMismatch(t *testing.T) {
	t.Parallel()
	p := mustCompile(t, `[aé]{0,5000}`)
	for _, test := range []struct {
		text  string
		match bool
		work  uint64
	}{
		{"", true, 5},
		{"aé", true, 16},
		{"!é", false, 16},
		{strings.Repeat("a", 5001), false, 25010},
	} {
		got, work, err := match(p, test.text, MatchOptions{MaxWork: test.work}, new(Scratch))
		if err != nil || got != test.match || work != test.work {
			t.Errorf("%.10q: got %t, %d, %v, want %t, %d, nil", test.text, got, work, err, test.match, test.work)
		}
		if _, _, err := match(p, test.text, MatchOptions{MaxWork: test.work - 1}, new(Scratch)); !IsLimit(err) {
			t.Errorf("%.10q: one unit short: %v, want a limit", test.text, err)
		}
	}
}

func TestMatchWorkIsExactBudget(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ source, input string }{
		{`abc`, "abc"}, {`[a-z]+`, "hello"}, {`[A-Z]{2}\d{4}`, "AB1234"},
		{`(a|aa)*b`, "aab"}, {`(a|b)*c`, "abababc"}, {`[a-z]+`, strings.Repeat("é", 300)},
	} {
		for label, pattern := range compilations(t, test.source) {
			t.Run(test.source+"/"+label, func(t *testing.T) {
				t.Parallel()
				scratch := new(Scratch)
				matched, work, err := match(pattern, test.input, unlimitedWork, scratch)
				if err != nil {
					t.Fatalf("%q: %v", test.source, err)
				}
				if work < uint64(len(test.input)) {
					t.Errorf("%q: work %d below input bytes %d", test.source, work, len(test.input))
				}
				got, again, err := match(pattern, test.input, MatchOptions{MaxWork: work}, scratch)
				if err != nil || got != matched || again != work {
					t.Errorf("%q at budget=work: %v, %d, %v; want %v, %d, nil", test.source, got, again, err, matched, work)
				}
				if _, _, err := match(pattern, test.input, MatchOptions{MaxWork: work - 1}, scratch); !IsLimit(err) {
					t.Errorf("%q at work-1: error = %v, want limit", test.source, err)
				}
			})
		}
	}
}

func TestMatchWorkRepeatsWithReusedScratch(t *testing.T) {
	t.Parallel()
	for _, source := range []string{`(a|aa)*b`, `[a-z]+`, `(a|b)*c`} {
		for label, pattern := range compilations(t, source) {
			t.Run(source+"/"+label, func(t *testing.T) {
				t.Parallel()
				input := strings.Repeat("a", 500) + "b"
				var scratch Scratch
				_, first, err := match(pattern, input, unlimitedWork, &scratch)
				if err != nil {
					t.Fatal(err)
				}
				for range 3 {
					if _, again, err := match(pattern, input, unlimitedWork, &scratch); err != nil || again != first {
						t.Errorf("%q: repeated work = %d, %v; want %d", source, again, err, first)
					}
				}
				scratch.Reset(16)
				if _, again, err := match(pattern, input, unlimitedWork, &scratch); err != nil || again != first {
					t.Errorf("%q: work after Reset = %d, %v; want %d", source, again, err, first)
				}
			})
		}
	}
}

func TestLongInputIsNotCappedByStateCount(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		source, input string
		want          bool
	}{
		{`[a-z]+`, strings.Repeat("a", 200_000), true},
		{`[a-z]+`, strings.Repeat("a", 200_000) + "1", false},
		{`(a|b)*c`, strings.Repeat("ab", 100_000) + "c", true},
		{`(a|b)*c`, strings.Repeat("ab", 100_000), false},
	} {
		for label, pattern := range compilations(t, test.source) {
			t.Run(test.source+"/"+label, func(t *testing.T) {
				t.Parallel()
				got, _, err := match(pattern, test.input, unlimitedWork, new(Scratch))
				if err != nil || got != test.want {
					t.Errorf("%q (%d bytes): %v, %v; want %v, nil", test.source, len(test.input), got, err, test.want)
				}
			})
		}
	}
}

// Work is bounded by 72 * (runes+1) * tracked states, the constant documented
// on MatchOptions: 66 per state per rune for the bitset runner (1 + N + N*64
// closure bits, N <= 64), plus up to 4 input bytes per rune; the general NFA
// needs at most 11. The last pattern runs on the general runner.
func TestMatchWorkIsBoundedByRunesTimesStates(t *testing.T) {
	t.Parallel()
	const k = 72
	for _, source := range []string{`(a|aa)*b`, `(a{1,20}|b)*c`, `(a|ab){1,60}x`} {
		pattern := mustCompileWithoutDFA(t, source)
		states := uint64(pattern.trackedSlots()) //nolint:gosec // tracked slots are bounded by the compile limit.
		if source == `(a|ab){1,60}x` && pattern.mode != modeGeneral {
			t.Fatalf("%q: runner %s, want general", source, modeName(pattern))
		}
		for _, n := range []uint64{1_000, 2_000} {
			input := strings.Repeat("a", int(n)) //nolint:gosec // Test constants are small.
			_, work, err := match(pattern, input, MatchOptions{MaxWork: math.MaxUint64}, new(Scratch))
			if err != nil {
				t.Fatal(err)
			}
			if bound := k * (n + 1) * states; work > bound {
				t.Errorf("%q n=%d: work %d exceeds %d", source, n, work, bound)
			}
		}
	}
}

func TestCountedRepeatWorkGrowsLinearlyWithBoundUnlessMinimumIsLarge(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ source, unit string }{
		{`([A-Za-z0-9]|[\+\?/\-:\(\)\., ]){1,%d}`, "a"},
		{`([a-z]+[0-9]){1,%d}`, "a1"},
		{`([a-z]+){1,%d}`, "a"},
		{`(a|aa){1,%d}`, "a"},
		{`(a?){1,%d}`, "a"},
		{`(a?){%d}`, "a"},
		{`(a{0,2}){1,%d}`, "a"},
		{`([a-z]*[0-9]?){1,%d}`, "a"},
		{`(a|aa){3,%d}`, "a"},
	} {
		var previous uint64
		for _, bound := range []int{100, 200, 400} {
			source := fmt.Sprintf(c.source, bound)
			pattern := mustCompileWithoutDFA(t, source)
			if pattern.mode != modeGeneral {
				t.Fatalf("%s: runner %s, want general", source, modeName(pattern))
			}
			matched, work, err := pattern.Match([]byte(strings.Repeat(c.unit, bound)), unlimitedWork, new(Scratch))
			if err != nil || !matched {
				t.Fatalf("%s: matched=%v err=%v", source, matched, err)
			}
			if previous != 0 && work > 3*previous {
				t.Errorf("%s: doubling the bound and input raised work from %d to %d, want at most %d", source, previous, work, 3*previous)
			}
			previous = work
		}
	}
}

func TestMatchWorkIndependentOfScratchHistory(t *testing.T) {
	t.Parallel()
	pattern := mustCompileWithoutDFA(t, `(a|ab){1,60}x`)
	if pattern.mode != modeGeneral {
		t.Fatal("precondition: pattern must use the general NFA matcher")
	}
	small := mustCompileWithoutDFA(t, `(a|ab){1,20}x`)
	if small.mode != modeGeneral || small.trackedSlots() >= pattern.trackedSlots() {
		t.Fatal("precondition: smaller NFA pattern required")
	}
	input := strings.Repeat("a", 30) + "x"
	warmed := new(Scratch)
	if _, _, err := match(pattern, input, unlimitedWork, warmed); err != nil {
		t.Fatal(err)
	}
	grown := new(Scratch)
	if _, _, err := match(small, "aax", unlimitedWork, grown); err != nil {
		t.Fatal(err)
	}
	if cap(grown.nfa.seen) >= pattern.trackedSlots() {
		t.Fatal("precondition: scratch must need growth")
	}
	_, want, err := match(pattern, input, unlimitedWork, new(Scratch))
	if err != nil {
		t.Fatal(err)
	}
	for label, scratch := range map[string]*Scratch{"empty": {}, "warmed": warmed, "grown": grown} {
		if _, got, err := match(pattern, input, unlimitedWork, scratch); err != nil || got != want {
			t.Errorf("%s: work = %d, %v; want %d", label, got, err, want)
		}
	}
	if _, _, err := match(pattern, input, MatchOptions{MaxWork: want}, new(Scratch)); err != nil {
		t.Errorf("MaxWork=work on cold scratch: %v", err)
	}
}

// Each offset plants markers equal to one post-wrap generation of the large
// match, so a stale marker would read as a visit or as a smaller count
// already present in that generation.
func TestMatchAfterGenerationWrapIgnoresStaleMarkers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, small, large, largeInput string
		plant                          func(s *Scratch, small *Pattern, marker uint32) (planted int)
	}{
		{
			name: "visits", small: `(a|ab){1,20}x`, large: `(a|ab){1,60}x`, largeInput: strings.Repeat("a", 30) + "x",
			plant: func(s *Scratch, small *Pattern, marker uint32) int {
				stale := s.nfa.seen[:cap(s.nfa.seen)]
				for i := small.trackedSlots(); i < len(stale); i++ {
					stale[i] = marker
				}
				return len(stale) - small.trackedSlots()
			},
		},
		{
			name: "dominance", small: `(a|ab){1,20}x`, large: `(a|ab){1,20}x(b|bc){1,40}y`, largeInput: "aax" + strings.Repeat("b", 20) + "y",
			plant: func(s *Scratch, small *Pattern, marker uint32) int {
				stale := s.nfa.least[:cap(s.nfa.least)]
				for i := len(small.states); i < len(stale); i++ {
					stale[i] = leastCount{mark: marker}
				}
				return len(stale) - len(small.states)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			small, large := mustCompileWithoutDFA(t, test.small), mustCompileWithoutDFA(t, test.large)
			if small.counted == nil || large.counted == nil {
				t.Fatal("precondition: two counted patterns")
			}
			const smallInput = "aax"
			counted := new(Scratch)
			if _, _, err := match(small, smallInput, unlimitedWork, counted); err != nil {
				t.Fatal(err)
			}
			closures := counted.nfa.mark
			wantMatched, wantWork, err := match(large, test.largeInput, unlimitedWork, new(Scratch))
			if err != nil {
				t.Fatal(err)
			}
			for offset := uint32(1); offset <= uint32(len(test.largeInput))+2; offset++ { //nolint:gosec // the input is short.
				scratch := new(Scratch)
				if _, _, err := match(large, test.largeInput, unlimitedWork, scratch); err != nil {
					t.Fatal(err)
				}
				if test.plant(scratch, small, closures+offset) <= 0 {
					t.Fatal("precondition: the large match leaves markers past the small pattern's")
				}
				scratch.nfa.mark = ^uint32(0)
				if _, _, err := match(small, smallInput, unlimitedWork, scratch); err != nil {
					t.Fatal(err)
				}
				if scratch.nfa.mark != closures {
					t.Fatalf("precondition: mark after wrap = %d, want %d", scratch.nfa.mark, closures)
				}
				matched, work, err := match(large, test.largeInput, unlimitedWork, scratch)
				if err != nil || matched != wantMatched || work != wantWork {
					t.Errorf("offset %d: after wrap = %v, %d, %v; want %v, %d", offset, matched, work, err, wantMatched, wantWork)
				}
			}
		})
	}
}
