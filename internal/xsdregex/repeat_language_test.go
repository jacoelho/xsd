package xsdregex

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var repeatLanguageBodies = []string{
	`a`, `ab`, `a|aa`, `a?`, `a*`, `[ab]+`, `a?b?`, `a|ab`, `b|a?`, `[ab]{1,2}`, `a{0,2}`, `ab|a`, `(a|b)(a|b)?`,
}

var repeatLanguageQuantifiers = []string{
	`{0,1}`, `{0,3}`, `{1,2}`, `{1,6}`, `{0,40}`, `{1,70}`, `{2}`, `{3}`, `{5}`, `{2,4}`, `{3,40}`, `{0,}`, `{2,}`, `{4,}`, `{5,9}`,
}

var repeatLanguageWrappers = []string{`%s`, `(%s)*`, `a(%s)b?`, `(%s){1,3}`, `((%s)b){0,4}a?`, `(%s)|b{2,30}`, `((%s)b?){2,6}`}

func repeatLanguageSources(body string) []string {
	var sources []string
	for _, quantifier := range repeatLanguageQuantifiers {
		for _, wrapper := range repeatLanguageWrappers {
			sources = append(sources, fmt.Sprintf(wrapper, "("+body+")"+quantifier))
		}
	}
	return sources
}

func mustParse(t *testing.T, source string) *node {
	t.Helper()
	p := newParser([]rune(source), fixedCompileLimits)
	root, err := p.parse()
	if err != nil {
		t.Fatalf("parse %q: %v", source, err)
	}
	return root
}

// repeatLanguageInputs holds every string over {a,b} up to length 8 and runs
// of a, optionally framed by b, long enough to cross every bound above.
func repeatLanguageInputs() []string {
	inputs := []string{""}
	for length := 1; length <= 8; length++ {
		for bits := range 1 << length {
			var b strings.Builder
			for i := range length {
				b.WriteByte("ab"[bits>>i&1])
			}
			inputs = append(inputs, b.String())
		}
	}
	for n := 9; n <= 150; n += 1 + n/40 {
		run := strings.Repeat("a", n)
		inputs = append(inputs, run, "b"+run, run+"b", run+"ab")
	}
	return inputs
}

func TestCountedRepeatsAcceptSameLanguageAsGoRegexp(t *testing.T) {
	t.Parallel()
	inputs := repeatLanguageInputs()
	for _, body := range repeatLanguageBodies {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			assertRepeatLanguage(t, body, inputs)
		})
	}
}

func assertRepeatLanguage(t *testing.T, body string, inputs []string) {
	t.Helper()
	runners := map[string]int{}
	for _, source := range repeatLanguageSources(body) {
		oracle, err := regexp.Compile(`^(?:` + source + `)$`)
		if err != nil {
			t.Fatalf("regexp.Compile(%q): %v", source, err)
		}
		for label, pattern := range compilations(t, source) {
			runners[modeName(pattern)]++
			if pattern.counted != nil {
				runners["counted"]++
			}
			for name, match := range matchers() {
				for _, input := range inputs {
					matched, _, err := match(pattern, input, unlimitedWork, new(Scratch))
					if err != nil {
						t.Fatalf("%s %s %q on %q: %v", label, name, source, input, err)
					}
					if want := oracle.MatchString(input); matched != want {
						t.Fatalf("%s %s %q (runner %s) on %q: matched = %v, want %v", label, name, source, modeName(pattern), input, matched, want)
					}
				}
			}
		}
	}
	for _, runner := range []string{"dfa", "bitset", "general", "counted"} {
		if runners[runner] == 0 {
			t.Errorf("body %q: no pattern ran on the %s runner", body, runner)
		}
	}
}

func TestCountedMachineHoldsAtMostUnrolledStatesAndTracksAtMostThreeTimesAsMany(t *testing.T) {
	t.Parallel()
	large := []string{`(a|aa){1,19000}`, `([a-z]+[0-9]){1,19000}`, `(a?){2,24000}`, `((ab){2}c?){1,9000}`, `(a|b)*a(a|b){1,24000}`}
	for _, source := range large {
		if mustCompileWithoutDFA(t, source).counted == nil {
			t.Fatalf("%q: no counter", source)
		}
	}
	sources := large
	for _, body := range repeatLanguageBodies {
		sources = append(sources, repeatLanguageSources(body)...)
	}
	for _, source := range sources {
		unrolled := newRepeatPlan(mustParse(t, source), 0).unrolled
		pattern := mustCompileWithoutDFA(t, source)
		if states := uint64(len(pattern.states)); states > unrolled {
			t.Errorf("%q: %d states, want at most %d unrolled", source, states, unrolled)
		}
		if tracked := uint64(pattern.trackedSlots()); tracked > 3*unrolled { //nolint:gosec // tracked slots are bounded by the compile limit.
			t.Errorf("%q: %d tracked states, want at most 3 * %d unrolled", source, tracked, unrolled)
		}
	}
}

func TestMachineLargerThanItsPlanAdmitsIsAnInternalError(t *testing.T) {
	t.Parallel()
	root := mustParse(t, `a{40}`)
	understated := repeatPlan{unrolled: 1}
	limits := compileLimits{states: 8, dfaStates: 8, dfaEntries: maxDFAEntries, dfaSteps: fixedCompileLimits.dfaSteps}
	if table, _, err := compileDFA(root, understated.unrolled, limits); table != nil || !IsInternal(err) {
		t.Errorf("compileDFA of 41 states admitted as %d = %v, %v; want an internal error", understated.unrolled, table, err)
	}
	if _, err := compileNFA(root, understated, limits); !IsInternal(err) {
		t.Errorf("compileNFA of 41 states admitted as %d error = %v, want internal", understated.unrolled, err)
	}
}

func TestMachineWithATransitionToNoStateIsAnInternalError(t *testing.T) {
	t.Parallel()
	valid := []instruction{
		{kind: instructionSplit, out: 1, out1: 2},
		{kind: instructionSet, set: singletonSet('a'), out: 3, out1: -1},
		{kind: instructionCountHead, out: 1, out1: 3},
		{kind: instructionJump, out: 4, out1: -1},
		{kind: instructionAccept, out: -1, out1: -1},
	}
	if err := checkTransitions(valid, 0); err != nil {
		t.Fatalf("valid machine error = %v", err)
	}
	for name, corrupt := range map[string]func(states []instruction){
		"split out below zero":          func(states []instruction) { states[0].out = -1 },
		"split out1 past the end":       func(states []instruction) { states[0].out1 = len(states) },
		"set out below zero":            func(states []instruction) { states[1].out = -3 },
		"counter head out past the end": func(states []instruction) { states[2].out = len(states) },
		"counter head out1 below zero":  func(states []instruction) { states[2].out1 = -1 },
		"jump out past the end":         func(states []instruction) { states[3].out = len(states) },
		"unknown instruction":           func(states []instruction) { states[4].kind = 0 },
	} {
		states := slices.Clone(valid)
		corrupt(states)
		if err := checkTransitions(states, 0); !IsInternal(err) {
			t.Errorf("%s: error = %v, want internal", name, err)
		}
	}
	for _, start := range []int{-1, len(valid)} {
		if err := checkTransitions(valid, start); !IsInternal(err) {
			t.Errorf("start %d: error = %v, want internal", start, err)
		}
	}
}

func TestEpsilonWalkThatReachesACounterHeadIsAnInternalError(t *testing.T) {
	t.Parallel()
	counted := []instruction{
		{kind: instructionCountHead, out: 1, out1: 2},
		{kind: instructionSet, set: singletonSet('a'), out: 0, out1: -1},
		{kind: instructionAccept, out: -1, out1: -1},
	}
	if _, _, err := precomputeClosures(counted, 0); !IsInternal(err) {
		t.Errorf("precomputeClosures error = %v, want internal", err)
	}
	builder := dfaBuilder{states: counted, budget: buildBudget{remaining: fixedCompileLimits.dfaSteps}, entries: fixedCompileLimits.dfaEntries}
	if table := builder.build(0); table != nil || !IsInternal(builder.defect) {
		t.Errorf("dfaBuilder.build = %v, defect %v; want no table and an internal defect", table, builder.defect)
	}
}

func TestCounterFreeMachineOfAtMost64StatesRunsOnBitsets(t *testing.T) {
	t.Parallel()
	var sources []string
	for _, body := range repeatLanguageBodies {
		sources = append(sources, repeatLanguageSources(body)...)
	}
	for _, source := range sources {
		pattern := mustCompileWithoutDFA(t, source)
		if pattern.mode == modeRunLength {
			continue
		}
		wantBitset := pattern.counted == nil && len(pattern.states) <= compactStateLimit
		if got := pattern.mode == modeBitset; got != wantBitset {
			t.Errorf("%q: %d states, counters %t: bitset runner %t, want %t", source, len(pattern.states), pattern.counted != nil, got, wantBitset)
		}
	}
}

func TestRepeatPlanUnrolledCountEqualsUnrolledMachine(t *testing.T) {
	t.Parallel()
	sources := []string{`a`, `(a|b){33000}`, `((ab){2}c){1,40}`, `(a{2,5}|b?){0,7}c*`, `()`, `(|a)`, `a{0}`, `(a{3}){2,}`}
	for _, body := range repeatLanguageBodies {
		sources = append(sources, repeatLanguageSources(body)...)
	}
	for _, source := range sources {
		root := mustParse(t, source)
		c := nfaCompiler{limit: fixedCompileLimits.states}
		if _, err := c.compileRoot(root); err != nil {
			t.Fatalf("compile %q: %v", source, err)
		}
		if got, want := newRepeatPlan(root, 0).unrolled, uint64(len(c.states)); got != want {
			t.Errorf("%q: plan counts %d unrolled states, compiler emits %d", source, got, want)
		}
	}
}

func TestCountedRepeatsBeyondGoLimit(t *testing.T) {
	t.Parallel()
	if !matchEvery(t, `0{1001}`, strings.Repeat("0", 1001)) {
		t.Fatal("exact repeat did not match its count")
	}
	if matchEvery(t, `0{1001}`, strings.Repeat("0", 1000)) {
		t.Fatal("exact repeat matched one fewer")
	}
	if !matchEvery(t, `a{1001,}`, strings.Repeat("a", 2_000)) {
		t.Fatal("open repeat did not match above its minimum")
	}
}

func TestCharacterSetRepeatAboveTheStateBoundCompiles(t *testing.T) {
	t.Parallel()
	for _, source := range []string{`[a-z]{100001}`, `[a-z]{50001}[a-z]{50000}`} {
		for length, want := range map[int]bool{100_000: false, 100_001: true, 100_002: false} {
			if got := matchEvery(t, source, strings.Repeat("q", length)); got != want {
				t.Errorf("%s matched %d letters = %t, want %t", source, length, got, want)
			}
		}
	}
	if !matchEvery(t, `.{0,100001}`, "abc") {
		t.Error("bounded wildcard repeat above the state bound did not match")
	}
}

func TestCountedRepeatIsNotExpanded(t *testing.T) {
	t.Parallel()
	pattern, err := Compile(`a{18446744073709551615}`)
	if err != nil {
		t.Fatalf("huge exact repeat error = %v, want a compiled pattern", err)
	}
	if got := pattern.RetainedBytes(); got > 1024 {
		t.Fatalf("huge exact repeat retains %d bytes, want at most 1024", got)
	}
	if matched, _, err := pattern.Match([]byte("aaa"), MatchOptions{MaxWork: 1 << 20}, new(Scratch)); err != nil || matched {
		t.Fatalf("huge exact repeat matched three characters = %t, %v", matched, err)
	}
	if _, err := Compile(`a{18446744073709551616}`); !IsLimit(err) {
		t.Fatalf("overflowing repeat error = %v, want limit", err)
	}
}
