package value

import (
	"encoding/binary"
	"strconv"
	"strings"
)

// listNamespaces numbers the distinct namespace names of the QName and
// NOTATION items of one list from 1, in order of first occurrence. The list
// writes a namespace name in full for the first item that has it and its
// number for every later one (listName), so its enumeration key, canonical
// text and identity hold each distinct name once. Equal lists number their
// namespaces alike, so the numbers keep two lists equal exactly when their
// items are. The empty namespace name has no number.
//
// first serves a list of one namespace without the map. A lookup compares or
// hashes the name, so it reads the name's bytes unless the resolver returned
// the string first holds.
type listNamespaces struct {
	rest  map[string]uint32
	first string
}

// number returns the number of namespace, which is not empty, and whether an
// earlier item of the list had it.
func (n *listNamespaces) number(namespace string) (number uint32, repeated bool) {
	switch n.first {
	case "":
		n.first = namespace
		return 1, false
	case namespace:
		return 1, true
	}
	if number, repeated = n.rest[namespace]; repeated {
		return number, true
	}
	if n.rest == nil {
		n.rest = make(map[string]uint32)
	}
	//nolint:gosec // A list holds at most MaxUint32 items (evalListField), so its distinct namespaces fit.
	number = uint32(len(n.rest)) + 2
	n.rest[namespace] = number
	return number, false
}

// listName is one QName or NOTATION item as its list writes it. number is the
// item's namespace in listNamespaces, 0 for the empty name, and repeated
// reports that an earlier item had that namespace.
type listName struct {
	name     *ExpandedName
	number   uint32
	repeated bool
}

// appendEnumerationKey appends the item's key: its kind, then 0 and the
// namespace name or else the number of a repeated namespace, then the local
// name. The key of a list determines its items, because the numbers follow
// from the names written before them.
func (n listName) appendEnumerationKey(b []byte, kind primitiveKind) []byte {
	b = append(b, byte(kind))
	if n.repeated {
		b = binary.AppendUvarint(b, uint64(n.number))
	} else {
		b = append(b, 0)
		b = appendKeyText(b, n.name.Namespace)
	}
	return appendKeyText(b, n.name.Local)
}

// listNameReference starts the text of an item with a repeated namespace. No
// other item text starts with it: a local name is an NCName, and a namespace
// written in full follows "{".
const listNameReference = '#'

// textBytes returns the length of what writeText writes.
func (n listName) textBytes() int {
	switch {
	case n.name.Namespace == "":
		return len(n.name.Local)
	case !n.repeated:
		return len(n.name.Namespace) + 2 + len(n.name.Local)
	}
	var digits [10]byte
	return 2 + len(strconv.AppendUint(digits[:0], uint64(n.number), 10)) + len(n.name.Local)
}

// writeText writes the item's canonical text, which is also its identity
// spelling: formatExpandedName for the first item of a namespace, and
// "#n:local" for an item whose namespace is the list's n-th.
func (n listName) writeText(b *strings.Builder) {
	if !n.repeated {
		if n.name.Namespace != "" {
			b.WriteByte('{')
			b.WriteString(n.name.Namespace)
			b.WriteByte('}')
		}
		b.WriteString(n.name.Local)
		return
	}
	var digits [10]byte
	b.WriteByte(listNameReference)
	b.Write(strconv.AppendUint(digits[:0], uint64(n.number), 10))
	b.WriteByte(':')
	b.WriteString(n.name.Local)
}
