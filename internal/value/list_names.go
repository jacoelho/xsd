package value

// listNamespaces numbers the distinct namespace names of the QName and
// NOTATION items of one list from 1, in order of first occurrence, and links
// them for the value (valueNamespace). The list writes every such item by the
// number of its namespace, so its canonical text and identity copy no name.
// Equal lists number their namespaces alike, so the numbers and the names
// keep two lists equal exactly when their items are. The empty namespace name
// has no number.
//
// A namespace is found by the ID its resolver gave it
// (ExpandedName.NamespaceID), and its name is not read. first and firstID
// serve a list of one namespace without a map.
type listNamespaces struct {
	byID    map[uint32]uint32
	first   *valueNamespace
	last    *valueNamespace
	count   uint32
	firstID uint32
}

// isFirst reports whether the namespace the resolver gave id is the list's
// first, whose number is 1. It is the whole lookup for all but the first item
// of a list in one namespace.
func (n *listNamespaces) isFirst(id uint32) bool {
	return n.first != nil && id == n.firstID
}

// number returns the number of namespace, which the resolver gave id and
// which is neither empty nor the list's first, and the bytes the list counts
// for the namespace name (parsedValue.textBytes): none when an earlier item
// of the list had it.
func (n *listNamespaces) number(namespace string, id uint32) (number uint32, nameBytes int) {
	if n.first == nil {
		n.first = &valueNamespace{name: namespace}
		n.last, n.firstID, n.count = n.first, id, 1
		return 1, len(namespace) + 2
	}
	if earlier, seen := n.byID[id]; seen {
		return earlier, 0
	}
	// A list holds at most MaxUint32 items (evalList), so its distinct
	// namespaces fit.
	n.count++
	if n.byID == nil {
		n.byID = make(map[uint32]uint32)
	}
	n.byID[id] = n.count
	n.last.next = &valueNamespace{name: namespace}
	n.last = n.last.next
	return n.count, len(namespace) + 2
}
