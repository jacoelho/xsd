package schema

import (
	"encoding/xml"
	"io"
	"strconv"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/internal/xmlstream"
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
	namespace xmlstream.Handle
	orders    childOrderState
	content   childContent
	placement schemaElementPlacement
	opaque    bool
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
	source, ok := root.semantic.kind.(*schemaDocumentSource)
	if !ok || source == nil {
		return schemaDefaults{}, withSchemaCompileLocation(root, xsderrors.InternalInvariant("schema defaults require a typed document source", nil))
	}
	return source.Defaults, nil
}

func (s *typedSchemaParseState) parse() error {
	for {
		tok, err := s.parser.Next()
		if xmlstream.IsEOF(err) {
			break
		}
		if err != nil {
			return schemaStreamError(s.parser, err, s.limits)
		}
		if err := s.handleToken(tok); err != nil {
			return err
		}
	}
	if err := s.parser.Complete(); err != nil {
		return schemaStreamError(s.parser, err, s.limits)
	}
	return nil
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

// schemaReaderLimitError maps every reader limit to the schema option that
// configured it. The schema reader sets no input-byte limit.
func schemaReaderLimitError(limit xmlstream.Limit, line, col int, err error, limits compileLimits) error {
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
		return s.start(tok.Start.Attr, tok.Line, tok.Column)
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

// start admits the current start token. attrs are its attributes, whose names
// Reader.Start expands in place.
func (s *typedSchemaParseState) start(attrs []xmlstream.Attr, line, col int) error {
	if err := s.validateStartLimits(line, col); err != nil {
		return err
	}
	namespaceFrame, element, err := s.parser.Start()
	if err != nil {
		return schemaStreamError(s.parser, err, s.limits)
	}

	parent := s.parentFrame()
	if typedOpaqueDescendant(parent) {
		s.appendOpaqueFrame(element, namespaceFrame)
		return nil
	}

	s.nodes++
	s.syntax, err = s.startSyntax(element, attrs, line, col)
	if err != nil {
		return err
	}
	frame := typedSchemaParseFrame{
		name:      element,
		namespace: namespaceFrame,
		opaque:    typedStartOpaque(parent, element),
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

func (s *typedSchemaParseState) appendOpaqueFrame(name xml.Name, namespace xmlstream.Handle) {
	s.nodes++
	s.stack = append(s.stack, typedSchemaParseFrame{name: name, namespace: namespace, opaque: true})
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
	syntax.buildSemanticSource(node, &values)
	node.valueNamespaces = s.scopes.retain(s.doc, s.parser, node.local, syntax.Attrs)
	return nil
}

func (s *typedSchemaParseState) startSyntax(element xml.Name, streamAttrs []xmlstream.Attr, line, col int) (schemaSyntaxNode, error) {
	attrs, err := schemaAttributesStream(s.parser, element, streamAttrs)
	if err != nil {
		return schemaSyntaxNode{}, schemaStreamError(s.parser, err, s.limits)
	}
	return schemaSyntaxNode{
		doc:    s.doc,
		Name:   element,
		scope:  s.parser,
		Attrs:  attrs,
		Line:   line,
		Column: col,
	}, nil
}

// schemaAttributesStream returns the attributes of element that schema
// admission reads. Its only failure is a reader error from Reader.AttrValue,
// which the caller maps with schemaStreamError.
func schemaAttributesStream(reader *xmlstream.Reader, element xml.Name, attrs []xmlstream.Attr) ([]schemaAttribute, error) {
	if len(attrs) == 0 {
		return nil, nil
	}
	out := make([]schemaAttribute, 0, len(attrs))
	for i := range attrs {
		attr := &attrs[i]
		value, err := reader.AttrValue(attr)
		if err != nil {
			return nil, err
		}
		if normalized, ok := normalizeSchemaAttribute(element, attr.Name, value); ok {
			out = append(out, normalized)
		}
	}
	return out, nil
}

// normalizeSchemaAttribute returns the attribute schema admission reads, or
// false for one it does not: a namespace declaration, which belongs to the
// namespace frame of xmlstream.Reader.Start, and an attribute of a namespace
// other than the XSD and XML ones, which no schema rule reads. It is the one
// place white space is collapsed in a value whose type collapses it (I-033 in
// docs/spec/INTERPRETATIONS.md): the unqualified attributes
// schemaAttributeCollapses names, xml:base, an anyURI, xml:lang, a language,
// and xml:space, an NCName.
func normalizeSchemaAttribute(element, name xml.Name, value string) (schemaAttribute, bool) {
	switch name.Space {
	case "":
		if schemaAttributeCollapses(element, name.Local) {
			value = lex.CollapseXMLWhitespace(value)
		}
	case vocab.XMLNamespaceURI:
		if name.Local == vocab.XMLAttrBase || name.Local == vocab.XMLAttrLang || name.Local == vocab.XMLAttrSpace {
			value = lex.CollapseXMLWhitespace(value)
		}
	case vocab.XSDNamespaceURI:
	default:
		return schemaAttribute{}, false
	}
	return schemaAttribute{Name: name, Value: value}, true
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

func (s *typedSchemaParseState) validateStartLimits(line, col int) error {
	if s.nodes >= s.limits.MaxSchemaInstantiatedNodes {
		return schemaParseAt(line, col, xsderrors.CodeSchemaLimit, "schema nodes exceed "+optionMaxSchemaInstantiatedNodes, nil)
	}
	return nil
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

// admitTypedNode retains the schema element name opens under parent. Only an
// opaque frame has no node, and the children of an opaque frame are opaque
// frames themselves; see appendOpaqueFrame.
func (s *typedSchemaParseState) admitTypedNode(name xml.Name, parent *typedSchemaParseFrame, line, col int) (*schemaNode, error) {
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
	default:
		parent.node.children = append(parent.node.children, node)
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
	if parent.content == childContentAnnotationPayload {
		return admitAnnotationEnvelopeStart(n, attrs)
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
		if parent.content != childContentSchema && len(parent.node.children) != 0 {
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

func admitAnnotationEnvelopeStart(n *schemaSyntaxNode, attrs startTagAttributes) error {
	// The payload envelope is admitted separately; arbitrary descendants are
	// skipped by the caller after this attribute check.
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
	if err := s.parser.MatchEnd(frame.namespace); err != nil {
		return schemaStreamError(s.parser, err, s.limits)
	}
	if err := s.parser.CommitEnd(frame.namespace); err != nil {
		return schemaStreamError(s.parser, err, s.limits)
	}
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
