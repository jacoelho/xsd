package validate

import (
	"encoding/binary"
	"encoding/xml"
	"slices"
	"strings"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

type xmlDocument[P any] struct {
	elements      []xmlDocumentElement[P]
	retainedPaths documentPathStore
	// pathText is the rendered path of the first pathTextDepth open elements,
	// kept so diagnostics under one ancestor chain share one rendering. It
	// never exceeds maxDiagnosticPathBytes: a longer path is elided and
	// rendered per diagnostic instead.
	pathText      string
	pathScratch   []byte
	pathTextDepth int
}

// xmlDocumentElement stores the expanded name only; prefixes are never
// retained, so paths render as lexical local names or expanded names.
type xmlDocumentElement[P any] struct {
	payload P
	name    xml.Name
	handle  xmlstream.Handle
	pathRef documentPathRef
	// childPathNode is the latest single-segment child node under this
	// element; an equal sibling reuses it, so repeated siblings add no nodes.
	childPathNode int
	// pathEnd is this element's end offset in xmlDocument.pathText; valid only
	// below pathTextDepth.
	pathEnd  int
	pathMode xmlPathMode
}

// retainedPath preserves an exact diagnostic path within its validation call.
// IDs, IDREFs, and published identity tuples keep one when their element may
// pop before the diagnostic is emitted; pending selections keep only a depth
// and project it from the live path instead. The string is materialized only
// when a diagnostic is emitted, and only by the document that retained it.
type retainedPath struct {
	ref documentPathRef
}

func (d *xmlDocument[P]) retainedPathString(p retainedPath) string {
	return d.retainedPaths.pathString(p.ref)
}

// documentPathStore holds document-owned, parent-linked encoded path suffixes
// that share live prefixes. Each live element is encoded at most once before
// it is popped (its pathRef), consecutive equal siblings share
// one node, and a suffix stores the namespace of its expanded segments once
// for each namespace declaration, not per occurrence. While it encodes a
// suffix the store finds a namespace by the number of its declaration, which
// the open elements hold, so encoding a path and reusing a sibling's node
// read no namespace name. References never outlive the validation call:
// semantic discard releases all of them, and reset drops capacity above the
// session high-water bound.
type documentPathStore struct {
	namespaceScratch map[uint64]int
	// expanded holds, by the index of an open element, the declarations
	// that tell expanded segments apart. It is empty until an element is
	// committed with commitExpandedStart, so a document without one holds
	// nothing for its elements.
	expanded   []expandedSegment
	nodes      []documentPathNode
	namespaces []string
}

// expandedSegment is what the path store holds for an open element whose
// path segment is written with its namespace, and for an element above one.
type expandedSegment struct {
	// namespace is the number of the namespace declaration that binds the
	// namespace of the element (xmlstream.Reader.NamespaceDeclaration).
	namespace uint64
	// latestChild is the namespace of the element that childPathNode of
	// this element was stored for, and zero for a lexical one.
	latestChild uint64
}

type documentPathNode struct {
	text           string
	parent         documentPathRef
	namespaceStart int
	namespaceCount int
}

// documentPathRef identifies a complete segment boundary in an encoded node.
// Node indexes are one-based so the zero value is invalid.
type documentPathRef struct {
	node int
	end  int
}

type documentPathNamespaceEncoder struct {
	store *documentPathStore
	ids   map[uint64]int
	// first holds the declaration numbers of the namespaces the suffix has
	// added, until there are more than it holds and ids indexes them all.
	first [documentPathNamespaceLinearLimit]uint64
	start int
}

type documentPathEncoding struct {
	text           string
	namespaceStart int
	namespaceCount int
}

type documentPathExtension struct {
	parent documentPathRef
	start  int
}

type xmlPathMode uint8

const (
	xmlPathInvalid xmlPathMode = iota
	xmlPathLexical
	xmlPathExpanded
)

const (
	documentPathNamespaceLinearLimit  = 8
	documentPathExpandedSegmentMarker = 0 // XML 1.0 forbids NUL in names.
)

type preparedXMLStart struct {
	name   xml.Name
	handle xmlstream.Handle
}

func (d *xmlDocument[P]) prepareStart(reader *xmlstream.Reader, limits validationLimits) (preparedXMLStart, error) {
	handle, element, err := reader.Start()
	if err != nil {
		return preparedXMLStart{}, streamError(reader, err, d, limits)
	}
	return preparedXMLStart{name: element, handle: handle}, nil
}

// commitStart opens start as the current element and returns its payload,
// zero, for the caller to fill in place. The pointer is valid until the next
// start or end.
func (d *xmlDocument[P]) commitStart(start preparedXMLStart) *P {
	return d.appendStart(start, xmlPathLexical)
}

// commitExpandedStart is commitStart for an element whose path segment
// renders its expanded name. namespace is the number of the declaration that
// binds the namespace of the element.
func (d *xmlDocument[P]) commitExpandedStart(start preparedXMLStart, namespace uint64) *P {
	payload := d.appendStart(start, xmlPathExpanded)
	index := len(d.elements) - 1
	for len(d.retainedPaths.expanded) <= index {
		d.retainedPaths.expanded = append(d.retainedPaths.expanded, expandedSegment{})
	}
	d.retainedPaths.expanded[index] = expandedSegment{namespace: namespace}
	return payload
}

// segmentNamespace returns the declaration number of the namespace of the
// element at index, and zero for an element whose path segment is lexical.
func (d *xmlDocument[P]) segmentNamespace(index int) uint64 {
	if d.elements[index].pathMode != xmlPathExpanded {
		return 0
	}
	return d.retainedPaths.expanded[index].namespace
}

func (d *xmlDocument[P]) appendStart(start preparedXMLStart, pathMode xmlPathMode) *P {
	d.elements = append(d.elements, xmlDocumentElement[P]{})
	element := &d.elements[len(d.elements)-1]
	element.name = start.name
	element.handle = start.handle
	element.pathMode = pathMode
	return &element.payload
}

func (d *xmlDocument[P]) validateEnd(reader *xmlstream.Reader) error {
	return reader.MatchEnd(d.elements[len(d.elements)-1].handle)
}

func (d *xmlDocument[P]) commitEnd(reader *xmlstream.Reader) error {
	if d.depth() == 0 {
		return xsderrors.InternalInvariant("cannot commit XML end element with no open element", nil)
	}

	if err := reader.CommitEnd(d.elements[len(d.elements)-1].handle); err != nil {
		return xsderrors.InternalInvariant("", err)
	}

	i := len(d.elements) - 1
	d.elements[i] = xmlDocumentElement[P]{}
	d.elements = d.elements[:i]
	d.truncatePathText(i)
	return nil
}

// syntaxStart admits an element start that nothing assesses and pushes it
// with a zero payload.
func (d *xmlDocument[P]) syntaxStart(reader *xmlstream.Reader, limits validationLimits) error {
	start, err := d.prepareStart(reader, limits)
	if err != nil {
		return err
	}
	d.commitStart(start)
	return nil
}

// syntaxEnd checks and pops the end of an element that nothing assesses.
func (d *xmlDocument[P]) syntaxEnd(reader *xmlstream.Reader, limits validationLimits) error {
	if err := d.validateEnd(reader); err != nil {
		return streamError(reader, err, d, limits)
	}
	return d.commitEnd(reader)
}

// truncatePathText drops cached path text for elements at or above depth.
func (d *xmlDocument[P]) truncatePathText(depth int) {
	if d.pathTextDepth <= depth {
		return
	}
	d.pathTextDepth = depth
	if depth == 0 {
		d.pathText = ""
		return
	}
	d.pathText = d.pathText[:d.elements[depth-1].pathEnd]
}

// reset rebuilds the document for the next one. Fields named in the literal
// keep bounded capacity; every other field is zero.
func (d *xmlDocument[P]) reset(maxRetainedCap int) {
	d.retainedPaths.reset(maxRetainedCap)
	*d = xmlDocument[P]{
		elements:      resetRetainedReferences(d.elements, maxRetainedCap),
		retainedPaths: d.retainedPaths,
		pathScratch:   d.pathScratch,
	}
}

func (d *xmlDocument[P]) depth() int {
	return len(d.elements)
}

func (d *xmlDocument[P]) current() (*P, bool) {
	if len(d.elements) == 0 {
		return nil, false
	}
	return &d.elements[len(d.elements)-1].payload, true
}

func (d *xmlDocument[P]) clearPayloads() {
	var zero P
	for i := range d.elements {
		d.elements[i].payload = zero
	}
}

// pathString renders the current instance path for a diagnostic.
func (d *xmlDocument[P]) pathString() string {
	return d.pathStringAtDepth(d.depth())
}

// pathStringWithChild renders the current path extended by a child that is not
// committed yet.
func (d *xmlDocument[P]) pathStringWithChild(name xml.Name, mode xmlPathMode) string {
	depth := d.depth()
	child := xmlPathSegment{name: name, mode: mode}
	if parent, ok := d.pathPrefix(depth); ok {
		buf := d.pathScratch[:0]
		buf = append(buf, parent...)
		buf = appendDiagnosticPathSegment(buf, child)
		d.pathScratch = buf[:0]
		if len(buf) <= maxDiagnosticPathBytes {
			return string(buf)
		}
	}
	return renderDiagnosticPath(depth+1, func(i int) xmlPathSegment {
		if i == depth {
			return child
		}
		return d.pathSegment(i)
	})
}

func (d *xmlDocument[P]) pathStringAtDepth(depth int) string {
	if depth < 0 || depth > d.depth() {
		panic("XML path depth is invalid")
	}
	if depth == 0 {
		return "/"
	}
	if path, ok := d.pathPrefix(depth); ok {
		return path
	}
	return renderDiagnosticPath(depth, d.pathSegment)
}

// pathPrefix returns the unelided path of the first depth elements, extending
// the cached text as needed. It reports false, leaving the cache as it was,
// when that path exceeds maxDiagnosticPathBytes and must be elided.
func (d *xmlDocument[P]) pathPrefix(depth int) (string, bool) {
	if depth == 0 {
		return "", true
	}
	if depth <= d.pathTextDepth {
		return d.pathText[:d.elements[depth-1].pathEnd], true
	}
	buf := d.pathScratch[:0]
	buf = append(buf, d.pathText...)
	for i := d.pathTextDepth; i < depth; i++ {
		buf = appendDiagnosticPathSegment(buf, d.pathSegment(i))
		if len(buf) > maxDiagnosticPathBytes {
			d.pathScratch = buf[:0]
			return "", false
		}
		// Offsets at or above pathTextDepth are ignored until the cache
		// is committed below.
		d.elements[i].pathEnd = len(buf)
	}
	d.pathScratch = buf[:0]
	d.pathText = string(buf)
	d.pathTextDepth = depth
	return d.pathText, true
}

func (d *xmlDocument[P]) pathSegment(i int) xmlPathSegment {
	return xmlPathSegment{name: d.elements[i].name, mode: d.elements[i].pathMode}
}

func (d *xmlDocument[P]) retainPathAtDepth(depth int) retainedPath {
	if depth < 0 || depth > d.depth() {
		panic("XML path depth is invalid")
	}
	if depth == 0 {
		panic("retained XML path requires an element")
	}
	if ref := d.elements[depth-1].pathRef; ref.node != 0 {
		return retainedPath{ref: ref}
	}

	extension := d.pathExtension(depth)
	return d.retainPathSuffix(extension.start, depth, extension.parent)
}

func (d *xmlDocument[P]) pathExtension(depth int) documentPathExtension {
	extension := documentPathExtension{}
	for i := depth - 1; i >= 0; i-- {
		if ref := d.elements[i].pathRef; ref.node != 0 {
			extension.parent = ref
			extension.start = i + 1
			break
		}
	}
	return extension
}

func (d *xmlDocument[P]) retainPathSuffix(start, depth int, parent documentPathRef) retainedPath {
	encoding, path, reused := d.encodeOrReuseSibling(start, depth, parent)
	if reused {
		return path
	}
	d.retainedPaths.nodes = append(d.retainedPaths.nodes, documentPathNode{
		text:           encoding.text,
		parent:         parent,
		namespaceStart: encoding.namespaceStart,
		namespaceCount: encoding.namespaceCount,
	})
	node := len(d.retainedPaths.nodes)
	position := 0
	namespaces := d.retainedPaths.namespaces[encoding.namespaceStart : encoding.namespaceStart+encoding.namespaceCount]
	for i := start; i < depth; i++ {
		if d.elements[i].pathRef.node != 0 {
			panic("XML path element already has a retained reference")
		}
		position += d.encodedPathSegmentLength(i, encoding.text[position:], namespaces)
		d.elements[i].pathRef = documentPathRef{node: node, end: position}
	}
	if position != len(encoding.text) {
		panic("retained XML path suffix is incomplete")
	}
	if start == depth-1 && start > 0 {
		d.elements[start-1].childPathNode = node
		// An expanded child has an entry of its own, so its parent has one;
		// a lexical child overwrites what an earlier element left there.
		if parent := start - 1; parent < len(d.retainedPaths.expanded) {
			d.retainedPaths.expanded[parent].latestChild = d.segmentNamespace(start)
		}
	}
	return retainedPath{ref: documentPathRef{node: node, end: position}}
}

// encodeOrReuseSibling reuses the parent's latest child node for an equal
// single-segment suffix, comparing a lexical segment before encoding it, and
// otherwise returns the suffix encoding.
func (d *xmlDocument[P]) encodeOrReuseSibling(start, depth int, parent documentPathRef) (documentPathEncoding, retainedPath, bool) {
	sibling, ok := d.siblingPathNode(start, depth, parent)
	if !ok {
		return d.encodePathSuffix(start, depth), retainedPath{}, false
	}
	node := d.retainedPaths.nodes[sibling-1]
	if element := d.elements[start]; element.pathMode == xmlPathLexical {
		if local := element.name.Local; node.namespaceCount == 0 && len(node.text) == 1+len(local) &&
			node.text[0] == '/' && node.text[1:] == local {
			return documentPathEncoding{}, d.reuseSiblingPathNode(start, sibling, len(node.text)), true
		}
		return d.encodePathSuffix(start, depth), retainedPath{}, false
	}
	encoding := d.encodePathSuffix(start, depth)
	if node.text != encoding.text || d.retainedPaths.expanded[start-1].latestChild != d.segmentNamespace(start) {
		return encoding, retainedPath{}, false
	}
	d.retainedPaths.truncateNamespaces(encoding.namespaceStart)
	return documentPathEncoding{}, d.reuseSiblingPathNode(start, sibling, len(node.text)), true
}

// siblingPathNode returns the node an equal single-segment suffix may reuse:
// the latest child node of the element before start, if it hangs from parent.
func (d *xmlDocument[P]) siblingPathNode(start, depth int, parent documentPathRef) (int, bool) {
	if start != depth-1 || start == 0 {
		return 0, false
	}
	node := d.elements[start-1].childPathNode
	if node == 0 || d.retainedPaths.nodes[node-1].parent != parent {
		return 0, false
	}
	return node, true
}

func (d *xmlDocument[P]) reuseSiblingPathNode(index, node, end int) retainedPath {
	ref := documentPathRef{node: node, end: end}
	d.elements[index].pathRef = ref
	return retainedPath{ref: ref}
}

func (d *xmlDocument[P]) encodePathSuffix(start, depth int) documentPathEncoding {
	namespaces := documentPathNamespaceEncoder{store: &d.retainedPaths, start: len(d.retainedPaths.namespaces)}
	encodedLength := 0
	for i := start; i < depth; i++ {
		element := d.elements[i]
		switch element.pathMode {
		case xmlPathExpanded:
			namespaceID := namespaces.intern(element.name.Space, d.retainedPaths.expanded[i].namespace)
			encodedLength += documentPathNameReferenceLength(namespaceID, element.name.Local)
		case xmlPathLexical:
			encodedLength += 1 + len(element.name.Local)
		case xmlPathInvalid:
			panic("XML path mode is invalid")
		default:
			panic("XML path mode is unknown")
		}
	}

	var text strings.Builder
	text.Grow(encodedLength)
	for i := start; i < depth; i++ {
		element := d.elements[i]
		switch element.pathMode {
		case xmlPathExpanded:
			namespaceID := namespaces.lookup(d.retainedPaths.expanded[i].namespace)
			appendDocumentPathNameReference(&text, namespaceID, element.name.Local)
		case xmlPathLexical:
			appendEncodedLexicalSegment(&text, element.name.Local)
		case xmlPathInvalid:
			panic("XML path mode is invalid")
		default:
			panic("XML path mode is unknown")
		}
	}
	encoding := documentPathEncoding{
		text:           text.String(),
		namespaceStart: namespaces.start,
		namespaceCount: len(d.retainedPaths.namespaces) - namespaces.start,
	}
	namespaces.release()
	return encoding
}

func (d *xmlDocument[P]) encodedPathSegmentLength(index int, text string, namespaces []string) int {
	element := d.elements[index]
	switch element.pathMode {
	case xmlPathExpanded:
		if text == "" || text[0] != documentPathExpandedSegmentMarker {
			panic("expanded XML path segment is not encoded")
		}
		_, consumed := decodeExpandedDocumentPathName(text[1:], namespaces)
		return 1 + consumed
	case xmlPathLexical:
		return 1 + len(element.name.Local)
	case xmlPathInvalid:
		panic("XML path mode is invalid")
	default:
		panic("XML path mode is unknown")
	}
}

// intern returns the position, among the namespaces of the suffix, of the
// namespace that declaration binds, and adds name for a declaration the
// suffix has not met.
func (e *documentPathNamespaceEncoder) intern(name string, declaration uint64) int {
	id, known := e.find(declaration)
	if known {
		return id
	}
	id = len(e.store.namespaces) - e.start
	e.store.namespaces = append(e.store.namespaces, name)
	switch {
	case e.ids != nil:
		e.ids[declaration] = id
	case id < len(e.first):
		e.first[id] = declaration
	default:
		if e.store.namespaceScratch == nil {
			e.store.namespaceScratch = make(map[uint64]int, 2*len(e.first))
		}
		e.ids = e.store.namespaceScratch
		for known, first := range e.first {
			e.ids[first] = known
		}
		e.ids[declaration] = id
	}
	return id
}

// find returns the position of the namespace that declaration binds among
// those the suffix has added.
func (e *documentPathNamespaceEncoder) find(declaration uint64) (int, bool) {
	if e.ids != nil {
		id, known := e.ids[declaration]
		return id, known
	}
	added := len(e.store.namespaces) - e.start
	id := slices.Index(e.first[:added], declaration)
	return id, id >= 0
}

func (e *documentPathNamespaceEncoder) lookup(declaration uint64) int {
	id, known := e.find(declaration)
	if !known {
		panic("expanded XML path namespace is not retained")
	}
	return id
}

func (e *documentPathNamespaceEncoder) release() {
	clear(e.ids)
	e.ids = nil
}

func documentPathNameReferenceLength(namespaceID int, local string) int {
	return 1 + documentPathUintLength(namespaceID) + documentPathUintLength(len(local)) + len(local)
}

func documentPathUintLength(value int) int {
	var encoded [binary.MaxVarintLen64]byte
	return binary.PutUvarint(encoded[:], uint64(value)) //nolint:gosec // Path lengths and namespace IDs are non-negative.
}

func appendDocumentPathNameReference(text *strings.Builder, namespaceID int, local string) {
	text.WriteByte(documentPathExpandedSegmentMarker)
	appendDocumentPathUint(text, namespaceID)
	appendDocumentPathUint(text, len(local))
	text.WriteString(local)
}

func appendDocumentPathUint(text *strings.Builder, value int) {
	var encoded [binary.MaxVarintLen64]byte
	length := binary.PutUvarint(encoded[:], uint64(value)) //nolint:gosec // Path lengths and namespace IDs are non-negative.
	text.Write(encoded[:length])
}

// appendEncodedLexicalSegment writes the stored encoding of a lexical segment.
func appendEncodedLexicalSegment(text *strings.Builder, local string) {
	text.WriteByte('/')
	text.WriteString(local)
}

// maxDiagnosticPathBytes is an upper bound on every rendered instance path.
// One escaped value renders to at most diagnostictext.MaxEscapedValueBytes
// (515) bytes, so an expanded segment ("/{" namespace "}" local) is at most
// 3+2*515 = 1033 bytes, under half the budget: the first and last segments
// always fit.
const maxDiagnosticPathBytes = 4096

const diagnosticPathElision = "/..."

type xmlPathSegment struct {
	name xml.Name
	mode xmlPathMode
}

func appendDiagnosticPathSegment(buf []byte, segment xmlPathSegment) []byte {
	buf = append(buf, '/')
	switch segment.mode {
	case xmlPathExpanded:
		buf = append(buf, '{')
		buf = diagnostictext.AppendEscaped(buf, segment.name.Space)
		buf = append(buf, '}')
	case xmlPathLexical:
	case xmlPathInvalid:
		panic("XML path mode is invalid")
	default:
		panic("XML path mode is unknown")
	}
	return diagnostictext.AppendEscaped(buf, segment.name.Local)
}

// maxDiagnosticPathSegmentBytes bounds one rendered segment; see
// maxDiagnosticPathBytes.
const maxDiagnosticPathSegmentBytes = 3 + 2*diagnostictext.MaxEscapedValueBytes

// renderDiagnosticPath renders count segments, read through segmentAt, as a
// display path. Names are bounded and escaped by diagnostictext. A path over
// maxDiagnosticPathBytes has its middle elided. Segments are read by index and
// rendering stops once the budget is exceeded, so the work and the scratch
// memory are bounded by the budget, not by the depth.
func renderDiagnosticPath(count int, segmentAt func(int) xmlPathSegment) string {
	if count == 0 {
		return "/"
	}
	// The loop exits after the first segment that crosses the budget, so this
	// buffer never grows.
	var stack [maxDiagnosticPathBytes + maxDiagnosticPathSegmentBytes]byte
	buf := stack[:0]
	prefix, prefixBytes := 0, 0
	for i := range count {
		buf = appendDiagnosticPathSegment(buf, segmentAt(i))
		if len(buf) > maxDiagnosticPathBytes {
			return elideDiagnosticPath(count, segmentAt, buf[:prefixBytes], prefix)
		}
		if len(buf) <= maxDiagnosticPathBytes/2 {
			prefix, prefixBytes = i+1, len(buf)
		}
	}
	return string(buf)
}

// elideDiagnosticPath writes head, the longest whole-segment prefix within half
// the budget covering the first prefix segments, then "/...", then the longest
// whole-segment suffix that fits the rest.
func elideDiagnosticPath(count int, segmentAt func(int) xmlPathSegment, head []byte, prefix int) string {
	remainder := maxDiagnosticPathBytes - len(head) - len(diagnosticPathElision)
	var scratch [maxDiagnosticPathSegmentBytes]byte
	suffix, suffixBytes := count, 0
	for suffix > prefix {
		segment := appendDiagnosticPathSegment(scratch[:0], segmentAt(suffix-1))
		if suffixBytes+len(segment) > remainder {
			break
		}
		suffixBytes += len(segment)
		suffix--
	}
	out := make([]byte, 0, len(head)+len(diagnosticPathElision)+suffixBytes)
	out = append(out, head...)
	out = append(out, diagnosticPathElision...)
	for i := suffix; i < count; i++ {
		out = appendDiagnosticPathSegment(out, segmentAt(i))
	}
	return string(out)
}

func (d *xmlDocument[P]) discardRetainedPaths() {
	for i := range d.elements {
		d.elements[i].pathRef = documentPathRef{}
		d.elements[i].childPathNode = 0
	}
	d.retainedPaths.truncate(0)
	d.retainedPaths.truncateNamespaces(0)
}

func (s *documentPathStore) pathString(ref documentPathRef) string {
	if ref.node == 0 {
		panic("retained XML path node is invalid")
	}
	var inlineChain [32]documentPathRef
	chain := inlineChain[:0]
	for ref.node != 0 {
		current := s.referencedNode(ref)
		chain = append(chain, ref)
		ref = current.parent
	}

	var inline [32]xmlPathSegment
	segments := inline[:0]
	for _, ref := range slices.Backward(chain) {
		current := s.nodes[ref.node-1]
		segments = appendStoredPathSegments(segments, current.text[:ref.end], s.nodeNamespaces(current))
	}
	return renderDiagnosticPath(len(segments), func(i int) xmlPathSegment { return segments[i] })
}

func (s *documentPathStore) referencedNode(ref documentPathRef) documentPathNode {
	if ref.node <= 0 || ref.node > len(s.nodes) {
		panic("retained XML path node is invalid")
	}
	current := s.nodes[ref.node-1]
	if ref.end <= 0 || ref.end > len(current.text) {
		panic("retained XML path boundary is invalid")
	}
	if current.parent.node < 0 || current.parent.node >= ref.node ||
		(current.parent.node == 0 && current.parent.end != 0) {
		panic("retained XML path parent is invalid")
	}
	return current
}

func (s *documentPathStore) nodeNamespaces(node documentPathNode) []string {
	if node.namespaceStart < 0 || node.namespaceCount < 0 ||
		node.namespaceStart > len(s.namespaces)-node.namespaceCount {
		panic("retained XML path namespace range is invalid")
	}
	return s.namespaces[node.namespaceStart : node.namespaceStart+node.namespaceCount]
}

// appendStoredPathSegments decodes stored path text: lexical segments are
// "/local" runs and expanded segments start with the marker byte.
func appendStoredPathSegments(segments []xmlPathSegment, text string, namespaces []string) []xmlPathSegment {
	for text != "" {
		if text[0] == documentPathExpandedSegmentMarker {
			name, consumed := decodeExpandedDocumentPathName(text[1:], namespaces)
			segments = append(segments, xmlPathSegment{name: name, mode: xmlPathExpanded})
			text = text[1+consumed:]
			continue
		}
		if text[0] != '/' {
			panic("lexical XML path segment is not encoded")
		}
		end := len(text)
		if next := strings.IndexAny(text[1:], "/\x00"); next >= 0 {
			end = 1 + next
		}
		segments = append(segments, xmlPathSegment{name: xml.Name{Local: text[1:end]}, mode: xmlPathLexical})
		text = text[end:]
	}
	return segments
}

func decodeExpandedDocumentPathName(text string, namespaces []string) (xml.Name, int) {
	namespaceID, namespaceBytes := decodeDocumentPathUint(text)
	if namespaceID < 0 || namespaceID >= len(namespaces) {
		panic("expanded XML path namespace is invalid")
	}
	localLength, lengthBytes := decodeDocumentPathUint(text[namespaceBytes:])
	localStart := namespaceBytes + lengthBytes
	if localLength < 0 || localLength > len(text)-localStart {
		panic("expanded XML path local name is invalid")
	}
	localEnd := localStart + localLength
	return xml.Name{Space: namespaces[namespaceID], Local: text[localStart:localEnd]}, localEnd
}

func decodeDocumentPathUint(text string) (decoded, consumed int) {
	value, consumed := binary.Uvarint([]byte(text))
	if consumed <= 0 {
		panic("encoded XML path integer is invalid")
	}
	decoded = int(value) //nolint:gosec // The round trip below rejects values outside int's range.
	if decoded < 0 || uint64(decoded) != value {
		panic("encoded XML path integer is invalid")
	}
	return decoded, consumed
}

func (s *documentPathStore) truncate(length int) {
	clear(s.nodes[length:])
	s.nodes = s.nodes[:length]
}

func (s *documentPathStore) truncateNamespaces(length int) {
	clear(s.namespaces[length:])
	s.namespaces = s.namespaces[:length]
}

func (s *documentPathStore) reset(maxRetainedCap int) {
	oversizedNamespaces := cap(s.namespaces) > maxRetainedCap
	if cap(s.nodes) > maxRetainedCap {
		s.nodes = nil
	} else {
		s.truncate(0)
	}
	if oversizedNamespaces {
		s.namespaces = nil
	} else {
		s.truncateNamespaces(0)
	}
	if oversizedNamespaces {
		s.namespaceScratch = nil
	} else {
		clear(s.namespaceScratch)
	}
	if cap(s.expanded) > maxRetainedCap {
		s.expanded = nil
	} else {
		s.expanded = s.expanded[:0]
	}
}

func (d *xmlDocument[P]) context(line, col int) startContext {
	return startContext{document: d, line: line, column: col}
}
