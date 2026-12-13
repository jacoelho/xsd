package xsdregex

import "math"

type instructionKind uint8

const (
	instructionSet instructionKind = iota + 1
	instructionSplit
	instructionJump
	instructionAccept
	// instructionCountHead holds the number of finished iterations; a thread
	// enters a counted repeat at its head with count zero. It starts
	// another (out, count plus one) while the count is below the maximum and
	// leaves the repeat (out1) once the count reaches the minimum. Body exits
	// lead back to the head, so a body state's count is the iteration it is in.
	instructionCountHead
)

type instruction struct {
	set  rangeSet
	out  int
	out1 int
	kind instructionKind
}

// compactStateLimit is the largest machine the bitset runner takes.
const compactStateLimit = 64

type compiledNFA struct {
	counted      *countedRepeats
	states       []instruction
	closures     [][]int
	startTargets []int
	start        int
}

// countedRepeats holds the tables of a machine with counters. A thread is a
// state and a count, and slots gives each pair its own visit marker.
type countedRepeats struct {
	counters     []counter
	slots        []stateSlots
	trackedSlots int
}

// counter is one counted repeat r{min,max} whose body is compiled once. A
// thread inside it carries the number of finished iterations. Counts at or
// above min that are larger than another count at the same state are
// dominated: the smaller count admits every continuation the larger one does.
// An unbounded counter stores counts above min as min.
type counter struct {
	min       uint32
	max       uint32
	unbounded bool
}

func (c counter) limit() uint32 {
	if c.unbounded {
		return c.min
	}
	return c.max
}

// stateSlots places one state's visit slots: a state outside every counter
// has one slot, a state inside a counter one per count up to its limit.
// Counts at or above dominatedFrom are dominated by smaller ones; it is
// math.MaxUint32 outside counters and in unbounded counters, whose counts
// above the minimum are already stored as the minimum.
type stateSlots struct {
	first         uint32
	dominatedFrom uint32
	counter       int32
}

type counterRegion struct {
	first, end int
	counter    int32
}

// compileNFA builds the Thompson graph; Compile assembles the Pattern.
//
// Rejected: returning a fully initialized Pattern from this helper, because
// its frame stays live during bitset allocation and enlarges that allocation
// call chain; reopen only with evidence of non-increasing stack retention,
// which removing intermediate records and preserving field layout do not give.
func compileNFA(root *node, plan repeatPlan, options compileLimits) (compiledNFA, error) {
	// Admission charges the unrolled size so counted repeats admit exactly the
	// patterns their unrolled form does.
	if plan.unrolled > options.states {
		return compiledNFA{}, &patternError{kind: errorLimit, offset: -1, what: stateLimitError}
	}
	c := nfaCompiler{limit: options.states, counted: plan.counted, states: make([]instruction, 0, plan.planned)}
	start, err := c.compileRoot(root)
	if err != nil {
		return compiledNFA{}, err
	}
	nfa := compiledNFA{states: c.states, start: start}
	if len(c.counters) != 0 {
		slots, tracked := layoutSlots(len(c.states), c.counters, c.regions)
		nfa.counted = &countedRepeats{counters: exactly(c.counters), slots: slots, trackedSlots: tracked}
		return nfa, nil
	}
	// Precomputed closures are only useful to the bitset runner, and the
	// Pattern retains tables derived from them rather than the closures.
	// Larger machines use the bounded on-demand walk and avoid carrying a
	// potentially quadratic derived graph through compilation. The bitset
	// runner holds no counts, so a machine with counters always takes the walk.
	if len(c.states) <= compactStateLimit {
		nfa.closures, nfa.startTargets, err = precomputeClosures(c.states, start)
	}
	return nfa, err
}

type nfaCompiler struct {
	counted  map[*node]counter
	states   []instruction
	counters []counter
	regions  []counterRegion
	// limit is the state bound the caller admitted the repeat plan under. The
	// plan counts at least the states compiled here, so a machine that reaches
	// limit is a defect of the plan, not a property of the pattern.
	limit uint64
}

const stateLimitError = "compiled NFA state count exceeds limit"

// compileRoot compiles the whole pattern, ending in the accept state, and
// returns its start state.
func (c *nfaCompiler) compileRoot(root *node) (int, error) {
	whole, err := c.compile(root)
	if err != nil {
		return 0, err
	}
	accept, err := c.emit(instruction{kind: instructionAccept, out: -1, out1: -1})
	if err != nil {
		return 0, err
	}
	if err := c.patch(whole.exits, accept); err != nil {
		return 0, err
	}
	if err := checkTransitions(c.states, whole.start); err != nil {
		return 0, err
	}
	return whole.start, nil
}

// checkTransitions confirms that the start and every transition of a finished
// machine name one of its states and that every state has a known kind. It is
// the only check of these facts: the closure walks, the DFA builder and the
// matchers index states without bounds checks of their own.
func checkTransitions(states []instruction, start int) error {
	if !namesState(start, states) {
		return &patternError{kind: errorInternal, offset: -1, what: "NFA start names no state"}
	}
	for _, state := range states {
		var named bool
		switch state.kind {
		case instructionSet, instructionJump:
			named = namesState(state.out, states)
		case instructionSplit, instructionCountHead:
			named = namesState(state.out, states) && namesState(state.out1, states)
		case instructionAccept:
			named = true
		}
		if !named {
			return &patternError{kind: errorInternal, offset: -1, what: "NFA transition names no state"}
		}
	}
	return nil
}

func namesState(target int, states []instruction) bool {
	return target >= 0 && target < len(states)
}

func (c *nfaCompiler) emit(instruction instruction) (int, error) {
	if uint64(len(c.states)) >= c.limit {
		return -1, &patternError{kind: errorInternal, offset: -1, what: "NFA has more states than its repeat plan admitted"}
	}
	pc := len(c.states)
	c.states = append(c.states, instruction)
	return pc, nil
}

type fragment struct {
	exits exitList
	start int
}

// exitList lists the transitions of a fragment that have no target yet. The
// list is threaded through the transitions themselves, each holding the link
// to the next until patch gives it a target, so joining two lists is one
// assignment and a fragment allocates nothing (Cox, "Regular Expression
// Matching Can Be Simple And Fast", https://swtch.com/~rsc/regexp/regexp1.html).
//
// first and last name transitions by reference: 2*pc+1 for the out of state
// pc and 2*pc+2 for its out1. Zero is no transition, so the zero exitList is
// empty. An unpatched transition holds -1 minus the reference of the next,
// which is negative, so checkTransitions rejects a machine with a transition
// patch never reached.
type exitList struct {
	first, last int
}

func outOf(pc int) exitList {
	return exitList{first: 2*pc + 1, last: 2*pc + 1}
}

func out1Of(pc int) exitList {
	return exitList{first: 2*pc + 2, last: 2*pc + 2}
}

// transition returns the transition a reference of an exitList names.
func (c *nfaCompiler) transition(reference int) *int {
	state := &c.states[(reference-1)/2]
	if reference%2 == 1 {
		return &state.out
	}
	return &state.out1
}

// join returns the exits of a followed by those of b.
func (c *nfaCompiler) join(a, b exitList) exitList {
	if a.first == 0 {
		return b
	}
	if b.first == 0 {
		return a
	}
	*c.transition(a.last) = -1 - b.first
	return exitList{first: a.first, last: b.last}
}

// patch gives every transition of exits the target, which empties the list.
func (c *nfaCompiler) patch(exits exitList, target int) error {
	for reference := exits.first; reference != 0; {
		if reference < 0 || reference > 2*len(c.states) {
			return &patternError{kind: errorInternal, offset: -1, what: "invalid NFA exit list"}
		}
		transition := c.transition(reference)
		reference = -1 - *transition
		*transition = target
	}
	return nil
}

func (c *nfaCompiler) compile(current *node) (fragment, error) {
	switch current.kind {
	case nodeEmpty:
		return c.compileEmpty()
	case nodeSet:
		return c.compileSet(current.set)
	case nodeConcat:
		return c.compileConcat(current.children)
	case nodeAlt:
		return c.compileAlt(current.children)
	case nodeRepeat:
		return c.compileRepeat(current)
	default:
		return fragment{}, &patternError{kind: errorInternal, offset: -1, what: "invalid AST node"}
	}
}

func (c *nfaCompiler) compileEmpty() (fragment, error) {
	pc, err := c.emit(instruction{kind: instructionJump, out: -1, out1: -1})
	if err != nil {
		return fragment{}, err
	}
	return fragment{start: pc, exits: outOf(pc)}, nil
}

func (c *nfaCompiler) compileSet(set rangeSet) (fragment, error) {
	pc, err := c.emit(instruction{kind: instructionSet, set: set, out: -1, out1: -1})
	if err != nil {
		return fragment{}, err
	}
	return fragment{start: pc, exits: outOf(pc)}, nil
}

func (c *nfaCompiler) compileConcat(children []*node) (fragment, error) {
	result, err := c.compile(children[0])
	if err != nil {
		return fragment{}, err
	}
	for _, child := range children[1:] {
		next, err := c.compile(child)
		if err != nil {
			return fragment{}, err
		}
		if err := c.patch(result.exits, next.start); err != nil {
			return fragment{}, err
		}
		result.exits = next.exits
	}
	return result, nil
}

func (c *nfaCompiler) compileAlt(children []*node) (fragment, error) {
	result, err := c.compile(children[0])
	if err != nil {
		return fragment{}, err
	}
	for _, child := range children[1:] {
		next, err := c.compile(child)
		if err != nil {
			return fragment{}, err
		}
		split, err := c.emit(instruction{kind: instructionSplit, out: result.start, out1: next.start})
		if err != nil {
			return fragment{}, err
		}
		result = fragment{start: split, exits: c.join(result.exits, next.exits)}
	}
	return result, nil
}

func (c *nfaCompiler) compileRepeat(current *node) (fragment, error) {
	child := current.body
	if bounds, ok := c.counted[current]; ok {
		return c.compileCounter(bounds, child)
	}
	result, err := c.compileRequired(child, current.min)
	if err != nil {
		return fragment{}, err
	}
	if current.unbounded {
		return c.compileUnboundedRepeat(result, child)
	}
	return c.compileOptionalRepeats(result, child, current.max-current.min)
}

func (c *nfaCompiler) compileRequired(child *node, minimum uint64) (fragment, error) {
	if minimum == 0 {
		return c.compileEmpty()
	}
	result, err := c.compile(child)
	if err != nil {
		return fragment{}, err
	}
	// Repeat bounds are uint64 so the repeat plan counts an oversized bound in
	// full and its admission rejects the pattern, where a truncated bound
	// would compile.
	for count := uint64(1); count < minimum; count++ {
		next, err := c.compile(child)
		if err != nil {
			return fragment{}, err
		}
		if err := c.patch(result.exits, next.start); err != nil {
			return fragment{}, err
		}
		result.exits = next.exits
	}
	return result, nil
}

// compileRepeatSplit connects incoming edges to a split between the body
// and a skip. The caller decides where the body exits and the skip lead.
func (c *nfaCompiler) compileRepeatSplit(incoming exitList, child *node) (int, exitList, error) {
	body, err := c.compile(child)
	if err != nil {
		return 0, exitList{}, err
	}
	split, err := c.emit(instruction{kind: instructionSplit, out: body.start, out1: -1})
	if err != nil {
		return 0, exitList{}, err
	}
	if err := c.patch(incoming, split); err != nil {
		return 0, exitList{}, err
	}
	return split, body.exits, nil
}

func (c *nfaCompiler) compileUnboundedRepeat(result fragment, child *node) (fragment, error) {
	split, exits, err := c.compileRepeatSplit(result.exits, child)
	if err != nil {
		return fragment{}, err
	}
	if err := c.patch(exits, split); err != nil {
		return fragment{}, err
	}
	result.exits = out1Of(split)
	return result, nil
}

// compileOptionalRepeats nests the optional copies, x(x(x)?)?, so each copy
// is reachable only through the copy before it and every skip edge leaves the
// repeat. Chaining them as x?x?x? lets every later copy start from any
// earlier one, so all optional copies stay active even when the input admits
// one iteration count.
func (c *nfaCompiler) compileOptionalRepeats(result fragment, child *node, optional uint64) (fragment, error) {
	var skips exitList
	for count := uint64(0); count < optional; count++ { //nolint:intrange,modernize // preserve uint64 repeat bounds
		split, exits, err := c.compileRepeatSplit(result.exits, child)
		if err != nil {
			return fragment{}, err
		}
		result.exits = exits
		skips = c.join(skips, out1Of(split))
	}
	result.exits = c.join(skips, result.exits)
	return result, nil
}

// compileCounter emits the head and the body once. Every state from the
// head through the body belongs to the counter.
func (c *nfaCompiler) compileCounter(bounds counter, child *node) (fragment, error) {
	head, err := c.emit(instruction{kind: instructionCountHead, out: -1, out1: -1})
	if err != nil {
		return fragment{}, err
	}
	body, err := c.compile(child)
	if err != nil {
		return fragment{}, err
	}
	if err := c.patch(body.exits, head); err != nil {
		return fragment{}, err
	}
	c.states[head].out = body.start
	id := int32(len(c.counters)) //nolint:gosec // counters are bounded by the state limit.
	c.counters = append(c.counters, bounds)
	c.regions = append(c.regions, counterRegion{first: head, end: len(c.states), counter: id})
	return fragment{start: head, exits: out1Of(head)}, nil
}

// layoutSlots gives each state its visit slots in state order and returns the
// total. A counter with limit L over b body states takes (b+1)*(L+1) slots
// where its unrolled form takes at least b*L states, and counters require
// L >= 2, so the total is at most three times the unrolled state count.
func layoutSlots(stateCount int, counters []counter, regions []counterRegion) ([]stateSlots, int) {
	slots := make([]stateSlots, stateCount)
	for pc := range slots {
		slots[pc] = stateSlots{dominatedFrom: math.MaxUint32, counter: -1}
	}
	for _, region := range regions {
		bounds := counters[region.counter]
		dominatedFrom := uint32(math.MaxUint32)
		if !bounds.unbounded {
			dominatedFrom = bounds.min
		}
		for pc := region.first; pc < region.end; pc++ {
			slots[pc] = stateSlots{dominatedFrom: dominatedFrom, counter: region.counter}
		}
	}
	total := 0
	for pc := range slots {
		slots[pc].first = uint32(total)
		if id := slots[pc].counter; id >= 0 {
			total += int(counters[id].limit()) + 1
		} else {
			total++
		}
	}
	return slots, total
}

// precomputeClosures removes repeated epsilon-graph walks from the hot match
// loop for the small machines used by the bitset runner. Larger machines use
// the bounded on-demand walk instead of retaining a derived graph.
func precomputeClosures(states []instruction, start int) ([][]int, []int, error) {
	seen := make([]uint32, len(states))
	var mark uint32
	startTargets, ok := epsilonTargets(states, start, seen, &mark)
	if !ok {
		return nil, nil, errCounterHeadInWalk
	}
	closures := make([][]int, len(states))
	for pc, instruction := range states {
		if instruction.kind != instructionSet {
			continue
		}
		if closures[pc], ok = epsilonTargets(states, instruction.out, seen, &mark); !ok {
			return nil, nil, errCounterHeadInWalk
		}
	}
	return closures, startTargets, nil
}

func epsilonTargets(states []instruction, start int, seen []uint32, mark *uint32) ([]int, bool) {
	beginEpsilonMark(seen, mark)
	stack := []int{start}
	targets := make([]int, 0, 4)
	for len(stack) != 0 {
		pc, rest := popEpsilonState(stack)
		stack = rest
		if seen[pc] == *mark {
			continue
		}
		seen[pc] = *mark
		if !walkEpsilonState(states[pc], pc, &stack, &targets) {
			return nil, false
		}
	}
	return targets, true
}

func beginEpsilonMark(seen []uint32, mark *uint32) {
	(*mark)++
	if *mark != 0 {
		return
	}
	clear(seen)
	*mark = 1
}

func popEpsilonState(stack []int) (int, []int) {
	last := len(stack) - 1
	return stack[last], stack[:last]
}

// walkEpsilonState pushes the targets of a split or jump and records a set or
// accept state. It reports false for a counter head, which only a machine
// compiled with counters holds and no walk takes.
func walkEpsilonState[T int | uint32](state instruction, pc int, stack *[]int, targets *[]T) bool {
	switch state.kind {
	case instructionSplit:
		*stack = append(*stack, state.out, state.out1)
	case instructionJump:
		*stack = append(*stack, state.out)
	case instructionSet, instructionAccept:
		*targets = append(*targets, T(pc))
	case instructionCountHead:
		return false
	}
	return true
}

// errCounterHeadInWalk reports a counter head in a machine an epsilon walk
// takes: compileDFA compiles without counters, and compileNFA precomputes
// closures only for a machine that has none.
var errCounterHeadInWalk = &patternError{kind: errorInternal, offset: -1, what: "epsilon walk reached a counter head"}

type bitsetNFA struct {
	closureBits []uint64
	startBits   uint64
	acceptBits  uint64
	enabled     bool
}

// buildBitsetNFA returns the tables of the bitset runner for a machine whose
// closures compileNFA precomputed, and none for any other machine.
func buildBitsetNFA(states []instruction, closures [][]int, startTargets []int) bitsetNFA {
	if closures == nil {
		return bitsetNFA{}
	}
	closureBits := make([]uint64, len(states))
	for pc, targets := range closures {
		closureBits[pc] = targetBits(targets)
	}
	return bitsetNFA{enabled: true, closureBits: closureBits, startBits: targetBits(startTargets), acceptBits: buildAcceptBits(states)}
}

// targetBits returns the bits of targets, states of a machine of at most
// compactStateLimit states.
func targetBits(targets []int) uint64 {
	var set uint64
	for _, target := range targets {
		set |= uint64(1) << uint(target)
	}
	return set
}

func buildAcceptBits(states []instruction) uint64 {
	var acceptBits uint64
	for pc, instruction := range states {
		if instruction.kind == instructionAccept {
			acceptBits |= uint64(1) << uint(pc)
		}
	}
	return acceptBits
}
