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

// compareQNameText orders interned names a and b by compareExpandedName.
func compareQNameText(names *nameTable, a, b QName) int {
	return compareExpandedName(
		ExpandedName{Namespace: names.Namespace(a.namespace), Local: names.Local(a.local)},
		ExpandedName{Namespace: names.Namespace(b.namespace), Local: names.Local(b.local)},
	)
}
