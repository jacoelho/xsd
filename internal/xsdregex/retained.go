package xsdregex

// Byte weights estimate retained memory per unit. Each is at least the size of
// the struct it names; retained_weights_test.go asserts that.
const (
	// instructionBytes estimates one instruction (NFA state).
	instructionBytes = 48
	// runLengthAtomBytes estimates one runLengthAtom.
	runLengthAtomBytes = 48
	// asciiSetBytes estimates one asciiSet.
	asciiSetBytes = 16
	// runeRangeBytes estimates one runeRange (two runes).
	runeRangeBytes = 8
	// wordBytes estimates one uint64 of Pattern.closureBits.
	wordBytes = 8
	// patternBytes estimates the fixed Pattern and runLengthPattern overhead.
	patternBytes        = 256
	countedRepeatsBytes = 64
	counterBytes        = 12
	stateSlotsBytes     = 12
	// dfaBytes estimates the fixed dfa overhead, its ASCII classes included.
	dfaBytes = 224
	// dfaEntryBytes estimates one table entry and one alphabet page.
	dfaEntryBytes = 2
	// dfaRunBytes estimates one alphabet run.
	dfaRunBytes = 4
)

// RetainedBytes estimates the memory the compiled machine retains: every
// retained slice is charged by capacity at its weight, since the allocator
// keeps the capacity whatever the length. The DFA table and its alphabet, or
// the instructions or run-length atoms with their ASCII sets, the closure bitsets
// and the counter tables are counted, each distinct character-range backing
// array once, and the source. Every retained derived structure must be counted
// here; a new retained table without a term here escapes admission.
func (p *Pattern) RetainedBytes() uint64 {
	total := uint64(patternBytes) + uint64(len(p.source)) + runeRangeBytes*p.retainedRanges
	switch p.mode {
	case modeDFA:
		return total + dfaBytes + dfaEntryBytes*uint64(cap(p.dfa.next)+cap(p.dfa.alphabet.pages)) +
			dfaRunBytes*uint64(cap(p.dfa.alphabet.runs))
	case modeLiteral:
		return total + uint64(len(p.literal))
	case modeRunLength:
		return total + runLengthAtomBytes*uint64(cap(p.runLength.atoms)) + asciiSetBytes*uint64(cap(p.runLength.ascii))
	case modeBitset, modeGeneral:
		total += instructionBytes * uint64(cap(p.states))
		total += wordBytes * uint64(cap(p.closureBits))
		if p.counted != nil {
			total += countedRepeatsBytes + counterBytes*uint64(cap(p.counted.counters)) +
				stateSlotsBytes*uint64(cap(p.counted.slots))
		}
	}
	return total
}

// exactly returns values in an array of its length. Every slice a Pattern
// retains is built at its length or passes through here, because
// RetainedBytes charges an array by capacity and append leaves slack.
func exactly[T any](values []T) []T {
	if len(values) == cap(values) {
		return values
	}
	exact := make([]T, len(values))
	copy(exact, values)
	return exact
}
