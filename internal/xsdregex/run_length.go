package xsdregex

import (
	"math"
	"strings"
	"unicode/utf8"
)

// runLengthAtoms returns the atoms of a pattern that is a concatenation of
// character sets and their repeats. It reports false for any other pattern.
// A repeat count has no bound here: the run-length matcher keeps one atom per
// repeat whatever its count.
func runLengthAtoms(root *node) ([]runLengthAtom, bool) {
	var collector runLengthCollector
	if !collector.visit(root) {
		return nil, false
	}
	return collector.atoms, true
}

type runLengthAtom struct {
	set       rangeSet
	min       uint64
	max       uint64
	unbounded bool
}

type runLengthCollector struct {
	atoms []runLengthAtom
}

func (c *runLengthCollector) visit(current *node) bool {
	switch current.kind {
	case nodeEmpty:
		return true
	case nodeSet:
		c.atoms = append(c.atoms, runLengthAtom{set: current.set, min: 1, max: 1})
		return true
	case nodeConcat:
		return c.visitConcat(current.children)
	case nodeAlt:
		return false
	case nodeRepeat:
		return c.visitRepeat(current)
	}
	return false
}

func (c *runLengthCollector) visitConcat(children []*node) bool {
	for _, child := range children {
		if !c.visit(child) {
			return false
		}
	}
	return true
}

func (c *runLengthCollector) visitRepeat(current *node) bool {
	if current.body.kind != nodeSet {
		return false
	}
	c.atoms = append(c.atoms, runLengthAtom{
		set:       current.body.set,
		min:       current.min,
		max:       current.max,
		unbounded: current.unbounded,
	})
	return true
}

func runLengthLiteral(atoms []runLengthAtom) (string, bool) {
	var literal strings.Builder
	for _, atom := range atoms {
		if atom.min != atom.max || atom.unbounded || atom.min > 1 || len(atom.set.ranges) != 1 || atom.set.ranges[0].lo != atom.set.ranges[0].hi {
			return "", false
		}
		literal.WriteRune(atom.set.ranges[0].lo)
	}
	return literal.String(), true
}

// newRunLengthPattern returns the matcher of atoms that are not a literal.
// Compile calls it once it has selected the run-length matcher, so a pattern
// that compiles to a table builds no ASCII sets.
func newRunLengthPattern(atoms []runLengthAtom) *runLengthPattern {
	return &runLengthPattern{atoms: exactly(atoms), fixed: runLengthFixed(atoms), ascii: newASCIISets(atoms)}
}

// runLengthPattern matches a concatenation of character sets and their repeats
// that Compile builds no table for, by run lengths.
//
// A fixed pattern (every atom has equal minimum and maximum counts) is matched
// by one cursor over the atom sets; repetition counts never expand into
// per-position instructions.
type runLengthPattern struct {
	atoms []runLengthAtom
	// ascii holds the ASCII members of each atom's set, one entry per atom.
	// It is nil when every set is one range, which a comparison tests.
	ascii []asciiSet
	fixed bool
}

func runLengthFixed(atoms []runLengthAtom) bool {
	for _, atom := range atoms {
		if atom.unbounded || atom.min != atom.max {
			return false
		}
	}
	return true
}

// newASCIISets returns the ASCII members of each atom's set, or nil when every
// set is one range.
func newASCIISets(atoms []runLengthAtom) []asciiSet {
	multi := false
	for _, atom := range atoms {
		multi = multi || len(atom.set.ranges) != 1
	}
	if !multi {
		return nil
	}
	sets := make([]asciiSet, len(atoms))
	for index, atom := range atoms {
		sets[index] = newASCIISet(atom.set)
	}
	return sets
}

// asciiSet holds the members of a set below utf8.RuneSelf, one bit each.
type asciiSet [2]uint64

func newASCIISet(set rangeSet) asciiSet {
	var members asciiSet
	for _, current := range set.ranges {
		if current.lo >= utf8.RuneSelf {
			break
		}
		for r := current.lo; r <= min(current.hi, utf8.RuneSelf-1); r++ {
			members[r>>6] |= 1 << (r & 63)
		}
	}
	return members
}

// has reports whether r is a member. It requires isASCII(r); masking the word
// index spares the bounds check that requirement makes redundant.
func (s *asciiSet) has(r rune) bool {
	return s[r>>6&1]>>(r&63)&1 != 0
}

func isASCII(r rune) bool {
	return uint32(r) < utf8.RuneSelf //nolint:gosec // A negative rune converts above utf8.RuneSelf, so it is not ASCII.
}

// matchString and matchBytes run with budget already charged for the input
// bytes; they charge the per-row work of the dynamic program on top of it.
func (p *runLengthPattern) matchString(input string, budget *matchBudget, scratch *Scratch) (bool, error) {
	if len(input) <= runLengthStackRunes {
		return p.matchShortInput(runLengthInput{stringInput: input}, budget)
	}
	return p.matchDecodedRunes(scratch.runLength.decodeString(input), budget, &scratch.runLength)
}

func (p *runLengthPattern) matchBytes(input []byte, budget *matchBudget, scratch *Scratch) (bool, error) {
	if len(input) <= runLengthStackRunes {
		return p.matchShortInput(runLengthInput{bytesInput: input, isBytes: true}, budget)
	}
	return p.matchDecodedRunes(scratch.runLength.decodeBytes(input), budget, &scratch.runLength)
}

const (
	runLengthStackRunes  = 128
	runLengthStackStates = 2 * (runLengthStackRunes + 1)
)

// runLengthInput is the runtime-tagged string/byte carrier for the run-length
// matcher's path that decodes onto the stack. Rejected: extending it to all regex loops,
// because matched small-machine and retained-scratch workloads exceeded the allowed
// 3% median CPU loss; representation-specific rune loops keep compiler
// specialization.
type runLengthInput struct {
	stringInput string
	bytesInput  []byte
	isBytes     bool
}

func (p *runLengthPattern) matchShortInput(input runLengthInput, budget *matchBudget) (bool, error) {
	var runes [runLengthStackRunes]rune
	decodedCount := decodeRunLengthInput(input, runes[:])
	if p.fixed {
		return p.matchFixed(runes[:decodedCount], budget)
	}
	var states [runLengthStackStates]bool
	return p.matchRuns(runes[:decodedCount], budget, prepareRunLengthStates(decodedCount, states[:0]))
}

func (p *runLengthPattern) matchDecodedRunes(runes []rune, budget *matchBudget, scratch *runLengthScratch) (bool, error) {
	if p.fixed {
		return p.matchFixed(runes, budget)
	}
	return p.matchRuns(runes, budget, scratch.rows(len(runes)))
}

func (input runLengthInput) length() int {
	if input.isBytes {
		return len(input.bytesInput)
	}
	return len(input.stringInput)
}

func (input runLengthInput) runeAt(offset int) (rune, int) {
	if input.isBytes {
		return utf8.DecodeRune(input.bytesInput[offset:])
	}
	return utf8.DecodeRuneInString(input.stringInput[offset:])
}

// decodeRunLengthInput fills dst, which must hold every rune of input.
func decodeRunLengthInput(input runLengthInput, dst []rune) int {
	count := 0
	for offset := 0; offset < input.length(); {
		value, size := input.runeAt(offset)
		dst[count] = value
		count++
		offset += size
	}
	return count
}

// runLengthScratch is the storage of the run-length matcher that a Scratch keeps
// between matches. A match reads nothing a match before it left there.
type runLengthScratch struct {
	runes  []rune
	states []bool
}

func (s *runLengthScratch) reset(maxRetainedRunes int) {
	s.runes = resetRetained(s.runes, maxRetainedRunes)
	s.states = resetRetained(s.states, retainedStateLimit(maxRetainedRunes))
}

func resetRetained[T any](values []T, maxCapacity int) []T {
	if cap(values) > maxCapacity {
		return nil
	}
	return values[:0]
}

// retainedStateLimit returns the size of the two rows of maxRetainedRunes
// runes. It saturates, so a bound too large to double keeps every row.
func retainedStateLimit(maxRetainedRunes int) int {
	if maxRetainedRunes > (math.MaxInt-2)/2 {
		return math.MaxInt
	}
	return 2 * (maxRetainedRunes + 1)
}

func (s *runLengthScratch) decodeString(input string) []rune {
	runes := s.runes[:0]
	for offset := 0; offset < len(input); {
		value, size := utf8.DecodeRuneInString(input[offset:])
		runes = append(runes, value)
		offset += size
	}
	s.runes = runes
	return runes
}

func (s *runLengthScratch) decodeBytes(input []byte) []rune {
	runes := s.runes[:0]
	for offset := 0; offset < len(input); {
		value, size := utf8.DecodeRune(input[offset:])
		runes = append(runes, value)
		offset += size
	}
	s.runes = runes
	return runes
}

// rows returns the two dynamic-programming rows for runeCount runes, holding
// whatever the match before left in them.
func (s *runLengthScratch) rows(runeCount int) []bool {
	s.states = prepareRunLengthStates(runeCount, s.states)
	return s.states
}

// prepareRunLengthStates sizes the two dynamic-programming rows. The row size is
// bounded by the input length, which the caller has already charged.
func prepareRunLengthStates(runeCount int, states []bool) []bool {
	size := 2 * (runeCount + 1)
	if cap(states) < size {
		return make([]bool, size)
	}
	return states[:size]
}

// matchFixed charges every atom as the run scan does, even when an
// exact-count mismatch could finish without visiting every atom.
func (p *runLengthPattern) matchFixed(runes []rune, budget *matchBudget) (bool, error) {
	state := runLengthMatchState{budget: budget}
	for range p.atoms {
		if err := state.chargeAtom(len(runes) + 1); err != nil {
			return false, err
		}
	}
	return p.matchFixedRunes(runes), nil
}

func (p *runLengthPattern) matchRuns(runes []rune, budget *matchBudget, states []bool) (bool, error) {
	rowSize := len(runes) + 1
	prev, next := states[:rowSize], states[rowSize:]
	clear(prev)
	prev[0] = true
	state := runLengthMatchState{prev: prev, next: next, budget: budget}
	for index := range p.atoms {
		if err := state.advance(p, index, runes, rowSize); err != nil {
			return false, err
		}
	}
	return state.prev[len(runes)], nil
}

func (p *runLengthPattern) matchFixedRunes(runes []rune) bool {
	offset := 0
	for index, atom := range p.atoms {
		if atom.min > uint64(len(runes)-offset) {
			return false
		}
		end := offset + int(atom.min) //nolint:gosec // The comparison bounds min by the remaining int-sized slice.
		if !p.allInSet(index, runes[offset:end]) {
			return false
		}
		offset = end
	}
	return offset == len(runes)
}

func (p *runLengthPattern) allInSet(index int, runes []rune) bool {
	set := p.atoms[index].set
	if len(set.ranges) != 1 {
		members := p.multiRange(index)
		return members.containsAll(runes)
	}
	only := set.ranges[0]
	for _, value := range runes {
		if value < only.lo || value > only.hi {
			return false
		}
	}
	return true
}

// multiRange returns the set of atom index, which is not one range.
func (p *runLengthPattern) multiRange(index int) multiRangeSet {
	return multiRangeSet{ranges: p.atoms[index].set, ascii: p.ascii[index]}
}

// multiRangeSet tests membership of a set that is not one range: an ASCII
// rune by its bit, any other by searching the ranges. Each loop over runes
// spells the test out, because one method holding both branches exceeds the
// compiler's inlining budget and would cost a call per rune.
//
// Rejected: the bits inside runLengthAtom, because an atom of one range, which a
// comparison tests, would retain bits it never reads; inside rangeSet, because every NFA instruction
// holds one and would grow by a third; built per match, because the work
// charged per atom does not cover building them.
type multiRangeSet struct {
	ranges rangeSet
	ascii  asciiSet
}

func (s *multiRangeSet) containsAll(runes []rune) bool {
	for _, r := range runes {
		var member bool
		if isASCII(r) {
			member = s.ascii.has(r)
		} else {
			member = s.ranges.contains(r)
		}
		if !member {
			return false
		}
	}
	return true
}

type runLengthMatchState struct {
	budget *matchBudget
	prev   []bool
	next   []bool
}

func (s *runLengthMatchState) advance(p *runLengthPattern, index int, runes []rune, rowSize int) error {
	// The run scan and sliding-window updates each visit at most one input
	// offset per direction. Charge that bound before doing the work.
	if err := s.chargeAtom(rowSize); err != nil {
		return err
	}
	clear(s.next)
	atom := p.atoms[index]
	if atom.min == 0 {
		copy(s.next, s.prev)
	}
	if minCount, maxCount, ok := runLengthRepeatBounds(atom, len(runes)); ok {
		p.markRuns(index, runes, s.prev, s.next, minCount, maxCount)
	}
	s.prev, s.next = s.next, s.prev
	return nil
}

func (s *runLengthMatchState) chargeAtom(rowSize int) error {
	if uint64(rowSize) > (math.MaxUint64-1)/4 { //nolint:gosec // rowSize is a non-negative slice-derived bound
		return &patternError{kind: errorLimit, offset: -1, what: matchWorkLimitError}
	}
	return s.budget.step(uint64(rowSize)*4 + 1) //nolint:gosec // rowSize is a non-negative slice-derived bound
}

func runLengthRepeatBounds(atom runLengthAtom, runeCount int) (minCount, maxCount int, ok bool) {
	runes := uint64(runeCount) //nolint:gosec // runeCount is a slice length, never negative.
	if atom.min > runes {
		return 0, 0, false
	}
	minRepeat := atom.min
	if minRepeat == 0 {
		minRepeat = 1
	}
	if minRepeat > runes {
		return 0, 0, false
	}
	minCount = int(minRepeat)
	maxCount = runeCount
	if !atom.unbounded && atom.max < runes {
		// The comparison above proves atom.max is representable as an int.
		maxCount = int(atom.max) //nolint:gosec // bounded by maxCount
	}
	return minCount, maxCount, true
}

func (p *runLengthPattern) markRuns(index int, runes []rune, prev, next []bool, minRepeat, maxRepeat int) {
	if set := p.atoms[index].set; len(set.ranges) == 1 {
		markSingleRangeRuns(runes, prev, next, set.ranges[0], minRepeat, maxRepeat)
		return
	}
	markMultiRangeRuns(runes, prev, next, p.multiRange(index), minRepeat, maxRepeat)
}

func markSingleRangeRuns(runes []rune, prev, next []bool, match runeRange, minRepeat, maxRepeat int) {
	start := 0
	for start < len(runes) {
		for start < len(runes) && (runes[start] < match.lo || runes[start] > match.hi) {
			start++
		}
		runStart := start
		for start < len(runes) && match.lo <= runes[start] && runes[start] <= match.hi {
			start++
		}
		markRun(prev, next, atomRun{start: runStart, end: start, minRepeat: minRepeat, maxRepeat: maxRepeat, bounded: maxRepeat < len(runes)})
	}
}

func markMultiRangeRuns(runes []rune, prev, next []bool, set multiRangeSet, minRepeat, maxRepeat int) {
	run := atomRun{start: -1, minRepeat: minRepeat, maxRepeat: maxRepeat, bounded: maxRepeat < len(runes)}
	for index, r := range runes {
		var member bool
		if isASCII(r) {
			member = set.ascii.has(r)
		} else {
			member = set.ranges.contains(r)
		}
		if member == (run.start >= 0) {
			continue
		}
		if member {
			run.start = index
			continue
		}
		run.end = index
		markRun(prev, next, run)
		run.start = -1
	}
	if run.start >= 0 {
		run.end = len(runes)
		markRun(prev, next, run)
	}
}

type atomRun struct {
	start     int
	end       int
	minRepeat int
	maxRepeat int
	bounded   bool
}

func markRun(prev, next []bool, run atomRun) {
	if run.end-run.start < run.minRepeat {
		return
	}
	if run.bounded {
		markBoundedRun(prev, next, run)
		return
	}
	markUnboundedRun(prev, next, run)
}

func markUnboundedRun(prev, next []bool, run atomRun) {
	active := 0
	for pos := run.start + run.minRepeat; pos <= run.end; pos++ {
		if prev[pos-run.minRepeat] {
			active++
		}
		if active > 0 {
			next[pos] = true
		}
	}
}

func markBoundedRun(prev, next []bool, run atomRun) {
	active := 0
	for pos := run.start + run.minRepeat; pos <= run.end; pos++ {
		if prev[pos-run.minRepeat] {
			active++
		}
		remove := pos - run.maxRepeat - 1
		if remove >= run.start && prev[remove] {
			active--
		}
		if active > 0 {
			next[pos] = true
		}
	}
}
