package xmlstream

import (
	"github.com/jacoelho/xsd/internal/vocab"
)

// scopedNamespace returns a number that tells the namespace bound to prefix
// from the namespaces of the other bindings in scope: two prefixes have one
// number exactly when their namespace names are equal. The number holds while
// the binding is in scope. It is zero for a prefix no binding in scope
// supplies: an unbound one, xml, or the empty prefix without a default
// namespace declaration.
func (s *stack) scopedNamespace(prefix string) uint32 {
	head := s.defaultHead
	if prefix != "" {
		head = s.active[prefix]
	}
	if head == 0 {
		return 0
	}
	return s.scopedNumber(head)
}

// scopedNumber returns the scoped number of the binding head, counted from
// one.
func (s *stack) scopedNumber(head uint32) uint32 {
	if s.scoped == nil {
		s.scoped = new(scopedNamespaces)
	}
	return s.scoped.number(s.bindings, int(head-1))
}

// scopedNamespaces numbers, from 1, the namespace names of the bindings in
// scope that something asked to tell apart (stack.scopedNumber): bindings
// with equal names share a number, and a number is free for another name
// once the last binding that has it is popped. Numbering a binding reads its
// name once, and popping it once more, so the work is in proportion to the
// declarations of the document and not to the values that name them.
//
// identities is parallel to the start of stack.bindings and holds the number
// of each binding, zero until asked. names counts the numbered bindings of
// each name. released holds the numbers free for reuse.
type scopedNamespaces struct {
	names      map[string]scopedNamespace
	identities []uint32
	released   []uint32
	peak       int
	last       uint32
}

type scopedNamespace struct {
	number   uint32
	bindings uint32
}

// number returns the number of the name of bindings[index], numbering it
// first when no caller asked before.
func (n *scopedNamespaces) number(bindings []binding, index int) uint32 {
	if index < len(n.identities) && n.identities[index] != 0 {
		return n.identities[index]
	}
	for len(n.identities) <= index {
		n.identities = append(n.identities, 0)
	}
	name := bindings[index].uri
	entry, numbered := n.names[name]
	if !numbered {
		if n.names == nil {
			n.names = make(map[string]scopedNamespace)
		}
		if free := len(n.released); free != 0 {
			entry.number = n.released[free-1]
			n.released = n.released[:free-1]
		} else {
			// appendBinding admits fewer than MaxUint32 bindings and each
			// number in use belongs to one of them.
			n.last++
			entry.number = n.last
		}
	}
	entry.bindings++
	n.names[name] = entry
	n.peak = max(n.peak, len(n.names))
	n.identities[index] = entry.number
	return entry.number
}

// release forgets the numbers of bindings[mark:], which are being popped.
func (n *scopedNamespaces) release(bindings []binding, mark int) {
	for index := len(n.identities) - 1; index >= mark; index-- {
		if n.identities[index] == 0 {
			continue
		}
		name := bindings[index].uri
		entry := n.names[name]
		entry.bindings--
		if entry.bindings == 0 {
			delete(n.names, name)
			n.released = append(n.released, entry.number)
		} else {
			n.names[name] = entry
		}
	}
	n.identities = n.identities[:mark]
}

func (n *scopedNamespaces) reset() {
	if n.peak > maxRetainedSliceCap {
		n.names = nil
	} else {
		clear(n.names)
	}
	n.identities = resetRetainedSlice(n.identities)
	n.released = resetRetainedSlice(n.released)
	n.peak, n.last = 0, 0
}

// declaration resolves prefix as resolvePrefix does and returns the number of
// the declaration that binds it: xmlPrefixDeclaration for the xml prefix, and
// zero for no namespace, which is the empty prefix without a default
// namespace. The bindings of the root element follow xmlPrefixDeclaration in
// document order, and those below it follow them in the order first asked
// for.
func (s *stack) declaration(prefix string) (uri string, number uint64, ok bool) {
	head := s.defaultHead
	if prefix != "" && prefix != vocab.XMLPrefix {
		if head = s.active[prefix]; head == 0 {
			return "", 0, false
		}
	}
	uri, number = s.prefixDeclaration(prefix, head)
	return uri, number, true
}

// prefixDeclaration returns the namespace name and the declaration number of
// prefix, which the binding head supplies unless prefix is xml.
func (s *stack) prefixDeclaration(prefix string, head uint32) (uri string, number uint64) {
	if prefix == vocab.XMLPrefix {
		return vocab.XMLNamespaceURI, xmlPrefixDeclaration
	}
	return s.bindingDeclaration(head)
}

// bindingDeclaration returns the namespace name and the declaration number
// of the binding head, both zero for no binding and for one that undeclares
// the default namespace.
func (s *stack) bindingDeclaration(head uint32) (uri string, number uint64) {
	if head == 0 {
		return "", 0
	}
	index := int(head - 1)
	uri = s.bindings[index].uri
	if uri == "" {
		return "", 0
	}
	root := s.frames[0].bindingEnd
	if index < root {
		return uri, xmlPrefixDeclaration + uint64(head)
	}
	if s.declared == nil {
		s.declared = new(declarationNumbers)
	}
	//nolint:gosec // root is the length of a slice.
	return uri, xmlPrefixDeclaration + uint64(root) + s.declared.count(s.frames[1:], root, s.serial, index-root)
}

// declarationNumbers counts the bindings below the root element of a
// document that a caller asked to tell apart (stack.declaration): a binding
// keeps its count while it is in scope, and no later binding of the document
// gets it. Counting reads no namespace name. The bindings of the root element
// need no count: none goes out of scope, so its position tells each apart.
//
// counts is parallel to stack.bindings past those of the root element and
// holds the count of each binding, zero until asked. An entry outlives its
// binding until the next request, which drops the entries of every frame
// admitted since the request before: releasing them when a frame is popped
// would add a branch to every end tag of a reader nobody asks. current is
// the serial of the frame admitted last when a count was last asked for.
type declarationNumbers struct {
	counts  []uint64
	current uint64
	// asked is the last count given, which no document shorter than 2^64
	// bytes wraps.
	asked uint64
}

// xmlPrefixDeclaration is the declaration number of the xml prefix, which no
// binding supplies.
const xmlPrefixDeclaration = 1

// count returns the count of the binding at index among those below the root
// element, counting it first when no caller asked before. nested are the
// open frames below the root element, whose bindings start at root, and
// current is the serial of the frame admitted last.
func (n *declarationNumbers) count(nested []stackFrame, root int, current uint64, index int) uint64 {
	if n.current != current {
		kept := len(n.counts)
		for i := len(nested) - 1; i >= 0 && nested[i].serial > n.current; i-- {
			kept = min(kept, nested[i].bindingMark-root)
		}
		n.counts = n.counts[:kept]
		n.current = current
	}
	if len(n.counts) <= index {
		n.counts = append(n.counts, make([]uint64, index+1-len(n.counts))...)
	}
	if n.counts[index] == 0 {
		n.asked++
		n.counts[index] = n.asked
	}
	return n.counts[index]
}

func (n *declarationNumbers) reset() {
	*n = declarationNumbers{counts: resetRetainedSlice(n.counts)}
}
