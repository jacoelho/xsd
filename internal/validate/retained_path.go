package validate

import (
	"encoding/binary"
	"encoding/xml"
	"slices"
	"strings"
)

// retainedPath preserves an exact diagnostic path within its validation call.
// IDs, IDREFs, and published identity tuples keep one when their element may
// pop before the diagnostic is emitted; pending selections keep only a depth
// and project it from the live path instead. The string is materialized only
// when a diagnostic is emitted, and only by the document that retained it.
type retainedPath struct {
	ref documentPathRef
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

const (
	documentPathNamespaceLinearLimit  = 8
	documentPathExpandedSegmentMarker = 0 // XML 1.0 forbids NUL in names.
)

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

type documentPathExtension struct {
	parent documentPathRef
	start  int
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

type documentPathEncoding struct {
	text           string
	namespaceStart int
	namespaceCount int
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

// segmentNamespace returns the declaration number of the namespace of the
// element at index, and zero for an element whose path segment is lexical.
func (d *xmlDocument[P]) segmentNamespace(index int) uint64 {
	if d.elements[index].pathMode != xmlPathExpanded {
		return 0
	}
	return d.retainedPaths.expanded[index].namespace
}

type documentPathNamespaceEncoder struct {
	store *documentPathStore
	ids   map[uint64]int
	// first holds the declaration numbers of the namespaces the suffix has
	// added, until there are more than it holds and ids indexes them all.
	first [documentPathNamespaceLinearLimit]uint64
	start int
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

func (d *xmlDocument[P]) retainedPathString(p retainedPath) string {
	return d.retainedPaths.pathString(p.ref)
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

func (d *xmlDocument[P]) discardRetainedPaths() {
	for i := range d.elements {
		d.elements[i].pathRef = documentPathRef{}
		d.elements[i].childPathNode = 0
	}
	d.retainedPaths.truncate(0)
	d.retainedPaths.truncateNamespaces(0)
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
