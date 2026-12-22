package schema

import (
	"cmp"
	"encoding/binary"
	"slices"

	"github.com/jacoelho/xsd/xsderrors"
)

// dfaConfig is one configuration of a deterministic state: a state of the
// counted source automaton and the interned values of its counters. Interned
// vectors make a configuration a fixed-size comparable value, so equal
// configurations are equal values.
type dfaConfig struct {
	State    uint32
	Counters dfaCounterVectorID
}

type dfaCounterVectorID uint32

// dfaZeroCounters is interned first by every determinization, so the zero
// configuration value is the start configuration of source state zero.
const dfaZeroCounters dfaCounterVectorID = 0

// dfaConfigKeyBytes is the encoded width of one configuration in a state key:
// the source state and the counter vector ID, little endian.
const dfaConfigKeyBytes = 8

// dfaCounterVectors interns the counter vectors of one determinization. A
// vector is stored once however many configurations hold it.
//
// A vector of width w is new only when an action changed it, so before intern
// stores it, collectConfig has charged a step for its source edge and
// collectEdge w + 1 and at least one per action: at least w + 3 steps. A new
// vector holds its values, a copy of them as its ids key and an ids entry.
// With Go 1.27.3 on darwin/arm64 these held at most 67 live bytes, spare
// slice and map capacity included, at width 1 over 1,024 to 1,048,576 vectors,
// and fewer per step at widths up to 64, so vectors take at most about 17
// live bytes per step; fewer than 1,024 vectors held under 600 KiB in all.
type dfaCounterVectors struct {
	ids    map[string]dfaCounterVectorID
	values []uint32
	key    []byte
	width  int
}

func newDFACounterVectors(width int) (dfaCounterVectors, error) {
	v := dfaCounterVectors{ids: make(map[string]dfaCounterVectorID), width: width}
	if _, err := v.intern(make([]uint32, width)); err != nil {
		return dfaCounterVectors{}, err
	}
	return v, nil
}

func (v *dfaCounterVectors) intern(counters []uint32) (dfaCounterVectorID, error) {
	v.key = v.key[:0]
	for _, counter := range counters {
		v.key = binary.LittleEndian.AppendUint32(v.key, counter)
	}
	if id, ok := v.ids[string(v.key)]; ok {
		return id, nil
	}
	n, err := checkedUint32Index(len(v.ids), "content model DFA counter vector limit exceeded")
	if err != nil {
		return 0, err
	}
	id := dfaCounterVectorID(n)
	v.ids[string(v.key)] = id
	v.values = append(v.values, counters...)
	return id, nil
}

// vector returns the interned counters of id. The result is capped at its
// width, and interning never rewrites stored values, so it stays valid while
// further vectors are interned.
func (v *dfaCounterVectors) vector(id dfaCounterVectorID) []uint32 {
	start := int(id) * v.width
	end := start + v.width
	return v.values[start:end:end]
}

// compareConfigs orders configurations by source state, then by counter
// values. The order is independent of interning order, so a state's
// configurations, and the particle that first reaches each transition term,
// do not depend on which vector was interned first.
func (v *dfaCounterVectors) compareConfigs(a, b dfaConfig) int {
	if n := cmp.Compare(a.State, b.State); n != 0 {
		return n
	}
	if a.Counters == b.Counters {
		return 0
	}
	return slices.Compare(v.vector(a.Counters), v.vector(b.Counters))
}

// dfaTransitionSet is one transition of the row being built: the
// configurations its source edges reach and the source position
// of the first edge that joined it.
type dfaTransitionSet struct {
	Configs []dfaConfig
	Pos     int
	Key     dfaTransitionKey
}

// dfaTransitionKey identifies the transition a source edge joins: its kind
// and the ID of the element declaration or wildcard it references, so the
// edges of one term share a transition, or, for the position of a choice
// without branches, the position, so no two such positions share one.
type dfaTransitionKey struct {
	ID   uint32
	Kind particleKind
}

func (b *dfaBuilder) compileDeterministicModel(start uint32) (compiledModel, error) {
	bounds, boundsErr := b.counterBounds()
	if boundsErr != nil {
		return compiledModel{}, boundsErr
	}
	compilation, err := newDeterministicModelCompilation(b, bounds)
	if err != nil {
		return compiledModel{}, err
	}
	if err := compilation.start(start); err != nil {
		return compiledModel{}, err
	}
	if err := compilation.compileRows(); err != nil {
		return compiledModel{}, err
	}
	rows := compilation.rows
	if err := b.c.checkCompiledRowsUPA(rows); err != nil {
		return compiledModel{}, err
	}
	if b.emptyChoices {
		rows = withoutEmptyChoiceEdges(rows)
	}
	return compiledModel{Kind: compiledModelDFA, Rows: rows}, nil
}

// withoutEmptyChoiceEdges removes, in place, the edges of the positions of
// choices without branches, which no item takes, and the rows only those
// edges reach, renumbering the rest in order. Row zero stays first.
// The removed rows and edges stay charged to the retained budget:
// determinization built them and the Unique Particle Attribution checks read
// them.
func withoutEmptyChoiceEdges(rows []compiledModelRow) []compiledModelRow {
	reached := rowsReachedByItems(rows)
	number := make([]uint32, len(rows))
	var next uint32
	for state := range rows {
		if reached[state] {
			number[state] = next
			next++
		}
	}
	kept := rows[:0]
	for state, row := range rows {
		if !reached[state] {
			continue
		}
		row.Edges = slices.DeleteFunc(row.Edges, func(edge compiledModelEdge) bool {
			return edge.Particle.Kind == particleModel
		})
		for i := range row.Edges {
			row.Edges[i].To = number[row.Edges[i].To]
		}
		kept = append(kept, row)
	}
	clear(rows[len(kept):])
	return kept
}

// rowsReachedByItems reports which rows edges other than those of choices
// without branches reach from row zero.
func rowsReachedByItems(rows []compiledModelRow) []bool {
	reached := make([]bool, len(rows))
	reached[0] = true
	queue := []uint32{0}
	for len(queue) != 0 {
		state := queue[0]
		queue = queue[1:]
		for _, edge := range rows[state].Edges {
			if edge.Particle.Kind != particleModel && !reached[edge.To] {
				reached[edge.To] = true
				queue = append(queue, edge.To)
			}
		}
	}
	return reached
}

// dfaStates interns the states of one construction phase, each in the phase's
// own encoding. The index of a key in discovery order is its state ID.
// Existing states remain usable after the last permitted state has been
// admitted.
type dfaStates struct {
	ids  map[string]uint32
	keys []string
}

func newDFAStates() dfaStates {
	return dfaStates{ids: make(map[string]uint32)}
}

func (s *dfaStates) intern(encoded []byte, limit int) (uint32, error) {
	if id, ok := s.ids[string(encoded)]; ok {
		return id, nil
	}
	if len(s.keys) >= limit {
		return 0, errContentModelStateLimit
	}
	id, err := checkedUint32Index(len(s.keys), "content model DFA state limit exceeded")
	if err != nil {
		return 0, err
	}
	key := string(encoded)
	s.ids[key] = id
	s.keys = appendDoubling(s.keys, key)
	return id, nil
}

// deterministicModelCompilation determinizes one counted source automaton. A
// deterministic state is identified by its key, the encoding of its normalized
// configurations; states.keys[id] is the only stored form of state id's
// configurations. States are discovered in ID order and their rows are built
// in the same order, so states.keys[len(rows):] is the work queue. Row
// construction reuses the scratch fields across rows.
type deterministicModelCompilation struct {
	builder    *dfaBuilder
	states     dfaStates
	groupIndex map[dfaTransitionKey]int
	bounds     dfaCounterBounds
	rows       []compiledModelRow
	configs    []dfaConfig
	groups     []dfaTransitionSet
	counters   []uint32
	key        []byte
	vectors    dfaCounterVectors
}

func newDeterministicModelCompilation(b *dfaBuilder, bounds dfaCounterBounds) (*deterministicModelCompilation, error) {
	vectors, err := newDFACounterVectors(int(b.counters))
	if err != nil {
		return nil, err
	}
	return &deterministicModelCompilation{
		builder:    b,
		states:     newDFAStates(),
		groupIndex: make(map[dfaTransitionKey]int),
		bounds:     bounds,
		vectors:    vectors,
		counters:   make([]uint32, b.counters),
	}, nil
}

// The first state interned is the entry row of every published DFA.
func (c *deterministicModelCompilation) start(start uint32) error {
	if err := c.builder.c.work.spend(int(c.builder.counters)); err != nil {
		return err
	}
	if err := c.builder.spendDFAConfigs(1); err != nil {
		return err
	}
	_, err := c.stateIDNormalized([]dfaConfig{{State: start, Counters: dfaZeroCounters}})
	return err
}

func (c *deterministicModelCompilation) stateIDNormalized(configs []dfaConfig) (uint32, error) {
	if len(configs) > c.builder.limit {
		return 0, errContentModelStateLimit
	}
	c.key = c.key[:0]
	for _, config := range configs {
		c.key = binary.LittleEndian.AppendUint32(c.key, config.State)
		c.key = binary.LittleEndian.AppendUint32(c.key, uint32(config.Counters))
	}
	return c.states.intern(c.key, c.builder.limit)
}

func (c *deterministicModelCompilation) normalize(configs []dfaConfig) []dfaConfig {
	slices.SortFunc(configs, c.vectors.compareConfigs)
	return c.withoutCovered(slices.Compact(configs))
}

// coveringWindow bounds the configurations withoutCovered compares each one
// with, so its work stays a constant factor of the steps spendDFAConfigs
// charged.
const coveringWindow = 16

// withoutCovered removes, in place, configurations another one of their source
// state covers. A count that has reached its repeat's minimum passes the same
// exits as a higher one and admits every repetition the higher one admits, so
// the configuration with the lower count matches whatever the other matches
// and reaches the same positions. A covering configuration sorts first.
// Missing one keeps a redundant configuration: no verdict changes, but a model
// can reach a limit it would otherwise stay under.
func (c *deterministicModelCompilation) withoutCovered(configs []dfaConfig) []dfaConfig {
	kept := configs[:0]
	for _, config := range configs {
		if !c.covered(kept[max(0, len(kept)-coveringWindow):], config) {
			kept = append(kept, config)
		}
	}
	return kept
}

func (c *deterministicModelCompilation) covered(kept []dfaConfig, config dfaConfig) bool {
	return slices.ContainsFunc(kept, func(k dfaConfig) bool {
		return k.State == config.State && c.covers(k.Counters, config.Counters)
	})
}

func (c *deterministicModelCompilation) covers(low, high dfaCounterVectorID) bool {
	lower, higher := c.vectors.vector(low), c.vectors.vector(high)
	for slot, count := range lower {
		if count != higher[slot] && (count > higher[slot] || count < c.bounds.mins[slot]) {
			return false
		}
	}
	return true
}

func (c *deterministicModelCompilation) compileRows() error {
	for len(c.rows) < len(c.states.keys) {
		configs := c.decodeState(c.states.keys[len(c.rows)])
		if err := c.builder.c.work.spend(len(configs) + 1); err != nil {
			return err
		}
		if err := c.builder.c.retained.spend(1); err != nil {
			return err
		}
		row, err := c.deterministicRow(configs)
		if err != nil {
			return err
		}
		c.rows = appendDoubling(c.rows, row)
	}
	return nil
}

func (c *deterministicModelCompilation) decodeState(key string) []dfaConfig {
	c.configs = c.configs[:0]
	data := []byte(key)
	for len(data) > 0 {
		c.configs = append(c.configs, dfaConfig{
			State:    binary.LittleEndian.Uint32(data),
			Counters: dfaCounterVectorID(binary.LittleEndian.Uint32(data[4:])),
		})
		data = data[dfaConfigKeyBytes:]
	}
	return c.configs
}

// Preserve the geometric capacity sequence even when the allocator rounds
// the backing array up. Growing from the rounded capacity can force a
// final oversized allocation just before the state limit.
func appendDoubling[S ~[]E, E any](s S, e E) S {
	if len(s) == cap(s) {
		grown := make(S, len(s), max(4, 2*len(s)))
		copy(grown, s)
		s = grown
	}
	return append(s, e)
}

// deterministicRow builds the row of one state. Its edges are the dominant heap
// term of determinization in the shapes measured, and the budget bounds them:
// each edge is one transition group, and before the group's edge is allocated
// collectConfig has charged a step for the source edge that opened the group,
// collectEdge a step for passing it, and the group count a step for the group.
// An edge is 32 bytes on every supported platform, so live row edges request
// at most 32/3 bytes per step. appendTransition charges at least two more
// steps per edge, so the edges of finished rows request at most 32/5 bytes per
// step; the 32/3 allows for the row in progress when the budget runs out.
// Each row's edges are one exact-capacity allocation, which the Go allocator
// rounds up by at most 40960/32800, about 1.249: the worst case is 1025 edges,
// 32,800 bytes, which exceeds the largest size class and rounds up to whole
// 8 KiB pages. Smaller rows round up by less. Allocated row edges therefore
// take at most about 13.3 bytes per step.
//
// The key of each state this row discovers stays within the same figure. A
// key is 8 bytes per configuration, at most 10 allocated, and before
// stateIDNormalized allocates it, each of its configurations has cost a step
// in collectConfig, one in collectEdge and one in appendTransition's
// spendDFAConfigs, and its group one more each in deterministicRow and
// spendDFAConfigs. A group of k configurations therefore holds at most
// 40 + 10k bytes of edge and key for at least 3k + 2 steps, at most 10 bytes
// per step, so a finished row stays under the 13.3 of a row in progress. The
// states map entry and the keys slot of each state are fixed per state, so
// MaxContentModelStates bounds them.
func (c *deterministicModelCompilation) deterministicRow(configs []dfaConfig) (compiledModelRow, error) {
	var row compiledModelRow
	for _, config := range configs {
		if err := c.collectConfig(&row, config); err != nil {
			return compiledModelRow{}, err
		}
	}
	if err := c.builder.c.work.spend(len(c.groups)); err != nil {
		return compiledModelRow{}, err
	}
	if err := c.builder.c.retained.spend(len(c.groups)); err != nil {
		return compiledModelRow{}, err
	}
	slices.SortFunc(c.groups, func(a, b dfaTransitionSet) int {
		return compareDFATransitionKey(a.Key, b.Key)
	})
	if len(c.groups) != 0 {
		row.Edges = make([]compiledModelEdge, 0, len(c.groups))
	}
	for i := range c.groups {
		if err := c.appendTransition(&row, &c.groups[i]); err != nil {
			return compiledModelRow{}, err
		}
	}
	c.groups = c.groups[:0]
	return row, nil
}

func (c *deterministicModelCompilation) collectConfig(row *compiledModelRow, config dfaConfig) error {
	b := c.builder
	if !validUint32Index(config.State, len(b.rows)) {
		return xsderrors.InternalInvariant("content model DFA state out of range", nil)
	}
	source := b.rows[config.State]
	if err := b.c.work.spend(len(source)); err != nil {
		return err
	}
	counters := c.vectors.vector(config.Counters)
	accepts, edges := source.split()
	if err := b.collectDeterministicAccept(row, accepts, counters, c.bounds.caps); err != nil {
		return err
	}
	for _, edge := range edges {
		if err := c.collectEdge(edge, counters); err != nil {
			return err
		}
	}
	return nil
}

func (b *dfaBuilder) collectDeterministicAccept(row *compiledModelRow, accepts []dfaStateEntry, counters, caps []uint32) error {
	for _, accept := range accepts {
		guards := b.follow.prefixes[accept.Prefix].guards
		if err := b.c.work.spend(len(guards)); err != nil {
			return err
		}
		ok, err := dfaGuardsOK(counters, caps, guards)
		if err != nil {
			return err
		}
		if ok {
			row.Accept = true
			break
		}
	}
	return nil
}

func (c *deterministicModelCompilation) collectEdge(edge dfaStateEntry, counters []uint32) error {
	prefix := c.builder.follow.prefixes[edge.Prefix]
	work := c.builder.c.work
	if err := work.spend(len(prefix.guards)); err != nil {
		return err
	}
	ok, err := dfaGuardsOK(counters, c.bounds.caps, prefix.guards)
	if err != nil || !ok {
		return err
	}
	if err = work.spend(len(counters) + len(prefix.actions) + 1); err != nil {
		return err
	}
	next, err := c.applyActions(counters, prefix.actions)
	if err != nil {
		return err
	}
	group, err := c.group(edge.Pos)
	if err != nil {
		return err
	}
	if group.Pos != edge.Pos {
		if err := c.checkSharedTermUPA(c.builder.positions[group.Pos], c.builder.particle(edge)); err != nil {
			return err
		}
	}
	to, ok := c.builder.follow.state(edge.Pos)
	if !ok {
		return xsderrors.InternalInvariant("content model DFA position has no follow state", nil)
	}
	group.Configs = append(group.Configs, dfaConfig{State: to, Counters: next})
	return nil
}

func (c *deterministicModelCompilation) applyActions(counters []uint32, actions []compiledAction) (dfaCounterVectorID, error) {
	c.counters = append(c.counters[:0], counters...)
	if err := applyDFAActions(c.counters, c.bounds.caps, actions); err != nil {
		return 0, err
	}
	return c.vectors.intern(c.counters)
}

// checkSharedTermUPA reports the Unique Particle Attribution violation of a,
// the particle of a transition, and b, the particle of an edge from another
// position that joins it: one configuration set reaches both positions, and
// they consume the same items. The source rows compare only the positions of
// one source state whose counting guards are not complementary, and the
// determinized rows only transitions of different terms, so two kinds of pair
// are seen only here: positions of two source states that share a term, and
// positions of one source state whose complementary guards both hold under
// different configurations of the set, as in (c{3,}|ref d){2}, ref d?. Edges
// of one position under different counter values share its transition without
// competing.
func (c *deterministicModelCompilation) checkSharedTermUPA(a, b contentParticle) error {
	particles, overlap, err := c.builder.c.analysis.Overlap(a, b)
	if err != nil || !overlap {
		return err
	}
	return c.builder.c.upaError(particles)
}

func (c *deterministicModelCompilation) group(pos int) (*dfaTransitionSet, error) {
	particle := c.builder.positions[pos]
	key, err := dfaTransitionKeyOf(particle, pos)
	if err != nil {
		return nil, err
	}
	// groupIndex is a sparse set over the model's terms. A slot from an
	// earlier row is live only if the current row has filled it with key.
	// Clearing the whole index would charge narrow rows for earlier wide ones.
	if i, ok := c.groupIndex[key]; ok && i < len(c.groups) && c.groups[i].Key == key {
		return &c.groups[i], nil
	}
	i := len(c.groups)
	c.groupIndex[key] = i
	group := dfaTransitionSet{Pos: pos, Key: key}
	if i < cap(c.groups) {
		c.groups = c.groups[:i+1]
		group.Configs = c.groups[i].Configs[:0]
		c.groups[i] = group
	} else {
		c.groups = append(c.groups, group)
	}
	return &c.groups[i], nil
}

func (c *deterministicModelCompilation) appendTransition(row *compiledModelRow, group *dfaTransitionSet) error {
	if err := c.builder.spendDFAConfigs(len(group.Configs)); err != nil {
		return err
	}
	group.Configs = c.normalize(group.Configs)
	to, err := c.stateIDNormalized(group.Configs)
	if err != nil {
		return err
	}
	row.Edges = append(row.Edges, compiledModelEdge{Particle: c.builder.positions[group.Pos], To: to})
	return nil
}

// dfaCounterBounds holds, for each counter slot, the count from which no guard
// tells values apart (caps) and the count from which every exit guard passes
// (mins).
type dfaCounterBounds struct {
	caps []uint32
	mins []uint32
}

func (b *dfaBuilder) counterBounds() (dfaCounterBounds, error) {
	if err := b.c.work.spend(int(b.counters) + len(b.rows) + 1); err != nil {
		return dfaCounterBounds{}, err
	}
	bounds := dfaCounterBounds{caps: make([]uint32, b.counters), mins: make([]uint32, b.counters)}
	for _, row := range b.rows {
		if err := b.addRowCounterBounds(bounds, row); err != nil {
			return dfaCounterBounds{}, err
		}
	}
	return bounds, nil
}

func (b *dfaBuilder) addRowCounterBounds(bounds dfaCounterBounds, row dfaSourceRow) error {
	for _, e := range row {
		guards := b.follow.prefixes[e.Prefix].guards
		if err := b.c.work.spend(len(guards) + 1); err != nil {
			return err
		}
		if err := bounds.add(guards); err != nil {
			return err
		}
	}
	return nil
}

func (b *dfaBuilder) spendDFAConfigs(count int) error {
	if err := b.c.work.spend(count + 1); err != nil {
		return err
	}
	return b.c.work.spendProduct(count, int(b.counters))
}

func (b dfaCounterBounds) add(guards []compiledGuard) error {
	for _, guard := range guards {
		if !validUint32Index(guard.Slot, len(b.caps)) {
			return xsderrors.InternalInvariant("content model DFA guard references invalid counter", nil)
		}
		if guard.N == 0 {
			continue
		}
		b.caps[guard.Slot] = max(b.caps[guard.Slot], guard.N-1)
		if guard.Kind == compiledGuardExitMin {
			b.mins[guard.Slot] = max(b.mins[guard.Slot], guard.N-1)
		}
	}
	return nil
}

func dfaGuardsOK(counters, caps []uint32, guards []compiledGuard) (bool, error) {
	for _, guard := range guards {
		if ok, err := dfaGuardOK(counters, caps, guard); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func dfaGuardOK(counters, caps []uint32, guard compiledGuard) (bool, error) {
	if !validUint32Index(guard.Slot, len(counters)) || !validUint32Index(guard.Slot, len(caps)) {
		return false, xsderrors.InternalInvariant("content model DFA guard references invalid counter", nil)
	}
	count := counters[guard.Slot]
	switch guard.Kind {
	case compiledGuardExitMin:
		return guard.N == 0 || count >= guard.N-1, nil
	case compiledGuardLoopMax:
		return guard.N > 0 && count < guard.N-1, nil
	default:
		return false, xsderrors.InternalInvariant("content model DFA guard kind out of range", nil)
	}
}

func applyDFAActions(counters, caps []uint32, actions []compiledAction) error {
	for _, action := range actions {
		if !validUint32Index(action.Slot, len(counters)) || !validUint32Index(action.Slot, len(caps)) {
			return xsderrors.InternalInvariant("content model DFA action references invalid counter", nil)
		}
		switch action.Kind {
		case compiledActionInc:
			if counters[action.Slot] < caps[action.Slot] {
				counters[action.Slot]++
			}
		case compiledActionReset:
			counters[action.Slot] = 0
		default:
			return xsderrors.InternalInvariant("content model DFA action kind out of range", nil)
		}
	}
	return nil
}

func dfaTransitionKeyOf(p contentParticle, pos int) (dfaTransitionKey, error) {
	switch p.Kind {
	case particleElement:
		return dfaTransitionKey{Kind: p.Kind, ID: uint32(p.Element)}, nil
	case particleWildcard:
		return dfaTransitionKey{Kind: p.Kind, ID: uint32(p.Wildcard)}, nil
	case particleModel:
		id, err := checkedUint32Index(pos, "content model DFA position limit exceeded")
		return dfaTransitionKey{Kind: p.Kind, ID: id}, err
	default:
		return dfaTransitionKey{}, xsderrors.InternalInvariant("content model DFA edge particle has unknown kind", nil)
	}
}

func compareDFATransitionKey(a, b dfaTransitionKey) int {
	if n := cmp.Compare(a.Kind, b.Kind); n != 0 {
		return n
	}
	return cmp.Compare(a.ID, b.ID)
}

func complementaryCountingGuards(loopEdge, exitEdge []compiledGuard) bool {
	for _, loop := range loopEdge {
		if loop.Kind != compiledGuardLoopMax {
			continue
		}
		for _, exit := range exitEdge {
			if exit.Kind == compiledGuardExitMin && exit.Slot == loop.Slot && exit.N == loop.N {
				return true
			}
		}
	}
	return false
}

func compareCompiledGuards(a, b []compiledGuard) int {
	if n := cmp.Compare(len(a), len(b)); n != 0 {
		return n
	}
	return slices.CompareFunc(a, b, compareCompiledGuard)
}

func compareCompiledGuard(a, b compiledGuard) int {
	if n := cmp.Compare(a.Slot, b.Slot); n != 0 {
		return n
	}
	if n := cmp.Compare(a.Kind, b.Kind); n != 0 {
		return n
	}
	return cmp.Compare(a.N, b.N)
}

func compareCompiledActions(a, b []compiledAction) int {
	if n := cmp.Compare(len(a), len(b)); n != 0 {
		return n
	}
	return slices.CompareFunc(a, b, func(x, y compiledAction) int {
		if n := cmp.Compare(x.Slot, y.Slot); n != 0 {
			return n
		}
		return cmp.Compare(x.Kind, y.Kind)
	})
}

// appendDFAStateKey's keys are equal exactly when the normalized entry sets
// are, so a key identifies a DFA state.
func appendDFAStateKey(b []byte, entries []dfaStateEntry) []byte {
	for _, e := range entries {
		b = binary.AppendVarint(b, int64(e.Pos))
		b = binary.AppendUvarint(b, uint64(e.Prefix))
	}
	return b
}

func decodeDFAStateKey(entries []dfaStateEntry, key string) []dfaStateEntry {
	data := []byte(key)
	for len(data) > 0 {
		pos, n := binary.Varint(data)
		data = data[n:]
		prefix, n := binary.Uvarint(data)
		data = data[n:]
		entries = append(entries, dfaStateEntry{
			Pos:    int(pos),
			Prefix: uint32(prefix), //nolint:gosec // The key encodes a uint32 prefix.
		})
	}
	return entries
}
