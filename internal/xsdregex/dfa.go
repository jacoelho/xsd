package xsdregex

import (
	"math/bits"
	"slices"
	"unicode/utf8"
)

// dfa is a deterministic automaton over the classes of its alphabet. A state
// is the offset of its row in next, so a step is one lookup; row zero is the
// dead state, whose entries all lead back to it. States at or above
// acceptFrom accept.
type dfa struct {
	next       []uint16
	alphabet   alphabet
	start      int
	acceptFrom int
}

// match reports whether the automaton accepts input. It charges one unit
// per rune it steps over: all of them, or those up to the one that enters the
// dead state. The charge follows the loop, which the caller's charge for the
// input bytes already bounds.
func (d *dfa) match(input []byte, budget *matchBudget) (bool, error) {
	next := d.next
	state := d.start
	offset, continuation := 0, 0
	for offset < len(input) && state != 0 {
		var class uint8
		if first := input[offset]; first < utf8.RuneSelf {
			class = d.alphabet.ascii[first]
			offset++
		} else {
			value, size := utf8.DecodeRune(input[offset:])
			class = d.alphabet.class(value)
			offset += size
			continuation += size - 1
		}
		state = int(next[state+int(class)])
	}
	if err := budget.step(uint64(offset - continuation)); err != nil {
		return false, err
	}
	return state >= d.acceptFrom, nil
}

// maxDFAEntries is the largest table whose row offsets fit an entry.
const maxDFAEntries = 1 << 16

// An abandoned DFA attempt leaves its checked unrolled graph available
// for a counter-free NFA. A skipped attempt builds no graph.
type dfaAttempt struct {
	table    *dfa
	unrolled compiledNFA
	steps    uint64
}

// compileDFA determinises the pattern's unrolled NFA and returns the steps it
// spent. An absent table with a nil error means the caller compiles another
// matcher.
//
// An NFA of more than limits.dfaStates states, or any NFA when
// limits.dfaEntries exceeds maxDFAEntries, gets no table and spends no step. A started attempt is abandoned when the table would exceed
// limits.dfaEntries entries or construction limits.dfaSteps steps, when
// newClasses or alphabet.index refuses the pattern's sets, or when two rows
// hash alike.
//
// A non-nil error is internal: the NFA compiler refuses root, unrolled
// undercounts its states, or a closure walk reaches a counter head.
func compileDFA(root *node, unrolled uint64, limits compileLimits) (dfaAttempt, error) {
	if unrolled > limits.dfaStates || limits.dfaEntries > maxDFAEntries {
		return dfaAttempt{}, nil
	}
	c := nfaCompiler{limit: limits.dfaStates, states: make([]instruction, 0, unrolled)}
	start, err := c.compileRoot(root)
	if err != nil {
		return dfaAttempt{}, err
	}
	b := dfaBuilder{states: c.states, budget: buildBudget{remaining: limits.dfaSteps}, entries: limits.dfaEntries}
	table := b.build(start)
	if b.defect != nil {
		return dfaAttempt{}, b.defect
	}
	attempt := dfaAttempt{table: table, steps: limits.dfaSteps - b.budget.remaining}
	if table == nil {
		attempt.unrolled = compiledNFA{states: c.states, start: start}
	}
	return attempt, nil
}

type dfaBuilder struct {
	// rows maps the hash of a row's members to the row.
	rows   map[uint64]uint16
	states []instruction
	// setOf maps a set state to its index in the alphabet's set list.
	setOf []int32
	// targetFirst and targets hold, per set state, the set and accept states
	// its match leads to through empty transitions.
	targetFirst []uint32
	targets     []uint32
	// memberFirst and members hold the NFA states of each row.
	memberFirst []uint32
	members     []uint32
	table       []uint16
	// seen marks the states one closure walk visited with its generation.
	seen  []uint32
	stack []int
	// defect holds the internal error that stopped the build, if any.
	defect  error
	classes classes
	budget  buildBudget
	entries uint64
	mark    uint32
}

func (b *dfaBuilder) build(start int) *dfa {
	if !b.buildClasses() || !b.buildTargets() {
		return nil
	}
	// Row zero is the dead state: no members, every entry zero.
	b.rows = make(map[uint64]uint16, len(b.states))
	b.memberFirst = append(make([]uint32, 0, len(b.states)+2), 0, 0)
	b.members = make([]uint32, 0, 2*len(b.states))
	initial, ok := b.closure(nil, start)
	if !ok {
		return nil
	}
	slices.Sort(initial)
	first, ok := b.row(initial)
	if !ok || !b.fill() {
		return nil
	}
	return b.finish(first)
}

func (b *dfaBuilder) buildClasses() bool {
	if !b.budget.spend(len(b.states)) {
		return false
	}
	b.setOf = make([]int32, len(b.states))
	b.seen = make([]uint32, len(b.states))
	indexes := make(map[setKey]int32)
	var sets []rangeSet
	for pc, state := range b.states {
		b.setOf[pc] = -1
		if state.kind != instructionSet || len(state.set.ranges) == 0 {
			continue
		}
		key := setKey{first: &state.set.ranges[0], count: len(state.set.ranges)}
		index, ok := indexes[key]
		if !ok {
			index = int32(len(sets)) //nolint:gosec // Sets are bounded by the state count.
			indexes[key] = index
			sets = append(sets, state.set)
		}
		b.setOf[pc] = index
	}
	var ok bool
	b.classes, ok = newClasses(sets, &b.budget)
	return ok
}

func (b *dfaBuilder) buildTargets() bool {
	b.targetFirst = make([]uint32, len(b.states)+1)
	b.targets = make([]uint32, 0, len(b.states))
	for pc, state := range b.states {
		b.targetFirst[pc] = uint32(len(b.targets)) //nolint:gosec // Targets are bounded by the construction budget.
		if state.kind != instructionSet {
			continue
		}
		var ok bool
		if b.targets, ok = b.closure(b.targets, state.out); !ok {
			return false
		}
	}
	b.targetFirst[len(b.states)] = uint32(len(b.targets)) //nolint:gosec // Targets are bounded by the construction budget.
	return true
}

// closure appends the set and accept states reachable from pc through empty
// transitions, each once. The budget bounds the walks, so mark cannot wrap.
func (b *dfaBuilder) closure(dst []uint32, pc int) ([]uint32, bool) {
	b.mark++
	b.stack = append(b.stack[:0], pc)
	for len(b.stack) != 0 {
		current := b.stack[len(b.stack)-1]
		b.stack = b.stack[:len(b.stack)-1]
		if !b.budget.spend(1) {
			return nil, false
		}
		if b.seen[current] == b.mark {
			continue
		}
		b.seen[current] = b.mark
		switch state := b.states[current]; state.kind {
		case instructionSplit:
			b.stack = append(b.stack, state.out, state.out1)
		case instructionJump:
			b.stack = append(b.stack, state.out)
		case instructionSet, instructionAccept:
			dst = append(dst, uint32(current)) //nolint:gosec // States are bounded by the DFA state limit.
		case instructionCountHead:
			b.defect = errCounterHeadInWalk
			return nil, false
		}
	}
	return dst, true
}

// errCounterHeadInWalk reports a counter head in the machine compileDFA
// determinises, which it compiles without counters.
var errCounterHeadInWalk = &patternError{kind: errorInternal, offset: -1, what: "epsilon walk reached a counter head"}

// FNV-1a parameters (http://www.isthe.com/chongo/tech/comp/fnv/).
const (
	fnvOffset = 14695981039346656037
	fnvPrime  = 1099511628211
)

func hashMembers(members []uint32) uint64 {
	hash := uint64(fnvOffset)
	for _, member := range members {
		hash = (hash ^ uint64(member)) * fnvPrime
	}
	return hash
}

// rowCount returns the rows added so far, the dead row among them.
func (b *dfaBuilder) rowCount() int {
	return len(b.memberFirst) - 1
}

func (b *dfaBuilder) accepts(index int) bool {
	for _, member := range b.members[b.memberFirst[index]:b.memberFirst[index+1]] {
		if b.states[member].kind == instructionAccept {
			return true
		}
	}
	return false
}

// row returns the row whose members are the sorted, distinct NFA states in
// members, adding it when it is new. Two rows whose members hash alike abandon
// the attempt.
func (b *dfaBuilder) row(members []uint32) (uint16, bool) {
	if !b.budget.spend(1 + len(members)) {
		return 0, false
	}
	hash := hashMembers(members)
	if existing, ok := b.rows[hash]; ok {
		return existing, slices.Equal(b.members[b.memberFirst[existing]:b.memberFirst[existing+1]], members)
	}
	index := b.rowCount()
	if uint64(index+1)*uint64(b.classes.count) > b.entries { //nolint:gosec // Row and class counts are non-negative.
		return 0, false
	}
	b.rows[hash] = uint16(index) //nolint:gosec // The entry limit bounds the row count below 1<<16.
	b.members = append(b.members, members...)
	b.memberFirst = append(b.memberFirst, uint32(len(b.members))) //nolint:gosec // Members are bounded by the construction budget.
	return uint16(index), true                                    //nolint:gosec // The entry limit bounds the row count below 1<<16.
}

// fill computes the entries of every row. Computing a row's entries adds the
// rows they lead to, which the loop reaches in turn.
func (b *dfaBuilder) fill() bool {
	width := b.classes.count
	b.table = make([]uint16, width, min(uint64(len(b.states)+1)*uint64(width), b.entries)) //nolint:gosec // State and class counts are non-negative.
	reached := make([][]uint32, width)
	for index := 1; index < b.rowCount(); index++ {
		if !b.reach(index, reached) {
			return false
		}
		for class := range reached {
			entry, ok := b.entry(reached[class])
			if !ok {
				return false
			}
			reached[class] = reached[class][:0]
			b.table = append(b.table, entry)
		}
	}
	return true
}

// reach appends to reached, per class, the states the members of row index
// lead to on a character of that class.
func (b *dfaBuilder) reach(index int, reached [][]uint32) bool {
	for _, member := range b.members[b.memberFirst[index]:b.memberFirst[index+1]] {
		set := b.setOf[member]
		if set < 0 {
			continue
		}
		targets := b.targets[b.targetFirst[member]:b.targetFirst[member+1]]
		if !b.budget.spend(len(targets) * len(b.classes.bySet[set])) {
			return false
		}
		for _, class := range b.classes.bySet[set] {
			reached[class] = append(reached[class], targets...)
		}
	}
	return true
}

// entry returns the row of the states in reached, which it sorts and
// deduplicates in place. No states lead to the dead row.
func (b *dfaBuilder) entry(reached []uint32) (uint16, bool) {
	count := len(reached)
	if count == 0 {
		return 0, true
	}
	if !b.budget.spend(count * bits.Len(uint(count))) {
		return 0, false
	}
	slices.Sort(reached)
	return b.row(slices.Compact(reached))
}

// finish numbers accepting rows last and rewrites entries as row offsets.
// The dead row is not accepting and is the first row, so it keeps offset zero.
func (b *dfaBuilder) finish(first uint16) *dfa {
	width := b.classes.count
	offsets := make([]uint16, b.rowCount())
	position := 0
	for index := range offsets {
		if !b.accepts(index) {
			offsets[index] = uint16(position)
			position += width
		}
	}
	acceptFrom := position
	// Only the dead row owns offset zero. Assign the remaining rows in
	// discovery order so long bounded repeats traverse the table forwards.
	for index := 1; index < len(offsets); index++ {
		if offsets[index] == 0 {
			offsets[index] = uint16(position)
			position += width
		}
	}
	next := make([]uint16, len(b.table))
	for index, offset := range offsets {
		for class := range width {
			next[int(offset)+class] = offsets[b.table[index*width+class]]
		}
	}
	return &dfa{next: next, alphabet: b.classes.alphabet, start: int(offsets[first]), acceptFrom: acceptFrom}
}
