package schema

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/jacoelho/xsd/internal/value"
)

// simpleTypeDerivation is the graph metadata needed to test simple-type derivation.
type simpleTypeDerivation struct {
	Union          []SimpleTypeID
	Base           SimpleTypeID
	Variety        value.Variety
	UnionHasFacets bool
}

// valueSimpleTypeDerivation reads the derivation projection of id from the
// builder.
func valueSimpleTypeDerivation(builder *value.Builder, id SimpleTypeID) (simpleTypeDerivation, error) {
	view, ok := builder.TypeView(id)
	if !ok {
		return simpleTypeDerivation{}, errSimpleDerivationNoValueType
	}
	constrained, ok := builder.UnionHasFacets(id)
	if !ok {
		return simpleTypeDerivation{}, errSimpleDerivationNoValueType
	}
	derivation := simpleTypeDerivation{Base: view.Base, Variety: view.Variety, UnionHasFacets: constrained}
	if view.Variety != value.Union {
		return derivation, nil
	}
	uses, ok := builder.ConstructorUses(id)
	if !ok {
		return simpleTypeDerivation{}, errSimpleDerivationNoValueType
	}
	derivation.Union = uses.Members()
	return derivation, nil
}

// complexTypeDerivation is the graph metadata needed to test complex-type derivation.
type complexTypeDerivation struct {
	Base  TypeID
	Kind  derivationKind
	Block DerivationMask
}

// newComplexTypeDerivationForComplexType returns the runtime derivation
// projection for one complex type.
func newComplexTypeDerivationForComplexType(ct complexTypeMetadata) complexTypeDerivation {
	return complexTypeDerivation{
		Base:  ct.Base,
		Kind:  ct.Derivation,
		Block: ct.Block,
	}
}

// typeDerivationRead is the published type-derivation index used by
// validation-time derivation traversal. It retains only graph facts; value
// programs remain the authority for simple-type semantics and facets.
type typeDerivationRead struct {
	index *typeDerivationIndex
}

type typeDerivationIndex struct {
	unionMembers      unionMemberLists
	simpleIn          []uint32
	simpleOut         []uint32
	complexIn         []uint32
	complexOut        []uint32
	complexExtensions []uint32
	complexRestricts  []uint32
	complexSimpleBase []SimpleTypeID
	complexSimpleMask []DerivationMask
	anyType           complexTypeID
}

var (
	errSimpleDerivationNoValueType    = newBuildDefect("simple type has no value definition")
	errSimpleDerivationTypeInvalid    = newBuildDefect("simple type derivation references invalid type")
	errSimpleDerivationUnionNested    = newBuildDefect("simple type union holds a union without facets as a member")
	errDerivationAnyTypeInvalid       = newBuildDefect("type derivation projection stores invalid anyType")
	errSimpleDerivationCycle          = newBuildDefect("simple type derivation graph contains a cycle")
	errComplexDerivationCycle         = newBuildDefect("complex type derivation graph contains a cycle")
	errSimpleDerivationBaseInvalid    = newBuildDefect("simple type derivation graph references invalid base")
	errComplexDerivationBaseInvalid   = newBuildDefect("complex type derivation graph references invalid base")
	errComplexDerivationSimpleInvalid = newBuildDefect("complex type derivation graph references invalid simple base")
	errDerivationKindInvalid          = newBuildDefect("complex type derivation graph stores invalid derivation kind")
)

// simpleDerivationOf reads the derivation projection of one simple type of
// the graph an index is built from.
type simpleDerivationOf func(SimpleTypeID) (simpleTypeDerivation, error)

// newTypeDerivationReadForTypes builds the derivation index, reading the
// structure of every simple type from the builder that completed it.
func newTypeDerivationReadForTypes(
	anyType complexTypeID,
	builder *value.Builder,
	simpleTypes []simpleType,
	complexTypes []complexTypeMetadata,
) (typeDerivationRead, error) {
	return newTypeDerivationRead(anyType, len(simpleTypes), func(id SimpleTypeID) (simpleTypeDerivation, error) {
		if simpleTypes[id].Missing {
			return simpleTypeDerivation{Base: NoSimpleType}, nil
		}
		return valueSimpleTypeDerivation(builder, id)
	}, complexTypes)
}

func newTypeDerivationRead(
	anyType complexTypeID,
	simpleCount int,
	simpleType simpleDerivationOf,
	complexTypes []complexTypeMetadata,
) (typeDerivationRead, error) {
	if !validComplexTypeID(anyType, len(complexTypes)) {
		return typeDerivationRead{}, errDerivationAnyTypeInvalid
	}
	index := &typeDerivationIndex{anyType: anyType}
	if err := buildTypeDerivationIndex(index, simpleCount, simpleType, complexTypes); err != nil {
		return typeDerivationRead{}, err
	}
	return typeDerivationRead{index: index}, nil
}

func buildTypeDerivationIndex(
	r *typeDerivationIndex,
	simpleCount int,
	simpleType simpleDerivationOf,
	complexTypes []complexTypeMetadata,
) error {
	simpleParents, err := simpleDerivationParents(simpleCount, simpleType)
	if err != nil {
		return err
	}
	simpleForest, simpleOK := buildDerivationForest(simpleParents)
	if !simpleOK {
		return errSimpleDerivationCycle
	}
	r.simpleIn = simpleForest.in
	r.simpleOut = simpleForest.out
	r.unionMembers, err = newUnionMemberLists(simpleForest, simpleParents, simpleType)
	if err != nil {
		return err
	}
	complexParents, err := complexDerivationParents(simpleCount, complexTypes)
	if err != nil {
		return err
	}
	complexForest, complexOK := buildDerivationForest(complexParents)
	if !complexOK {
		return errComplexDerivationCycle
	}
	r.complexIn = complexForest.in
	r.complexOut = complexForest.out
	initializeComplexDerivationIndex(r, len(complexTypes))
	return populateComplexDerivationIndex(r, complexTypes, complexParents, complexForest.order)
}

func simpleDerivationParents(count int, simpleType simpleDerivationOf) ([]int, error) {
	parents := make([]int, count)
	for i := range parents {
		parents[i] = -1
		typ, err := simpleType(SimpleTypeID(i))
		if err != nil {
			return nil, err
		}
		if typ.Base == NoSimpleType {
			continue
		}
		if !validSimpleTypeID(typ.Base, count) {
			return nil, errSimpleDerivationBaseInvalid
		}
		parents[i] = int(typ.Base)
	}
	return parents, nil
}

// unionMemberLists holds, for each simple type of an index, the members a
// derivation can pass through from it, which unionMembers defines. Words 2i
// and 2i+1 bound the members of type i among the words that follow the bounds
// of every type. A list is ordered by pre-order number and holds no member
// that is another one or restricts it, so the intervals of its members are
// disjoint and at most one of them holds a derived type. Unions of one member
// set have the bounds of one list, and a restriction without facets has the
// bounds of the union it restricts.
type unionMemberLists []uint32

func (l unionMemberLists) of(typ SimpleTypeID) []uint32 {
	if len(l) == 0 {
		return nil
	}
	return l[l[2*typ]:l[2*typ+1]]
}

// newUnionMemberLists returns nil when no type of the graph has a member a
// derivation can pass through, and otherwise one allocation that holds each
// distinct member set once and room to order the longest. It works in
// storage the forest no longer needs: keys, a word for each type, and
// forest.order, which holds the pre-order again when it returns a list.
func newUnionMemberLists(forest derivationForest, keys []int, simpleType simpleDerivationOf) (unionMemberLists, error) {
	count := len(forest.in)
	owned, err := collectUnionMemberOwners(forest.order[:0], keys, count, simpleType)
	if err != nil || len(owned.ids) == 0 {
		return nil, err
	}
	if int64(count)*2+int64(owned.members)+int64(owned.longest) > math.MaxUint32 {
		return nil, errSimpleDerivationTypeInvalid
	}
	owners := owned.ids
	// Equal keys are adjacent, so only the lists of one key are compared.
	slices.SortFunc(owners, func(a, b int) int {
		return cmp.Or(cmp.Compare(keys[a], keys[b]), cmp.Compare(a, b))
	})
	distinct, err := distinctUnionMemberCount(owners, keys, simpleType)
	if err != nil {
		return nil, err
	}
	lists := make(unionMemberLists, 2*count, 2*count+distinct+owned.longest)
	if lists, err = placeUnionMembers(lists, owners, keys, forest, simpleType); err != nil {
		return nil, err
	}
	for id, in := range forest.in {
		forest.order[in] = id
	}
	if err = shareRestrictedUnionMembers(lists, forest.order, simpleType); err != nil {
		return nil, err
	}
	return lists, nil
}

// shareRestrictedUnionMembers gives each restriction that shares the member
// list of its base the bounds of that base. preorder names a base before its
// restrictions.
func shareRestrictedUnionMembers(lists unionMemberLists, preorder []int, simpleType simpleDerivationOf) error {
	for _, id := range preorder {
		_, sharedWith, err := derivationUnionMembers(simpleType, SimpleTypeID(id)) //nolint:gosec // preorder holds the indexes of the simple types.
		if err != nil {
			return err
		}
		if sharedWith != NoSimpleType {
			lists[2*id], lists[2*id+1] = lists[2*sharedWith], lists[2*sharedWith+1]
		}
	}
	return nil
}

// unionMemberOwners names the types that have a member list of their own,
// which excludes a restriction that shares the list of its base.
type unionMemberOwners struct {
	ids []int
	// members counts the members of every list, and longest those of the
	// longest.
	members, longest int
}

// collectUnionMemberOwners appends the owners to ids and stores the key of
// each in keys.
func collectUnionMemberOwners(ids, keys []int, count int, simpleType simpleDerivationOf) (unionMemberOwners, error) {
	owned := unionMemberOwners{ids: ids}
	for id := range count {
		members, sharedWith, err := derivationUnionMembers(simpleType, SimpleTypeID(id))
		if err != nil {
			return unionMemberOwners{}, err
		}
		if len(members) == 0 || sharedWith != NoSimpleType {
			continue
		}
		keys[id] = unionMemberSetKey(members)
		owned.ids = append(owned.ids, id)
		owned.members += len(members)
		owned.longest = max(owned.longest, len(members))
	}
	return owned, nil
}

// unionMemberSetKey returns the same key for one set of members in any
// order: the sum of the splitmix64 mix of each.
func unionMemberSetKey(members []SimpleTypeID) int {
	sum := uint64(len(members))
	for _, member := range members {
		z := uint64(member) + 0x9e3779b97f4a7c15
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		sum += z ^ (z >> 31)
	}
	return int(sum % math.MaxInt)
}

// distinctUnionMemberCount returns how many members the lists hold when the
// owners of one key share a list. Sets that differ under one key need more,
// which placeUnionMembers appends.
func distinctUnionMemberCount(owners, keys []int, simpleType simpleDerivationOf) (int, error) {
	distinct := 0
	for i, id := range owners {
		if i != 0 && keys[id] == keys[owners[i-1]] {
			continue
		}
		members, _, err := derivationUnionMembers(simpleType, SimpleTypeID(id)) //nolint:gosec // owners holds the indexes of simple types.
		if err != nil {
			return 0, err
		}
		distinct += len(members)
	}
	return distinct, nil
}

// placeUnionMembers orders the members of each owner at the end of lists and
// keeps them unless an earlier owner of the same key has the same list, whose
// bounds the owner then takes. It moves the owners that kept a list to the
// front of their key, so an owner is compared with those alone.
func placeUnionMembers(lists unionMemberLists, owners, keys []int, forest derivationForest, simpleType simpleDerivationOf) (unionMemberLists, error) {
	first, kept := 0, 0
	for i, id := range owners {
		if i != 0 && keys[id] != keys[owners[i-1]] {
			first, kept = i, 0
		}
		start := len(lists)
		var err error
		if lists, err = appendOrderedUnionMembers(lists, SimpleTypeID(id), forest, simpleType); err != nil { //nolint:gosec // owners holds the indexes of simple types.
			return nil, err
		}
		if same, found := equalUnionMembers(lists, owners[first:first+kept], lists[start:]); found {
			lists = lists[:start]
			lists[2*id], lists[2*id+1] = lists[2*same], lists[2*same+1]
			continue
		}
		lists[2*id], lists[2*id+1] = uint32(start), uint32(len(lists)) //nolint:gosec // The bounds and members of every list fit uint32, as checked before the allocation.
		owners[i], owners[first+kept] = owners[first+kept], owners[i]
		kept++
	}
	return lists, nil
}

func equalUnionMembers(lists unionMemberLists, owners []int, members []uint32) (int, bool) {
	for _, owner := range owners {
		if slices.Equal(lists[lists[2*owner]:lists[2*owner+1]], members) {
			return owner, true
		}
	}
	return 0, false
}

// appendOrderedUnionMembers appends the members a derivation can pass through
// from id, ordered by pre-order number and without one that is an earlier one
// or restricts it.
func appendOrderedUnionMembers(lists unionMemberLists, id SimpleTypeID, forest derivationForest, simpleType simpleDerivationOf) (unionMemberLists, error) {
	start := len(lists)
	lists, err := appendUnionMembers(lists, id, len(forest.in), simpleType)
	if err != nil {
		return nil, err
	}
	own := lists[start:]
	slices.SortFunc(own, func(a, b uint32) int {
		return cmp.Compare(forest.in[a], forest.in[b])
	})
	kept := own[:0]
	for _, member := range own {
		if len(kept) == 0 || forest.in[member] >= forest.out[kept[len(kept)-1]] {
			kept = append(kept, member)
		}
	}
	return lists[:start+len(kept)], nil
}

func appendUnionMembers(lists unionMemberLists, id SimpleTypeID, count int, simpleType simpleDerivationOf) (unionMemberLists, error) {
	members, _, err := derivationUnionMembers(simpleType, id)
	if err != nil {
		return nil, err
	}
	for _, member := range members {
		if !validSimpleTypeID(member, count) {
			return nil, errSimpleDerivationTypeInvalid
		}
		nested, err := simpleType(member)
		if err != nil {
			return nil, err
		}
		if len(unionMembers(nested)) != 0 {
			return nil, errSimpleDerivationUnionNested
		}
		lists = append(lists, uint32(member))
	}
	return lists, nil
}

// derivationUnionMembers returns the members a derivation can pass through
// from id, and the base id shares that list with (sharesUnionMembersOf), or
// NoSimpleType.
func derivationUnionMembers(simpleType simpleDerivationOf, id SimpleTypeID) (members []SimpleTypeID, sharedWith SimpleTypeID, err error) {
	typ, err := simpleType(id)
	if err != nil {
		return nil, NoSimpleType, err
	}
	members = unionMembers(typ)
	if len(members) == 0 || typ.Base == NoSimpleType {
		return members, NoSimpleType, nil
	}
	base, err := simpleType(typ.Base)
	if err != nil {
		return nil, NoSimpleType, err
	}
	if sharesUnionMembersOf(base) {
		return members, typ.Base, nil
	}
	return members, NoSimpleType, nil
}

// sharesUnionMembersOf reports whether a union without facets has the member
// list of its base type base. A restriction of a union has the {member type
// definitions} of the union it restricts, which the value program holds once
// for both (value.ConstructorUses.Members); with no facet of its own, it
// restricts a union without facets.
func sharesUnionMembersOf(base simpleTypeDerivation) bool {
	return base.Variety == value.Union
}

func complexDerivationParents(simpleCount int, complexTypes []complexTypeMetadata) ([]int, error) {
	parents := make([]int, len(complexTypes))
	for i := range parents {
		parents[i] = -1
		base, ok := complexTypes[i].Base.complexID()
		if ok {
			if !validComplexTypeID(base, len(complexTypes)) {
				return nil, errComplexDerivationBaseInvalid
			}
			parents[i] = int(base)
			continue
		}
		if base, ok := complexTypes[i].Base.simpleID(); ok && !validSimpleTypeID(base, simpleCount) {
			return nil, errComplexDerivationSimpleInvalid
		}
	}
	return parents, nil
}

func initializeComplexDerivationIndex(r *typeDerivationIndex, count int) {
	r.complexExtensions = make([]uint32, count)
	r.complexRestricts = make([]uint32, count)
	r.complexSimpleBase = make([]SimpleTypeID, count)
	r.complexSimpleMask = make([]DerivationMask, count)
	for i := range r.complexSimpleBase {
		r.complexSimpleBase[i] = NoSimpleType
	}
}

func populateComplexDerivationIndex(
	r *typeDerivationIndex,
	types []complexTypeMetadata,
	parents, order []int,
) error {
	for _, i := range order {
		ct := types[i]
		if parent := parents[i]; parent >= 0 {
			r.complexExtensions[i] = r.complexExtensions[parent]
			r.complexRestricts[i] = r.complexRestricts[parent]
			r.complexSimpleBase[i] = r.complexSimpleBase[parent]
			r.complexSimpleMask[i] = r.complexSimpleMask[parent]
		} else if base, ok := ct.Base.simpleID(); ok {
			r.complexSimpleBase[i] = base
		}
		if err := applyComplexDerivationKind(r, i, ct.Derivation); err != nil {
			return err
		}
	}
	return nil
}

func applyComplexDerivationKind(r *typeDerivationIndex, index int, kind derivationKind) error {
	switch kind {
	case derivationKindExtension:
		r.complexExtensions[index]++
		r.complexSimpleMask[index] |= DerivationExtension
	case derivationKindRestriction:
		r.complexRestricts[index]++
		r.complexSimpleMask[index] |= DerivationRestriction
	case derivationKindNone:
	default:
		return fmt.Errorf("complex type %d derivation kind %d: %w", index, kind, errDerivationKindInvalid)
	}
	return nil
}

type derivationForestFrame struct {
	node  int
	child int
}

type derivationForest struct {
	in    []uint32
	out   []uint32
	order []int
}

// buildDerivationForest reports false when parents contains a cycle. Each
// entry of parents is -1 for a root or the index of its parent; the callers
// that convert type IDs to parents own that bound.
func buildDerivationForest(parents []int) (derivationForest, bool) {
	firstChild, nextSibling := derivationForestChildren(parents)
	audit := derivationForestAudit{
		firstChild:  firstChild,
		nextSibling: nextSibling,
		in:          make([]uint32, len(parents)),
		out:         make([]uint32, len(parents)),
		state:       make([]uint8, len(parents)),
		order:       make([]int, 0, len(parents)),
		stack:       make([]derivationForestFrame, 0, min(len(parents), 1_024)),
	}
	for i, parent := range parents {
		if parent < 0 && audit.state[i] == 0 && !audit.visit(i) {
			return derivationForest{}, false
		}
	}
	if slices.Contains(audit.state, uint8(0)) {
		return derivationForest{}, false
	}
	return derivationForest{in: audit.in, out: audit.out, order: audit.order}, true
}

func derivationForestChildren(parents []int) (firstChild, nextSibling []int) {
	firstChild = make([]int, len(parents))
	nextSibling = make([]int, len(parents))
	for i := range firstChild {
		firstChild[i] = -1
		nextSibling[i] = -1
	}
	for child, parent := range parents {
		if parent < 0 {
			continue
		}
		nextSibling[child] = firstChild[parent]
		firstChild[parent] = child
	}
	return firstChild, nextSibling
}

type derivationForestAudit struct {
	firstChild  []int
	nextSibling []int
	in          []uint32
	out         []uint32
	state       []uint8
	order       []int
	stack       []derivationForestFrame
	clock       uint32
}

func (a *derivationForestAudit) visit(root int) bool {
	a.push(root)
	for len(a.stack) != 0 {
		last := len(a.stack) - 1
		frame := &a.stack[last]
		if frame.child < 0 {
			a.complete(last, frame.node)
			continue
		}
		child := frame.child
		frame.child = a.nextSibling[child]
		if a.state[child] != 0 {
			return false
		}
		a.push(child)
	}
	return true
}

func (a *derivationForestAudit) push(node int) {
	a.state[node] = 1
	a.in[node] = a.clock
	a.clock++
	a.order = append(a.order, node)
	a.stack = append(a.stack, derivationForestFrame{node: node, child: a.firstChild[node]})
}

func (a *derivationForestAudit) complete(last, node int) {
	a.out[node] = a.clock
	a.state[node] = 2
	a.stack = a.stack[:last]
}

// AnyTypeID returns the complex type ID of xs:anyType.
func (r typeDerivationRead) AnyTypeID() complexTypeID {
	return r.index.anyType
}

// SimpleTypeCount returns the number of simple-type derivation nodes.
func (r typeDerivationRead) SimpleTypeCount() int {
	return len(r.index.simpleIn)
}

// ComplexTypeCount returns the number of complex-type derivation nodes.
func (r typeDerivationRead) ComplexTypeCount() int {
	return len(r.index.complexIn)
}

func deriveTypeMask(
	rt *schemaBuild,
	derived, base TypeID,
	work func(int) error,
) (DerivationMask, bool, error) {
	if baseID, ok := base.simpleID(); ok {
		d, found, err := deriveFromSimpleType(rt, derived, baseID, work)
		return d.mask(), found, err
	}
	if err := work(1); err != nil {
		return 0, false, err
	}
	if derived == base {
		return 0, true, nil
	}
	derivedID, ok := derived.complexID()
	if base == complexRef(rt.AnyType) {
		if ok {
			return complexAnyTypeDerivationMask(rt, derivedID, work)
		}
		return DerivationRestriction, true, nil
	}
	baseID, isComplex := base.complexID()
	if !ok || !isComplex {
		return 0, false, nil
	}
	return complexTypeDerivationMask(rt, derivedID, baseID, work)
}

// simpleBaseDerivation is a derivation to a simple base type in two parts: the
// methods of the complex steps from the derived type down to core, the simple
// type its simple content is derived from (the derived type itself when it is
// simple), and the methods from core to the base.
type simpleBaseDerivation struct {
	core   SimpleTypeID
	steps  DerivationMask
	simple DerivationMask
}

func (d simpleBaseDerivation) mask() DerivationMask {
	return d.steps | d.simple
}

func deriveFromSimpleType(
	rt *schemaBuild,
	derived TypeID,
	base SimpleTypeID,
	work func(int) error,
) (simpleBaseDerivation, bool, error) {
	if err := work(1); err != nil {
		return simpleBaseDerivation{}, false, err
	}
	d := simpleBaseDerivation{core: NoSimpleType}
	if id, ok := derived.simpleID(); ok {
		d.core = id
	} else if id, ok := derived.complexID(); ok {
		var err error
		if d.core, d.steps, err = complexSimpleContentCore(rt, id, work); err != nil {
			return simpleBaseDerivation{}, false, err
		}
	}
	if d.core == NoSimpleType {
		return simpleBaseDerivation{}, false, nil
	}
	simple, found, err := simpleTypeDerivationMaskOf(rt, d.core, base, work)
	if err != nil || !found {
		return simpleBaseDerivation{}, false, err
	}
	d.simple = simple
	return d, true, nil
}

// substitutionDerivation is the derivation of a substitution group member's
// type from its head's type. full is the method set Element Declaration
// Properties Correct clause 4 tests against the head's {final}. blocking is the
// method set Substitution Group OK (Transitive) clause 2.3 tests against
// blocking, to which union membership contributes no method, as I-027 of
// docs/spec/INTERPRETATIONS.md records.
type substitutionDerivation struct {
	full     DerivationMask
	blocking DerivationMask
}

// deriveSubstitution derives member from head in one walk. When the member's
// simple content core reaches a union head through {member type definitions}
// alone, blocking keeps only the complex steps above that core.
//
// The union derivation search cannot also answer whether such a
// membership-only path exists: it explores one member's whole subtree, base
// steps included, before trying the next member, and stops at the first path
// it finds. A type that is both a member and a restriction of an earlier member
// is first found through the restriction, so memberWalk walks the member
// edges separately, once, and only when the simple part has a method to remove.
func deriveSubstitution(
	rt *schemaBuild,
	member, head TypeID,
	memberWalk *unionMemberWalk,
	work func(int) error,
) (substitutionDerivation, bool, error) {
	headID, ok := head.simpleID()
	if !ok {
		mask, found, err := deriveTypeMask(rt, member, head, work)
		return substitutionDerivation{full: mask, blocking: mask}, found, err
	}
	d, found, err := deriveFromSimpleType(rt, member, headID, work)
	if err != nil || !found {
		return substitutionDerivation{}, false, err
	}
	derivation := substitutionDerivation{full: d.mask(), blocking: d.mask()}
	if d.simple == 0 {
		return derivation, true, nil
	}
	membership, err := memberWalk.reaches(rt, d.core, headID, work)
	if err != nil {
		return substitutionDerivation{}, false, err
	}
	if membership {
		derivation.blocking = d.steps
	}
	return derivation, true, nil
}

// derivation reports how derived derives from base. It reads no list whose
// length a schema sets: a complex or restriction step is an interval
// comparison, and a union base one binary search over its members.
func (r typeDerivationRead) derivation(derived, base TypeID) (DerivationMask, bool) {
	if derived == base {
		return 0, true
	}
	index := r.index
	var mask DerivationMask
	var found bool
	derivedComplex, derivedIsComplex := derived.complexID()
	baseComplex, baseIsComplex := base.complexID()
	derivedSimple, derivedIsSimple := derived.simpleID()
	baseSimple, baseIsSimple := base.simpleID()
	switch {
	case base == complexRef(index.anyType):
		if derivedIsComplex {
			mask, found = r.complexAnyTypeDerivation(derivedComplex)
		} else if derivedIsSimple {
			mask, found = DerivationRestriction, true
		}
	case derivedIsComplex && baseIsComplex:
		mask, found = r.complexDerivation(derivedComplex, baseComplex)
	case derivedIsComplex && baseIsSimple:
		mask, found = r.complexSimpleDerivation(derivedComplex, baseSimple)
	case derivedIsSimple && baseIsSimple:
		mask, found = r.simpleDerivation(derivedSimple, baseSimple)
	}
	return mask, found
}

func (r typeDerivationRead) complexSimpleDerivation(derived complexTypeID, base SimpleTypeID) (DerivationMask, bool) {
	index := r.index
	if !validComplexTypeID(derived, len(index.complexSimpleBase)) {
		return 0, false
	}
	anchor := index.complexSimpleBase[derived]
	if anchor == NoSimpleType {
		return 0, false
	}
	simpleMask, found := r.simpleDerivation(anchor, base)
	if !found {
		return 0, false
	}
	return index.complexSimpleMask[derived] | simpleMask, true
}

func (r typeDerivationRead) simpleDerivation(derived, base SimpleTypeID) (DerivationMask, bool) {
	index := r.index
	if derived == base {
		return 0, true
	}
	if !validSimpleTypeID(derived, len(index.simpleIn)) || !validSimpleTypeID(base, len(index.simpleIn)) {
		return 0, false
	}
	in := index.simpleIn[derived]
	if index.simpleIn[base] <= in && in < index.simpleOut[base] {
		return DerivationRestriction, true
	}
	// The intervals of the members are disjoint and in order, so only the last
	// one that starts at or before derived can hold it.
	members := index.unionMembers.of(base)
	after, found := slices.BinarySearchFunc(members, in, func(member, in uint32) int {
		return cmp.Compare(index.simpleIn[member], in)
	})
	if found || after != 0 && in < index.simpleOut[members[after-1]] {
		return DerivationRestriction, true
	}
	return 0, false
}

func (r typeDerivationRead) complexDerivation(derived, base complexTypeID) (DerivationMask, bool) {
	index := r.index
	if !validComplexTypeID(derived, len(index.complexIn)) || !validComplexTypeID(base, len(index.complexIn)) ||
		index.complexIn[base] > index.complexIn[derived] || index.complexIn[derived] >= index.complexOut[base] {
		return 0, false
	}
	var mask DerivationMask
	if index.complexExtensions[derived] > index.complexExtensions[base] {
		mask |= DerivationExtension
	}
	if index.complexRestricts[derived] > index.complexRestricts[base] {
		mask |= DerivationRestriction
	}
	return mask, true
}

func (r typeDerivationRead) complexAnyTypeDerivation(derived complexTypeID) (DerivationMask, bool) {
	index := r.index
	if !validComplexTypeID(derived, len(index.complexIn)) || !validComplexTypeID(index.anyType, len(index.complexIn)) {
		return 0, false
	}
	if derived == index.anyType {
		return 0, true
	}
	if mask, ok := r.complexDerivation(derived, index.anyType); ok {
		return mask, true
	}
	if index.complexSimpleBase[derived] != NoSimpleType {
		return index.complexSimpleMask[derived] | DerivationRestriction, true
	}
	return 0, false
}

func substitutionTypeBlocks(rt *schemaBuild, derived, base TypeID, work func(int) error) (DerivationMask, error) {
	if derived == base {
		return 0, nil
	}
	blocks, err := baseSubstitutionTypeBlock(rt, base)
	if err != nil {
		return 0, err
	}
	current, ok := derived.complexID()
	if !ok {
		return blocks, nil
	}
	for range len(rt.ComplexTypes) {
		if err := work(1); err != nil {
			return 0, err
		}
		step, err := nextSubstitutionTypeBlock(rt, current, base)
		if err != nil {
			return 0, err
		}
		if step.done {
			return blocks, nil
		}
		blocks |= step.block
		current = step.parent
	}
	return 0, newBuildDefect("complex type derivation graph is cyclic")
}

func baseSubstitutionTypeBlock(rt *schemaBuild, base TypeID) (DerivationMask, error) {
	baseID, ok := base.complexID()
	if !ok {
		return 0, nil
	}
	baseType, ok := rt.ComplexTypeDerivation(baseID)
	if !ok {
		return 0, newBuildDefect("substitution type derivation references invalid base")
	}
	return baseType.Block, nil
}

type substitutionTypeBlockStep struct {
	parent complexTypeID
	block  DerivationMask
	done   bool
}

func nextSubstitutionTypeBlock(
	rt *schemaBuild,
	current complexTypeID,
	base TypeID,
) (substitutionTypeBlockStep, error) {
	typ, ok := rt.ComplexTypeDerivation(current)
	if !ok {
		return substitutionTypeBlockStep{}, newBuildDefect("substitution type derivation references invalid type")
	}
	if typ.Base == base {
		return substitutionTypeBlockStep{done: true}, nil
	}
	parent, ok := typ.Base.complexID()
	if !ok {
		return substitutionTypeBlockStep{done: true}, nil
	}
	parentType, ok := rt.ComplexTypeDerivation(parent)
	if !ok {
		return substitutionTypeBlockStep{}, newBuildDefect("substitution type derivation references invalid base")
	}
	return substitutionTypeBlockStep{block: parentType.Block, parent: parent}, nil
}

func derivationKindMask(kind derivationKind) DerivationMask {
	switch kind {
	case derivationKindExtension:
		return DerivationExtension
	case derivationKindRestriction:
		return DerivationRestriction
	case derivationKindNone:
		return 0
	default:
	}
	return 0
}

// complexSimpleContentCore follows current's complex derivation steps to the
// simple type its simple content is derived from, returning that type and the
// methods of the complex steps taken, or NoSimpleType when the chain ends
// without a simple base.
func complexSimpleContentCore(rt *schemaBuild, current complexTypeID, work func(int) error) (SimpleTypeID, DerivationMask, error) {
	var steps DerivationMask
	for range len(rt.ComplexTypes) {
		if err := work(1); err != nil {
			return NoSimpleType, 0, err
		}
		derivation, found := rt.ComplexTypeDerivation(current)
		if !found {
			return NoSimpleType, 0, newBuildDefect("complex type derivation references invalid type")
		}
		steps |= derivationKindMask(derivation.Kind)
		if simple, isSimple := derivation.Base.simpleID(); isSimple {
			return simple, steps, nil
		}
		var isComplex bool
		if current, isComplex = derivation.Base.complexID(); !isComplex {
			return NoSimpleType, 0, nil
		}
	}
	return NoSimpleType, 0, newBuildDefect("complex type derivation graph is cyclic")
}

func complexAnyTypeDerivationMask(
	rt *schemaBuild,
	derived complexTypeID,
	work func(int) error,
) (DerivationMask, bool, error) {
	var mask DerivationMask
	for range len(rt.ComplexTypes) {
		step, err := nextComplexAnyTypeDerivation(rt, derived, work)
		if err != nil {
			return 0, false, err
		}
		if !step.valid {
			return 0, false, nil
		}
		mask |= step.mask
		if step.done {
			return mask, true, nil
		}
		derived = step.next
	}
	return 0, false, newBuildDefect("complex type derivation graph is cyclic")
}

type complexAnyTypeDerivationStep struct {
	next  complexTypeID
	mask  DerivationMask
	done  bool
	valid bool
}

func nextComplexAnyTypeDerivation(
	rt *schemaBuild,
	derived complexTypeID,
	work func(int) error,
) (complexAnyTypeDerivationStep, error) {
	if err := work(1); err != nil {
		return complexAnyTypeDerivationStep{}, err
	}
	if derived == rt.AnyType {
		return complexAnyTypeDerivationStep{done: true, valid: true}, nil
	}
	typ, ok := rt.ComplexTypeDerivation(derived)
	if !ok {
		return complexAnyTypeDerivationStep{}, newBuildDefect("complex type derivation references invalid type")
	}
	step := complexAnyTypeDerivationStep{mask: derivationKindMask(typ.Kind), valid: true}
	if typ.Base.isSimple() {
		step.mask |= DerivationRestriction
		step.done = true
		return step, nil
	}
	parent, ok := typ.Base.complexID()
	if !ok {
		return complexAnyTypeDerivationStep{}, nil
	}
	step.next = parent
	return step, nil
}

func simpleTypeDerivationMaskOf(
	rt *schemaBuild,
	derived, base SimpleTypeID,
	work func(int) error,
) (DerivationMask, bool, error) {
	if derived == base {
		return 0, true, nil
	}
	if err := work(2); err != nil {
		return 0, false, err
	}
	st, ok, err := rt.SimpleTypeDerivation(derived)
	if err != nil || !ok {
		return 0, false, err
	}
	baseType, ok, err := rt.SimpleTypeDerivation(base)
	if err != nil || !ok {
		return 0, false, err
	}
	if baseType.Variety != value.Union {
		return simpleTypeBaseChainDerivationMask(rt, base, st, work)
	}
	return simpleTypeUnionDerivationMask(rt, derived, base, work)
}

func simpleTypeBaseChainDerivationMask(
	rt *schemaBuild,
	base SimpleTypeID,
	st simpleTypeDerivation,
	work func(int) error,
) (DerivationMask, bool, error) {
	for {
		step, err := nextSimpleBaseDerivation(rt, base, st, work)
		if err != nil || !step.valid {
			return 0, false, err
		}
		if step.found {
			return DerivationRestriction, true, nil
		}
		st = step.typ
	}
}

type simpleBaseDerivationStep struct {
	typ   simpleTypeDerivation
	found bool
	valid bool
}

// nextSimpleBaseDerivation steps from typ to its base. The base chain ends:
// value.Builder keeps the references between simple types acyclic.
func nextSimpleBaseDerivation(
	rt *schemaBuild,
	base SimpleTypeID,
	typ simpleTypeDerivation,
	work func(int) error,
) (simpleBaseDerivationStep, error) {
	if typ.Base == NoSimpleType {
		return simpleBaseDerivationStep{}, nil
	}
	if typ.Base == base {
		return simpleBaseDerivationStep{found: true, valid: true}, nil
	}
	if err := work(1); err != nil {
		return simpleBaseDerivationStep{}, err
	}
	nextType, ok, err := rt.SimpleTypeDerivation(typ.Base)
	if err != nil || !ok {
		return simpleBaseDerivationStep{}, err
	}
	return simpleBaseDerivationStep{typ: nextType, valid: true}, nil
}

type simpleTypeDerivationFrame struct {
	derived SimpleTypeID
	base    SimpleTypeID
	next    int
	entered bool
}

func simpleTypeUnionDerivationMask(
	rt *schemaBuild,
	derived, base SimpleTypeID,
	work func(int) error,
) (DerivationMask, bool, error) {
	limit := simpleTypeDerivationPairLimit(len(rt.SimpleTypes))
	if err := work(min(limit, 1_024) + 2); err != nil {
		return 0, false, err
	}
	search := simpleTypeUnionDerivationSearch{
		rt:    rt,
		work:  work,
		limit: limit,
		stack: make([]simpleTypeDerivationFrame, 0, min(limit, 1_024)),
		seen:  make(map[[2]SimpleTypeID]struct{}),
	}
	search.push(derived, base)
	for len(search.stack) != 0 {
		found, err := search.advance()
		if err != nil {
			return 0, false, err
		}
		if found {
			return DerivationRestriction, true, nil
		}
	}
	return 0, false, nil
}

// simpleTypeUnionDerivationSearch is a depth-first search over (derived, base)
// pairs. seen holds each entered pair, which is not entered again: a finished
// pair is not derived, and a pair still on the stack is never reached from
// below it, since value.Builder keeps the references between simple types
// acyclic.
type simpleTypeUnionDerivationSearch struct {
	rt    *schemaBuild
	work  func(int) error
	seen  map[[2]SimpleTypeID]struct{}
	stack []simpleTypeDerivationFrame
	limit int
}

func (s *simpleTypeUnionDerivationSearch) advance() (bool, error) {
	if err := s.work(3); err != nil {
		return false, err
	}
	last := len(s.stack) - 1
	frame := &s.stack[last]
	if frame.derived == frame.base {
		return true, nil
	}
	types, open, err := s.open(last, frame)
	if !open {
		return false, err
	}
	members := unionMembers(types.base)
	memberCount := len(members)
	if frame.next < memberCount {
		return s.visitMember(frame, members[frame.next])
	}
	if frame.next == memberCount {
		frame.next++
		if found, continued := s.visitBase(frame, types.derived); found || continued {
			return found, nil
		}
	}
	s.pop(last)
	return false, nil
}

type simpleTypeDerivationFrameTypes struct {
	derived simpleTypeDerivation
	base    simpleTypeDerivation
}

// open reads the types of the top frame and enters it. It reports false, after
// popping the frame, when either type is missing or the pair was already
// entered, and false with the error of a failed read or work charge.
func (s *simpleTypeUnionDerivationSearch) open(
	last int,
	frame *simpleTypeDerivationFrame,
) (simpleTypeDerivationFrameTypes, bool, error) {
	derived, ok, err := s.rt.SimpleTypeDerivation(frame.derived)
	if err != nil || !ok {
		s.pop(last)
		return simpleTypeDerivationFrameTypes{}, false, err
	}
	base, ok, err := s.rt.SimpleTypeDerivation(frame.base)
	if err != nil || !ok {
		s.pop(last)
		return simpleTypeDerivationFrameTypes{}, false, err
	}
	if handled, err := s.enter(last, frame); handled || err != nil {
		return simpleTypeDerivationFrameTypes{}, false, err
	}
	return simpleTypeDerivationFrameTypes{derived: derived, base: base}, true, nil
}

func (s *simpleTypeUnionDerivationSearch) enter(
	last int,
	frame *simpleTypeDerivationFrame,
) (bool, error) {
	if frame.entered {
		return false, nil
	}
	pair := [2]SimpleTypeID{frame.derived, frame.base}
	if _, entered := s.seen[pair]; entered {
		s.pop(last)
		return true, nil
	}
	if err := s.work(1); err != nil {
		return false, err
	}
	s.seen[pair] = struct{}{}
	frame.entered = true
	return false, nil
}

// unionMembers returns the {member type definitions} a derivation can pass
// through from typ: none unless typ is a union without facets, as I-010 of
// docs/spec/INTERPRETATIONS.md records for restricted unions.
func unionMembers(typ simpleTypeDerivation) []SimpleTypeID {
	if typ.Variety != value.Union || typ.UnionHasFacets {
		return nil
	}
	return typ.Union
}

func (s *simpleTypeUnionDerivationSearch) visitMember(
	frame *simpleTypeDerivationFrame,
	member SimpleTypeID,
) (bool, error) {
	if err := s.work(1); err != nil {
		return false, err
	}
	frame.next++
	if frame.derived == member {
		return true, nil
	}
	if _, entered := s.seen[[2]SimpleTypeID{frame.derived, member}]; !entered {
		s.push(frame.derived, member)
	}
	return false, nil
}

func (s *simpleTypeUnionDerivationSearch) visitBase(
	frame *simpleTypeDerivationFrame,
	derived simpleTypeDerivation,
) (found, handled bool) {
	if derived.Base == NoSimpleType {
		return false, false
	}
	if derived.Base == frame.base {
		return true, true
	}
	if _, entered := s.seen[[2]SimpleTypeID{derived.Base, frame.base}]; !entered {
		s.push(derived.Base, frame.base)
	}
	return false, true
}

func (s *simpleTypeUnionDerivationSearch) push(derived, base SimpleTypeID) {
	s.stack = appendDFSFrame(s.stack, simpleTypeDerivationFrame{derived: derived, base: base}, s.limit)
}

func (s *simpleTypeUnionDerivationSearch) pop(last int) {
	s.stack = s.stack[:last]
}

// unionMemberWalk is the scratch state of union membership walks, reused
// across the substitution edges of one compile. Between walks seen is empty:
// each walk clears exactly the bits it set, so a walk costs what it visits,
// not the number of simple types.
type unionMemberWalk struct {
	seen    []uint64
	marked  []SimpleTypeID
	pending []SimpleTypeID
}

// reaches reports whether derived equals base or is reached from base through
// {member type definitions} alone, descending into members that are
// themselves unions, along the edges unionMembers gives. Such a derivation
// takes no base-chain step.
func (w *unionMemberWalk) reaches(
	rt *schemaBuild,
	derived, base SimpleTypeID,
	work func(int) error,
) (bool, error) {
	if derived == base {
		return true, nil
	}
	typ, ok, err := rt.SimpleTypeDerivation(base)
	if err != nil || !ok || len(unionMembers(typ)) == 0 {
		return false, err
	}
	if words := (len(rt.SimpleTypes) + 63) / 64; len(w.seen) != words {
		w.seen = make([]uint64, words)
	}
	defer w.reset()
	w.mark(base)
	w.pending = append(w.pending, base)
	for len(w.pending) != 0 {
		last := len(w.pending) - 1
		current := w.pending[last]
		w.pending = w.pending[:last]
		if current == derived {
			return true, nil
		}
		if err := w.pushUnseenMembers(rt, current, work); err != nil {
			return false, err
		}
	}
	return false, nil
}

func (w *unionMemberWalk) pushUnseenMembers(rt *schemaBuild, current SimpleTypeID, work func(int) error) error {
	typ, ok, err := rt.SimpleTypeDerivation(current)
	if err != nil || !ok {
		return err
	}
	members := unionMembers(typ)
	if err := work(1 + len(members)); err != nil {
		return err
	}
	for _, id := range members {
		if w.mark(id) {
			w.pending = append(w.pending, id)
		}
	}
	return nil
}

func (w *unionMemberWalk) mark(id SimpleTypeID) bool {
	if !markSimpleTypeSeen(w.seen, id) {
		return false
	}
	w.marked = append(w.marked, id)
	return true
}

func (w *unionMemberWalk) reset() {
	for _, id := range w.marked {
		w.seen[uint64(id)/64] &^= uint64(1) << (uint64(id) % 64)
	}
	w.marked = w.marked[:0]
	w.pending = w.pending[:0]
}

// markSimpleTypeSeen sets id in seen and reports whether it was unset. An ID
// beyond seen names no simple type, so it reports false.
func markSimpleTypeSeen(seen []uint64, id SimpleTypeID) bool {
	word, bit := uint64(id)/64, uint64(1)<<(uint64(id)%64)
	if word >= uint64(len(seen)) || seen[word]&bit != 0 {
		return false
	}
	seen[word] |= bit
	return true
}

func simpleTypeDerivationPairLimit(count int) int {
	if count <= 0 {
		return math.MaxInt
	}
	if count > math.MaxInt/count {
		return math.MaxInt
	}
	return count * count
}

func complexTypeDerivationMask(
	rt *schemaBuild,
	derived, base complexTypeID,
	work func(int) error,
) (DerivationMask, bool, error) {
	if !validComplexTypeID(base, len(rt.ComplexTypes)) {
		return 0, false, newBuildDefect("complex type derivation references invalid base")
	}
	var mask DerivationMask
	for range len(rt.ComplexTypes) {
		step, ok, err := complexParentDerivation(rt, derived, work)
		if err != nil {
			return 0, false, err
		}
		if !ok {
			return 0, false, nil
		}
		mask |= step.mask
		if step.parent == base {
			return mask, true, nil
		}
		derived = step.parent
	}
	return 0, false, newBuildDefect("complex type derivation graph is cyclic")
}

type complexParentDerivationStep struct {
	parent complexTypeID
	mask   DerivationMask
}

func complexParentDerivation(
	rt *schemaBuild,
	derived complexTypeID,
	work func(int) error,
) (complexParentDerivationStep, bool, error) {
	if err := work(1); err != nil {
		return complexParentDerivationStep{}, false, err
	}
	typ, ok := rt.ComplexTypeDerivation(derived)
	if !ok {
		return complexParentDerivationStep{}, false, newBuildDefect("complex type derivation references invalid type")
	}
	parent, ok := typ.Base.complexID()
	if !ok {
		return complexParentDerivationStep{}, false, nil
	}
	return complexParentDerivationStep{parent: parent, mask: derivationKindMask(typ.Kind)}, true, nil
}
