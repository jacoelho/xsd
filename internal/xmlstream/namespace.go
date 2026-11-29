package xmlstream

import (
	"encoding/xml"
	"errors"
	"math"
	"slices"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/vocab"
)

type binding struct {
	Prefix       string
	URI          string
	Parent       uint32
	PreviousSame uint32
	// Symbol is the symbol the stack's NameSymbols gave URI, or zero.
	Symbol uint32
}

type contextStore struct {
	bindings []binding
}

type stackFrame struct {
	lexical     lexicalName
	previous    uint32
	bindingMark int
	bindingEnd  int
	serial      uint64
}

// stack owns nested XML namespace frames. Every admitted start returns the
// capability required to close or abort that exact frame.
//
// The binding chain in store is authoritative. active and
// defaultHead are projections of the bindings visible from head, restored
// through PreviousSame; admission, rollback, pop, and Reset update the chain
// and both projections together. Once Context publishes the store
// (persistent), the chain becomes append-only: pop no longer truncates it and
// Reset detaches it instead of reusing it.
type stack struct {
	store         *contextStore
	active        map[string]uint32
	frames        []stackFrame
	resolvedAttrs []xml.Name
	// symbols gives each binding appended after setSymbols its Symbol.
	symbols     NameSymbols
	seen        nameSet
	serial      uint64
	activePeak  int
	head        uint32
	defaultHead uint32
	// noNamespace is the symbol of no namespace. elementNamespace is the
	// namespace symbol of the element resolveElement last resolved and
	// outlives that element, so Reader reads it only while a start is
	// admitted. Zero in either stands for a symbol the stack does not hold.
	noNamespace      uint32
	elementNamespace uint32
	persistent       bool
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
	store  *contextStore
	serial uint64
}

// Handle is an opaque capability for one admitted element. Only Reader.Start
// can create a valid handle; Reader validates ownership and top-of-stack
// position before any end or abort operation.
type Handle struct {
	frame frame
}

// IsZero reports whether f identifies no admitted frame.
func (f frame) IsZero() bool {
	return f.store == nil && f.serial == 0
}

// lexicalName is an XML name before namespace expansion.
type lexicalName struct {
	Prefix string
	Local  string
}

// Context is an immutable namespace projection retained beyond stack mutation.
type Context struct {
	store       *contextStore
	head        uint32
	defaultHead uint32
}

// lexicalOf converts the repository's lexical xml.Name spelling to an explicit name.
func lexicalOf(name xml.Name) lexicalName {
	return lexicalName{Prefix: name.Space, Local: name.Local}
}

// StartStream atomically admits a borrowed stream start element. On success it
// replaces every lexical attribute name with its expanded name. Namespace
// declaration attributes use the reserved XMLNS namespace URI in that
// expanded representation; their lexical xmlns sentinel is used only during
// admission.
func (s *stack) StartStream(start *StartElement, values *cache) (frame, xml.Name, error) {
	if start == nil {
		return frame{}, xml.Name{}, errors.New("nil XML start element")
	}
	lexical := lexicalOf(start.Name)
	mark, previous := s.beginAdmission()
	for i := range start.Attr {
		attr := &start.Attr[i]
		if !isLexicalNamespaceName(attr.Name) {
			continue
		}
		if err := s.appendStreamBinding(attr, values); err != nil {
			return s.abortAdmission(mark, previous, err)
		}
	}
	element, err := s.resolveElement(lexical)
	if err != nil {
		return s.abortAdmission(mark, previous, err)
	}
	resolved := s.prepareAttributeAdmission(len(start.Attr))
	for i := range start.Attr {
		name, err := s.resolveStreamAttribute(start.Attr[i].Name)
		if err != nil {
			return s.abortAdmission(mark, previous, err)
		}
		resolved[i] = name
	}
	admitted := s.commitAdmission(mark, previous, lexical)
	replaceStreamAttributeNames(start, resolved)
	s.clearAttributeAdmission()
	return admitted, element, nil
}

func (s *stack) appendStreamBinding(attr *Attr, values *cache) error {
	value, err := attr.attrValue(values)
	if err != nil {
		return err
	}
	return s.appendBinding(attr.Name, value)
}

func replaceStreamAttributeNames(start *StartElement, resolved []xml.Name) {
	for i := range start.Attr {
		start.Attr[i].Name = resolved[i]
	}
}

func (s *stack) resolveStreamAttribute(lexical xml.Name) (xml.Name, error) {
	name, err := s.resolveAttribute(lexical)
	if err != nil {
		return xml.Name{}, err
	}
	if err := s.seen.add(name); err != nil {
		return xml.Name{}, err
	}
	return name, nil
}

func (s *stack) abortAdmission(mark int, previous uint32, err error) (frame, xml.Name, error) {
	s.rollbackAdmission(mark, previous)
	return frame{}, xml.Name{}, err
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
	if _, ok := s.resolveName(xml.Name{Space: end.Prefix, Local: end.Local}, elementName); !ok {
		return errors.New("unbound namespace prefix " + diagnostictext.Quote(end.Prefix))
	}
	return errors.New("end element " + quoteLexical(end) + " does not match start element " + quoteLexical(current.lexical))
}

// Abort releases the identified top frame without validating a closing name.
func (s *stack) Abort(frame frame) error {
	if _, err := s.ownedTop(frame); err != nil {
		return err
	}
	s.pop()
	return nil
}

func (s *stack) ownedTop(frame frame) (*stackFrame, error) {
	if frame.IsZero() {
		return nil, errors.New("namespace frame is empty")
	}
	if len(s.frames) == 0 || s.store != frame.store {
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

func (s *stack) beginAdmission() (int, uint32) {
	s.ensureStore()
	return len(s.store.bindings), s.head
}

func (s *stack) commitAdmission(mark int, previous uint32, lexical lexicalName) frame {
	s.serial++
	if s.serial == 0 {
		s.serial++
	}
	admitted := frame{store: s.store, serial: s.serial}
	s.frames = append(s.frames, stackFrame{
		serial:      admitted.serial,
		lexical:     lexical,
		previous:    previous,
		bindingMark: mark,
		bindingEnd:  len(s.store.bindings),
	})
	return admitted
}

func (s *stack) rollbackAdmission(mark int, previous uint32) {
	s.restoreActiveBindings(mark, len(s.store.bindings))
	clear(s.store.bindings[mark:])
	s.store.bindings = s.store.bindings[:mark]
	s.head = previous
	s.clearAttributeAdmission()
}

func (s *stack) pop() {
	i := len(s.frames) - 1
	current := s.frames[i]
	s.frames[i] = stackFrame{}
	s.frames = s.frames[:i]
	s.head = current.previous
	s.restoreActiveBindings(current.bindingMark, current.bindingEnd)
	if !s.persistent {
		clear(s.store.bindings[current.bindingMark:])
		s.store.bindings = s.store.bindings[:current.bindingMark]
	}
}

func (s *stack) ensureStore() {
	if s.store == nil {
		s.store = new(contextStore)
	}
}

func (s *stack) restoreActiveBindings(start, end int) {
	for i := end - 1; i >= start; i-- {
		current := s.store.bindings[i]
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

// Attribute workspaces are empty between admissions. Cleanup clears every
// prepared slot before releasing the range, including partially written ranges.
func (s *stack) prepareAttributeAdmission(n int) []xml.Name {
	if cap(s.resolvedAttrs) < n {
		s.resolvedAttrs = make([]xml.Name, n)
	} else {
		s.resolvedAttrs = s.resolvedAttrs[:n]
	}
	return s.resolvedAttrs
}

func (s *stack) clearAttributeAdmission() {
	if len(s.resolvedAttrs) == 0 {
		return
	}
	s.seen.reset()
	clear(s.resolvedAttrs)
	s.resolvedAttrs = s.resolvedAttrs[:0]
}

func (s *stack) resolveElement(lexical lexicalName) (xml.Name, error) {
	uri, symbol, ok := s.resolvePrefix(lexical.Prefix)
	if !ok {
		return xml.Name{}, errors.New("unbound namespace prefix " + diagnostictext.Quote(lexical.Prefix))
	}
	s.elementNamespace = symbol
	return xml.Name{Space: uri, Local: lexical.Local}, nil
}

func (s *stack) resolveAttribute(name xml.Name) (xml.Name, error) {
	if isLexicalNamespaceName(name) {
		return expandedNamespaceName(name), nil
	}
	resolved, ok := s.resolveName(name, attributeName)
	if !ok {
		return xml.Name{}, errors.New("unbound namespace prefix " + diagnostictext.Quote(name.Space))
	}
	return resolved, nil
}

// quoteLexical quotes prefix:local without allocating the full name first.
func quoteLexical(name lexicalName) string {
	if name.Prefix == "" {
		return diagnostictext.Quote(name.Local)
	}
	return diagnostictext.QuoteParts(name.Prefix, ":", name.Local)
}

// Context returns a constant-time immutable view of all active bindings. The
// default-namespace head is captured with the chain head because lookup
// resolves the empty prefix from it directly, so later shadowing cannot change
// the captured resolution.
func (s *stack) Context() Context {
	if s.store == nil {
		return Context{}
	}
	s.persistent = true
	return Context{store: s.store, head: s.head, defaultHead: s.defaultHead}
}

// Lookup resolves a prefix in an immutable context.
func (c Context) Lookup(prefix string) (string, bool) {
	return lookup(c.store, c.head, c.defaultHead, prefix)
}

const nameSetLinearLimit = 16

type nameSet struct {
	index map[xml.Name]struct{}
	names [nameSetLinearLimit]xml.Name
	n     int
	peak  int
}

func (s *nameSet) reset() {
	clear(s.index)
	clear(s.names[:s.n])
	s.n = 0
}

func (s *nameSet) add(name xml.Name) error {
	if s.index != nil {
		if _, ok := s.index[name]; ok {
			return duplicateAttributeError(name)
		}
		s.index[name] = struct{}{}
		if len(s.index) > s.peak {
			s.peak = len(s.index)
		}
		return nil
	}
	if slices.Contains(s.names[:s.n], name) {
		return duplicateAttributeError(name)
	}
	if s.n < len(s.names) {
		s.names[s.n] = name
		s.n++
		if s.n > s.peak {
			s.peak = s.n
		}
		return nil
	}
	s.index = make(map[xml.Name]struct{}, s.n+1)
	for _, existing := range s.names[:s.n] {
		s.index[existing] = struct{}{}
	}
	s.index[name] = struct{}{}
	s.peak = len(s.index)
	return nil
}

func (s *nameSet) resetRetained(maxRetained int) {
	if s.peak > maxRetained {
		s.index = nil
	}
	s.reset()
	s.peak = 0
}

func duplicateAttributeError(name xml.Name) error {
	return errors.New("duplicate attribute " + diagnostictext.ExpandedName(name.Space, name.Local))
}

// Reset invalidates live frames and clears the stack while retaining bounded
// private storage. A store published through Context is detached, never reused.
func (s *stack) Reset(maxRetainedCap int) {
	s.frames = resetRetainedReferences(s.frames, maxRetainedCap)
	s.resolvedAttrs = resetRetainedReferences(s.resolvedAttrs, maxRetainedCap)
	s.seen.resetRetained(maxRetainedCap)
	if s.persistent {
		s.store = nil
	} else if s.store != nil {
		s.store.bindings = resetRetainedReferences(s.store.bindings, maxRetainedCap)
	}
	if s.activePeak > maxRetainedCap {
		s.active = nil
	} else {
		clear(s.active)
	}
	s.head = 0
	s.defaultHead = 0
	s.activePeak = 0
	s.persistent = false
}

func resetRetainedReferences[T any](values []T, maxRetainedCap int) []T {
	if cap(values) > maxRetainedCap {
		return nil
	}
	clear(values)
	return values[:0]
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
	if uint64(len(s.store.bindings)) >= uint64(math.MaxUint32) {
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
	s.store.bindings = append(s.store.bindings, binding{
		Prefix:       prefix,
		URI:          uri,
		Parent:       s.head,
		PreviousSame: previousSame,
		Symbol:       s.namespaceSymbol(uri),
	})
	s.head = uint32(len(s.store.bindings)) //nolint:gosec // The MaxUint32 guard above proves the conversion safe.
	if prefix == "" {
		s.defaultHead = s.head
	} else {
		s.active[prefix] = s.head
		s.activePeak = max(s.activePeak, len(s.active))
	}
	return nil
}

type nameKind uint8

const (
	elementName nameKind = iota
	attributeName
)

func (s *stack) resolveName(name xml.Name, kind nameKind) (xml.Name, bool) {
	if name.Space != "" {
		uri, _, ok := s.resolvePrefix(name.Space)
		if !ok {
			return xml.Name{}, false
		}
		return xml.Name{Space: uri, Local: name.Local}, true
	}
	if kind == elementName {
		uri, _, _ := s.resolvePrefix("")
		return xml.Name{Space: uri, Local: name.Local}, true
	}
	return name, true
}

// Lookup resolves a namespace prefix in the active stack.
func (s *stack) Lookup(prefix string) (string, bool) {
	uri, _, ok := s.resolvePrefix(prefix)
	return uri, ok
}

// resolvePrefix resolves a namespace prefix in the active stack. symbol is
// the symbol of the namespace, zero when the stack holds none: no symbols
// are attached, or the prefix is xml, which no binding supplies.
func (s *stack) resolvePrefix(prefix string) (uri string, symbol uint32, ok bool) {
	if prefix == vocab.XMLPrefix {
		return vocab.XMLNamespaceURI, 0, true
	}
	if prefix == "" {
		if s.defaultHead != 0 {
			b := &s.store.bindings[s.defaultHead-1]
			return b.URI, b.Symbol, true
		}
		return "", s.noNamespace, true
	}
	if head, ok := s.active[prefix]; ok {
		b := &s.store.bindings[head-1]
		return b.URI, b.Symbol, true
	}
	return "", 0, false
}

func lookup(store *contextStore, head, defaultHead uint32, prefix string) (string, bool) {
	if prefix == vocab.XMLPrefix {
		return vocab.XMLNamespaceURI, true
	}
	if prefix == "" {
		if defaultHead != 0 {
			return store.bindings[defaultHead-1].URI, true
		}
		return "", true
	}
	for head != 0 {
		current := store.bindings[head-1]
		if current.Prefix == prefix {
			return current.URI, true
		}
		head = current.Parent
	}
	return "", false
}

// isLexicalNamespaceName reports whether name uses the parser's lexical
// sentinel for an xmlns declaration. It is valid before namespace expansion.
func isLexicalNamespaceName(name xml.Name) bool {
	return name.Space == vocab.XMLNSPrefix || (name.Space == "" && name.Local == vocab.XMLNSPrefix)
}

// IsExpandedNamespaceName reports whether name is an expanded xmlns
// declaration name. It is valid after successful namespace admission. It
// compares the reserved XMLNS namespace URI, so an ordinary attribute whose
// prefix is bound to the relative namespace name "xmlns" remains ordinary;
// IsLexicalNamespaceName must not be applied to expanded names.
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
