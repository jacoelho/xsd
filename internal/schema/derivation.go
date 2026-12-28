package schema

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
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
	return simpleTypeDerivation{Union: view.Members, Base: view.Base, Variety: view.Variety, UnionHasFacets: view.UnionHasFacets}, nil
}

// complexTypeDerivation is the graph metadata needed to test complex-type derivation.
type complexTypeDerivation struct {
	Base  TypeID
	Kind  derivationKind
	Block DerivationMask
}

// newComplexTypeDerivationForComplexType returns the derivation projection the
// compile-time walks of schemaBuild read for one complex type; the published
// index is built from complexTypeMetadata.
func newComplexTypeDerivationForComplexType(ct complexTypeMetadata) complexTypeDerivation {
	return complexTypeDerivation{
		Base:  ct.Base,
		Kind:  ct.Derivation,
		Block: ct.Block,
	}
}

// typeDerivationIndex is the published type-derivation index that
// validation-time derivation checks read. It retains only graph facts; value
// programs remain the authority for simple-type semantics and facets.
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
	errSimpleDerivationNoValueType    = xsderrors.InternalInvariant("simple type has no value definition", nil)
	errSimpleDerivationTypeInvalid    = xsderrors.InternalInvariant("simple type derivation references invalid type", nil)
	errSimpleDerivationUnionNested    = xsderrors.InternalInvariant("simple type union holds a union without facets as a member", nil)
	errDerivationAnyTypeInvalid       = xsderrors.InternalInvariant("type derivation projection stores invalid anyType", nil)
	errSimpleDerivationCycle          = xsderrors.InternalInvariant("simple type derivation graph contains a cycle", nil)
	errComplexDerivationWalkInvalid   = xsderrors.InternalInvariant("complex type derivation references invalid type", nil)
	errComplexDerivationCycle         = xsderrors.InternalInvariant("complex type derivation graph contains a cycle", nil)
	errSimpleDerivationBaseInvalid    = xsderrors.InternalInvariant("simple type derivation graph references invalid base", nil)
	errComplexDerivationBaseInvalid   = xsderrors.InternalInvariant("complex type derivation graph references invalid base", nil)
	errComplexDerivationSimpleInvalid = xsderrors.InternalInvariant("complex type derivation graph references invalid simple base", nil)
	errDerivationKindInvalid          = xsderrors.InternalInvariant("complex type derivation graph stores invalid derivation kind", nil)
)

// simpleDerivationOf reads the derivation projection of one simple type of
// the graph an index is built from.
type simpleDerivationOf func(SimpleTypeID) (simpleTypeDerivation, error)

// newTypeDerivationIndexForTypes builds the derivation index, reading the
// structure of every simple type from the builder that completed it.
func newTypeDerivationIndexForTypes(
	anyType complexTypeID,
	builder *value.Builder,
	simpleTypes []simpleType,
	complexTypes []complexTypeMetadata,
) (*typeDerivationIndex, error) {
	return newTypeDerivationIndex(anyType, len(simpleTypes), func(id SimpleTypeID) (simpleTypeDerivation, error) {
		if simpleTypes[id].Missing {
			return simpleTypeDerivation{Base: NoSimpleType}, nil
		}
		return valueSimpleTypeDerivation(builder, id)
	}, complexTypes)
}

func newTypeDerivationIndex(
	anyType complexTypeID,
	simpleCount int,
	simpleType simpleDerivationOf,
	complexTypes []complexTypeMetadata,
) (*typeDerivationIndex, error) {
	if !validID(anyType, len(complexTypes)) {
		return nil, errDerivationAnyTypeInvalid
	}
	index := &typeDerivationIndex{anyType: anyType}
	if err := buildTypeDerivationIndex(index, simpleCount, simpleType, complexTypes); err != nil {
		return nil, err
	}
	return index, nil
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
		if !validID(typ.Base, count) {
			return nil, errSimpleDerivationBaseInvalid
		}
		parents[i] = int(typ.Base)
	}
	return parents, nil
}

func complexDerivationParents(simpleCount int, complexTypes []complexTypeMetadata) ([]int, error) {
	parents := make([]int, len(complexTypes))
	for i := range parents {
		parents[i] = -1
		base, ok := complexTypes[i].Base.complexID()
		if ok {
			if !validID(base, len(complexTypes)) {
				return nil, errComplexDerivationBaseInvalid
			}
			parents[i] = int(base)
			continue
		}
		if base, ok := complexTypes[i].Base.simpleID(); ok && !validID(base, simpleCount) {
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
	case derivationKindRestriction:
		r.complexRestricts[index]++
	case derivationKindNone:
	default:
		return fmt.Errorf("complex type %d derivation kind %d: %w", index, kind, errDerivationKindInvalid)
	}
	r.complexSimpleMask[index] |= derivationKindMask(kind)
	return nil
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
	forest := derivationForest{
		in:    make([]uint32, len(parents)),
		out:   make([]uint32, len(parents)),
		order: make([]int, 0, len(parents)),
	}
	for i, parent := range parents {
		if parent < 0 {
			forest.visit(i, parents, firstChild, nextSibling)
		}
	}
	return forest, len(forest.order) == len(parents)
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

// visit numbers the tree of root in preorder: the entry of a node is its
// position, and its exit is the position after its last descendant.
func (f *derivationForest) visit(root int, parents, firstChild, nextSibling []int) {
	node := root
	for {
		f.in[node] = f.position()
		f.order = append(f.order, node)
		if firstChild[node] >= 0 {
			node = firstChild[node]
			continue
		}
		f.out[node] = f.position()
		for nextSibling[node] < 0 {
			node = parents[node]
			if node < 0 {
				return
			}
			f.out[node] = f.position()
		}
		node = nextSibling[node]
	}
}

func (f *derivationForest) position() uint32 {
	return uint32(len(f.order)) // #nosec G115 -- order holds each type at most once, and type IDs are uint32.
}

// AnyTypeID returns the complex type ID of xs:anyType.
func (index *typeDerivationIndex) AnyTypeID() complexTypeID {
	return index.anyType
}

// typeDerivation separates the methods tested against final from the ones
// tested against block. Direct membership in a union contributes restriction
// only to final (I-027). Each complex step also contributes a unit of work
// for the block check, which is charged only if final permits the edge.
type typeDerivation struct {
	depth                  int
	full, blocking, blocks DerivationMask
}

func deriveType(rt *schemaBuild, derived, base TypeID, work func(int) error) (typeDerivation, bool, error) {
	if err := work(1); err != nil {
		return typeDerivation{}, false, err
	}
	stop, err := derivationStop(rt, base)
	if err != nil {
		return typeDerivation{}, false, err
	}
	walk, err := walkComplexDerivation(rt, derived, stop, work)
	if err != nil {
		return typeDerivation{}, false, err
	}
	d := typeDerivation{depth: walk.depth, full: walk.methods, blocking: walk.methods, blocks: walk.between}
	if simple, ok := base.simpleID(); ok {
		return d.throughSimpleBase(rt, walk.end, simple, work)
	}
	if walk.end != base {
		if stop != rt.AnyType {
			return typeDerivation{}, false, nil
		}
		d.full |= DerivationRestriction
		d.blocking = d.full
	}
	if derived != base {
		d.blocks |= rt.ComplexTypes[stop].Block
	}
	return d, true, nil
}

func derivationStop(rt *schemaBuild, base TypeID) (complexTypeID, error) {
	if base.isSimple() {
		return rt.AnyType, nil
	}
	id, ok := base.complexID()
	if !ok {
		return 0, xsderrors.InternalInvariant("type derivation base is neither simple nor complex", nil)
	}
	if !validID(id, len(rt.ComplexTypes)) {
		return 0, errComplexDerivationWalkInvalid
	}
	return id, nil
}

func (d typeDerivation) throughSimpleBase(rt *schemaBuild, end TypeID, base SimpleTypeID, work func(int) error) (typeDerivation, bool, error) {
	if end == complexRef(rt.AnyType) {
		return typeDerivation{}, false, nil
	}
	core, ok := end.simpleID()
	if !ok {
		return typeDerivation{}, false, errComplexDerivationWalkInvalid
	}
	via, err := simpleTypeDerivationVia(rt, core, base, work)
	if err != nil || via == NoSimpleType {
		return typeDerivation{}, false, err
	}
	if core != base {
		d.full |= DerivationRestriction
		if via != core {
			d.blocking = d.full
		}
	}
	return d, true, nil
}

// derivation reports how derived derives from base. It reads no list whose
// length a schema sets: a complex or restriction step is an interval
// comparison, and a union base one binary search over its members.
func (index *typeDerivationIndex) derivation(derived, base TypeID) (DerivationMask, bool) {
	if derived == base {
		return 0, true
	}
	var mask DerivationMask
	var found bool
	derivedComplex, derivedIsComplex := derived.complexID()
	baseComplex, baseIsComplex := base.complexID()
	derivedSimple, derivedIsSimple := derived.simpleID()
	baseSimple, baseIsSimple := base.simpleID()
	switch {
	case base == complexRef(index.anyType):
		if derivedIsComplex {
			mask, found = index.complexAnyTypeDerivation(derivedComplex)
		} else if derivedIsSimple {
			mask, found = DerivationRestriction, true
		}
	case derivedIsComplex && baseIsComplex:
		mask, found = index.complexDerivation(derivedComplex, baseComplex)
	case derivedIsComplex && baseIsSimple:
		mask, found = index.complexSimpleDerivation(derivedComplex, baseSimple)
	case derivedIsSimple && baseIsSimple:
		mask, found = index.simpleDerivation(derivedSimple, baseSimple)
	}
	return mask, found
}

func (index *typeDerivationIndex) complexSimpleDerivation(derived complexTypeID, base SimpleTypeID) (DerivationMask, bool) {
	anchor := index.complexSimpleBase[derived]
	if anchor == NoSimpleType {
		return 0, false
	}
	simpleMask, found := index.simpleDerivation(anchor, base)
	if !found {
		return 0, false
	}
	return index.complexSimpleMask[derived] | simpleMask, true
}

func (index *typeDerivationIndex) simpleDerivation(derived, base SimpleTypeID) (DerivationMask, bool) {
	if derived == base {
		return 0, true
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

func (index *typeDerivationIndex) complexDerivation(derived, base complexTypeID) (DerivationMask, bool) {
	if index.complexIn[base] > index.complexIn[derived] || index.complexIn[derived] >= index.complexOut[base] {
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

func (index *typeDerivationIndex) complexAnyTypeDerivation(derived complexTypeID) (DerivationMask, bool) {
	if derived == index.anyType {
		return 0, true
	}
	if mask, ok := index.complexDerivation(derived, index.anyType); ok {
		return mask, true
	}
	if index.complexSimpleBase[derived] != NoSimpleType {
		return index.complexSimpleMask[derived] | DerivationRestriction, true
	}
	return 0, false
}

func derivationKindMask(kind derivationKind) DerivationMask {
	switch kind {
	case derivationKindExtension:
		return DerivationExtension
	case derivationKindRestriction:
		return DerivationRestriction
	case derivationKindNone:
		return 0
	}
	return 0
}

// complexDerivationWalk is the base-type steps from a type to end:
// the methods of the steps and the {prohibited substitutions} of the types
// strictly between the two.
type complexDerivationWalk struct {
	depth   int
	end     TypeID
	methods DerivationMask
	between DerivationMask
}

// walkComplexDerivation follows the base types of derived, itself included, to
// the first of stop, a simple type and xs:anyType.
func walkComplexDerivation(rt *schemaBuild, derived TypeID, stop complexTypeID, work func(int) error) (complexDerivationWalk, error) {
	walk := complexDerivationWalk{end: derived}
	for depth := range len(rt.ComplexTypes) + 1 {
		if walk.end.isSimple() || walk.end == complexRef(stop) || walk.end == complexRef(rt.AnyType) {
			walk.depth = depth
			return walk, nil
		}
		if err := work(1); err != nil {
			return complexDerivationWalk{}, err
		}
		if err := walk.step(rt, derived); err != nil {
			return complexDerivationWalk{}, err
		}
	}
	return complexDerivationWalk{}, errComplexDerivationCycle
}

func (walk *complexDerivationWalk) step(rt *schemaBuild, derived TypeID) error {
	current, ok := walk.end.complexID()
	if !ok {
		return errComplexDerivationWalkInvalid
	}
	typ, ok := rt.ComplexTypeDerivation(current)
	if !ok {
		return errComplexDerivationWalkInvalid
	}
	if walk.end != derived {
		walk.between |= typ.Block
	}
	walk.methods |= derivationKindMask(typ.Kind)
	walk.end = typ.Base
	return nil
}

const unionMembersPerStep = 64

// simpleTypeDerivationVia returns the first type of derived's base chain,
// derived included, that is base or one of the members unionMembers gives base,
// or NoSimpleType when derived does not derive from base. No such member is
// itself a union without facets (appendFlattenedUnionMember), so membership is
// one level deep.
func simpleTypeDerivationVia(
	rt *schemaBuild,
	derived, base SimpleTypeID,
	work func(int) error,
) (SimpleTypeID, error) {
	if derived == base {
		return base, nil
	}
	baseType, ok, err := rt.SimpleTypeDerivation(base)
	if err != nil || !ok {
		return NoSimpleType, err
	}
	return firstInBaseChain(rt, derived, base, unionMembers(baseType), work)
}

func firstInBaseChain(
	rt *schemaBuild,
	derived, base SimpleTypeID,
	members []SimpleTypeID,
	work func(int) error,
) (SimpleTypeID, error) {
	steps := 1 + (len(members)+unionMembersPerStep-1)/unionMembersPerStep
	for current := derived; current != NoSimpleType; {
		if err := work(steps); err != nil {
			return NoSimpleType, err
		}
		typ, ok, err := rt.SimpleTypeDerivation(current)
		if err != nil || !ok {
			return NoSimpleType, err
		}
		if current == base || slices.Contains(members, current) {
			return current, nil
		}
		current = typ.Base
	}
	return NoSimpleType, nil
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
