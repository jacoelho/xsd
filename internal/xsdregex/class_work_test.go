package xsdregex

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
)

func parsedSet(t *testing.T, source string) rangeSet {
	t.Helper()
	p := newParser([]rune(source), fixedCompileLimits)
	root, err := p.parse()
	if err != nil || root.kind != nodeSet {
		t.Fatalf("parse(%q) = %v, %v; want one set", source, root, err)
	}
	return root.set
}

func TestClassConstructionIsChargedAndBounded(t *testing.T) {
	t.Parallel()

	if pattern, err := Compile(strings.Repeat(`[\w\W]`, 99_000)); pattern != nil || !IsLimit(err) {
		t.Errorf("Compile of 99,000 classes that each unite \\w and \\W = (%v, %v), want nil and a limit error", pattern != nil, err)
	}

	const classes = 8
	named := uint64(len(parsedSet(t, `\w`).ranges) + len(parsedSet(t, `\W`).ranges))
	if got := mustCompile(t, strings.Repeat(`[\w\W]`, classes)).AnalysisSteps(); got < classes*named {
		t.Errorf("AnalysisSteps() of %d classes that each unite %d ranges = %d, want at least %d", classes, named, got, classes*named)
	}

	const repeats = 64_000
	once := mustCompile(t, `[\w]`).AnalysisSteps()
	repeated := mustCompile(t, "["+strings.Repeat(`\w`, repeats)+"]").AnalysisSteps()
	if repeated > once+4*repeats {
		t.Errorf("AnalysisSteps() of a class naming \\w %d times = %d, want at most %d: a repeated term is merged once", repeats, repeated, once+4*repeats)
	}
}

func TestPositiveShorthandEscapesHoldOnlyXMLCharactersAndBuildNoSet(t *testing.T) {
	t.Parallel()
	for _, source := range []string{`\d`, `\s`, `\w`, `\i`, `\c`, `.`} {
		budget := &buildBudget{remaining: math.MaxUint64}
		if outside := mustSet(subtractSets(parsedSet(t, source), xmlCharacters, budget)); len(outside.ranges) != 0 {
			t.Errorf("%s holds %d ranges of characters that are not XML characters", source, len(outside.ranges))
		}
		if got := setSteps(t, source); got != 0 {
			t.Errorf("%s spends %d set steps, want 0: its set is fixed", source, got)
		}
	}
}

func TestSetStepBoundAdmitsExactlyTheStepsAPatternSpends(t *testing.T) {
	t.Parallel()
	for _, source := range []string{`\D`, `\P{L}`, `[abc]`, `[^a-z]`, `[\w\W]`, `[\p{L}-[a-z]]`, `[\d\d\s\d]`} {
		limits := withoutDFA()
		spent := mustCompileWithoutDFA(t, source).AnalysisSteps()
		if spent == 0 {
			t.Fatalf("%q builds its sets in no step", source)
		}
		limits.setSteps = spent
		if _, err := compileWithLimits(source, limits); err != nil {
			t.Errorf("%q under the %d set steps it spends: %v", source, spent, err)
		}
		limits.setSteps = spent - 1
		_, err := compileWithLimits(source, limits)
		if failure, ok := errors.AsType[*patternError](err); !ok || failure.kind != errorLimit || failure.what != setStepLimitError {
			t.Errorf("%q under %d set steps, one fewer than it spends: error = %v, want the set-step limit", source, spent-1, err)
		}
	}
}

func TestBuiltSetsCarryNoAppendSlack(t *testing.T) {
	t.Parallel()
	for _, source := range []string{`[a-z]`, `\p{L}`, `\P{L}`, `[^\p{L}]`, `[\p{L}\p{N} ]`, `[\w-[a-z]]`, `\D`, `\W`} {
		if set := parsedSet(t, source); cap(set.ranges) != len(set.ranges) {
			t.Errorf("%s holds %d ranges in an array of %d", source, len(set.ranges), cap(set.ranges))
		}
	}
}

func TestEveryDotOfAPatternIsOneSet(t *testing.T) {
	t.Parallel()
	const dots = 1_000
	if pattern := mustCompile(t, strings.Repeat(".a", dots)); pattern.mode != modeDFA {
		t.Errorf("%d dots, each before an a, run on the %s runner, want a table: the alphabet holds one set for every dot", dots, modeName(pattern))
	}
	one, many := mustCompileWithoutDFA(t, "."), mustCompileWithoutDFA(t, strings.Repeat(".", dots))
	if one.AnalysisSteps() != many.AnalysisSteps() || one.retainedRanges != many.retainedRanges {
		t.Errorf("%d dots spend %d set steps and retain %d ranges, one dot %d and %d; want the same", dots, many.AnalysisSteps(), many.retainedRanges, one.AnalysisSteps(), one.retainedRanges)
	}
}

func TestRepeatedClassTermsNameTheSameCharacters(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ repeated, once string }{
		{`[\w\d\w\s\d\w]`, `[\w\d\s]`},
		{`[\p{L}a\p{L}\p{Nd}\p{L}]`, `[a\p{L}\p{Nd}]`},
		{`[^\s\s\S\s]`, `[^\s\S]`},
		{`[\p{IsBasicLatin}\p{IsBasicLatin}-[\d\d]]`, `[\p{IsBasicLatin}-[\d]]`},
	} {
		if got, want := parsedSet(t, test.repeated), parsedSet(t, test.once); !slices.Equal(got.ranges, want.ranges) {
			t.Errorf("%s holds %d ranges, %s holds %d; want the same characters", test.repeated, len(got.ranges), test.once, len(want.ranges))
		}
	}
}
