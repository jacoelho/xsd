package schema

import (
	"encoding/xml"
	"io"
	"slices"
	"strconv"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/pkg/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

// typedSchemaParseFrame owns only the active element's admission facts. A
// completed element is published as a schemaNode; no generic XML node tree is
// retained while parsing the next sibling.
type typedSchemaParseFrame struct {
	node *schemaNode
	// order is the content model that childContentFor selected for an
	// element whose content is childContentOrdered or childContentSchema;
	// orders is its progress through it.
	order     *childOrder
	name      xml.Name
	orders    childOrderState
	content   childContent
	placement schemaElementPlacement
	opaque    bool
	// hasChild is set by an annotation too, which node.children omits.
	hasChild bool
}

// childContent classifies the children a schema element admits as each child
// starts, so the first violation in document order is reported before the
// offending child's own XSD 1.0 checks run or its subtree is admitted. The
// (annotation?) content models of the schema for schemas, the
// (appinfo | documentation)* content of xs:annotation, the placement of
// xs:appinfo and xs:documentation, and the single leading xs:annotation of
// every component are decided here; every other content model is the
// childOrder of the element. Unsupported vocabulary is reported before this
// check; see rejectUnsupportedVocabulary.
type childContent uint8

const (
	childContentOrdered childContent = iota
	childContentAnnotationOnly
	childContentAnnotationPayload
	// childContentSchema is the content of xs:schema, where xs:annotation may
	// appear anywhere.
	childContentSchema
)

// childContentFor classifies the content of the XSD element named local in
// placement and selects the childOrder of an ordered content. Only
// XSD-namespace elements reach it.
func childContentFor(local string, placement schemaElementPlacement) (childContent, *childOrder) {
	if placement == schemaPlacementReference {
		return childContentAnnotationOnly, nil
	}
	switch local {
	case vocab.XSDElemSchema:
		return childContentSchema, &schemaChildOrder
	case vocab.XSDElemAnnotation:
		return childContentAnnotationPayload, nil
	case vocab.XSDElemInclude, vocab.XSDElemImport, vocab.XSDElemNotation, vocab.XSDElemSelector, vocab.XSDElemField, vocab.XSDElemAny, vocab.XSDElemAnyAttribute:
		return childContentAnnotationOnly, nil
	}
	if isFacetLocal(local) {
		return childContentAnnotationOnly, nil
	}
	return childContentOrdered, childOrderFor(local, placement)
}

// schemaIDs is the set of id attribute values one schema document declares.
type schemaIDs struct {
	declared map[string]struct{}
}

// declare records value and reports whether the document declares it for the
// first time.
func (ids *schemaIDs) declare(value string) bool {
	if _, duplicate := ids.declared[value]; duplicate {
		return false
	}
	if ids.declared == nil {
		ids.declared = make(map[string]struct{})
	}
	ids.declared[value] = struct{}{}
	return true
}

// startTagAttributes is what the attributes of one start tag are admitted
// into: the values admitted from its attributes, the ids of its document, and
// the pattern admission of its schema set.
type startTagAttributes struct {
	values   *admittedValues
	ids      *schemaIDs
	patterns *schemaPatterns
}

type typedSchemaParseState struct {
	parser   *xmlstream.Reader
	doc      *schemaDocument
	patterns *schemaPatterns
	ids      schemaIDs
	scopes   valueScopeRetention
	stack    []typedSchemaParseFrame
	// syntax is the start tag under admission, read only until start
	// returns. It lives here because admission lets its address escape.
	syntax schemaSyntaxNode
	limits compileLimits
	nodes  int
}

// parseSchemaDocument admits one source directly into compact semantic
// source records. A syntax node holds one start tag and is read only while
// that tag is admitted. The caller owns parser and may reuse it sequentially;
// this function detaches it before returning.
func parseSchemaDocument(name, key string, input io.Reader, limits compileLimits, parser *xmlstream.Reader, patterns *schemaPatterns) (*schemaDocument, error) {
	doc := &schemaDocument{name: name, key: key}
	if err := parser.Reset(input, xmlstream.Config{
		Limits: xmlstream.Limits{
			MaxTokenBytes: limits.MaxSchemaTokenBytes,
			MaxAttrs:      limits.MaxSchemaAttributes,
			MaxDepth:      limits.MaxSchemaDepth,
		},
	}); err != nil {
		return nil, xsderrors.WithLocation(name, 0, 0, schemaStreamError(parser, err, limits))
	}
	defer parser.Detach()
	state := typedSchemaParseState{parser: parser, doc: doc, limits: limits, patterns: patterns}
	if err := state.parse(); err != nil {
		return nil, xsderrors.WithLocation(name, 0, 0, err)
	}
	doc.nodes = state.nodes
	defaults, err := parseDocumentDefaultsNode(doc.root)
	if err != nil {
		return nil, xsderrors.WithLocation(name, 0, 0, err)
	}
	doc.defaults = defaults
	return doc, nil
}

func parseDocumentDefaultsNode(root *schemaNode) (schemaDefaults, error) {
	source, ok := root.semantic.(*schemaDocumentSource)
	if !ok || source == nil {
		return schemaDefaults{}, withSchemaCompileLocation(root, xsderrors.InternalInvariant("schema defaults require a typed document source", nil))
	}
	return source.Defaults, nil
}

func (s *typedSchemaParseState) parse() error {
	for {
		tok, err := s.parser.Next()
		if xmlstream.IsEOF(err) {
			return nil
		}
		if err != nil {
			return schemaStreamError(s.parser, err, s.limits)
		}
		if err := s.handleToken(tok); err != nil {
			return err
		}
	}
}

func schemaStreamError(reader *xmlstream.Reader, err error, limits compileLimits) error {
	if xmlstream.IsMisuse(err) {
		return xsderrors.InternalInvariant("xml reader lifecycle misuse", err)
	}
	line, col := reader.ErrorPos(err)
	if feature, ok := xmlstream.UnsupportedFeatureOf(err); ok {
		return xsderrors.WithLocation("", line, col, unsupportedSchemaFeature(feature, err))
	}
	if limit, ok := xmlstream.LimitOf(err); ok {
		return schemaReaderLimitError(limit, line, col, err, limits)
	}
	if failure, ok := xmlstream.DocumentFailureOf(err); ok {
		switch failure {
		case xmlstream.DocumentNoRoot:
			return schemaParseAt(line, col, xsderrors.CodeSchemaRoot, "empty schema document", nil)
		case xmlstream.DocumentUnclosedElements:
			return schemaParseAt(line, col, xsderrors.CodeSchemaXML, "unclosed schema element", nil)
		case xmlstream.DocumentMultipleRoots, xmlstream.DocumentTextOutsideRoot,
			xmlstream.DocumentCDATAOutsideRoot, xmlstream.DocumentReferenceOutsideRoot:
		}
	}
	return schemaParseAt(line, col, xsderrors.CodeSchemaXML, "invalid schema XML", err)
}

// schemaReaderLimitError names the schema option for each configured limit.
// The schema reader sets no input limit.
func schemaReaderLimitError(limit xmlstream.Limit, line, col int64, err error, limits compileLimits) error {
	var option string
	var configured int64
	switch limit {
	case xmlstream.LimitTokenBytes:
		option, configured = optionMaxSchemaTokenBytes, limits.MaxSchemaTokenBytes
	case xmlstream.LimitAttrs:
		option, configured = optionMaxSchemaAttributes, int64(limits.MaxSchemaAttributes)
	case xmlstream.LimitDepth:
		option, configured = optionMaxSchemaDepth, int64(limits.MaxSchemaDepth)
	case xmlstream.LimitInputBytes:
		return xsderrors.InternalInvariant("schema reader has no input limit", err)
	}
	return schemaParseAt(line, col, xsderrors.CodeSchemaLimit, option+"="+strconv.FormatInt(configured, 10)+" exceeded", err)
}

func unsupportedSchemaFeature(feature xmlstream.UnsupportedFeature, err error) error {
	switch feature {
	case xmlstream.UnsupportedDTD:
		return xsderrors.New(xsderrors.CodeUnsupportedDTD, "", err)
	case xmlstream.UnsupportedNonUTF8:
		return xsderrors.New(xsderrors.CodeUnsupportedNonUTF8, "schema documents must be UTF-8", err)
	case xmlstream.UnsupportedXMLVersion:
		return xsderrors.New(xsderrors.CodeUnsupportedXMLVersion, err.Error(), nil)
	case xmlstream.UnsupportedEntityReference:
		return xsderrors.New(xsderrors.CodeUnsupportedExternalEntity, "schema documents cannot reference undeclared entities", err)
	}
	return xsderrors.InternalInvariant("unknown xmlstream unsupported feature", err)
}

func (s *typedSchemaParseState) handleToken(tok *xmlstream.Token) error {
	switch tok.Kind {
	case xmlstream.KindStart:
		return s.start(tok)
	case xmlstream.KindEnd:
		return s.end()
	case xmlstream.KindCharData:
		if node := s.firstTextNode(tok.Data); node != nil {
			node.text.line, node.text.column = s.parser.ContentPos()
		}
		return nil
	case xmlstream.KindComment, xmlstream.KindPI:
		return xsderrors.InternalInvariant("schema parser received a comment or processing instruction token it did not ask for", nil)
	}
	return nil
}

func (s *typedSchemaParseState) start(tok *xmlstream.Token) error {
	if s.nodes >= s.limits.MaxSchemaInstantiatedNodes {
		return schemaParseAt(tok.Line, tok.Column, xsderrors.CodeSchemaLimit, "schema nodes exceed "+optionMaxSchemaInstantiatedNodes, nil)
	}
	s.nodes++

	element := tok.Start.Name
	parent := s.parentFrame()
	if typedOpaqueDescendant(parent) {
		s.stack = append(s.stack, typedSchemaParseFrame{name: element, opaque: true})
		return nil
	}

	attrs, err := schemaAttributesStream(s.syntax.Attrs, s.parser, tok.Start)
	if err != nil {
		return schemaStreamError(s.parser, err, s.limits)
	}
	s.syntax = schemaSyntaxNode{
		doc:    s.doc,
		Name:   element,
		scope:  s.parser,
		Attrs:  attrs,
		Line:   tok.Line,
		Column: tok.Column,
	}
	frame := typedSchemaParseFrame{
		name:   element,
		opaque: typedStartOpaque(parent, element),
	}
	if element.Space == vocab.XSDNamespaceURI {
		frame.placement = schemaElementPlacementOf(&s.syntax, typedParentName(parent))
		frame.content, frame.order = childContentFor(element.Local, frame.placement)
	}
	return s.admitTypedFrame(frame)
}

func typedParentName(parent *typedSchemaParseFrame) xml.Name {
	if parent == nil {
		return xml.Name{}
	}
	return parent.name
}

// admitTypedFrame admits the start tag s.syntax of the element initial opens.
// A failure ends the parse, so the stack is not unwound.
func (s *typedSchemaParseState) admitTypedFrame(initial typedSchemaParseFrame) error {
	syntax := &s.syntax
	parentIndex := len(s.stack) - 1
	s.stack = append(s.stack, initial)
	frame := &s.stack[len(s.stack)-1]
	var parent *typedSchemaParseFrame
	if parentIndex >= 0 {
		parent = &s.stack[parentIndex]
	}
	values := admittedValues{occurrence: newOccurrenceAdmission(frame.name, typedParentName(parent), s.limits.MaxFiniteOccurs)}
	if err := admitStart(syntax, frame.placement, parent, startTagAttributes{values: &values, ids: &s.ids, patterns: s.patterns}); err != nil {
		return err
	}
	if frame.opaque {
		return nil
	}
	node, err := s.admitTypedNode(frame.name, parent, syntax.Line, syntax.Column)
	if err != nil {
		return err
	}
	frame.node = node
	node.semantic = buildSemanticKind(syntax, &values)
	node.valueNamespaces = s.scopes.retain(s.doc, s.parser, node.local, syntax.Attrs)
	return nil
}

// Admission retains individual values, so the next start can reuse the
// previous tag's attribute records.
func schemaAttributesStream(previous []schemaAttribute, reader *xmlstream.Reader, start xmlstream.StartElement) ([]schemaAttribute, error) {
	clear(previous)
	out := slices.Grow(previous[:0], len(start.Attr))
	for i := range start.Attr {
		attr := &start.Attr[i]
		switch attr.Name.Space {
		case "", vocab.XMLNamespaceURI, vocab.XSDNamespaceURI:
		default:
			continue
		}
		value, err := reader.AttrValue(attr)
		if err != nil {
			return nil, err
		}
		out = append(out, normalizeSchemaAttribute(start.Name, attr.Name, value))
	}
	return out, nil
}

// normalizeSchemaAttribute is the one place white space is collapsed
// in a value whose type collapses it (I-033 in
// docs/spec/INTERPRETATIONS.md): the unqualified attributes
// schemaAttributeCollapses names, xml:base, an anyURI, xml:lang, a language,
// and xml:space, an NCName.
func normalizeSchemaAttribute(element, name xml.Name, value string) schemaAttribute {
	switch name.Space {
	case "":
		if schemaAttributeCollapses(element, name.Local) {
			value = lex.CollapseXMLWhitespace(value)
		}
	case vocab.XMLNamespaceURI:
		if name.Local == vocab.XMLAttrBase || name.Local == vocab.XMLAttrLang || name.Local == vocab.XMLAttrSpace {
			value = lex.CollapseXMLWhitespace(value)
		}
	}
	return schemaAttribute{Name: name, Value: value}
}

func schemaAttributeCollapses(element xml.Name, local string) bool {
	switch local {
	case vocab.XSDAttrDefault:
		return false
	case vocab.XSDAttrValue:
		return element.Space == vocab.XSDNamespaceURI && facetValueCollapses(element.Local)
	case vocab.XSDAttrFixed:
		return element.Space == vocab.XSDNamespaceURI &&
			element.Local != vocab.XSDElemElement && element.Local != vocab.XSDElemAttribute
	default:
		return true
	}
}

// typedStartOpaque marks xs:appinfo and xs:documentation payload as opaque:
// it is consumed as namespace-well-formed XML and counted against node limits,
// but never admitted as schema syntax or retained.
func typedStartOpaque(parent *typedSchemaParseFrame, name xml.Name) bool {
	return parent != nil && isXSDName(parent.name, vocab.XSDElemAnnotation) && typedAnnotationEnvelope(name)
}

func typedOpaqueDescendant(parent *typedSchemaParseFrame) bool {
	return parent != nil && parent.opaque
}

func typedAnnotationEnvelope(name xml.Name) bool {
	return isXSDName(name, vocab.XSDElemAppinfo) || isXSDName(name, vocab.XSDElemDocumentation)
}

func isXSDName(name xml.Name, local string) bool {
	return name.Space == vocab.XSDNamespaceURI && name.Local == local
}

// admitTypedNode retains the schema element name opens under parent, except an
// xs:annotation, which no later phase reads. Only an opaque frame has no node,
// and the children of an opaque frame are opaque frames themselves.
func (s *typedSchemaParseState) admitTypedNode(name xml.Name, parent *typedSchemaParseFrame, line, col int64) (*schemaNode, error) {
	node := &schemaNode{
		doc:    s.doc,
		local:  name.Local,
		line:   line,
		column: col,
	}
	switch {
	case parent == nil:
		s.doc.root = node
	case parent.node == nil:
		return nil, xsderrors.InternalInvariant("retained schema element has an unretained parent", nil)
	case name.Local != vocab.XSDElemAnnotation:
		parent.node.children = append(parent.node.children, node)
	}
	if parent != nil {
		parent.hasChild = true
	}
	return node, nil
}

func (s *typedSchemaParseState) parentFrame() *typedSchemaParseFrame {
	if len(s.stack) == 0 {
		return nil
	}
	return &s.stack[len(s.stack)-1]
}

// admitStart checks unsupported vocabulary before any other rule except that
// the root is xs:schema; see rejectUnsupportedVocabulary. Text earlier in
// parent precedes n in document order, so its diagnostic wins over every other
// violation of n but unsupported vocabulary. The attributes of n are admitted
// into attrs.
func admitStart(n *schemaSyntaxNode, placement schemaElementPlacement, parent *typedSchemaParseFrame, attrs startTagAttributes) error {
	if parent == nil {
		return admitRootStart(n, attrs)
	}
	foreign := n.Name.Space != vocab.XSDNamespaceURI
	if !foreign {
		if err := rejectUnsupportedVocabulary(n); err != nil {
			return err
		}
	}
	if err := rejectInvalidSchemaTextTyped(parent.node); err != nil {
		return err
	}
	if foreign {
		return schemaCompileAt(n, xsderrors.CodeSchemaContentModel, "foreign element "+diagnostictext.Quote(n.Name.Local)+" is not allowed in schema grammar")
	}
	if err := admitChildContent(n, parent); err != nil {
		return err
	}
	return admitXSDChildStart(n, placement, attrs)
}

// admitChildContent checks the schema-namespace child n against the content
// of parent and admits it there.
func admitChildContent(n *schemaSyntaxNode, parent *typedSchemaParseFrame) error {
	if (parent.content == childContentOrdered || parent.content == childContentSchema) && parent.order == nil {
		return withSchemaCompileLocation(n, xsderrors.InternalInvariant("schema element xs:"+diagnostictext.Quote(parent.name.Local)+" has no child order", nil))
	}
	if message := childContentViolation(n.Name.Local, parent); message != "" {
		return schemaCompileAt(n, xsderrors.CodeSchemaContentModel, message)
	}
	if parent.content == childContentOrdered || parent.content == childContentSchema {
		return parent.orders.accept(n, parent.order, parent.node)
	}
	return nil
}

// childContentViolation returns why parent cannot contain a schema-namespace
// child named child after the children parent already has, as far as its
// annotation-only content, annotation payload or annotation placement decide,
// or "" when they admit it. The childOrder of an ordered content decides the
// rest; see admitChildContent.
func childContentViolation(child string, parent *typedSchemaParseFrame) string {
	switch parent.content {
	case childContentAnnotationPayload:
		if child == vocab.XSDElemAppinfo || child == vocab.XSDElemDocumentation {
			return ""
		}
		return "xs:" + diagnostictext.Quote(parent.name.Local) + " can contain only xs:appinfo and xs:documentation, not xs:" + diagnostictext.Quote(child)
	case childContentAnnotationOnly:
		if child != vocab.XSDElemAnnotation {
			return "xs:" + diagnostictext.Quote(parent.name.Local) + " can contain only xs:annotation, not xs:" + diagnostictext.Quote(child)
		}
	case childContentOrdered, childContentSchema:
	}
	return annotationPlacementViolation(child, parent)
}

// annotationPlacementViolation returns why child, an xs:annotation,
// xs:appinfo or xs:documentation, cannot appear in parent at this position,
// or "" when it can or is none of them.
func annotationPlacementViolation(child string, parent *typedSchemaParseFrame) string {
	switch child {
	case vocab.XSDElemAppinfo, vocab.XSDElemDocumentation:
		return "xs:" + diagnostictext.Quote(child) + " can appear only in xs:annotation"
	case vocab.XSDElemAnnotation:
		if parent.content != childContentSchema && parent.hasChild {
			return "xs:" + diagnostictext.Quote(parent.name.Local) + " can contain xs:annotation only as its first child"
		}
	}
	return ""
}

func admitRootStart(n *schemaSyntaxNode, attrs startTagAttributes) error {
	if !isXSDName(n.Name, vocab.XSDElemSchema) {
		return schemaCompileAt(n, xsderrors.CodeSchemaRoot, "root element must be xs:schema")
	}
	if err := rejectUnsupportedVocabulary(n); err != nil {
		return err
	}
	return checkSchemaAttributesSyntax(n, schemaPlacementOther, attrs)
}

// admitXSDChildStart checks the attributes of n in start-tag order, then the
// attributes its placement requires. It runs after rejectUnsupportedVocabulary
// and admitChildContent, so unsupported vocabulary and a child that its
// parent's content forbids report that violation rather than the child's own.
// The syntax facts it reads are transient; compilation never treats them as a
// generic XML tree. Which unqualified attributes an element admits and
// requires in its placement, which of them exclude each other, whether
// minOccurs exceeds maxOccurs or a cap and whether an attribute declaration is
// named xmlns, is decided here, so those violations precede every later child
// in document order. A model group reference decides its occurrence when the
// group it names resolves (occurrenceAdmission.completeReference).
func admitXSDChildStart(n *schemaSyntaxNode, placement schemaElementPlacement, attrs startTagAttributes) error {
	if err := checkSchemaAttributesSyntax(n, placement, attrs); err != nil {
		return err
	}
	if err := checkRequiredSchemaAttributes(n, placement); err != nil {
		return err
	}
	if err := checkValueConstraintAttributes(n, attrs.values.use); err != nil {
		return err
	}
	if !attrs.values.occurrence.deferred() {
		occurs, err := attrs.values.occurrence.complete()
		if err != nil {
			return withSchemaCompileLocation(n, err)
		}
		attrs.values.occurs = occurs
	}
	return checkAttributeDeclarationName(n, attrs.values.use)
}

func (s *typedSchemaParseState) end() error {
	index := len(s.stack) - 1
	frame := &s.stack[index]
	s.stack = s.stack[:index]
	if frame.node == nil {
		return nil
	}
	return completeTypedNode(frame)
}

// completeTypedNode checks what the end tag of frame decides: text in the
// element precedes its end tag, so a text violation wins over a missing
// required child.
func completeTypedNode(frame *typedSchemaParseFrame) error {
	if err := rejectInvalidSchemaTextTyped(frame.node); err != nil {
		return err
	}
	if frame.order == nil {
		return nil
	}
	return frame.orders.rejectMissingChild(frame.order, frame.node)
}

func rejectInvalidSchemaTextTyped(n *schemaNode) error {
	if n.HasNonWhitespaceText() {
		path, line, column := n.textLocation()
		return xsderrors.WithLocation(path, line, column, xsderrors.New(xsderrors.CodeSchemaContentModel, "xs:"+diagnostictext.Quote(n.local)+" cannot contain text", nil))
	}
	return nil
}

// firstTextNode returns the open element's node when t is its first text that
// is not XML whitespace, for the caller to record where that text starts.
func (s *typedSchemaParseState) firstTextNode(t []byte) *schemaNode {
	if len(s.stack) == 0 {
		return nil
	}
	frame := &s.stack[len(s.stack)-1]
	if frame.node == nil || frame.node.HasNonWhitespaceText() || lex.IsXMLWhitespaceBytes(t) {
		return nil
	}
	return frame.node
}
