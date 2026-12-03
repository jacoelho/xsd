package xmlstream

import (
	"encoding/xml"
	"errors"
	"math"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/vocab"
)

type binding struct {
	Prefix       string
	URI          string
	PreviousSame uint32
	// Symbol is the symbol the stack's NameSymbols gave URI, or zero.
	Symbol uint32
}

type stackFrame struct {
	lexical     lexicalName
	bindingMark int
	bindingEnd  int
	serial      uint64
}

// stack owns nested XML namespace frames. Every admitted start returns the
// capability required to close that exact frame.
//
// The bindings are authoritative and hold those of the open frames in
// admission order. active and defaultHead are projections of the bindings
// in scope, restored through PreviousSame; admission, pop, and Reset
// update the bindings and both projections together.
type stack struct {
	// symbols gives each binding appended after setSymbols its Symbol.
	symbols NameSymbols
	active  map[string]uint32
	// wideNames holds the resolved attribute names of the start tag being
	// admitted when it has more than linearDuplicateLimit attributes, and is
	// empty between start tags. A narrower tag compares its names pairwise
	// and never reads it, so its cost does not depend on earlier tags.
	wideNames map[wideAttribute]struct{}
	// scoped is nil until something needs a scoped number: a caller that
	// asks for one, as a document with QName values makes its reader do, or
	// the admission of a start tag that cannot tell two of its attributes
	// apart by their bindings (sameNamespace, resolveWideAttributes).
	scoped *scopedNamespaces
	// declared is nil until a caller asks for the number of a declaration
	// below the root element: the reader of a schema for a declaration one
	// of its deferred values names, and the reader of a session for the
	// declaration of an element whose path segment is written with its
	// namespace.
	declared    *declarationNumbers
	bindings    []binding
	frames      []stackFrame
	widePeak    int
	serial      uint64
	activePeak  int
	defaultHead uint32
	// noNamespace is the symbol of no namespace. elementNamespace is the
	// namespace symbol of the element resolveElement last resolved and
	// outlives that element, so Reader reads it only while a start is
	// admitted. Zero in either stands for a symbol the stack does not hold.
	noNamespace      uint32
	elementNamespace uint32
	// elementBinding is the head of the binding that supplies the namespace
	// of that element, zero when no binding does, and is read under the same
	// condition.
	elementBinding uint32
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
	name := bindings[index].URI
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
		name := bindings[index].URI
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

// setSymbols attaches symbols to bindings appended from here on. The caller
// resets the stack before the next admission, so no live binding lacks one.
func (s *stack) setSymbols(symbols NameSymbols) {
	s.symbols = symbols
	s.noNamespace = s.namespaceSymbol("")
}

// namespaceSymbol returns the symbol of a namespace name, zero when no
// symbols are attached.
func (s *stack) namespaceSymbol(uri string) uint32 {
	if s.symbols == nil {
		return 0
	}
	return s.symbols.NamespaceSymbol(uri)
}

// frame identifies one admitted namespace frame. Its fields are intentionally
// opaque so callers cannot synthesize ownership of a live frame.
type frame struct {
	owner  *stack
	serial uint64
}

// Handle is an opaque capability for one admitted element. Only Reader.Start
// can create a valid handle; Reader validates ownership and top-of-stack
// position before any end operation.
type Handle struct {
	frame frame
}

// IsZero reports whether f identifies no admitted frame.
func (f frame) IsZero() bool {
	return f.owner == nil && f.serial == 0
}

// lexicalName is an XML name before namespace expansion.
type lexicalName struct {
	Prefix string
	Local  string
}

// lexicalOf converts the repository's lexical xml.Name spelling to an explicit name.
func lexicalOf(name xml.Name) lexicalName {
	return lexicalName{Prefix: name.Space, Local: name.Local}
}

// StartStream admits a borrowed stream start element and replaces every
// lexical attribute name with its expanded name. Namespace declaration
// attributes use the reserved XMLNS namespace URI in that expanded
// representation; their lexical xmlns sentinel is used only during admission.
// The caller resets the stack after a failed admission.
func (s *stack) StartStream(start *StartElement, values *cache, raw []byte) (frame, xml.Name, error) {
	lexical := lexicalOf(start.name)
	mark := len(s.bindings)
	attrs := start.Attr
	for i := range attrs {
		if isLexicalNamespaceName(attrs[i].Name) {
			if err := s.appendStreamBindings(attrs[i:], values, raw); err != nil {
				return frame{}, xml.Name{}, err
			}
			break
		}
	}
	element, err := s.resolveElement(lexical)
	if err != nil {
		return frame{}, xml.Name{}, err
	}
	if len(attrs) != 0 {
		if err := s.resolveAttributes(attrs); err != nil {
			return frame{}, xml.Name{}, err
		}
	}
	return s.commitAdmission(mark, lexical), element, nil
}

// resolveAttributes expands the names of attrs in place and rejects two
// attributes with one expanded name. Expansion keeps a local name, so a start
// tag whose local names all differ holds no such pair and compares no
// namespace; one with two equal local names tells their namespaces apart
// without reading a namespace name (sameNamespace).
//
//nolint:gocognit // The tag whose local names differ is resolved here so that it clears no namespace array and adds no call to a start tag.
func (s *stack) resolveAttributes(attrs []Attr) error {
	if len(attrs) > linearDuplicateLimit {
		return s.resolveWideAttributes(attrs)
	}
	if !sharesLocalName(attrs) {
		for i := range attrs {
			name, namespace, err := s.resolveAttribute(attrs[i].Name)
			if err != nil {
				return err
			}
			attrs[i].Name, attrs[i].namespaceSymbol = name, namespace.symbol
		}
		return nil
	}
	var namespaces [linearDuplicateLimit]attributeNamespace
	for i := range attrs {
		name, namespace, err := s.resolveAttribute(attrs[i].Name)
		if err != nil {
			return err
		}
		for j := range attrs[:i] {
			if attrs[j].Name.Local == name.Local && s.sameNamespace(namespaces[j], namespace) {
				return duplicateAttributeError(name)
			}
		}
		namespaces[i] = namespace
		attrs[i].Name, attrs[i].namespaceSymbol = name, namespace.symbol
	}
	return nil
}

// sharesLocalName reports whether two of attrs have one local name.
func sharesLocalName(attrs []Attr) bool {
	for i := range attrs {
		for j := range attrs[:i] {
			if attrs[j].Name.Local == attrs[i].Name.Local {
				return true
			}
		}
	}
	return false
}

// attributeNamespace tells the namespace of an attribute from those of the
// other attributes of its start tag without holding its name: binding is the
// binding that supplies the namespace, counted from one, and is zero for a
// namespace no binding supplies, which reserved then names. symbol is the
// symbol of the namespace: that of no namespace for an unprefixed name,
// whatever default namespace is in scope, and zero for a namespace
// declaration and for the xml prefix, which no binding supplies.
type attributeNamespace struct {
	binding  uint32
	symbol   uint32
	reserved reservedNamespace
}

// reservedNamespace is a namespace of an attribute that no binding supplies.
// A binding supplies none of them: validateNamespaceBinding admits no
// prefixed binding of the empty name or of the xmlns namespace, and one of
// the xml namespace only for the xml prefix, which resolves without it.
type reservedNamespace uint8

const (
	// reservedNoNamespace is the namespace of an unprefixed attribute.
	reservedNoNamespace reservedNamespace = iota
	// reservedXMLNSNamespace is the namespace of a namespace declaration.
	reservedXMLNSNamespace
	// reservedXMLNamespace is the namespace of the xml prefix.
	reservedXMLNamespace
)

// sameNamespace reports whether two attributes of the start tag being
// admitted are in one namespace. Two bindings supply one namespace when their
// names are equal, which their scoped numbers tell: a name is read when its
// binding is first numbered and not for each comparison.
func (s *stack) sameNamespace(a, b attributeNamespace) bool {
	if a == b {
		return true
	}
	if a.binding == 0 || b.binding == 0 {
		return false
	}
	return s.scopedNumber(a.binding) == s.scopedNumber(b.binding)
}

// wideAttribute is the expanded name of an attribute of a start tag with
// more than linearDuplicateLimit attributes, its namespace held as
// attributeNamespace holds it except that scoped is the scoped number of the
// binding, so that equal names under two bindings make one key.
type wideAttribute struct {
	local    string
	scoped   uint32
	reserved reservedNamespace
}

// appendStreamBindings appends the bindings that attrs declare. It holds the
// whole declaration loop so that StartStream keeps raw live across no call: a
// start tag that declares no namespace then pays nothing for the parameter.
func (s *stack) appendStreamBindings(attrs []Attr, values *cache, raw []byte) error {
	for i := range attrs {
		if !isLexicalNamespaceName(attrs[i].Name) {
			continue
		}
		value, err := attrs[i].attrValue(values, raw)
		if err != nil {
			return err
		}
		if err := s.appendBinding(attrs[i].Name, value); err != nil {
			return err
		}
	}
	return nil
}

// resolveWideAttributes expands in place the names of a start tag with more
// than linearDuplicateLimit attributes, detecting duplicates through
// wideNames, which it leaves empty.
func (s *stack) resolveWideAttributes(attrs []Attr) (err error) {
	if s.wideNames == nil {
		s.wideNames = make(map[wideAttribute]struct{}, len(attrs))
	}
	s.widePeak = max(s.widePeak, len(attrs))
	for i := range attrs {
		var name xml.Name
		var namespace attributeNamespace
		if name, namespace, err = s.resolveAttribute(attrs[i].Name); err != nil {
			break
		}
		key := wideAttribute{local: name.Local, reserved: namespace.reserved}
		if namespace.binding != 0 {
			key.scoped = s.scopedNumber(namespace.binding)
		}
		if _, duplicate := s.wideNames[key]; duplicate {
			err = duplicateAttributeError(name)
			break
		}
		s.wideNames[key] = struct{}{}
		attrs[i].Name, attrs[i].namespaceSymbol = name, namespace.symbol
	}
	clear(s.wideNames)
	return err
}

// matchClosingName validates a lexical closing name against an already-owned frame.
// The caller must have obtained current from ownedTop and must not allow the
// stack to mutate before this call. Keeping that proof at the Reader boundary
// preserves its invalid-frame error classification without checking ownership
// twice.
func (s *stack) matchClosingName(current *stackFrame, end lexicalName) error {
	if end == current.lexical {
		return nil
	}
	if _, _, ok := s.resolvePrefix(end.Prefix); !ok {
		return errors.New("unbound namespace prefix " + diagnostictext.Quote(end.Prefix))
	}
	return errors.New("end element " + quoteLexical(end) + " does not match start element " + quoteLexical(current.lexical))
}

func (s *stack) ownedTop(frame frame) (*stackFrame, error) {
	if frame.IsZero() {
		return nil, errors.New("namespace frame is empty")
	}
	if len(s.frames) == 0 || s != frame.owner {
		return nil, errors.New("namespace frame is not owned by this stack")
	}
	current := &s.frames[len(s.frames)-1]
	if current.serial != frame.serial {
		return nil, errors.New("namespace frame is not the current frame")
	}
	return current, nil
}

func (s *stack) currentLexical() lexicalName {
	if len(s.frames) == 0 {
		return lexicalName{}
	}
	return s.frames[len(s.frames)-1].lexical
}

func (s *stack) depth() int {
	return len(s.frames)
}

func (s *stack) commitAdmission(mark int, lexical lexicalName) frame {
	s.serial++
	if s.serial == 0 {
		s.serial++
	}
	admitted := frame{owner: s, serial: s.serial}
	s.frames = append(s.frames, stackFrame{
		serial:      admitted.serial,
		lexical:     lexical,
		bindingMark: mark,
		bindingEnd:  len(s.bindings),
	})
	return admitted
}

func (s *stack) pop() {
	i := len(s.frames) - 1
	current := s.frames[i]
	s.frames[i] = stackFrame{}
	s.frames = s.frames[:i]
	s.restoreActiveBindings(current.bindingMark, current.bindingEnd)
	if s.scoped != nil && len(s.scoped.identities) > current.bindingMark {
		s.scoped.release(s.bindings, current.bindingMark)
	}
	clear(s.bindings[current.bindingMark:])
	s.bindings = s.bindings[:current.bindingMark]
}

func (s *stack) restoreActiveBindings(start, end int) {
	for i := end - 1; i >= start; i-- {
		current := s.bindings[i]
		if current.Prefix == "" {
			s.defaultHead = current.PreviousSame
			continue
		}
		if current.PreviousSame == 0 {
			delete(s.active, current.Prefix)
			continue
		}
		s.active[current.Prefix] = current.PreviousSame
	}
}

func (s *stack) resolveElement(lexical lexicalName) (xml.Name, error) {
	uri, binding, ok := s.resolvePrefix(lexical.Prefix)
	if !ok {
		return xml.Name{}, errors.New("unbound namespace prefix " + diagnostictext.Quote(lexical.Prefix))
	}
	s.elementNamespace = binding.symbol
	s.elementBinding = binding.head
	return xml.Name{Space: uri, Local: lexical.Local}, nil
}

// resolveAttribute expands the lexical name of an attribute and returns what
// tells its namespace from those of the other attributes of the start tag,
// with the symbol of the namespace.
func (s *stack) resolveAttribute(name xml.Name) (xml.Name, attributeNamespace, error) {
	if name.Space == "" {
		if name.Local == vocab.XMLNSPrefix {
			return expandedNamespaceName(name), attributeNamespace{reserved: reservedXMLNSNamespace}, nil
		}
		return name, attributeNamespace{symbol: s.noNamespace, reserved: reservedNoNamespace}, nil
	}
	if name.Space == vocab.XMLNSPrefix {
		return expandedNamespaceName(name), attributeNamespace{reserved: reservedXMLNSNamespace}, nil
	}
	if name.Space == vocab.XMLPrefix {
		return xml.Name{Space: vocab.XMLNamespaceURI, Local: name.Local}, attributeNamespace{reserved: reservedXMLNamespace}, nil
	}
	head, ok := s.active[name.Space]
	if !ok {
		return xml.Name{}, attributeNamespace{}, errors.New("unbound namespace prefix " + diagnostictext.Quote(name.Space))
	}
	b := &s.bindings[head-1]
	return xml.Name{Space: b.URI, Local: name.Local}, attributeNamespace{binding: head, symbol: b.Symbol}, nil
}

// quoteLexical quotes prefix:local without allocating the full name first.
func quoteLexical(name lexicalName) string {
	if name.Prefix == "" {
		return diagnostictext.Quote(name.Local)
	}
	return diagnostictext.QuoteParts(name.Prefix, ":", name.Local)
}

// linearDuplicateLimit is the widest start tag whose attribute names are
// compared pairwise for duplicates.
const linearDuplicateLimit = 16

func duplicateAttributeError(name xml.Name) error {
	return errors.New("duplicate attribute " + diagnostictext.ExpandedName(name.Space, name.Local))
}

// Reset invalidates live frames and clears the stack while retaining bounded
// private storage.
func (s *stack) Reset() {
	s.frames = resetRetainedSlice(s.frames)
	if s.widePeak > maxRetainedSliceCap {
		s.wideNames = nil
	}
	s.widePeak = 0
	s.bindings = resetRetainedSlice(s.bindings)
	if s.activePeak > maxRetainedSliceCap {
		s.active = nil
	} else {
		clear(s.active)
	}
	s.defaultHead = 0
	s.activePeak = 0
	if s.scoped != nil {
		s.scoped.reset()
	}
	if s.declared != nil {
		s.declared.reset()
	}
}

// appendBinding admits relative namespace names, prefixed or default, as an
// extension and retains their exact spelling: neither validator checks URI
// syntax. Beyond the xml and xmlns reservations, only an empty prefixed
// binding is rejected.
func (s *stack) appendBinding(name xml.Name, uri string) error {
	prefix := ""
	var err error
	if name.Space == vocab.XMLNSPrefix {
		prefix = name.Local
		err = validateNamespaceBinding(prefix, uri)
	} else {
		err = validateDefaultNamespaceBinding(uri)
	}
	if err != nil {
		return err
	}
	if uint64(len(s.bindings)) >= uint64(math.MaxUint32) {
		return errors.New("namespace binding limit exceeded")
	}
	var previousSame uint32
	if prefix == "" {
		previousSame = s.defaultHead
	} else {
		if s.active == nil {
			s.active = make(map[string]uint32)
		}
		previousSame = s.active[prefix]
	}
	s.bindings = append(s.bindings, binding{
		Prefix:       prefix,
		URI:          uri,
		PreviousSame: previousSame,
		Symbol:       s.namespaceSymbol(uri),
	})
	head := uint32(len(s.bindings)) //nolint:gosec // The MaxUint32 guard above proves the conversion safe.
	if prefix == "" {
		s.defaultHead = head
	} else {
		s.active[prefix] = head
		s.activePeak = max(s.activePeak, len(s.active))
	}
	return nil
}

// Lookup resolves a namespace prefix in the active stack.
func (s *stack) Lookup(prefix string) (string, bool) {
	uri, _, ok := s.resolvePrefix(prefix)
	return uri, ok
}

// namespaceBinding tells how the stack holds the namespace a prefix resolves
// to. symbol is the symbol of the namespace, zero when the stack holds none:
// no symbols are attached, or the prefix is xml, which no binding supplies.
// head is the head of the binding that supplies the namespace, zero when
// none does: the prefix is xml, or it is empty and no default namespace
// declaration is in scope.
type namespaceBinding struct {
	symbol uint32
	head   uint32
}

// resolvePrefix resolves a namespace prefix in the active stack.
func (s *stack) resolvePrefix(prefix string) (uri string, binding namespaceBinding, ok bool) {
	if prefix == vocab.XMLPrefix {
		return vocab.XMLNamespaceURI, namespaceBinding{}, true
	}
	head := s.defaultHead
	if prefix != "" {
		if head, ok = s.active[prefix]; !ok {
			return "", namespaceBinding{}, false
		}
	} else if head == 0 {
		return "", namespaceBinding{symbol: s.noNamespace}, true
	}
	b := &s.bindings[head-1]
	return b.URI, namespaceBinding{symbol: b.Symbol, head: head}, true
}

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

// declaration resolves prefix as resolvePrefix does and returns the number of
// the declaration that binds it: xmlPrefixDeclaration for the xml prefix, and
// zero for no namespace, which is the empty prefix without a default
// namespace. The bindings of the root element follow xmlPrefixDeclaration in
// document order, and those below it follow them in the order first asked
// for.
func (s *stack) declaration(prefix string) (uri string, number uint64, ok bool) {
	if prefix == vocab.XMLPrefix {
		return vocab.XMLNamespaceURI, xmlPrefixDeclaration, true
	}
	head := s.defaultHead
	if prefix != "" {
		if head = s.active[prefix]; head == 0 {
			return "", 0, false
		}
	}
	uri, number = s.bindingDeclaration(head)
	return uri, number, true
}

// bindingDeclaration returns the namespace name and the declaration number
// of the binding head, both zero for no binding and for one that undeclares
// the default namespace.
func (s *stack) bindingDeclaration(head uint32) (uri string, number uint64) {
	if head == 0 {
		return "", 0
	}
	index := int(head - 1)
	uri = s.bindings[index].URI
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

// isLexicalNamespaceName reports whether name uses the parser's lexical
// sentinel for an xmlns declaration. It is valid before namespace expansion.
func isLexicalNamespaceName(name xml.Name) bool {
	return name.Space == vocab.XMLNSPrefix || (name.Space == "" && name.Local == vocab.XMLNSPrefix)
}

// IsExpandedNamespaceName reports whether name is an expanded xmlns
// declaration name. It is valid after successful namespace admission. It
// compares the reserved XMLNS namespace URI, so an ordinary attribute whose
// prefix is bound to the relative namespace name "xmlns" remains ordinary.
func IsExpandedNamespaceName(name xml.Name) bool {
	return name.Space == vocab.XMLNSNamespaceURI
}

func expandedNamespaceName(name xml.Name) xml.Name {
	local := vocab.XMLNSPrefix
	if name.Space == vocab.XMLNSPrefix {
		local = name.Local
	}
	return xml.Name{Space: vocab.XMLNSNamespaceURI, Local: local}
}

func validateNamespaceBinding(prefix, uri string) error {
	if prefix == vocab.XMLNSPrefix {
		return errors.New("xmlns prefix cannot be declared")
	}
	if prefix == vocab.XMLPrefix {
		if uri != vocab.XMLNamespaceURI {
			return errors.New("xml prefix must be bound to " + vocab.XMLNamespaceURI)
		}
		return nil
	}
	if uri == "" {
		return errors.New("prefixed namespace binding cannot be empty")
	}
	if uri == vocab.XMLNamespaceURI {
		return errors.New("xml namespace URI can only be bound to xml prefix")
	}
	if uri == vocab.XMLNSNamespaceURI {
		return errors.New("xmlns namespace URI cannot be declared")
	}
	return nil
}

func validateDefaultNamespaceBinding(uri string) error {
	if uri == vocab.XMLNamespaceURI {
		return errors.New("xml namespace URI cannot be the default namespace")
	}
	if uri == vocab.XMLNSNamespaceURI {
		return errors.New("xmlns namespace URI cannot be declared")
	}
	return nil
}
