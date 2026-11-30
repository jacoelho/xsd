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
// in scope, restored through PreviousSame; admission, rollback, pop, and Reset
// update the bindings and both projections together.
type stack struct {
	bindings      []binding
	active        map[string]uint32
	frames        []stackFrame
	resolvedAttrs []xml.Name
	// symbols gives each binding appended after setSymbols its Symbol.
	symbols NameSymbols
	// wideNames holds the resolved attribute names of the start tag being
	// admitted when it has more than linearDuplicateLimit attributes, and is
	// empty between start tags. A narrower tag compares its names pairwise
	// and never reads it, so its cost does not depend on earlier tags.
	wideNames   map[xml.Name]struct{}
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
	mark := s.beginAdmission()
	for i := range start.Attr {
		attr := &start.Attr[i]
		if !isLexicalNamespaceName(attr.Name) {
			continue
		}
		if err := s.appendStreamBinding(attr, values); err != nil {
			return s.abortAdmission(mark, err)
		}
	}
	element, err := s.resolveElement(lexical)
	if err != nil {
		return s.abortAdmission(mark, err)
	}
	resolved := s.prepareAttributeAdmission(len(start.Attr))
	if len(start.Attr) > linearDuplicateLimit {
		if err := s.resolveWideAttributes(start.Attr, resolved); err != nil {
			return s.abortAdmission(mark, err)
		}
	} else {
		for i := range start.Attr {
			name, err := s.resolveAttribute(start.Attr[i].Name)
			if err != nil {
				return s.abortAdmission(mark, err)
			}
			if slices.Contains(resolved[:i], name) {
				return s.abortAdmission(mark, duplicateAttributeError(name))
			}
			resolved[i] = name
		}
	}
	admitted := s.commitAdmission(mark, lexical)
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

// resolveWideAttributes resolves the names of a start tag with more than
// linearDuplicateLimit attributes into resolved, detecting duplicates through
// wideNames, which it leaves empty.
func (s *stack) resolveWideAttributes(attrs []Attr, resolved []xml.Name) (err error) {
	if s.wideNames == nil {
		s.wideNames = make(map[xml.Name]struct{}, len(attrs))
	}
	s.widePeak = max(s.widePeak, len(attrs))
	for i := range attrs {
		var name xml.Name
		if name, err = s.resolveAttribute(attrs[i].Name); err != nil {
			break
		}
		if _, duplicate := s.wideNames[name]; duplicate {
			err = duplicateAttributeError(name)
			break
		}
		s.wideNames[name] = struct{}{}
		resolved[i] = name
	}
	clear(s.wideNames)
	return err
}

func (s *stack) abortAdmission(mark int, err error) (frame, xml.Name, error) {
	s.rollbackAdmission(mark)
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

func (s *stack) beginAdmission() int {
	return len(s.bindings)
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

func (s *stack) rollbackAdmission(mark int) {
	s.restoreActiveBindings(mark, len(s.bindings))
	clear(s.bindings[mark:])
	s.bindings = s.bindings[:mark]
	s.clearAttributeAdmission()
}

func (s *stack) pop() {
	i := len(s.frames) - 1
	current := s.frames[i]
	s.frames[i] = stackFrame{}
	s.frames = s.frames[:i]
	s.restoreActiveBindings(current.bindingMark, current.bindingEnd)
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

// linearDuplicateLimit is the widest start tag whose attribute names are
// compared pairwise for duplicates.
const linearDuplicateLimit = 16

func duplicateAttributeError(name xml.Name) error {
	return errors.New("duplicate attribute " + diagnostictext.ExpandedName(name.Space, name.Local))
}

// Reset invalidates live frames and clears the stack while retaining bounded
// private storage.
func (s *stack) Reset(maxRetainedCap int) {
	s.frames = resetRetainedReferences(s.frames, maxRetainedCap)
	s.resolvedAttrs = resetRetainedReferences(s.resolvedAttrs, maxRetainedCap)
	if s.widePeak > maxRetainedCap {
		s.wideNames = nil
	}
	s.widePeak = 0
	s.bindings = resetRetainedReferences(s.bindings, maxRetainedCap)
	if s.activePeak > maxRetainedCap {
		s.active = nil
	} else {
		clear(s.active)
	}
	s.defaultHead = 0
	s.activePeak = 0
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
			b := &s.bindings[s.defaultHead-1]
			return b.URI, b.Symbol, true
		}
		return "", s.noNamespace, true
	}
	if head, ok := s.active[prefix]; ok {
		b := &s.bindings[head-1]
		return b.URI, b.Symbol, true
	}
	return "", 0, false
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
