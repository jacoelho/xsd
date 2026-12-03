package schema

import (
	"cmp"
	"maps"
	"slices"
)

// sortedQNames returns map keys ordered by expanded name text.
func sortedQNames[T any](m map[QName]T, names nameTable) []QName {
	return slices.SortedFunc(maps.Keys(m), func(a, b QName) int {
		return compareQNameText(&names, a, b)
	})
}

// compareExpandedName is the expanded-name order: namespace URI, then local
// name, both by text. It is the only definition of that order, used by every
// diagnostic that lists or picks names and by every check that stops at its
// first failure, so none of them depends on the order in which names were
// interned.
func compareExpandedName(a, b ExpandedName) int {
	if n := compareNamespaceURI(a.Namespace, b.Namespace); n != 0 {
		return n
	}
	return cmp.Compare(a.Local, b.Local)
}

// compareNamespaceURI orders namespace URIs by text, the first key of
// compareExpandedName.
func compareNamespaceURI(a, b string) int {
	return cmp.Compare(a, b)
}

// compareNamespaces orders namespaces a and b by compareNamespaceURI. It
// reads both names, where the read view of a published schema orders them
// by rank (nameReadView.compareNamespaces).
func (n *nameTable) compareNamespaces(a, b namespaceID) int {
	return compareNamespaceURI(n.Namespace(a), n.Namespace(b))
}

// namespaceRanks returns, by namespace ID, the position of the name of each
// interned namespace among those names in the order of compareNamespaceURI.
// Ordering the namespaces reads their names; a caller that orders items by
// their namespaces compares ranks and reads no name for an item.
func (n *nameTable) namespaceRanks() []uint32 {
	count := len(n.namespaces)
	ranks := make([]uint32, 2*count)
	order := ranks[count:]
	for id := range order {
		order[id] = uint32(id)
	}
	slices.SortFunc(order, func(a, b uint32) int {
		return n.compareNamespaces(namespaceID(a), namespaceID(b))
	})
	for rank, id := range order {
		ranks[id] = uint32(rank)
	}
	return ranks[:count:count]
}

// compareQNameText orders interned names a and b by compareExpandedName.
func compareQNameText(names *nameTable, a, b QName) int {
	return compareExpandedName(
		ExpandedName{Namespace: names.Namespace(a.namespace), Local: names.Local(a.local)},
		ExpandedName{Namespace: names.Namespace(b.namespace), Local: names.Local(b.local)},
	)
}
