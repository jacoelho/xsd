package value

// listNamespaces numbers the distinct namespace names of the QName and
// NOTATION items of one list from 1, in order of first occurrence, and links
// them for the value (valueNamespace). The list writes every such item by the
// number of its namespace, so its canonical text and identity copy no name.
// Equal lists number their namespaces alike, so the numbers and the names
// keep two lists equal exactly when their items are. The empty namespace name
// has no number.
//
// first serves a list of one namespace without the map. A lookup compares or
// hashes the name, so it reads the name's bytes unless the resolver returned
// the string first holds.
type listNamespaces struct {
	rest  map[string]uint32
	first *valueNamespace
	last  *valueNamespace
}

// isFirst reports whether namespace is the list's first, whose number is 1.
// It is the whole lookup for all but the first item of a list in one
// namespace.
func (n *listNamespaces) isFirst(namespace string) bool {
	return n.first != nil && n.first.name == namespace
}

// number returns the number of namespace, which is neither empty nor the
// list's first, and the bytes the list counts for the name
// (parsedValue.textBytes): none when an earlier item of the list had it.
func (n *listNamespaces) number(namespace string) (number uint32, nameBytes int) {
	if n.first == nil {
		n.first = &valueNamespace{name: namespace}
		n.last = n.first
		return 1, len(namespace) + 2
	}
	if earlier, seen := n.rest[namespace]; seen {
		return earlier, 0
	}
	if n.rest == nil {
		n.rest = make(map[string]uint32)
	}
	//nolint:gosec // A list holds at most MaxUint32 items (evalListField), so its distinct namespaces fit.
	number = uint32(len(n.rest)) + 2
	n.rest[namespace] = number
	n.last.next = &valueNamespace{name: namespace}
	n.last = n.last.next
	return number, len(namespace) + 2
}
