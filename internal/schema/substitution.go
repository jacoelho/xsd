package schema

import (
	"cmp"
	"errors"
	"slices"

	"github.com/jacoelho/xsd/xsderrors"
)

// substitutionClosureLimitError reports that the aggregate number of raw
// head/member ancestor pairs exceeds the configured bound.
type substitutionClosureLimitError struct {
	Limit int
}

// substitutionMembershipError identifies an invalid direct member/head edge.
type substitutionMembershipError struct {
	Cause  error
	Member ElementID
	Head   ElementID
}

var (
	// errSubstitutionMemberTypeNotDerived reports that a substitution member's
	// type is not derived from the substitution head's type.
	errSubstitutionMemberTypeNotDerived = errors.New("substitution member type is not derived from head")
	// errSubstitutionMemberTypeExcludedDerivation reports that the head's final
	// constraint blocks the member's derivation path.
	errSubstitutionMemberTypeExcludedDerivation = errors.New("substitution member type uses excluded derivation")
)

// substitutionTable is the immutable substitution-group projection.
// Compilation reads it over build element IDs, and publication copies it over
// published element IDs (published). Its slices are intentionally private.
// Each head's span of entries holds its effective members first and its
// abstract and blocked members after them, the effective part in name-ID
// order, so a lookup searches the effective part and no reader of it meets a
// member it must skip. byName holds the same span's entry positions in expanded-name
// order (namespace URI, then local name), the order of every check that stops
// at its first failure and of every diagnostic that lists members.
type substitutionTable struct {
	spans   []substitutionSpan
	entries []substitutionEntry
	byName  []uint32
}

// compileSubstitutionTable is the substitution table of a schema being
// compiled. nameRank orders its heads and members by expanded name, so placing
// a head among its members reads no name. Its ranks are over compile-time
// element IDs, so a published table has none.
type compileSubstitutionTable struct {
	substitutionTable

	nameRank []uint32
}

// namedBefore reports whether the expanded name of head sorts before that of
// member, one of its members.
func (t compileSubstitutionTable) namedBefore(head, member ElementID) bool {
	return t.nameRank[head] < t.nameRank[member]
}

// substitutionSpan locates a head's entries: count entries from start, of
// which the first effective are its effective members.
type substitutionSpan struct {
	start     uint32
	effective uint32
	count     uint32
}

type substitutionEntry struct {
	name   QName
	member ElementID
}

// rawSubstitutionEntry is one of a head's raw transitive entries with whether
// it is effective, which the table holds as the entry's position in its span.
type rawSubstitutionEntry struct {
	substitutionEntry

	effective bool
}

// buildSubstitutionTable validates the direct substitution forest and builds a
// bounded transitive table. maxClosureEntries counts every raw ancestor pair,
// including entries later excluded from effective name matching.
func buildSubstitutionTable(
	rt *schemaBuild,
	names *nameTable,
	elements []elementDecl,
	globals map[QName]ElementID,
	maxClosureEntries int,
	work func(int) error,
) (compileSubstitutionTable, error) {
	if maxClosureEntries < 0 {
		return compileSubstitutionTable{}, newBuildDefect("substitution closure entry limit must be non-negative")
	}
	forest, err := validateSubstitutionForest(names, elements, globals, substitutionClosureLimit(maxClosureEntries))
	if err != nil {
		return compileSubstitutionTable{}, err
	}
	if forest.total == 0 {
		return compileSubstitutionTable{}, nil
	}
	edges, err := validateSubstitutionEdges(rt, elements, forest.affiliations, work)
	if err != nil {
		return compileSubstitutionTable{}, err
	}
	spans := allocateSubstitutionSpans(forest.affiliations)
	entries := populateSubstitutionEntries(spans, forest.total, elements, forest.affiliations, edges)
	namespaceRank := names.namespaceRanks()
	return newSubstitutionTable(spans, entries, elements, func(a, b QName) int {
		return compareExpandedName(cmp.Compare(namespaceRank[a.namespace], namespaceRank[b.namespace]), names.Local(a.local), names.Local(b.local))
	}), nil
}

// allocateSubstitutionSpans returns each head's span with no member placed:
// its count is the head's raw transitive members and its effective part is
// empty. The closure limit bounds the counts' sum by maxUint32Index.
func allocateSubstitutionSpans(affiliations []ElementID) []substitutionSpan {
	spans := make([]substitutionSpan, len(affiliations))
	for member := range affiliations {
		for head := affiliations[member]; head != NoElement; head = affiliations[head] {
			spans[head].count++
		}
	}
	var start uint32
	for head := range spans {
		spans[head].start = start
		start += spans[head].count
	}
	return spans
}

// populateSubstitutionEntries fills total entries, each span's effective
// members from its start and the others from its end, and records each
// span's effective count.
func populateSubstitutionEntries(
	spans []substitutionSpan,
	total int,
	elements []elementDecl,
	affiliations []ElementID,
	edges []substitutionEdge,
) []substitutionEntry {
	entries := make([]substitutionEntry, total)
	excluded := make([]uint32, len(spans))
	for member := range elements {
		memberID := ElementID(member)
		memberDecl := elements[member]
		var methods, blocks DerivationMask
		for current, head := memberID, affiliations[member]; head != NoElement; current, head = head, affiliations[head] {
			methods |= edges[current].methods
			blocks |= edges[current].blocks
			span := &spans[head]
			var pos uint32
			if substitutionEffective(elements[head], memberDecl, methods, blocks) {
				pos = span.start + span.effective
				span.effective++
			} else {
				excluded[head]++
				pos = span.start + span.count - excluded[head]
			}
			entries[pos] = substitutionEntry{name: memberDecl.Name, member: memberID}
		}
	}
	return entries
}

// newSubstitutionTable is the only constructor of a non-empty table. It takes
// ownership of entries, whose spans hold their effective members first, sorts
// each span's effective part by name ID, and records the span's order under
// compareNames, the expanded-name order, in byName, and the place of each
// head, which elements names, in that order. Sorting is bounded by
// MaxSubstitutionClosureEntries, which buildSubstitutionTable checks before
// any entry exists; it is not charged to derivation work, which is bounded by
// direct edges. It calls compareNames for each member a logarithm of the
// members times, so buildSubstitutionTable passes an order that compares the
// ranks of two namespaces and reads the name of neither.
func newSubstitutionTable(spans []substitutionSpan, entries []substitutionEntry, elements []elementDecl, compareNames func(a, b QName) int) compileSubstitutionTable {
	ranked, rank := rankSubstitutionNames(spans, entries, elements, compareNames)
	position := make([]uint32, len(rank))
	byName := make([]uint32, len(entries))
	for i := range byName {
		byName[i] = uint32(i)
	}
	for _, span := range spans {
		spanEntries := entries[span.start : span.start+span.count]
		slices.SortFunc(spanEntries[:span.effective], compareSubstitutionEntry)
		spanByName := byName[span.start : span.start+span.count]
		for i, entry := range spanEntries {
			position[entry.member] = spanByName[i]
			spanByName[i] = rank[entry.member]
		}
		slices.Sort(spanByName)
		for i, r := range spanByName {
			spanByName[i] = position[ranked[r/2].member]
		}
	}
	return compileSubstitutionTable{spans: spans, entries: entries, byName: byName, nameRank: rank}
}

// rankSubstitutionNames returns each distinct member of entries once, ordered
// by compareNames and then by member ID, and a rank for every element that
// orders the members and the heads of spans by name. The member at position i
// has rank 2i+1, so spans sort by integer rank instead of comparing names
// again; a member is in a span at most once, so its rank orders the span. A
// head that is no member has rank 2i, where i members sort before it, which
// places it among members without a rank of its own. Only a member has an odd
// rank.
func rankSubstitutionNames(spans []substitutionSpan, entries []substitutionEntry, elements []elementDecl, compareNames func(a, b QName) int) ([]substitutionEntry, []uint32) {
	ranks := ElementID(len(spans)) //nolint:gosec // spans is an element-declaration table.
	for _, entry := range entries {
		ranks = max(ranks, entry.member+1)
	}
	rank := make([]uint32, ranks)
	ranked := distinctSubstitutionMembers(entries, rank)
	slices.SortFunc(ranked, func(a, b substitutionEntry) int {
		return cmp.Or(compareNames(a.name, b.name), cmp.Compare(a.member, b.member))
	})
	for i, entry := range ranked {
		rank[entry.member] = 2*uint32(i) + 1
	}
	for head, span := range spans {
		if span.count == 0 || rank[head] != 0 {
			continue
		}
		before, _ := slices.BinarySearchFunc(ranked, elements[head].Name, func(member substitutionEntry, head QName) int {
			return compareNames(member.name, head)
		})
		rank[head] = 2 * uint32(before) //nolint:gosec // before is at most the number of members.
	}
	return ranked, rank
}

// distinctSubstitutionMembers returns each member of entries once, in the
// order of its first entry, and leaves a mark that is not zero for it in
// seen, which holds zero for every element.
func distinctSubstitutionMembers(entries []substitutionEntry, seen []uint32) []substitutionEntry {
	const counted, taken = 1, 2
	count := 0
	for _, entry := range entries {
		if seen[entry.member] == 0 {
			seen[entry.member] = counted
			count++
		}
	}
	members := make([]substitutionEntry, 0, count)
	for _, entry := range entries {
		if seen[entry.member] == counted {
			seen[entry.member] = taken
			members = append(members, entry)
		}
	}
	return members
}

// published returns the table over published element IDs, with its own
// spans and entries and sharing byName with t. Every head and member is a
// global declaration, which is reached, so each has a published ID unless the
// build is corrupt. The numbering is monotone, so a span's effective part
// keeps its order.
func (t substitutionTable) published(elements publishedElements) (substitutionTable, error) {
	entries := make([]substitutionEntry, len(t.entries))
	for i, entry := range t.entries {
		id, ok := elements.id(entry.member)
		if !ok {
			return substitutionTable{}, xsderrors.InternalInvariant("substitution member has no published ID", nil)
		}
		entry.member = id
		entries[i] = entry
	}
	if len(t.spans) == 0 {
		return substitutionTable{entries: entries, byName: t.byName}, nil
	}
	if len(t.spans) != elements.declarations {
		return substitutionTable{}, xsderrors.InternalInvariant("substitution table does not cover the element declarations", nil)
	}
	spans := make([]substitutionSpan, elements.count)
	for head, span := range t.spans {
		id, ok := elements.id(ElementID(head)) // #nosec G115 -- spans is an element-declaration table.
		if ok {
			spans[id] = span
		} else if span.count != 0 {
			return substitutionTable{}, xsderrors.InternalInvariant("substitution head has no published ID", nil)
		}
	}
	return substitutionTable{spans: spans, entries: entries, byName: t.byName}, nil
}

// forEachEntryByName iterates head's raw transitive entries in expanded-name
// order until fn returns false. Abstract and blocked members are yielded with
// effective false, so a compilation check charges for them and skips them.
func (t substitutionTable) forEachEntryByName(head ElementID, fn func(rawSubstitutionEntry) bool) {
	span, ok := t.span(head)
	if !ok {
		return
	}
	effectiveEnd := span.start + span.effective
	for _, position := range t.byName[span.start : span.start+span.count] {
		if !fn(rawSubstitutionEntry{substitutionEntry: t.entries[position], effective: position < effectiveEnd}) {
			return
		}
	}
}

// effectiveEntries returns head's effective entries in name-ID order.
func (t substitutionTable) effectiveEntries(head ElementID) []substitutionEntry {
	span, ok := t.span(head)
	if !ok {
		return nil
	}
	return t.effectivePart(span)
}

// effectivePart returns the effective entries of a span that span returned.
// The slice's capacity ends with them, so an append cannot write another
// entry.
func (t substitutionTable) effectivePart(span substitutionSpan) []substitutionEntry {
	end := span.start + span.effective
	return t.entries[span.start:end:end]
}

// MemberByName returns the effective substitution member registered under head.
func (t substitutionTable) MemberByName(head ElementID, name QName) (ElementID, bool) {
	span, ok := t.span(head)
	if !ok || span.effective == 0 {
		return NoElement, false
	}
	entries := t.effectivePart(span)
	position, found := slices.BinarySearchFunc(entries, name, func(entry substitutionEntry, target QName) int {
		return compareQName(entry.name, target)
	})
	if !found {
		return NoElement, false
	}
	return entries[position].member, true
}

// HasMembers reports whether head has raw transitive substitution members.
func (t substitutionTable) HasMembers(head ElementID) bool {
	span, ok := t.span(head)
	return ok && span.count != 0
}

// span returns head's span, which lies within the entries: publication
// audits every span (validNameOrder), and a compiled table is built in bounds.
func (t substitutionTable) span(head ElementID) (substitutionSpan, bool) {
	if !validElementID(head, len(t.spans)) {
		return substitutionSpan{}, false
	}
	return t.spans[head], true
}

// withinEntries reports whether span's effective part lies within it and it
// lies within the entries.
func (t substitutionTable) withinEntries(span substitutionSpan) bool {
	return span.effective <= span.count && uint64(span.start)+uint64(span.count) <= uint64(len(t.entries))
}

// substitutionClosureLimit is maxClosureEntries, capped at maxUint32Index, the
// largest uint32 byName position, so the configured limit is the only bound a
// closure meets.
func substitutionClosureLimit(maxClosureEntries int) int {
	return min(maxClosureEntries, maxUint32Index)
}

// validNameOrder reports whether every span lies within the entries and
// byName holds, for every span, a permutation of that span's entry positions. It reads the table only, marking the
// positions each span has seen in one scratch slice over all entries: a
// bitset would chain each mark on the word the previous mark wrote.
func (t substitutionTable) validNameOrder() bool {
	if len(t.byName) != len(t.entries) {
		return false
	}
	seen := make([]bool, len(t.entries))
	for _, span := range t.spans {
		if !t.withinEntries(span) || !t.spanNameOrderIsPermutation(span, seen) {
			return false
		}
	}
	return true
}

// spanNameOrderIsPermutation reports whether the byName slots of span hold a
// permutation of its positions, using seen, which is clear on entry and on
// return, to find a repeated position.
func (t substitutionTable) spanNameOrderIsPermutation(span substitutionSpan, seen []bool) bool {
	positions := t.byName[span.start : span.start+span.count]
	permutation := true
	marked := 0
	for _, position := range positions {
		if position < span.start || position-span.start >= span.count || seen[position] {
			permutation = false
			break
		}
		seen[position] = true
		marked++
	}
	for _, value := range positions[:marked] {
		seen[value] = false
	}
	return permutation
}

type substitutionForest struct {
	affiliations []ElementID
	total        int
}

func validateSubstitutionForest(
	names *nameTable,
	elements []elementDecl,
	globals map[QName]ElementID,
	closureLimit int,
) (substitutionForest, error) {
	affiliations, hasAffiliations, err := validateSubstitutionAffiliations(names, elements, globals)
	if err != nil {
		return substitutionForest{}, err
	}
	if !hasAffiliations {
		return substitutionForest{}, nil
	}
	depth, err := substitutionForestDepths(affiliations)
	if err != nil {
		return substitutionForest{}, err
	}
	total, err := substitutionClosureSize(depth, closureLimit)
	if err != nil {
		return substitutionForest{}, err
	}
	return substitutionForest{affiliations: affiliations, total: total}, nil
}

func validateSubstitutionAffiliations(
	names *nameTable,
	elements []elementDecl,
	globals map[QName]ElementID,
) ([]ElementID, bool, error) {
	affiliations := make([]ElementID, len(elements))
	for i := range affiliations {
		affiliations[i] = NoElement
	}
	hasAffiliations := false
	for index, member := range elements {
		head, err := validateSubstitutionAffiliation(names, elements, globals, index, member)
		if err != nil {
			return nil, false, err
		}
		if head != NoElement {
			hasAffiliations = true
			affiliations[index] = head
		}
	}
	return affiliations, hasAffiliations, nil
}

func validateSubstitutionAffiliation(
	names *nameTable,
	elements []elementDecl,
	globals map[QName]ElementID,
	index int,
	member elementDecl,
) (ElementID, error) {
	if member.SubstitutionGroupAffiliation == NoElement {
		return NoElement, nil
	}
	memberID, ok := elementIndexID(index)
	if !ok {
		return NoElement, newBuildDefect("substitution member element ID is invalid")
	}
	if !names.ValidQName(member.Name) {
		return NoElement, newBuildDefect("substitution member name is invalid")
	}
	globalMember, ok := globals[member.Name]
	if !ok || globalMember != memberID {
		return NoElement, newBuildDefect("substitution member is not a global element")
	}
	if !validElementID(member.SubstitutionGroupAffiliation, len(elements)) {
		return NoElement, newBuildDefect("element declaration references invalid substitution head")
	}
	head := elements[member.SubstitutionGroupAffiliation]
	if !names.ValidQName(head.Name) {
		return NoElement, newBuildDefect("substitution head name is invalid")
	}
	globalHead, ok := globals[head.Name]
	if !ok || globalHead != member.SubstitutionGroupAffiliation {
		return NoElement, newBuildDefect("substitution head is not a global element")
	}
	return member.SubstitutionGroupAffiliation, nil
}

func substitutionForestDepths(affiliations []ElementID) ([]int, error) {
	state := make([]uint8, len(affiliations))
	depth := make([]int, len(affiliations))
	path := make([]ElementID, 0, len(affiliations))
	for start := range affiliations {
		if state[start] == 2 {
			continue
		}
		var err error
		path, err = traceSubstitutionPath(ElementID(start), affiliations, state, path[:0])
		if err != nil {
			return nil, err
		}
		completeSubstitutionPath(path, affiliations, state, depth)
	}
	return depth, nil
}

func traceSubstitutionPath(
	start ElementID,
	affiliations []ElementID,
	state []uint8,
	path []ElementID,
) ([]ElementID, error) {
	for current := start; current != NoElement && state[current] != 2; current = affiliations[current] {
		if state[current] == 1 {
			return nil, newBuildDefect("substitution group affiliations form a cycle")
		}
		state[current] = 1
		path = append(path, current)
	}
	return path, nil
}

func completeSubstitutionPath(path, affiliations []ElementID, state []uint8, depth []int) {
	for _, current := range slices.Backward(path) {
		if head := affiliations[current]; head != NoElement {
			depth[current] = depth[head] + 1
		}
		state[current] = 2
	}
}

// substitutionClosureSize returns the number of raw head/member ancestor
// pairs, which depth gives per member, or an error once it passes limit.
func substitutionClosureSize(depth []int, limit int) (int, error) {
	total := 0
	for _, ancestors := range depth {
		if ancestors > limit-total {
			return 0, substitutionClosureLimitError{Limit: limit}
		}
		total += ancestors
	}
	return total, nil
}

type substitutionEdge struct {
	methods DerivationMask
	blocks  DerivationMask
}

func validateSubstitutionEdges(
	rt *schemaBuild,
	elements []elementDecl,
	affiliations []ElementID,
	work func(int) error,
) ([]substitutionEdge, error) {
	edges := make([]substitutionEdge, len(elements))
	for member, head := range affiliations {
		if head == NoElement {
			continue
		}
		edge, err := validateSubstitutionEdge(rt, elements, member, head, work)
		if err != nil {
			return nil, err
		}
		edges[member] = edge
	}
	return edges, nil
}

func validateSubstitutionEdge(
	rt *schemaBuild,
	elements []elementDecl,
	member int,
	head ElementID,
	work func(int) error,
) (substitutionEdge, error) {
	memberID, ok := elementIndexID(member)
	if !ok {
		return substitutionEdge{}, newBuildDefect("substitution member index exceeds element ID range")
	}
	derivation, ok, err := deriveSubstitution(rt, elements[member].Type, elements[head].Type, work)
	if err != nil {
		return substitutionEdge{}, err
	}
	if !ok {
		return substitutionEdge{}, substitutionMembershipError{
			Cause:  errSubstitutionMemberTypeNotDerived,
			Member: memberID,
			Head:   head,
		}
	}
	if elements[head].Final&derivation.full != 0 {
		return substitutionEdge{}, substitutionMembershipError{
			Cause:  errSubstitutionMemberTypeExcludedDerivation,
			Member: memberID,
			Head:   head,
		}
	}
	blocks, err := substitutionTypeBlocks(rt, elements[member].Type, elements[head].Type, work)
	if err != nil {
		return substitutionEdge{}, err
	}
	return substitutionEdge{methods: derivation.blocking, blocks: blocks}, nil
}

func compareSubstitutionEntry(a, b substitutionEntry) int {
	if order := compareQName(a.name, b.name); order != 0 {
		return order
	}
	return cmp.Compare(a.member, b.member)
}

// compareQName is written out because cmp.Compare puts it past the inlining
// budget, and MemberByName calls it per probe of a validation lookup.
func compareQName(a, b QName) int {
	if a.namespace < b.namespace {
		return -1
	}
	if a.namespace > b.namespace {
		return 1
	}
	if a.local < b.local {
		return -1
	}
	if a.local > b.local {
		return 1
	}
	return 0
}

// Error returns the stable substitution closure limit message.
//
//nolint:revive // The receiver is required by error and carries type identity.
func (e substitutionClosureLimitError) Error() string {
	return "substitution closure entry limit exceeded"
}

// Error returns the stable invalid-membership message.
//
//nolint:revive // The receiver is required by error and carries type identity.
func (e substitutionMembershipError) Error() string {
	return "substitution member is not allowed by head"
}

// Unwrap returns the precise direct-membership failure.
func (e substitutionMembershipError) Unwrap() error {
	return e.Cause
}

func substitutionEffective(head, member elementDecl, mask, typeBlocks DerivationMask) bool {
	if member.Abstract {
		return false
	}
	if head.Block&derivationSubstitution != 0 {
		return false
	}
	return mask&head.Block == 0 && mask&typeBlocks == 0
}

func elementIndexID(id int) (ElementID, bool) {
	runtimeID, ok := newRuntimeID(id)
	if !ok {
		return NoElement, false
	}
	return ElementID(runtimeID), true
}
