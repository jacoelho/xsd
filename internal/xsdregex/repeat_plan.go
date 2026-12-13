package xsdregex

import (
	"math"
	"math/bits"
)

// repeatPlan chooses which repeats compile to a counter. unrolled is the state
// count of the machine with every repeat unrolled, and planned the state count
// of the machine the plan compiles to, accept state included in both.
//
// A repeat whose body has one non-zero length stays unrolled when its entry
// position is fixed or its count is exact: input position then fixes the
// iteration count, or no count is ever dominated, so unrolled copies keep one
// copy active per entry and skip the counter's step per iteration.
//
// Unrolling every repeat was rejected: a body that can match more than one
// length, such as a|aa or a?, keeps a copy active per reachable iteration, so
// matching costs input length times bound. Rewriting a nullable body's
// repeat as an unbounded one was rejected because a non-nullable body of
// several lengths stays quadratic. Counting every repeat was rejected because
// the counter's step per iteration made fixed-length repeats, which unrolling
// already matches in linear time, 30 to 60 percent slower. Counters are
// linear only where dominance applies: a count below the minimum is never
// dominated, so (a|aa){400,512} can track up to 400 counts per state
// (Holík et al., "Fast Matching of Regular Patterns with Synchronizing
// Counting", FoSSaCS 2023, arXiv:2301.12851).
//
// counted holds exactly the repeats that compile to a counter, each with its
// bounds. A machine whose unrolled form has at most compactStateLimit states
// counts none, so the bitset runner, which holds no counts, still applies.
type repeatPlan struct {
	counted map[*node]counter
	// marked lists the repeats marked counted, in marking order, so a counted
	// repeat can unmark those in its body: counters do not nest.
	marked   []*node
	unrolled uint64
	planned  uint64
}

// newRepeatPlan plans the repeats in this compilation's private syntax tree.
func newRepeatPlan(root *node) repeatPlan {
	var plan repeatPlan
	measureLength(root)
	cost := plan.visit(root, entryFixed)
	plan.unrolled = saturatingAdd(cost.unrolled, 1)
	plan.planned = saturatingAdd(cost.planned, 1)
	if plan.unrolled <= compactStateLimit {
		clear(plan.counted)
		plan.planned = plan.unrolled
	}
	return plan
}

type matchLength struct {
	min, max  uint64
	unbounded bool
}

func measureLength(current *node) matchLength {
	var length matchLength
	switch current.kind {
	case nodeSet:
		length = matchLength{min: 1, max: 1}
	case nodeConcat:
		length = measureConcat(current.children)
	case nodeAlt:
		length = measureAlt(current.children)
	case nodeRepeat:
		body := measureLength(current.body)
		length = matchLength{
			min:       saturatingMul(current.min, body.min),
			max:       saturatingMul(current.max, body.max),
			unbounded: current.unbounded && body.max != 0 || body.unbounded && current.max != 0,
		}
	case nodeEmpty:
	}
	current.variableLength = length.unbounded || length.min != length.max
	current.nullable = length.min == 0
	return length
}

func measureConcat(children []*node) matchLength {
	var total matchLength
	for _, child := range children {
		l := measureLength(child)
		total = matchLength{min: saturatingAdd(total.min, l.min), max: saturatingAdd(total.max, l.max), unbounded: total.unbounded || l.unbounded}
	}
	return total
}

func measureAlt(children []*node) matchLength {
	var total matchLength
	for i, child := range children {
		l := measureLength(child)
		if i == 0 {
			total = l
			continue
		}
		total = matchLength{min: min(total.min, l.min), max: max(total.max, l.max), unbounded: total.unbounded || l.unbounded}
	}
	return total
}

// entryPosition says whether a node always starts at the same input position.
type entryPosition uint8

const (
	entryVaries entryPosition = iota
	entryFixed
)

type planCost struct {
	unrolled uint64
	planned  uint64
}

func (c planCost) add(other planCost) planCost {
	return planCost{unrolled: saturatingAdd(c.unrolled, other.unrolled), planned: saturatingAdd(c.planned, other.planned)}
}

// Counters do not nest, so a counted repeat's body is charged unrolled.
func (p *repeatPlan) visit(current *node, entry entryPosition) planCost {
	switch current.kind {
	case nodeConcat:
		return p.visitConcat(current.children, entry)
	case nodeAlt:
		return p.visitAlt(current.children, entry)
	case nodeRepeat:
		return p.visitRepeat(current, entry)
	case nodeEmpty, nodeSet:
	}
	return planCost{unrolled: 1, planned: 1}
}

func (p *repeatPlan) visitConcat(children []*node, entry entryPosition) planCost {
	var total planCost
	for _, child := range children {
		cost := p.visit(child, entry)
		if child.variableLength {
			entry = entryVaries
		}
		total = total.add(cost)
	}
	return total
}

func (p *repeatPlan) visitAlt(children []*node, entry entryPosition) planCost {
	splits := uint64(len(children)) - 1
	total := planCost{unrolled: splits, planned: splits}
	for _, child := range children {
		total = total.add(p.visit(child, entry))
	}
	return total
}

func (p *repeatPlan) visitRepeat(current *node, entry entryPosition) planCost {
	child := current.body
	// Each unrolled copy of a fixed-length body starts at a fixed offset; a
	// loop or a body of varying length is entered at many positions.
	fixedBody := !child.variableLength && !child.nullable
	bodyEntry := entry
	if current.unbounded || !fixedBody {
		bodyEntry = entryVaries
	}
	inner := len(p.marked)
	body := p.visit(child, bodyEntry)
	cost := planCost{unrolled: repeatStates(current, body.unrolled), planned: repeatStates(current, body.planned)}
	if !countable(current) || fixedBody && (entry == entryFixed || !current.unbounded && current.min == current.max) {
		return cost
	}
	if counted := saturatingAdd(body.unrolled, 1); counted < cost.planned {
		p.count(current, inner)
		cost.planned = counted
	}
	return cost
}

func (p *repeatPlan) count(current *node, inner int) {
	for _, nested := range p.marked[inner:] {
		delete(p.counted, nested)
	}
	p.marked = append(p.marked[:inner], current)
	if p.counted == nil {
		p.counted = make(map[*node]counter)
	}
	p.counted[current] = current.bounds()
}

// bounds gives a counted repeat's counter. A body that matches the empty
// string can pad any run to the minimum, so r{m,n} accepts what r{0,n} does,
// and a zero minimum lets every count be dominated.
func (current *node) bounds() counter {
	minimum := current.min
	if current.body.nullable {
		minimum = 0
	}
	return counter{
		min:       uint32(minimum),
		max:       uint32(min(current.max, uint64(math.MaxUint32))),
		unbounded: current.unbounded,
	}
}

// countable reports whether a repeat iterates more than once, so a counter
// can replace copies of its body.
func countable(current *node) bool {
	if current.unbounded {
		return current.min >= 2
	}
	return current.max >= 2
}

// repeatStates mirrors compileRepeat's unrolled emission for a body of body
// states.
func repeatStates(current *node, body uint64) uint64 {
	required := uint64(1)
	if current.min != 0 {
		required = saturatingMul(current.min, body)
	}
	if current.unbounded {
		return saturatingAdd(required, saturatingAdd(body, 1))
	}
	return saturatingAdd(required, saturatingMul(current.max-current.min, saturatingAdd(body, 1)))
}

func saturatingAdd(a, b uint64) uint64 {
	if sum := a + b; sum >= a {
		return sum
	}
	return math.MaxUint64
}

func saturatingMul(a, b uint64) uint64 {
	high, low := bits.Mul64(a, b)
	if high != 0 {
		return math.MaxUint64
	}
	return low
}
