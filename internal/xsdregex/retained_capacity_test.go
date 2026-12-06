package xsdregex

import (
	"strings"
	"testing"
	"unsafe"
)

func retainedCapacityOracle(p *Pattern) uint64 {
	total := uint64(len(p.source)) + uint64(len(p.literal))
	if p.runLength != nil {
		total += uint64(cap(p.runLength.atoms)) * uint64(unsafe.Sizeof(runLengthAtom{}))
		total += uint64(cap(p.runLength.ascii)) * uint64(unsafe.Sizeof(asciiSet{}))
	}
	total += uint64(cap(p.states)) * uint64(unsafe.Sizeof(instruction{}))
	total += uint64(cap(p.closureBits)) * uint64(unsafe.Sizeof(uint64(0)))
	total += p.retainedRanges * uint64(unsafe.Sizeof(runeRange{}))
	if p.dfa != nil {
		total += uint64(cap(p.dfa.next)+cap(p.dfa.alphabet.pages)) * uint64(unsafe.Sizeof(uint16(0)))
		total += uint64(cap(p.dfa.alphabet.runs)) * uint64(unsafe.Sizeof(uint32(0)))
		total += uint64(unsafe.Sizeof(*p.dfa))
	}
	return total
}

func TestRetainedBytesCoversCapacityOfRetainedSlices(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, source, mode string
		compile            func(testing.TB, string) *Pattern
	}{
		{"literal", `abc`, "literal", mustCompile},
		{"table over ASCII", `(\d{3}-){2}[a-f]{4}`, "dfa", mustCompile},
		{"table with pages", `[\p{L}\p{N}]{1,35}`, "dfa", mustCompile},
		{"run-length", `[A-Z]{2}\d{4}`, "run-length", mustCompileWithoutDFA},
		{"small bitset", `(a|b)*c`, "bitset", mustCompileWithoutDFA},
		{"large NFA", `(a|b){33000}`, "general", mustCompile},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			p := test.compile(t, test.source)
			if got := modeName(p); got != test.mode {
				t.Fatalf("mode = %s, want %s", got, test.mode)
			}
			if got, floor := p.RetainedBytes(), retainedCapacityOracle(p); got < floor {
				t.Fatalf("RetainedBytes = %d, below the capacity of retained slices %d", got, floor)
			}
		})
	}
}

// retainedSliceSlack returns, per retained slice of p, the capacity it holds
// beyond its length.
func retainedSliceSlack(p *Pattern) map[string]int {
	slack := map[string]int{
		"states":      cap(p.states) - len(p.states),
		"closureBits": cap(p.closureBits) - len(p.closureBits),
	}
	if p.runLength != nil {
		slack["runLength.atoms"] = cap(p.runLength.atoms) - len(p.runLength.atoms)
		slack["runLength.ascii"] = cap(p.runLength.ascii) - len(p.runLength.ascii)
	}
	if p.counted != nil {
		slack["counted.counters"] = cap(p.counted.counters) - len(p.counted.counters)
		slack["counted.slots"] = cap(p.counted.slots) - len(p.counted.slots)
	}
	if p.dfa != nil {
		slack["dfa.next"] = cap(p.dfa.next) - len(p.dfa.next)
		slack["dfa.alphabet.runs"] = cap(p.dfa.alphabet.runs) - len(p.dfa.alphabet.runs)
		slack["dfa.alphabet.pages"] = cap(p.dfa.alphabet.pages) - len(p.dfa.alphabet.pages)
	}
	return slack
}

func TestRetainedSlicesCarryNoAppendSlack(t *testing.T) {
	t.Parallel()
	sources := []string{
		`(a|b)*a(a|b){70}`,
		`(a|b){20000}`,
		`(a|ab){1,60}x`,
		`((a|ab){1,60}x){2,9}(c|cd){3,70}`,
		`(a|b)*c`,
		`[a-c]{1,9000}` + strings.Repeat(`[x-z]?`, 37),
		`[a-c]{1,9000}` + strings.Repeat(`[\p{L}x]?`, 37),
		`(\p{L}|\p{N}|[a-f]|\p{Lu}|x)+[0-9]`,
		`[\p{L}\p{N}]{1,35}`,
	}
	for _, body := range repeatLanguageBodies {
		sources = append(sources, repeatLanguageSources(body)...)
	}
	modes := map[string]bool{}
	for _, source := range sources {
		for label, p := range compilations(t, source) {
			modes[modeName(p)] = true
			for slice, extra := range retainedSliceSlack(p) {
				if extra != 0 {
					t.Errorf("%q (%s, runner %s): %s holds %d unused slots", source, label, modeName(p), slice, extra)
				}
			}
		}
	}
	for _, mode := range []string{"dfa", "run-length", "bitset", "general"} {
		if !modes[mode] {
			t.Errorf("no source compiled to the %s runner", mode)
		}
	}
}
