package schema

import (
	"math"
	"slices"
)

// ContentState is the mutable validation state for one compiled content model.
// A DFA model reads state as its row and count as the occurrences of that
// row's counted particle. An xs:all model reads state as the number of its
// terms that have accepted a child and count as the required ones among them.
type ContentState struct {
	model   contentModelID
	state   uint32
	count   uint32
	present bool
}

// hasModel reports whether state references a compiled content model.
func (st ContentState) hasModel() bool {
	return st.present
}

// ContentScratch is the caller-owned all-group occurrence bit storage for one
// content-model operation.
type ContentScratch struct {
	bits   []uint64
	base   int
	length int
}

// NewContentScratch returns an opaque view over caller-owned all-group
// occurrence bits.
func NewContentScratch(bits []uint64, base, length int) ContentScratch {
	return ContentScratch{bits: bits, base: base, length: length}
}

// allSeen reports whether all-group particle i has already matched.
func (s *ContentScratch) allSeen(i int) (seen, valid bool) {
	idx, bit, ok := s.allBit(i)
	if !ok {
		return false, false
	}
	return s.bits[idx]&bit != 0, true
}

func (s *ContentScratch) allBit(i int) (int, uint64, bool) {
	if i < 0 || i/64 >= s.length {
		return 0, 0, false
	}
	idx := s.base + i/64
	if idx < 0 || idx >= len(s.bits) {
		return 0, 0, false
	}
	return idx, uint64(1) << uint(i%64), true
}

// ContentInput identifies a candidate child element for content-model matching.
type ContentInput struct {
	Name       RuntimeName
	HasXSIType bool
}

// ContentMatchKind is the outcome of offering one child element to a content
// model.
type ContentMatchKind uint8

const (
	// ContentMatchInvalid reports invalid published metadata or state.
	ContentMatchInvalid ContentMatchKind = iota
	// ContentMatchNone reports a valid state in which no particle accepts the
	// child.
	ContentMatchNone
	// ContentMatchDeclared selects a concrete element declaration.
	ContentMatchDeclared
	// ContentMatchAssessUndeclared selects wildcard assessment without a declaration.
	ContentMatchAssessUndeclared
	// ContentMatchSkip selects wildcard skip processing.
	ContentMatchSkip
	// ContentMatchStrictMissing records a strict wildcard without a declaration.
	ContentMatchStrictMissing
)

type contentMatch struct {
	element ElementID
	kind    ContentMatchKind
}

// accepted reports whether a particle accepts the child.
func (m contentMatch) accepted() bool {
	return m.kind > ContentMatchNone
}

// ContentCompletionStatus reports whether a content-model state may end.
type ContentCompletionStatus uint8

const (
	// ContentCompletionInvalid reports invalid published metadata or state.
	ContentCompletionInvalid ContentCompletionStatus = iota
	// ContentCompletionIncomplete reports a valid state that may not end.
	ContentCompletionIncomplete
	// ContentCompletionComplete reports a valid state that may end.
	ContentCompletionComplete
)

// contentFrame is the initial validation state for one element frame.
type contentFrame struct {
	state  ContentState
	allLen int
}

type compiledModelRead struct {
	allNames  map[QName]uint32
	Rows      []compiledModelRowRead
	All       []compiledAllTermRead
	Start     uint32
	AllBitLen uint32
	// AllRequired is the number of required terms in All.
	AllRequired uint32
	Kind        compiledModelKind
	Empty       bool
	// tablesDropped marks a root validation cannot enter whose rows or
	// xs:all terms compilation dropped (withoutTables); publication rejects
	// entering it.
	tablesDropped bool
}

// withoutTables returns m without its rows, xs:all terms and name index,
// marked as having dropped them when it had any.
func (m compiledModelRead) withoutTables() compiledModelRead {
	return compiledModelRead{
		Start:         m.Start,
		AllBitLen:     m.AllBitLen,
		Kind:          m.Kind,
		Empty:         m.Empty,
		tablesDropped: len(m.Rows) != 0 || len(m.All) != 0,
	}
}

// compiledModelRowRead has a per-architecture storage ceiling
// (TestCompiledModelRowReadStorageCeiling); optional dispatch metadata must not
// enlarge it. Each published row owns exactly one index variant, named by
// indexKind.
type compiledModelRowRead struct {
	Edges         []compiledModelEdgeRead
	index         publishedDFAIndex
	CountParticle compiledParticleRead
	Min           uint32
	Max           uint32
	Accept        bool
	Counted       bool
	Unbounded     bool
	indexKind     publishedDFAIndexKind
}

type publishedDFAIndexKind uint8

const (
	publishedDFALinear publishedDFAIndexKind = iota
	publishedDFAMap
	publishedDFADense
	// publishedDFARun marks a row whose edges are a window of its model's edge
	// run and whose index is the run's, shared by the run's other indexed
	// rows (dfaRowIndexAnalysis.indexRun).
	publishedDFARun
	// publishedDFARunDense is publishedDFARun with a dense run index.
	publishedDFARunDense
)

// Map data is ordered wildcard positions; dense data is metadata and slots;
// run data is the wildcard count, the ordered wildcard positions and the
// positions of repeated names; dense run data is dense metadata and slots of
// run positions. The row kind owns interpretation, so metadata
// never enters wildcard iteration.
type publishedDFAIndex struct {
	nameToEdge map[QName]uint32
	data       []uint32
}

type compiledModelEdgeRead struct {
	Particle compiledParticleRead
	To       uint32
}

type compiledAllTermRead struct {
	Particle compiledParticleRead
	Required bool
}

type compiledParticleRead struct {
	Element  publishedElementID
	Wildcard WildcardID
	Kind     particleKind
}

// ContentState returns the initial mutable content-model state for the frame.
func (f contentFrame) ContentState() ContentState {
	return f.state
}

// AllBitLen returns the number of all-group bit words required by the frame.
func (f contentFrame) AllBitLen() int {
	return f.allLen
}

// contentFrameForModel returns the frame that enters the content model
// modelID. It reports false for noContentModel: every complex type validation
// can start has a content model, so no frame of a complex type is without one.
func (rt *Schema) contentFrameForModel(modelID contentModelID) (contentFrame, bool) {
	if !validContentModelID(modelID, len(rt.program.CompiledModels)) {
		return contentFrame{}, false
	}
	model := &rt.program.CompiledModels[modelID]
	return contentFrame{
		state:  ContentState{model: modelID, state: model.Start, present: true},
		allLen: int(model.AllBitLen),
	}, true
}

// NextContent offers the child in to the content model st is in and returns
// the assessment its particle selects, with the element of a
// ContentMatchDeclared. A particle that accepts the child advances st and
// marks its all-group term in scratch; any other outcome leaves both as they
// were.
func (rt *Schema) NextContent(st *ContentState, in ContentInput, scratch *ContentScratch) (ContentMatchKind, ElementID) {
	if !st.hasModel() || !validContentModelID(st.model, len(rt.program.CompiledModels)) {
		return ContentMatchInvalid, NoElement
	}
	model := &rt.program.CompiledModels[st.model]
	var match contentMatch
	switch model.Kind {
	case compiledModelAny:
		match = rt.matchPublishedLax(in)
	case compiledModelAll:
		match = rt.nextPublishedAllContent(st, model, in, scratch)
	case compiledModelDFA:
		var next ContentState
		next, match = rt.nextPublishedDFAContent(*st, model, in)
		if match.accepted() {
			*st = next
		}
	case compiledModelEmpty:
		match = noContentMatch()
	default:
		match = invalidContentMatch()
	}
	return match.kind, match.element
}

// CompleteContent reports whether a content state of the published schema may
// end. Its work does not depend on the content model.
func (rt *Schema) CompleteContent(st ContentState) ContentCompletionStatus {
	if !st.hasModel() {
		return ContentCompletionInvalid
	}
	if !validContentModelID(st.model, len(rt.program.CompiledModels)) {
		return ContentCompletionInvalid
	}
	model := &rt.program.CompiledModels[st.model]
	switch model.Kind {
	case compiledModelEmpty, compiledModelAny:
		return ContentCompletionComplete
	case compiledModelAll:
		return completePublishedAllContent(st, model)
	case compiledModelDFA:
		return completePublishedDFAContent(st, model)
	default:
		return ContentCompletionInvalid
	}
}

func (rt *Schema) nextPublishedAllContent(st *ContentState, model *compiledModelRead, in ContentInput, scratch *ContentScratch) contentMatch {
	if model.allNames != nil {
		return rt.nextIndexedAllContent(st, model, in, scratch)
	}
	for i := range model.All {
		word, bit, valid := scratch.allBit(i)
		if !valid {
			return invalidContentMatch()
		}
		if scratch.bits[word]&bit != 0 {
			continue
		}
		term := &model.All[i]
		match := rt.matchPublishedDirectParticle(term.Particle, in)
		if match.kind == ContentMatchNone {
			continue
		}
		if match.accepted() {
			acceptAllTerm(st, scratch, term, word, bit)
		}
		return match
	}
	return noContentMatch()
}

// acceptAllTerm marks term, whose mark is bit of word, and counts it in st, so
// the counts of a state are those of the marks set for it.
func acceptAllTerm(st *ContentState, scratch *ContentScratch, term *compiledAllTermRead, word int, bit uint64) {
	scratch.bits[word] |= bit
	st.state++
	if term.Required {
		st.count++
	}
}

func (rt *Schema) nextIndexedAllContent(st *ContentState, model *compiledModelRead, in ContentInput, scratch *ContentScratch) contentMatch {
	if _, valid := scratch.allSeen(0); !valid {
		return invalidContentMatch()
	}
	if _, valid := scratch.allSeen(len(model.All) - 1); !valid {
		return invalidContentMatch()
	}
	if !in.Name.known {
		return noContentMatch()
	}
	i, found := model.allNames[in.Name.name]
	if !found {
		return noContentMatch()
	}
	word, bit, valid := scratch.allBit(int(i))
	if !valid || !validUint32Index(i, len(model.All)) {
		return invalidContentMatch()
	}
	if scratch.bits[word]&bit != 0 {
		return noContentMatch()
	}
	term := &model.All[i]
	match := rt.matchPublishedDirectParticle(term.Particle, in)
	if match.accepted() {
		acceptAllTerm(st, scratch, term, word, bit)
	}
	return match
}

func completePublishedAllContent(st ContentState, model *compiledModelRead) ContentCompletionStatus {
	complete := model.Empty
	if st.state != 0 {
		complete = st.count == model.AllRequired
	}
	if complete {
		return ContentCompletionComplete
	}
	return ContentCompletionIncomplete
}

func (rt *Schema) nextPublishedDFAContent(st ContentState, model *compiledModelRead, in ContentInput) (ContentState, contentMatch) {
	if !validUint32Index(st.state, len(model.Rows)) {
		return ContentState{}, invalidContentMatch()
	}
	row := &model.Rows[st.state]
	edges := row.Edges
	switch row.indexKind {
	case publishedDFAMap:
		return rt.nextPublishedIndexedDFAContent(st, model, row, row.index, in)
	case publishedDFARun:
		return rt.nextPublishedRunDFAContent(st, model, row, in)
	case publishedDFARunDense:
		edges = row.runDenseCandidate(in.Name)
	case publishedDFADense:
		edges = row.denseCandidate(in.Name)
	case publishedDFALinear:
	}
	return rt.takeFirstPublishedDFAEdge(st, model, edges, in)
}

// denseCandidate returns the edge that name selects through the row's dense
// index, or none.
func (row *compiledModelRowRead) denseCandidate(name RuntimeName) []compiledModelEdgeRead {
	if !name.known {
		return nil
	}
	pos := row.index.denseEdge(name.name)
	if pos < 0 {
		return nil
	}
	return row.Edges[pos : pos+1 : len(row.Edges)]
}

func completePublishedDFAContent(st ContentState, model *compiledModelRead) ContentCompletionStatus {
	if !validUint32Index(st.state, len(model.Rows)) {
		return ContentCompletionInvalid
	}
	row := &model.Rows[st.state]
	if row.Accept && (!row.Counted || st.count >= row.Min) {
		return ContentCompletionComplete
	}
	return ContentCompletionIncomplete
}

func (rt *Schema) nextPublishedIndexedDFAContent(st ContentState, model *compiledModelRead, row *compiledModelRowRead, idx publishedDFAIndex, in ContentInput) (ContentState, contentMatch) {
	candidates := newPublishedDFACandidates(idx, in)
	for {
		pos, ok := candidates.next()
		if !ok {
			return ContentState{}, noContentMatch()
		}
		next, match := rt.takeFirstPublishedDFAEdge(st, model, row.Edges[pos:pos+1:len(row.Edges)], in)
		if match.kind != ContentMatchNone {
			return next, match
		}
	}
}

type publishedDFACandidates struct {
	wildcards []uint32
	element   int
	nextWild  int
}

func newPublishedDFACandidates(idx publishedDFAIndex, in ContentInput) *publishedDFACandidates {
	element := -1
	if in.Name.known {
		if pos, ok := idx.nameToEdge[in.Name.name]; ok {
			element = int(pos)
		}
	}
	return &publishedDFACandidates{wildcards: idx.data, element: element}
}

// runDenseCandidate returns the edge that name selects through the dense
// index of the run that the row's edges are a window of, or none.
func (row *compiledModelRowRead) runDenseCandidate(name RuntimeName) []compiledModelEdgeRead {
	if !name.known {
		return nil
	}
	edge := row.index.denseEdge(name.name) - int(row.Edges[0].To-1)
	if edge < 0 || edge >= len(row.Edges) {
		return nil
	}
	return row.Edges[edge : edge+1]
}

// nextPublishedRunDFAContent dispatches a row whose edges are the run
// positions from start, which its first edge's target follows, to end, which
// is its last edge's target, through its model's run index. Candidates are
// run positions.
func (rt *Schema) nextPublishedRunDFAContent(st ContentState, model *compiledModelRead, row *compiledModelRowRead, in ContentInput) (ContentState, contentMatch) {
	start := row.Edges[0].To - 1
	end := row.Edges[len(row.Edges)-1].To
	data := row.index.data
	wildcards := data[1 : 1+data[0]]
	low, _ := slices.BinarySearch(wildcards, start)
	high, _ := slices.BinarySearch(wildcards, end)
	candidates := publishedDFACandidates{wildcards: wildcards[low:high], element: row.index.runElement(in, start, end)}
	for {
		pos, ok := candidates.next()
		if !ok {
			return ContentState{}, noContentMatch()
		}
		next, match := rt.takeFirstPublishedDFAEdge(st, model, row.Edges[pos-int(start):pos-int(start)+1:len(row.Edges)], in)
		if match.kind != ContentMatchNone {
			return next, match
		}
	}
}

// takeFirstPublishedDFAEdge returns the match that the first of edges to take
// in selects and the state it moves st to. A match that accepts nothing comes
// with a zero state.
func (rt *Schema) takeFirstPublishedDFAEdge(st ContentState, model *compiledModelRead, edges []compiledModelEdgeRead, in ContentInput) (ContentState, contentMatch) {
	for _, edge := range edges {
		match := rt.matchPublishedDirectParticle(edge.Particle, in)
		if match.kind == ContentMatchNone {
			continue
		}
		if match.kind == ContentMatchInvalid {
			return ContentState{}, match
		}
		next, ok := nextPublishedDFAState(st, model, edge)
		if !ok {
			continue
		}
		return next, match
	}
	return ContentState{}, noContentMatch()
}

// runElement returns the run position from start to end of the element edge
// that in's name selects through a run index, or -1.
func (idx publishedDFAIndex) runElement(in ContentInput, start, end uint32) int {
	if !in.Name.known {
		return -1
	}
	value, ok := idx.nameToEdge[in.Name.name]
	if !ok {
		return -1
	}
	pos := value
	if value&publishedRunRepeated != 0 {
		group := idx.data[value&^publishedRunRepeated:]
		positions := group[1 : 1+group[0]]
		i, _ := slices.BinarySearch(positions, start)
		if i == len(positions) {
			return -1
		}
		pos = positions[i]
	}
	if pos < start || pos >= end {
		return -1
	}
	return int(pos)
}

func (c *publishedDFACandidates) next() (int, bool) {
	switch {
	case c.nextWild < len(c.wildcards) && (c.element < 0 || int(c.wildcards[c.nextWild]) < c.element):
		position := int(c.wildcards[c.nextWild])
		c.nextWild++
		return position, true
	case c.element >= 0:
		position := c.element
		c.element = -1
		return position, true
	default:
		return 0, false
	}
}

func (rt *Schema) matchPublishedDirectParticle(p compiledParticleRead, in ContentInput) contentMatch {
	switch p.Kind {
	case particleElement:
		return rt.matchPublishedElementParticle(ElementID(p.Element), in)
	case particleWildcard:
		if !validWildcardID(p.Wildcard, len(rt.program.Wildcards)) {
			return invalidContentMatch()
		}
		return rt.matchPublishedWildcardParticle(rt.program.Wildcards[p.Wildcard], in)
	case particleModel:
		return invalidContentMatch()
	default:
	}
	return invalidContentMatch()
}

func (rt *Schema) matchPublishedElementParticle(element ElementID, in ContentInput) contentMatch {
	name, ok := rt.program.Elements.name(element)
	if !ok {
		return invalidContentMatch()
	}
	if !in.Name.known {
		return noContentMatch()
	}
	if name == in.Name.name {
		return declaredContentMatch(element)
	}
	if member, ok := rt.program.Substitutions.MemberByName(element, in.Name.name); ok {
		return declaredContentMatch(member)
	}
	return noContentMatch()
}

func (rt *Schema) matchPublishedWildcardParticle(w WildcardView, in ContentInput) contentMatch {
	if !w.Allows(in.Name) {
		return noContentMatch()
	}
	switch w.Process() {
	case ProcessStrict:
		return rt.matchPublishedStrictWildcard(in)
	case ProcessSkip:
		return skipContentMatch()
	case ProcessLax:
		return rt.matchPublishedLax(in)
	default:
		return invalidContentMatch()
	}
}

// matchPublishedLax selects the global declaration of the child's name, or
// assessment without a declaration: the lax rule of a lax wildcard and of
// xs:anyType content.
func (rt *Schema) matchPublishedLax(in ContentInput) contentMatch {
	if match, ok := rt.matchPublishedGlobalElement(in); ok {
		return match
	}
	return assessUndeclaredContentMatch()
}

func (rt *Schema) matchPublishedStrictWildcard(in ContentInput) contentMatch {
	if match, ok := rt.matchPublishedGlobalElement(in); ok {
		return match
	}
	if in.HasXSIType {
		return assessUndeclaredContentMatch()
	}
	return strictMissingContentMatch()
}

func (rt *Schema) matchPublishedGlobalElement(in ContentInput) (contentMatch, bool) {
	if !in.Name.known {
		return contentMatch{}, false
	}
	id, ok := rt.program.GlobalElements[in.Name.name]
	if !ok {
		return contentMatch{}, false
	}
	return declaredContentMatch(id), true
}

func invalidContentMatch() contentMatch {
	return contentMatch{element: NoElement, kind: ContentMatchInvalid}
}

func noContentMatch() contentMatch {
	return contentMatch{element: NoElement, kind: ContentMatchNone}
}

func declaredContentMatch(element ElementID) contentMatch {
	return contentMatch{element: element, kind: ContentMatchDeclared}
}

func assessUndeclaredContentMatch() contentMatch {
	return contentMatch{element: NoElement, kind: ContentMatchAssessUndeclared}
}

func skipContentMatch() contentMatch {
	return contentMatch{element: NoElement, kind: ContentMatchSkip}
}

func strictMissingContentMatch() contentMatch {
	return contentMatch{element: NoElement, kind: ContentMatchStrictMissing}
}

func nextPublishedDFAState(st ContentState, model *compiledModelRead, edge compiledModelEdgeRead) (ContentState, bool) {
	to := edge.To
	from := &model.Rows[st.state]
	next := &model.Rows[to]
	var count uint32
	var ok bool
	if from.Counted && to == st.state && edge.Particle == from.CountParticle {
		count, ok = nextPublishedDFASelfCount(st.count, from)
	} else {
		count, ok = nextPublishedDFATransitionCount(st.count, from, next, edge.Particle)
	}
	if !ok {
		return ContentState{}, false
	}
	st.state = to
	st.count = count
	return st, true
}

func nextPublishedDFASelfCount(count uint32, row *compiledModelRowRead) (uint32, bool) {
	if !row.Unbounded && count >= row.Max {
		return 0, false
	}
	if count != math.MaxUint32 {
		count++
	}
	return count, true
}

func nextPublishedDFATransitionCount(
	count uint32,
	from, next *compiledModelRowRead,
	particle compiledParticleRead,
) (uint32, bool) {
	if from.Counted && count < from.Min {
		return 0, false
	}
	if next.Counted && particle == next.CountParticle {
		return 1, true
	}
	return 0, true
}
