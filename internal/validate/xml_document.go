package validate

import (
	"encoding/xml"

	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

// xmlDocument is the stack of open elements of one instance document, each
// holding a payload P its consumer fills, and the source of the paths that
// diagnostics render.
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
	pathRef retainedPath
	// childPathNode is the latest single-segment child node under this
	// element; an equal sibling reuses it, so repeated siblings add no nodes.
	childPathNode int
	// pathEnd is this element's end offset in xmlDocument.pathText; valid only
	// below pathTextDepth.
	pathEnd  int
	pathMode xmlPathMode
}

type xmlPathMode uint8

const (
	xmlPathInvalid xmlPathMode = iota
	xmlPathLexical
	xmlPathExpanded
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

func (d *xmlDocument[P]) appendStart(start preparedXMLStart, pathMode xmlPathMode) *P {
	d.elements = append(d.elements, xmlDocumentElement[P]{})
	element := &d.elements[len(d.elements)-1]
	element.name = start.name
	element.handle = start.handle
	element.pathMode = pathMode
	return &element.payload
}

// matchEnd checks the end element the reader holds against the open element
// and returns that element's payload. The reader reports an end element with
// no open element as malformed XML, so a missing one is an internal
// invariant.
func (d *xmlDocument[P]) matchEnd(reader *xmlstream.Reader, limits validationLimits) (*P, error) {
	if len(d.elements) == 0 {
		return nil, xsderrors.InternalInvariant("XML end element has no open element", nil)
	}
	element := &d.elements[len(d.elements)-1]
	if err := reader.MatchEnd(element.handle); err != nil {
		return nil, streamError(reader, err, d, limits)
	}
	return &element.payload, nil
}

// commitEnd pops the open element whose end matchEnd matched.
func (d *xmlDocument[P]) commitEnd(reader *xmlstream.Reader) error {
	if err := reader.CommitEnd(d.elements[len(d.elements)-1].handle); err != nil {
		return xsderrors.InternalInvariant("XML reader rejected a matched end element", err)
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
	if _, err := d.matchEnd(reader, limits); err != nil {
		return err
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
func (d *xmlDocument[P]) reset() {
	d.retainedPaths.reset()
	*d = xmlDocument[P]{
		elements:      resetRetained(d.elements, maxRetainedSliceCap),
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
