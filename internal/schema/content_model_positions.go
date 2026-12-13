package schema

import (
	"slices"

	"github.com/jacoelho/xsd/xsderrors"
)

// dfaBuilder builds the counted source automaton of one content model and
// determinizes it. positions holds the particle of each position: an element,
// a wildcard, or, for a choice without branches, a model particle naming the
// choice (choiceWithoutBranchesNode); emptyChoices reports whether any
// position is one. repeatedGroups counts the repeating groups that enclose
// the particle being built. leafSets is the chunk the next leaf takes its
// sets from.
type dfaBuilder struct {
	c              *contentModelCompiler
	states         dfaStates
	positions      []contentParticle
	rows           []dfaSourceRow
	leafSets       []dfaLeafSets
	key            []byte
	follow         followTable
	limit          int
	repeatedGroups int
	counters       uint32
	emptyChoices   bool
}

const dfaEndPos = -1

// dfaNode is the position-automaton summary of one particle. First holds
// ascending positions: only a tail carries guards and actions, which the
// follow entries composed from it apply to every first position. First, Last
// and Counters are normalized and may be shared with the nodes it was built
// from, so they are never modified in place.
type dfaNode struct {
	First    []int
	Last     []dfaEntry
	Counters []uint32
	Nullable bool
}

type dfaEntry struct {
	Guards  []compiledGuard
	Actions []compiledAction
	Pos     int
}

type compiledGuardKind uint8

const (
	compiledGuardExitMin compiledGuardKind = iota
	compiledGuardLoopMax
)

type compiledGuard struct {
	Slot uint32
	N    uint32
	Kind compiledGuardKind
}

type compiledActionKind uint8

const (
	compiledActionInc compiledActionKind = iota
	compiledActionReset
)

type compiledAction struct {
	Slot uint32
	Kind compiledActionKind
}

// Normalization sorts by position, so the end entries precede all edges.
type dfaSourceRow []dfaStateEntry

func (r dfaSourceRow) split() (accepts, edges []dfaStateEntry) {
	i := 0
	for i < len(r) && r[i].Pos == dfaEndPos {
		i++
	}
	return r[:i:i], r[i:]
}

func (b *dfaBuilder) particle(e dfaStateEntry) contentParticle { return b.positions[e.Pos] }

// Existing follow states cost at most this many steps per edge.
const dfaSourceEdgeSteps = 32

// compile builds the automaton of model, the execution model of id.
func (b *dfaBuilder) compile(id contentModelID, model contentModelNode) (compiledModel, error) {
	if err := b.c.work.spend(1); err != nil {
		return compiledModel{}, err
	}
	root, err := b.groupNode(id, model)
	if err != nil {
		return compiledModel{}, err
	}
	start, err := b.rootStartEntries(root)
	if err != nil {
		return compiledModel{}, err
	}
	if followErr := b.appendRootEndFollows(root.Last); followErr != nil {
		return compiledModel{}, followErr
	}
	if normalizeErr := b.normalizeFollows(); normalizeErr != nil {
		return compiledModel{}, normalizeErr
	}
	startID, err := b.stateID(start)
	if err != nil {
		return compiledModel{}, err
	}
	if err := b.compileSourceRows(); err != nil {
		return compiledModel{}, err
	}
	if err := b.checkUPA(); err != nil {
		return compiledModel{}, err
	}
	return b.compileDeterministicModel(startID)
}

func (b *dfaBuilder) rootStartEntries(root dfaNode) ([]dfaStateEntry, error) {
	start := make([]dfaStateEntry, 0, len(root.First)+1)
	for _, pos := range root.First {
		start = append(start, dfaStateEntry{Pos: pos})
	}
	if !root.Nullable {
		return start, nil
	}
	if err := b.c.work.spend(1); err != nil {
		return nil, err
	}
	return append(start, dfaStateEntry{Pos: dfaEndPos}), nil
}

func (b *dfaBuilder) appendRootEndFollows(last []dfaEntry) error {
	if len(last) == 0 {
		return nil
	}
	end, err := b.follow.addSet([]int{dfaEndPos})
	if err != nil {
		return err
	}
	for _, tail := range last {
		if err := b.c.work.spend(len(tail.Guards) + len(tail.Actions) + 1); err != nil {
			return err
		}
		if err := b.follow.add(tail.Pos, tail.Guards, tail.Actions, end); err != nil {
			return err
		}
	}
	return nil
}

// compileSourceRows admits the states the row of each admitted state leads
// to, charging each row, and builds the rows once every state is admitted. A
// content model that stops at a limit while its states are admitted has
// therefore allocated no row.
func (b *dfaBuilder) compileSourceRows() error {
	count := 0
	var entries []dfaStateEntry
	// Admitting successors grows the key list during this walk.
	state := 0
	for state < len(b.states.keys) {
		if err := b.c.work.spend(1); err != nil {
			return err
		}
		entries = decodeDFAStateKey(entries[:0], b.states.keys[state])
		if err := b.row(entries); err != nil {
			return err
		}
		count += len(entries)
		state++
	}
	b.rows = make([]dfaSourceRow, len(b.states.keys))
	entries = make([]dfaStateEntry, 0, count)
	for state, key := range b.states.keys {
		first := len(entries)
		entries = decodeDFAStateKey(entries, key)
		b.rows[state] = entries[first:len(entries):len(entries)]
	}
	b.states = dfaStates{}
	return nil
}

// row admits each successor. Its input must be separate from follow table
// scratch because admitting a state can overwrite that scratch.
func (b *dfaBuilder) row(entries []dfaStateEntry) error {
	for _, e := range entries {
		if err := b.c.work.spend(b.follow.prefixes[e.Prefix].len() + 1); err != nil {
			return err
		}
		if e.Pos == dfaEndPos {
			continue
		}
		if e.Pos < 0 || e.Pos >= len(b.positions) {
			return xsderrors.InternalInvariant("content model DFA references invalid position", nil)
		}
		if err := b.admitFollowState(e.Pos); err != nil {
			return err
		}
	}
	return nil
}

func (b *dfaBuilder) stateID(entries []dfaStateEntry) (uint32, error) {
	if err := b.spendDFAEntries(entries); err != nil {
		return 0, err
	}
	return b.internState(b.follow.normalize(slices.Clone(entries)))
}

// admitFollowState admits the state of the follow set of pos. The reference
// that creates the follow class admits the set as a state and is charged the
// whole set. A later reference reads the state from the class and costs its
// row one edge, so it is charged the set up to dfaSourceEdgeSteps. States
// are admitted in order of their ids, so which reference creates a class, and
// the step at which a limit is met, depend on the model alone.
func (b *dfaBuilder) admitFollowState(pos int) error {
	ref, err := b.follow.class(pos)
	if err != nil {
		return err
	}
	if !ref.created {
		if spendErr := b.c.work.spend(min(ref.class.charge, dfaSourceEdgeSteps)); spendErr != nil {
			return spendErr
		}
		if !ref.class.state.known {
			return xsderrors.InternalInvariant("content model follow class has no state", nil)
		}
		return nil
	}
	if spendErr := b.c.work.spend(ref.class.charge); spendErr != nil {
		return spendErr
	}
	id, err := b.internState(ref.entries)
	if err != nil {
		return err
	}
	ref.class.state = cachedID{id: id, known: true}
	return nil
}

// internState returns the state of entries, which must be normalized,
// admitting it if it is new. The id of a state is the index of its key in
// b.states.keys.
func (b *dfaBuilder) internState(entries []dfaStateEntry) (uint32, error) {
	b.key = appendDFAStateKey(b.key[:0], entries)
	return b.states.intern(b.key, b.limit)
}

func (b *dfaBuilder) spendDFAEntries(entries []dfaStateEntry) error {
	if err := b.c.work.spend(len(entries) + 1); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := b.c.work.spend(b.follow.prefixes[entry.Prefix].len()); err != nil {
			return err
		}
	}
	return nil
}

func (b *dfaBuilder) modelNode(id contentModelID) (dfaNode, error) {
	if err := b.c.work.spend(1); err != nil {
		return dfaNode{}, err
	}
	model, ok := contentModelByID(b.c.rt.Models, id)
	if !ok {
		return dfaNode{}, xsderrors.InternalInvariant("content model DFA references missing content model", nil)
	}
	return b.groupNode(id, model)
}

func (b *dfaBuilder) groupNode(id contentModelID, model contentModelNode) (dfaNode, error) {
	var (
		node dfaNode
		err  error
	)
	if model.Occurs.Repeats() {
		b.repeatedGroups++
		defer func() { b.repeatedGroups-- }()
	}
	switch model.Kind {
	case modelEmpty:
		return dfaNode{}, xsderrors.InternalInvariant("empty content model reaches automaton construction", nil)
	case modelSequence:
		node, err = b.sequenceNode(model.Particles)
		if err != nil {
			return dfaNode{}, err
		}
	case modelChoice:
		node, err = b.choiceNode(id, model.Particles)
		if err != nil {
			return dfaNode{}, err
		}
	case modelAll:
		return dfaNode{}, xsderrors.InternalInvariant("xs:all content model is nested in a model group", nil)
	default:
		return dfaNode{}, xsderrors.InternalInvariant("content model has unknown kind", nil)
	}
	return b.repeat(node, model.Occurs)
}

// sequenceNode and choiceNode charge each child the lengths of the
// accumulated and child entry sets and of the child's counter set. Leaves
// take positions in particle order, so a child's entries follow every earlier
// sibling's and the union of sibling sets is their concatenation. A repeat
// takes its counter slot after its child is built (repeatMultiple), so a
// child's counters follow every earlier sibling's too and counter sets
// concatenate the same way.
func (b *dfaBuilder) sequenceNode(particles []contentParticle) (dfaNode, error) {
	node := dfaNode{Nullable: true}
	var first dfaSetUnion[int]
	var last dfaSetUnion[dfaEntry]
	var counters dfaSetUnion[uint32]
	for i, particle := range particles {
		leaves := 0
		for b.leafSetsFull() && leaves < leafSetChunk && i+leaves < len(particles) && particles[i+leaves].leaf() {
			leaves++
		}
		child, err := b.particleNode(particle, leaves)
		if err != nil {
			return dfaNode{}, err
		}
		if spendErr := b.c.work.spend(len(node.First) + len(node.Last) + len(child.First) + len(child.Last) + len(child.Counters)); spendErr != nil {
			return dfaNode{}, spendErr
		}
		if err := b.addFollows(node.Last, child.First); err != nil {
			return dfaNode{}, err
		}
		node = concatNode(node, child, &first, &last)
		node.Counters = counters.add(child.Counters)
	}
	return node, nil
}

// concatNode returns the entry sets and nullability of node followed by
// child; first and last accumulate node's entry sets.
func concatNode(node, child dfaNode, first *dfaSetUnion[int], last *dfaSetUnion[dfaEntry]) dfaNode {
	if node.Nullable {
		node.First = first.add(child.First)
	}
	if child.Nullable {
		node.Last = last.add(child.Last)
	} else {
		node.Last = last.reset(child.Last)
	}
	node.Nullable = node.Nullable && child.Nullable
	return node
}

//nolint:gocognit // The run of leaves is counted here, where particleNode charges each particle read; a helper would read the list uncharged.
func (b *dfaBuilder) choiceNode(id contentModelID, particles []contentParticle) (dfaNode, error) {
	var node dfaNode
	var first dfaSetUnion[int]
	var last dfaSetUnion[dfaEntry]
	var counters dfaSetUnion[uint32]
	for i, particle := range particles {
		leaves := 0
		for b.leafSetsFull() && leaves < leafSetChunk && i+leaves < len(particles) && particles[i+leaves].leaf() {
			leaves++
		}
		child, err := b.particleNode(particle, leaves)
		if err != nil {
			return dfaNode{}, err
		}
		if err := b.c.work.spend(len(node.First) + len(node.Last) + len(child.First) + len(child.Last) + len(child.Counters)); err != nil {
			return dfaNode{}, err
		}
		node.First = first.add(child.First)
		node.Last = last.add(child.Last)
		node.Counters = counters.add(child.Counters)
		node.Nullable = node.Nullable || child.Nullable
	}
	if node.Nullable || len(node.First) != 0 {
		return node, nil
	}
	return b.choiceWithoutBranchesNode(id)
}

// choiceWithoutBranchesNode gives a choice without branches a position of its
// own (I-052 of docs/spec/INTERPRETATIONS.md) with a transition of its own
// (dfaTransitionKey). compileDeterministicModel removes its edges before
// validation can take them.
func (b *dfaBuilder) choiceWithoutBranchesNode(id contentModelID) (dfaNode, error) {
	if err := b.c.work.spend(2); err != nil {
		return dfaNode{}, err
	}
	b.emptyChoices = true
	return b.leaf(modelParticle(id, occurrence{Min: 1, Max: 1}), 1), nil
}

// dfaSetUnion accumulates the union of normalized position, entry or counter
// sets, each holding only positions or slots above those of the sets before
// it. It shares the first set until a second joins it, then appends to a
// buffer it owns, so a shared set is never modified. The sets it returns have
// no spare capacity, so appending to one copies it instead of writing into
// the buffer.
type dfaSetUnion[E any] struct {
	elems []E
	owned bool
}

func (u *dfaSetUnion[E]) add(elems []E) []E {
	switch {
	case len(elems) == 0:
	case len(u.elems) == 0:
		u.elems = elems
		u.owned = false
	case !u.owned:
		u.elems = append(make([]E, 0, len(u.elems)+len(elems)), u.elems...)
		u.elems = append(u.elems, elems...)
		u.owned = true
	default:
		u.elems = append(u.elems, elems...)
	}
	return slices.Clip(u.elems)
}

func (u *dfaSetUnion[E]) reset(elems []E) []E {
	u.elems = elems
	u.owned = false
	return slices.Clip(elems)
}

// particleNode builds the node of p. leaves is how many leaves, p first, its
// group makes next, up to leafSetChunk; it is read when p is a leaf that
// finds leafSets full.
func (b *dfaBuilder) particleNode(p contentParticle, leaves int) (dfaNode, error) {
	if err := b.c.work.spend(1); err != nil {
		return dfaNode{}, err
	}
	var node dfaNode
	switch p.Kind {
	case particleElement, particleWildcard:
		if err := b.c.work.spend(2); err != nil {
			return dfaNode{}, err
		}
		node = b.leaf(p, leaves)
	case particleModel:
		child, positioned, err := b.groupParticleNode(p)
		if err != nil || !positioned {
			return child, err
		}
		node = child
	default:
		return dfaNode{}, xsderrors.InternalInvariant("content model particle has unknown kind", nil)
	}
	return b.repeat(node, p.Occurs)
}

// groupParticleNode returns the node of the group p names, before p's
// occurrence applies, and whether that occurrence still applies: a group
// that matches only the empty sequence, and a choice without branches outside
// every repeated group, are complete nodes.
func (b *dfaBuilder) groupParticleNode(p contentParticle) (dfaNode, bool, error) {
	empty, optional, err := b.c.choiceWithoutBranches(p)
	if err != nil {
		return dfaNode{}, false, err
	}
	termless := false
	if !empty {
		termless, err = b.c.groupTermless(p.Model)
	}
	switch {
	case err != nil:
		return dfaNode{}, false, err
	case optional, termless:
		return dfaNode{Nullable: true}, false, nil
	case empty && b.repeatedGroups == 0:
		node, nodeErr := b.choiceWithoutBranchesNode(p.Model)
		return node, false, nodeErr
	}
	node, err := b.particleModelNode(p)
	return node, true, err
}

func (b *dfaBuilder) particleModelNode(p contentParticle) (dfaNode, error) {
	if p.Occurs.Repeats() {
		b.repeatedGroups++
		defer func() { b.repeatedGroups-- }()
	}
	return b.modelNode(p.Model)
}

// leaf gives p a position. When leafSets is full it starts a chunk for
// leaves leaves, this one first.
func (b *dfaBuilder) leaf(p contentParticle, leaves int) dfaNode {
	pos := len(b.positions)
	b.positions = appendDoubling(b.positions, p)
	b.follow.addPosition()
	if b.leafSetsFull() {
		b.leafSets = make([]dfaLeafSets, 0, leaves)
	}
	b.leafSets = append(b.leafSets, dfaLeafSets{last: [1]dfaEntry{{Pos: pos}}, first: [1]int{pos}})
	sets := &b.leafSets[len(b.leafSets)-1]
	return dfaNode{First: sets.first[:], Last: sets.last[:]}
}

func (b *dfaBuilder) leafSetsFull() bool { return len(b.leafSets) == cap(b.leafSets) }

type dfaLeafSets struct {
	last  [1]dfaEntry
	first [1]int
}

// leafSetChunk is the most leaves whose sets share one allocation. A chunk
// is as long as the run of leaf particles that starts at its first leaf, up
// to this many, and every number of dfaLeafSets up to eight fills an
// allocator size class on 32-bit and 64-bit platforms, so the chunks
// allocate the bytes their leaves would one by one.
const leafSetChunk = 8

// leaf reports whether particleNode makes a leaf of p.
func (p contentParticle) leaf() bool {
	return p.Kind == particleElement || p.Kind == particleWildcard
}

// addFollows makes every tail followed by every position of first.
func (b *dfaBuilder) addFollows(tails []dfaEntry, first []int) error {
	if len(tails) == 0 || len(first) == 0 {
		return nil
	}
	set, err := b.follow.addSet(first)
	if err != nil {
		return err
	}
	for _, tail := range tails {
		if err := b.spendFollowPairs(len(tail.Guards)+len(tail.Actions), set); err != nil {
			return err
		}
		if err := b.follow.add(tail.Pos, tail.Guards, tail.Actions, set); err != nil {
			return err
		}
	}
	return nil
}

// spendFollowPairs charges, for each position of set, one step plus prefix,
// the number of guards and actions the tail adds to that follow entry.
func (b *dfaBuilder) spendFollowPairs(prefix int, set uint32) error {
	return b.c.work.spendProduct(b.follow.setLen(set), prefix+1)
}

func (b *dfaBuilder) repeat(child dfaNode, occurs occurrence) (dfaNode, error) {
	if err := b.c.work.spend(1); err != nil {
		return dfaNode{}, err
	}
	if occurs.IsAbsent() {
		return dfaNode{}, xsderrors.InternalInvariant("content model particle or model has no occurrence", nil)
	}
	if !occurs.Repeats() {
		child.Nullable = child.Nullable || occurs.Min == 0
		return child, nil
	}
	return b.repeatMultiple(child, occurs)
}

func (b *dfaBuilder) repeatMultiple(child dfaNode, occurs occurrence) (dfaNode, error) {
	if err := b.c.work.spend(len(child.First) + len(child.Last) + len(child.Counters)); err != nil {
		return dfaNode{}, err
	}
	counter, err := b.repeatCounter(occurs)
	if err != nil {
		return dfaNode{}, err
	}
	last, err := b.repeatLastEntries(child, occurs, counter)
	if err != nil {
		return dfaNode{}, err
	}
	if err := b.addRepeatLoopFollows(child, occurs, counter); err != nil {
		return dfaNode{}, err
	}
	return dfaNode{
		First:    child.First,
		Last:     last,
		Counters: repeatCounterSet(child.Counters, counter),
		Nullable: occurs.Min == 0 || child.Nullable,
	}, nil
}

type dfaRepeatCounter struct {
	slot   uint32
	active bool
}

func (b *dfaBuilder) repeatCounter(occurs occurrence) (dfaRepeatCounter, error) {
	if !repeatNeedsCounter(occurs) {
		return dfaRepeatCounter{}, nil
	}
	slot, err := b.newCounter()
	return dfaRepeatCounter{slot: slot, active: true}, err
}

// repeatCounterSet returns child with the repeat's own counter, whose slot
// is above every slot of child because the repeat takes it after child is
// built.
func repeatCounterSet(child []uint32, counter dfaRepeatCounter) []uint32 {
	if !counter.active {
		return child
	}
	return append(slices.Clip(child), counter.slot)
}

// Repetition preserves the distinct ascending tail positions. The new
// slot follows all child slots, so guards stay in order too.
func (b *dfaBuilder) repeatLastEntries(child dfaNode, occurs occurrence, counter dfaRepeatCounter) ([]dfaEntry, error) {
	if !counter.active {
		return child.Last, nil
	}
	extra := 2
	guarded := occurs.Min > 0 && !child.Nullable
	if guarded {
		extra++
	}
	last := make([]dfaEntry, len(child.Last))
	for i, tail := range child.Last {
		if err := b.c.work.spend(len(tail.Guards) + len(tail.Actions) + extra); err != nil {
			return nil, err
		}
		if guarded {
			tail.Guards = append(slices.Clip(tail.Guards), compiledGuard{Slot: counter.slot, N: occurs.Min, Kind: compiledGuardExitMin})
		}
		tail.Actions = append(slices.Clip(tail.Actions), compiledAction{Slot: counter.slot, Kind: compiledActionInc})
		last[i] = tail
	}
	return last, nil
}

func (b *dfaBuilder) addRepeatLoopFollows(child dfaNode, occurs occurrence, counter dfaRepeatCounter) error {
	if len(child.Last) == 0 || len(child.First) == 0 {
		return nil
	}
	set, err := b.follow.addSet(child.First)
	if err != nil {
		return err
	}
	for _, tail := range child.Last {
		if err := b.addRepeatLoopFollow(tail, set, child.Counters, occurs, counter); err != nil {
			return err
		}
	}
	return nil
}

func (b *dfaBuilder) addRepeatLoopFollow(tail dfaEntry, set uint32, childCounters []uint32, occurs occurrence, counter dfaRepeatCounter) error {
	extraGuards := 0
	if counter.active && !occurs.Unbounded {
		extraGuards = 1
	}
	extraActions := len(childCounters)
	if counter.active {
		extraActions++
	}
	if err := b.spendFollowPairs(len(tail.Guards)+extraGuards+len(tail.Actions)+extraActions, set); err != nil {
		return err
	}
	guards := tail.Guards
	if extraGuards != 0 {
		guards = append(slices.Clip(guards), compiledGuard{Slot: counter.slot, N: occurs.Max, Kind: compiledGuardLoopMax})
	}
	actions := tail.Actions
	if extraActions > 0 {
		actions = append(make([]compiledAction, 0, len(actions)+extraActions), actions...)
		if counter.active {
			actions = append(actions, compiledAction{Slot: counter.slot, Kind: compiledActionInc})
		}
		for _, slot := range childCounters {
			actions = append(actions, compiledAction{Slot: slot, Kind: compiledActionReset})
		}
	}
	return b.follow.add(tail.Pos, guards, actions, set)
}

func repeatNeedsCounter(occurs occurrence) bool {
	if occurs.Min > 1 {
		return true
	}
	return !occurs.Unbounded && occurs.Max > 1
}

func (b *dfaBuilder) newCounter() (uint32, error) {
	if b.counters == ^uint32(0) {
		return 0, xsderrors.New(xsderrors.CodeSchemaLimit, "content model counter limit exceeded", nil)
	}
	slot := b.counters
	b.counters++
	return slot, nil
}

// normalizeFollows charges normalizing every follow set; admitFollowState
// materializes each set when a row first reaches it.
func (b *dfaBuilder) normalizeFollows() error {
	return b.follow.chargeNormalization(b.c.work.spend)
}

func (b *dfaBuilder) checkUPA() error {
	for _, row := range b.rows {
		_, edges := row.split()
		needsCheck, err := particlesNeedUPACheck(b.c, edges, b.particle)
		if err != nil {
			return err
		}
		if !needsCheck {
			continue
		}
		if err := b.checkSourceRowUPA(edges); err != nil {
			return err
		}
	}
	return nil
}

func (b *dfaBuilder) checkSourceRowUPA(source []dfaStateEntry) error {
	edges, err := withoutEmptyChoices(b.c, source, b.particle)
	if err != nil {
		return err
	}
	for i, edge := range edges {
		for j := i + 1; j < len(edges); j++ {
			if err := b.checkSourceEdgePairUPA(edge, edges[j]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *dfaBuilder) checkSourceEdgePairUPA(a, next dfaStateEntry) error {
	if err := b.c.work.spend(1); err != nil {
		return err
	}
	if a.Pos == next.Pos {
		return nil
	}
	particles, overlap, err := b.c.analysis.Overlap(b.particle(a), b.particle(next))
	if err != nil || !overlap {
		return err
	}
	left, right := b.follow.prefixes[a.Prefix].guards, b.follow.prefixes[next.Prefix].guards
	if err := b.c.work.spendProduct(len(left), len(right)); err != nil {
		return err
	}
	if err := b.c.work.spendProduct(len(right), len(left)); err != nil {
		return err
	}
	if complementaryCountingGuards(left, right) || complementaryCountingGuards(right, left) {
		return nil
	}
	return b.c.upaError(particles)
}
