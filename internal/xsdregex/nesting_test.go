package xsdregex

import (
	"runtime"
	"strings"
	"testing"
)

func compileBytes(t *testing.T, source string) uint64 {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := Compile(source)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("Compile of %d bytes: %v", len(source), err)
	}
	return after.TotalAlloc - before.TotalAlloc
}

func branches(count int) string {
	return strings.TrimSuffix(strings.Repeat("a|", count), "|")
}

func wrapped(depth int, body, closing string) string {
	return strings.Repeat("(", depth) + body + strings.Repeat(closing, depth)
}

// Not parallel: it reads the bytes the process allocates.
func TestNestingDoesNotMultiplyCompileAllocation(t *testing.T) {
	const depth = 1_000
	for _, test := range []struct{ name, nested, shallow string }{
		{
			name:    "atoms in groups each followed by an atom",
			nested:  wrapped(depth, strings.Repeat("a", 20_000), ")b"),
			shallow: strings.Repeat("a", 20_000) + strings.Repeat("b", depth),
		},
		{
			name:    "branches in groups each followed by a branch",
			nested:  wrapped(depth, branches(20_000), ")|b"),
			shallow: branches(20_000) + strings.Repeat("|b", depth),
		},
		{
			name:    "branches in optional groups under the table bounds",
			nested:  wrapped(depth, branches(2_400), ")?"),
			shallow: wrapped(10, branches(2_400), ")?"),
		},
		{
			name:    "branches in optional groups over the table bounds",
			nested:  wrapped(depth, branches(45_000), ")?"),
			shallow: wrapped(10, branches(45_000), ")?"),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			shallow := compileBytes(t, test.shallow)
			if nested := compileBytes(t, test.nested); nested > 2*shallow {
				t.Errorf("Compile allocated %d bytes at depth %d and %d bytes without the depth, want at most twice as many", nested, depth, shallow)
			}
		})
	}
}

func TestRedundantGroupsCompileToTheSameMachine(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ grouped, plain string }{
		{`((ab)c)(d(ef))`, `abcdef`},
		{`((a|b)|c)|(d|(e|f))`, `a|b|c|d|e|f`},
		{`(((a|bc)))`, `a|bc`},
		{`((a|)|b)(()c)`, `(a||b)c`},
		{`((ab)(c|(d|e))){2,3}((f))?`, `(ab(c|d|e)){2,3}f?`},
		{`(((a|b)|c)?)?`, `((a|b|c)?)?`},
		{`((ab){1}c){1}d`, `abcd`},
	} {
		grouped, plain := mustCompileWithoutDFA(t, test.grouped), mustCompileWithoutDFA(t, test.plain)
		if grouped.mode != plain.mode || grouped.literal != plain.literal || grouped.start != plain.start || len(grouped.states) != len(plain.states) {
			t.Errorf("%s and %s compile to different machines: %s with %d states from %d, %s with %d states from %d",
				test.grouped, test.plain, modeName(grouped), len(grouped.states), grouped.start, modeName(plain), len(plain.states), plain.start)
			continue
		}
		for pc, state := range grouped.states {
			other := plain.states[pc]
			if state.kind != other.kind || state.out != other.out || state.out1 != other.out1 || !slicesEqualRanges(state.set, other.set) {
				t.Errorf("%s and %s differ at state %d: %+v and %+v", test.grouped, test.plain, pc, state, other)
				break
			}
		}
	}
}

func slicesEqualRanges(a, b rangeSet) bool {
	if len(a.ranges) != len(b.ranges) {
		return false
	}
	for index, current := range a.ranges {
		if current != b.ranges[index] {
			return false
		}
	}
	return true
}
