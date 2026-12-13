package value

import (
	"strconv"
	"strings"
)

// valueNamespace is one of the distinct namespace names of the QName and
// NOTATION items of a list Value, linked in the order the list first has
// them. The list writes those items by reference (writeNameReference): the
// number of a name is its position here, counted from 1. A name is the string
// the resolver returned, so a value copies no namespace name, however many of
// its items have it; only DiagnosticText and IdentityKey write one. The nodes are immutable once the value is published.
type valueNamespace struct {
	next *valueNamespace
	name string
}

// at returns the name with number, which the value has.
func (n *valueNamespace) at(number uint32) string {
	for ; number > 1; number-- {
		n = n.next
	}
	return n.name
}

// equal reports whether n and other hold the same names in the same order.
func (n *valueNamespace) equal(other *valueNamespace) bool {
	for ; n != nil && other != nil; n, other = n.next, other.next {
		if n.name != other.name {
			return false
		}
	}
	return n == other
}

// namedText returns the text of a value that hasNamespaces with every name
// written "{namespace}local", or its start once that holds literalTextBytes,
// which bounds the names at looks up.
func (v Value) namedText() string {
	if !v.facts.has(valueNamespacedAtom) {
		return string(appendNamedText(nil, v.canonical, v.namespaces.at))
	}
	if !v.facts.has(valueAtomCanonical) {
		return ""
	}
	if len(v.canonical) >= literalTextBytes {
		return "{" + v.canonical[:literalTextBytes]
	}
	return "{" + v.canonical + "}" + v.identity
}

// namedIdentityKey returns the identity key of a value that hasNamespaces.
// A list's key ends with its namespace names, each framed by its length, after
// a byte that starts no item.
func (v Value) namedIdentityKey() string {
	var b strings.Builder
	if v.facts.has(valueNamespacedAtom) {
		b.Grow(4 + len(v.canonical) + len(v.identity))
		b.WriteString(primitiveIdentityTag(v.facts.identityKind()))
		b.WriteByte('{')
		b.WriteString(v.canonical)
		b.WriteByte('}')
		b.WriteString(v.identity)
		return b.String()
	}
	size := 3 + len(v.identity)
	for n := v.namespaces; n != nil; n = n.next {
		size += len(n.name) + 21
	}
	b.Grow(size)
	b.WriteString(listIdentityTag)
	b.WriteString(v.identity)
	b.WriteByte(listIdentityNamespaces)
	var digits [20]byte
	for n := v.namespaces; n != nil; n = n.next {
		b.Write(strconv.AppendInt(digits[:0], int64(len(n.name)), 10))
		b.WriteByte(':')
		b.WriteString(n.name)
	}
	return b.String()
}

// listIdentityNamespaces follows the items of a list key that has namespace
// names. An item starts with the decimal length of its frame, so the byte
// starts none.
const listIdentityNamespaces = '\x1f'

// appendNamedText appends text with every name written "{namespace}local",
// text writing its QName and NOTATION values by reference, and stops once dst
// holds literalTextBytes bytes. namespace returns the name a number refers to.
func appendNamedText(dst []byte, text string, namespace func(number uint32) string) []byte {
	for len(dst) < literalTextBytes && text != "" {
		window := text[:min(len(text), literalTextBytes-len(dst))]
		reference := strings.IndexByte(window, nameReference)
		if reference < 0 {
			return append(dst, window...)
		}
		dst = append(dst, text[:reference]...)
		var number uint32
		number, text = readNameReference(text[reference+1:])
		name := namespace(number)
		dst = append(dst, '{')
		dst = append(dst, name[:min(len(name), literalTextBytes)]...)
		dst = append(dst, '}')
	}
	return dst
}
