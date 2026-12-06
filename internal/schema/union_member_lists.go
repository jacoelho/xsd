package schema

import (
	"cmp"
	"encoding/binary"
	"math"
	"slices"

	"github.com/jacoelho/xsd/internal/value"
)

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
// derivation can pass through, and otherwise one allocation that holds the
// list of each distinct member set once and room to order the longest. It
// works in storage the forest no longer needs: sameAs, a word for each type,
// and forest.order, which holds the pre-order again when it returns a list.
func newUnionMemberLists(forest derivationForest, sameAs []int, simpleType simpleDerivationOf) (unionMemberLists, error) {
	count := len(forest.in)
	owned, err := collectUnionMemberOwners(forest.order[:0], count, simpleType)
	if err != nil || len(owned.ids) == 0 {
		return nil, err
	}
	distinct, err := shareEqualUnionMemberSets(owned, sameAs, simpleType)
	if err != nil {
		return nil, err
	}
	if int64(count)*2+int64(distinct)+int64(owned.longest) > math.MaxUint32 {
		return nil, errSimpleDerivationTypeInvalid
	}
	lists := make(unionMemberLists, 2*count, 2*count+distinct+owned.longest)
	if lists, err = placeUnionMembers(lists, owned.ids, sameAs, forest, simpleType); err != nil {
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

// placeUnionMembers orders at the end of lists the members of each owner that
// sameAs gives no earlier owner, and gives every other owner the bounds of
// that earlier one. owners is in ID order.
func placeUnionMembers(lists unionMemberLists, owners, sameAs []int, forest derivationForest, simpleType simpleDerivationOf) (unionMemberLists, error) {
	for _, id := range owners {
		if first := sameAs[id]; first != id {
			lists[2*id], lists[2*id+1] = lists[2*first], lists[2*first+1]
			continue
		}
		start := len(lists)
		var err error
		if lists, err = appendOrderedUnionMembers(lists, SimpleTypeID(id), forest, simpleType); err != nil { //nolint:gosec // owners holds the indexes of simple types.
			return nil, err
		}
		lists[2*id], lists[2*id+1] = uint32(start), uint32(len(lists)) //nolint:gosec // The bounds and members of every list fit uint32, as checked before the allocation.
	}
	return lists, nil
}

// unionMemberOwners names, in ID order, the types that have a member list of
// their own, which excludes a restriction that shares the list of its base.
type unionMemberOwners struct {
	ids []int
	// longest counts the members of the longest list.
	longest int
}

// collectUnionMemberOwners appends the owners to ids.
func collectUnionMemberOwners(ids []int, count int, simpleType simpleDerivationOf) (unionMemberOwners, error) {
	owned := unionMemberOwners{ids: ids}
	for id := range count {
		members, sharedWith, err := derivationUnionMembers(simpleType, SimpleTypeID(id))
		if err != nil {
			return unionMemberOwners{}, err
		}
		if len(members) == 0 || sharedWith != NoSimpleType {
			continue
		}
		owned.ids = append(owned.ids, id)
		owned.longest = max(owned.longest, len(members))
	}
	return owned, nil
}

// shareEqualUnionMemberSets stores in sameAs, for each owner, the first owner
// that has its set of members, the owner itself when no earlier one has, and
// returns how many members those first owners hold. It finds a set in a map
// by its member IDs in ascending order, so two sets are compared only by the
// map and the work for an owner does not depend on the sets of the others.
func shareEqualUnionMemberSets(owned unionMemberOwners, sameAs []int, simpleType simpleDerivationOf) (int, error) {
	if len(owned.ids) == 1 {
		sameAs[owned.ids[0]] = owned.ids[0]
		return owned.longest, nil
	}
	sorted := make([]SimpleTypeID, 0, owned.longest)
	key := make([]byte, 0, 4*owned.longest)
	first := make(map[string]int)
	distinct := 0
	for _, id := range owned.ids {
		members, _, err := derivationUnionMembers(simpleType, SimpleTypeID(id)) //nolint:gosec // owned.ids holds the indexes of simple types.
		if err != nil {
			return 0, err
		}
		sorted = append(sorted[:0], members...)
		slices.Sort(sorted)
		key = key[:0]
		for _, member := range sorted {
			key = binary.BigEndian.AppendUint32(key, uint32(member))
		}
		if earlier, found := first[string(key)]; found {
			sameAs[id] = earlier
			continue
		}
		first[string(key)] = id
		sameAs[id] = id
		distinct += len(members)
	}
	return distinct, nil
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
