package schema

import (
	"math"
	"slices"
)

// ContentState is the mutable validation state for one compiled content model.
// A DFA model reads state as its row and count as the active particle or
// group count (rowCounter). An xs:all model reads state as the number of its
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
// occurrence bits: length words of bits from base. length must be at least
// the all-group word count the start of the state's content model reports;
// NextContent indexes bits without checking it.
func NewContentScratch(bits []uint64, base, length int) ContentScratch {
	return ContentScratch{bits: bits, base: base, length: length}
}

// allSeen reports whether all-group particle i has already matched, and
// whether i is inside the scratch, for the diagnostic read that checks it.
func (s *ContentScratch) allSeen(i int) (seen, valid bool) {
	if i < 0 || i/64 >= s.length || s.base+i/64 >= len(s.bits) {
		return false, false
	}
	word, bit := s.allBit(i)
	return s.bits[word]&bit != 0, true
}

func (s *ContentScratch) allBit(i int) (int, uint64) {
	return s.base + i/64, uint64(1) << uint(i%64)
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
	// ContentMatchNone reports that no particle accepts the child.
	ContentMatchNone ContentMatchKind = iota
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

type compiledModelRead struct {
	allNames map[QName]uint32
	Rows     []compiledModelRowRead
	All      []compiledAllTermRead
	// AllRequired is the number of required terms in All.
	AllRequired uint32
	Kind        compiledModelKind
	AllOptional bool
	// tablesDropped marks a root validation cannot enter whose rows or
	// xs:all terms compilation dropped (withoutTables); publication rejects
	// entering it.
	tablesDropped bool
}

// withoutTables returns m without its rows, xs:all terms and name index,
// marked as having dropped them when it had any.
func (m compiledModelRead) withoutTables() compiledModelRead {
	return compiledModelRead{
		Kind:          m.Kind,
		tablesDropped: len(m.Rows) != 0 || len(m.All) != 0,
	}
}

// Linear rows have no index. All indexed windows of a run share one
// descriptor, including its dispatch kind.
type compiledModelRowRead struct {
	index     *publishedDFAIndex
	Edges     []compiledModelEdgeRead
	Min       uint32
	Max       uint32
	Accept    bool
	Counter   rowCounter
	Unbounded bool
}

func (row *compiledModelRowRead) indexKind() publishedDFAIndexKind {
	if row.index == nil {
		return publishedDFALinear
	}
	return row.index.kind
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
// run positions. The index kind owns interpretation, so metadata
// never enters wildcard iteration.
type publishedDFAIndex struct {
	nameToEdge map[QName]uint32
	data       []uint32
	kind       publishedDFAIndexKind
}

type compiledModelEdgeRead struct {
	Particle compiledParticleRead
	To       uint32
}

type compiledAllTermRead struct {
	Element  publishedElementID
	Required bool
}

// Exactly one ID is present. Only a wildcard has noPublishedElement.
type compiledParticleRead struct {
	Element  publishedElementID
	Wildcard WildcardID
}

// contentStartOfModel returns the state that enters the published content
// model modelID and the number of all-group bit words that model needs. Every
// complex type validation can start has a content model, so no frame of a
// complex type is without one.
func (rt *Schema) contentStartOfModel(modelID contentModelID) (ContentState, int) {
	model := &rt.program.CompiledModels[modelID]
	return ContentState{model: modelID, present: true}, (len(model.All) + 63) / 64
}

// NextContent offers the child in to the content model st is in and returns
// the assessment its particle selects, with the element of a
// ContentMatchDeclared. A particle that accepts the child advances st and
// marks its all-group term in scratch; any other outcome leaves both as they
// were. st is a state the start of a complex type or an earlier step produced,
// and publication proves every table it reads, so the step indexes them.
func (rt *Schema) NextContent(st *ContentState, in ContentInput, scratch *ContentScratch) (ContentMatchKind, ElementID) {
	model := &rt.program.CompiledModels[st.model]
	var match contentMatch
	switch model.Kind {
	case compiledModelAny:
		match = rt.matchPublishedLax(&in)
	case compiledModelAll:
		match = rt.nextPublishedAllContent(st, model, &in, scratch)
	case compiledModelDFA:
		var next ContentState
		next, match = rt.nextPublishedDFAContent(*st, model, &in)
		if match.accepted() {
			*st = next
		}
	case compiledModelEmpty:
		match = noContentMatch()
	default:
		panic("content model kind is not published")
	}
	return match.kind, match.element
}

// CompleteContent reports whether a content state of the published schema may
// end. Its work does not depend on the content model. st is a state as for
// NextContent.
func (rt *Schema) CompleteContent(st ContentState) bool {
	model := &rt.program.CompiledModels[st.model]
	switch model.Kind {
	case compiledModelEmpty, compiledModelAny:
		return true
	case compiledModelAll:
		return completePublishedAllContent(st, model)
	case compiledModelDFA:
		return completePublishedDFAContent(st, model)
	default:
		panic("content model kind is not published")
	}
}

func (rt *Schema) nextPublishedAllContent(st *ContentState, model *compiledModelRead, in *ContentInput, scratch *ContentScratch) contentMatch {
	start, end := allCandidates(model, in.Name)
	for i := start; i < end; i++ {
		word, bit := scratch.allBit(i)
		if scratch.bits[word]&bit != 0 {
			continue
		}
		term := model.All[i]
		match := rt.matchPublishedElementParticle(ElementID(term.Element), in)
		if match.kind == ContentMatchDeclared {
			scratch.bits[word] |= bit
			st.state++
			if term.Required {
				st.count++
			}
			return match
		}
	}
	return noContentMatch()
}

func allCandidates(model *compiledModelRead, name RuntimeName) (start, end int) {
	if !name.known {
		return 0, 0
	}
	if model.allNames == nil {
		return 0, len(model.All)
	}
	i, found := model.allNames[name.name]
	if !found {
		return 0, 0
	}
	return int(i), int(i) + 1
}

func completePublishedAllContent(st ContentState, model *compiledModelRead) bool {
	return st.count == model.AllRequired || st.state == 0 && model.AllOptional
}

func (rt *Schema) nextPublishedDFAContent(st ContentState, model *compiledModelRead, in *ContentInput) (ContentState, contentMatch) {
	row := &model.Rows[st.state]
	edges := row.Edges
	switch row.indexKind() {
	case publishedDFAMap, publishedDFARun:
		return rt.nextPublishedIndexedDFAContent(st, model, row, in)
	case publishedDFADense, publishedDFARunDense:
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
	if row.index.kind == publishedDFARunDense {
		pos -= int(row.runWindowStart())
		if pos >= len(row.Edges) {
			return nil
		}
	}
	if pos < 0 {
		return nil
	}
	return row.Edges[pos : pos+1 : len(row.Edges)]
}

func completePublishedDFAContent(st ContentState, model *compiledModelRead) bool {
	row := &model.Rows[st.state]
	return row.Accept && (row.Counter == noCounter || st.count >= row.Min)
}

func (rt *Schema) nextPublishedIndexedDFAContent(st ContentState, model *compiledModelRead, row *compiledModelRowRead, in *ContentInput) (ContentState, contentMatch) {
	candidates, start := row.candidates(in)
	for {
		pos, ok := candidates.next()
		if !ok {
			return ContentState{}, noContentMatch()
		}
		pos -= start
		next, match := rt.takeFirstPublishedDFAEdge(st, model, row.Edges[pos:pos+1], in)
		if match.kind != ContentMatchNone {
			return next, match
		}
	}
}

type publishedDFACandidates struct {
	wildcards []uint32
	element   int
}

// Candidates use the index's coordinates. A shared run index restricts
// its positions to the row's window before merging names and wildcards.
func (row *compiledModelRowRead) candidates(in *ContentInput) (publishedDFACandidates, int) {
	idx := row.index
	if idx.kind == publishedDFARun {
		start := row.runWindowStart()
		end := row.Edges[len(row.Edges)-1].To
		wildcards := idx.data[1 : 1+idx.data[0]]
		low, _ := slices.BinarySearch(wildcards, start)
		high, _ := slices.BinarySearch(wildcards, end)
		return publishedDFACandidates{wildcards: wildcards[low:high], element: idx.runElement(in, start, end)}, int(start)
	}
	element := -1
	if in.Name.known {
		if pos, ok := idx.nameToEdge[in.Name.name]; ok {
			element = int(pos)
		}
	}
	return publishedDFACandidates{wildcards: idx.data, element: element}, 0
}

// runWindowStart returns the run position where the window of a row with
// edges starts: the position its first edge's target follows.
func (row *compiledModelRowRead) runWindowStart() uint32 {
	return row.Edges[0].To - 1
}

// takeFirstPublishedDFAEdge returns the match that the first of edges to take
// in selects and the state it moves st to. A match that accepts nothing comes
// with a zero state.
func (rt *Schema) takeFirstPublishedDFAEdge(st ContentState, model *compiledModelRead, edges []compiledModelEdgeRead, in *ContentInput) (ContentState, contentMatch) {
	for i := range edges {
		edge := &edges[i]
		match := rt.matchPublishedDirectParticle(edge.Particle, in)
		if match.kind == ContentMatchNone {
			continue
		}
		next, ok := nextPublishedDFAState(st, model, edge.To)
		if !ok {
			continue
		}
		return next, match
	}
	return ContentState{}, noContentMatch()
}

// runElement returns the run position from start to end of the element edge
// that in's name selects through a run index, or -1.
func (idx *publishedDFAIndex) runElement(in *ContentInput, start, end uint32) int {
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
	case len(c.wildcards) > 0 && (c.element < 0 || int(c.wildcards[0]) < c.element):
		position := int(c.wildcards[0])
		c.wildcards = c.wildcards[1:]
		return position, true
	case c.element >= 0:
		position := c.element
		c.element = -1
		return position, true
	default:
		return 0, false
	}
}

func (rt *Schema) matchPublishedDirectParticle(p compiledParticleRead, in *ContentInput) contentMatch {
	if p.Element == noPublishedElement {
		return rt.matchPublishedWildcardParticle(rt.program.Wildcards[p.Wildcard], in)
	}
	return rt.matchPublishedElementParticle(ElementID(p.Element), in)
}

func (rt *Schema) matchPublishedElementParticle(element ElementID, in *ContentInput) contentMatch {
	if !in.Name.known {
		return noContentMatch()
	}
	if rt.program.Elements.name(element) == in.Name.name {
		return declaredContentMatch(element)
	}
	if !rt.program.Substitutions.hasEffectiveMembers(element) {
		return noContentMatch()
	}
	return rt.matchPublishedSubstitutionMember(element, in.Name.name)
}

func (rt *Schema) matchPublishedSubstitutionMember(head ElementID, name QName) contentMatch {
	if member, ok := rt.program.Substitutions.MemberByName(head, name); ok {
		return declaredContentMatch(member)
	}
	return noContentMatch()
}

func (rt *Schema) matchPublishedWildcardParticle(w WildcardView, in *ContentInput) contentMatch {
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
		panic("published wildcard process mode is unknown")
	}
}

// matchPublishedLax selects the global declaration of the child's name, or
// assessment without a declaration: the lax rule of a lax wildcard and of
// xs:anyType content.
func (rt *Schema) matchPublishedLax(in *ContentInput) contentMatch {
	if id, ok := rt.LookupGlobalElement(in.Name); ok {
		return declaredContentMatch(id)
	}
	return assessUndeclaredContentMatch()
}

func (rt *Schema) matchPublishedStrictWildcard(in *ContentInput) contentMatch {
	if id, ok := rt.LookupGlobalElement(in.Name); ok {
		return declaredContentMatch(id)
	}
	if in.HasXSIType {
		return assessUndeclaredContentMatch()
	}
	return strictMissingContentMatch()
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

func nextPublishedDFAState(st ContentState, model *compiledModelRead, to uint32) (ContentState, bool) {
	from := &model.Rows[st.state]
	if from.Counter == countGroup || from.Counter == countParticle && to == st.state {
		return advanceContentCount(st, from, to)
	}
	if from.Counter == countParticle {
		if st.count < from.Min {
			return ContentState{}, false
		}
		st.count = 0
	}
	if model.Rows[to].Counter == countParticle {
		st.count = 1
	}
	st.state = to
	return st, true
}

func advanceContentCount(st ContentState, from *compiledModelRowRead, to uint32) (ContentState, bool) {
	if !from.Unbounded && st.count >= from.Max {
		return ContentState{}, false
	}
	if st.count != math.MaxUint32 {
		st.count++
	}
	st.state = to
	return st, true
}
