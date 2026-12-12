package xmlstream

import (
	"encoding/xml"
	"errors"
	"math"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/vocab"
)

// Handle is an opaque capability for one admitted element. Only Reader.Start
// can create a valid handle; Reader validates ownership and top-of-stack
// position before any end operation.
type Handle struct {
	frame frame
}

// frame identifies one admitted namespace frame. Its fields are intentionally
// opaque so callers cannot synthesize ownership of a live frame.
type frame struct {
	owner  *stack
	serial uint64
}

// isZero reports whether f identifies no admitted frame.
func (f frame) isZero() bool {
	return f.owner == nil && f.serial == 0
}

// IsExpandedNamespaceName reports whether name is an expanded xmlns
// declaration name. It is valid after successful namespace admission. It
// compares the reserved XMLNS namespace URI, so an ordinary attribute whose
// prefix is bound to the relative namespace name "xmlns" remains ordinary.
func IsExpandedNamespaceName(name xml.Name) bool {
	return name.Space == vocab.XMLNSNamespaceURI
}

// isLexicalNamespaceName reports whether name uses the parser's lexical
// sentinel for an xmlns declaration. It is valid before namespace expansion.
func isLexicalNamespaceName(name xml.Name) bool {
	return name.Space == vocab.XMLNSPrefix || (name.Space == "" && name.Local == vocab.XMLNSPrefix)
}

func expandedNamespaceName(name xml.Name) xml.Name {
	local := vocab.XMLNSPrefix
	if name.Space == vocab.XMLNSPrefix {
		local = name.Local
	}
	return xml.Name{Space: vocab.XMLNSNamespaceURI, Local: local}
}

// stack owns nested XML namespace frames. Every admitted start returns the
// capability required to close that exact frame.
//
// The bindings are authoritative and hold those of the open frames in
// admission order. active and defaultHead are projections of the bindings
// in scope, restored through previousSame; admission, pop, and reset
// update the bindings and both projections together.
type stack struct {
	// symbols gives each binding appended after setSymbols its symbol.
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
	// noNamespace is the symbol of no namespace and xmlNamespace that of the
	// xml prefix, which no binding holds. elementNamespace is the namespace
	// symbol of the element resolveElement last resolved and outlives that
	// element, so Reader reads it only while a start is admitted. Zero in any
	// stands for a symbol the stack does not hold.
	noNamespace      uint32
	xmlNamespace     uint32
	elementNamespace uint32
	// elementBinding is the binding head resolvePrefix gave the prefix of
	// that element, and is read under the same condition.
	elementBinding uint32
}

type stackFrame struct {
	lexical     lexicalName
	bindingMark int
	bindingEnd  int
	serial      uint64
}

type binding struct {
	prefix       string
	uri          string
	previousSame uint32
	// symbol is the symbol the stack's NameSymbols gave uri, or zero.
	symbol uint32
}

// lexicalName is an XML name before namespace expansion.
type lexicalName struct {
	prefix string
	local  string
}

// lexicalOf converts the repository's lexical xml.Name spelling to an explicit name.
func lexicalOf(name xml.Name) lexicalName {
	return lexicalName{prefix: name.Space, local: name.Local}
}

// reset invalidates live frames and clears the stack while retaining bounded
// private storage.
func (s *stack) reset() {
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

// setSymbols attaches symbols to bindings appended from here on. The caller
// resets the stack before the next admission, so no live binding lacks one.
func (s *stack) setSymbols(symbols NameSymbols) {
	s.symbols = symbols
	s.noNamespace = s.namespaceSymbol("")
	s.xmlNamespace = s.namespaceSymbol(vocab.XMLNamespaceURI)
}

// namespaceSymbol returns the symbol of a namespace name, zero when no
// symbols are attached.
func (s *stack) namespaceSymbol(uri string) uint32 {
	if s.symbols == nil {
		return 0
	}
	return s.symbols.NamespaceSymbol(uri)
}

// startStream admits a borrowed stream start element and replaces every
// lexical attribute name with its expanded name. Namespace declaration
// attributes use the reserved XMLNS namespace URI in that expanded
// representation; their lexical xmlns sentinel is used only during admission.
// The caller resets the stack after a failed admission.
func (s *stack) startStream(start *StartElement, values *cache, raw []byte) (frame, xml.Name, error) {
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

// appendStreamBindings appends the bindings that attrs declare. It holds the
// whole declaration loop so that startStream keeps raw live across no call: a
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
	if uint64(len(s.bindings)) >= uint64(xmlBindingHead-1) {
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
		prefix:       prefix,
		uri:          uri,
		previousSame: previousSame,
		symbol:       s.namespaceSymbol(uri),
	})
	head := uint32(len(s.bindings)) //nolint:gosec // The guard above holds every head below xmlBindingHead.
	if prefix == "" {
		s.defaultHead = head
	} else {
		s.active[prefix] = head
		s.activePeak = max(s.activePeak, len(s.active))
	}
	return nil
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

func (s *stack) resolveElement(lexical lexicalName) (xml.Name, error) {
	uri, binding, ok := s.resolvePrefix(lexical.prefix)
	if !ok {
		return xml.Name{}, unboundPrefixError(lexical.prefix)
	}
	s.elementNamespace = binding.symbol
	s.elementBinding = binding.head
	return xml.Name{Space: uri, Local: lexical.local}, nil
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

// resolveAttribute expands the lexical name of an attribute and returns what
// tells its namespace from those of the other attributes of the start tag,
// with the symbol of the namespace.
func (s *stack) resolveAttribute(name xml.Name) (xml.Name, attributeNamespace, error) {
	if isLexicalNamespaceName(name) {
		return expandedNamespaceName(name), attributeNamespace{reserved: reservedXMLNSNamespace}, nil
	}
	if name.Space == "" {
		return name, attributeNamespace{symbol: s.noNamespace, reserved: reservedNoNamespace}, nil
	}
	uri, binding, ok := s.resolvePrefix(name.Space)
	if !ok {
		return xml.Name{}, attributeNamespace{}, unboundPrefixError(name.Space)
	}
	namespace := attributeNamespace{binding: binding.head, symbol: binding.symbol}
	if binding.head == xmlBindingHead {
		namespace = attributeNamespace{symbol: binding.symbol, reserved: reservedXMLNamespace}
	}
	return xml.Name{Space: uri, Local: name.Local}, namespace, nil
}

// attributeNamespace tells the namespace of an attribute from those of the
// other attributes of its start tag without holding its name: binding is the
// binding that supplies the namespace, counted from one, and is zero for a
// namespace no binding supplies, which reserved then names. symbol is the
// symbol of the namespace: that of no namespace for an unprefixed name,
// whatever default namespace is in scope, and zero for a namespace
// declaration.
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

// wideAttribute is the expanded name of an attribute of a start tag with
// more than linearDuplicateLimit attributes, its namespace held as
// attributeNamespace holds it except that scoped is the scoped number of the
// binding, so that equal names under two bindings make one key.
type wideAttribute struct {
	local    string
	scoped   uint32
	reserved reservedNamespace
}

// linearDuplicateLimit is the widest start tag whose attribute names are
// compared pairwise for duplicates.
const linearDuplicateLimit = 16

func duplicateAttributeError(name xml.Name) error {
	return errors.New("duplicate attribute " + diagnostictext.ExpandedName(name.Space, name.Local))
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

func (s *stack) ownedTop(frame frame) (*stackFrame, error) {
	if frame.isZero() {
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

// matchClosingName validates a lexical closing name against an already-owned frame.
// The caller must have obtained current from ownedTop and must not allow the
// stack to mutate before this call. Keeping that proof at the Reader boundary
// preserves its invalid-frame error classification without checking ownership
// twice.
func (s *stack) matchClosingName(current *stackFrame, end lexicalName) error {
	if end == current.lexical {
		return nil
	}
	if _, _, ok := s.resolvePrefix(end.prefix); !ok {
		return unboundPrefixError(end.prefix)
	}
	return errors.New("end element " + quoteLexical(end) + " does not match start element " + quoteLexical(current.lexical))
}

// quoteLexical quotes prefix:local without allocating the full name first.
func quoteLexical(name lexicalName) string {
	if name.prefix == "" {
		return diagnostictext.Quote(name.local)
	}
	return diagnostictext.QuoteParts(name.prefix, ":", name.local)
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
		if current.prefix == "" {
			s.defaultHead = current.previousSame
			continue
		}
		if current.previousSame == 0 {
			delete(s.active, current.prefix)
			continue
		}
		s.active[current.prefix] = current.previousSame
	}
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

func (s *stack) lookup(prefix string) (string, bool) {
	uri, _, ok := s.resolvePrefix(prefix)
	return uri, ok
}

// resolvePrefix resolves a namespace prefix in the active stack.
func (s *stack) resolvePrefix(prefix string) (uri string, binding namespaceBinding, ok bool) {
	if prefix == vocab.XMLPrefix {
		return vocab.XMLNamespaceURI, namespaceBinding{symbol: s.xmlNamespace, head: xmlBindingHead}, true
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
	return b.uri, namespaceBinding{symbol: b.symbol, head: head}, true
}

func unboundPrefixError(prefix string) error {
	return errors.New("unbound namespace prefix " + diagnostictext.Quote(prefix))
}

// namespaceBinding tells how the stack holds the namespace a prefix resolves
// to. symbol is the symbol of the namespace, zero when no symbols are
// attached.
// head is the head of the binding that supplies the namespace, counted from
// one; xmlBindingHead for the xml prefix; and zero for the empty prefix when
// no default namespace declaration is in scope.
type namespaceBinding struct {
	symbol uint32
	head   uint32
}

// xmlBindingHead is the head of the xml prefix, which resolves without a
// binding, so a declaration of it in scope does not supply its namespace.
// appendBinding admits too few bindings for a binding to have it.
const xmlBindingHead = math.MaxUint32
