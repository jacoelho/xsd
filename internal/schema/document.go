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

type schemaDocument struct {
	root *schemaNode
	// valueNamespaces holds the namespace scopes of deferred QName values;
	// a node names its scope by valueNamespacesID.
	valueNamespaces []valueNamespaces
	name            string
	key             string
	defaults        schemaDefaults
	references      []schemaReference
	nodes           int
	// valueDeclarations is the highest number of a namespace declaration in
	// valueNamespaces (valueBinding).
	valueDeclarations uint64
}

// schemaNodeKey identifies a source node in one target-context view, by the
// number of the view (schemaSetDocument.view), or in none, with view zero.
// Views share the nodes of a document instead of copying the source tree.
type schemaNodeKey struct {
	node *schemaNode
	view int
}

func nodeKey(ctx *schemaSetDocument, n *schemaNode) schemaNodeKey {
	view := 0
	if ctx != nil {
		view = ctx.view
	}
	return schemaNodeKey{node: n, view: view}
}

func schemaGlobalName(source *schemaSemanticSource) (lexicalAttribute, bool) {
	switch source := source.kind.(type) {
	case *schemaSimpleTypeSource:
		return source.Global.Name, true
	case *schemaComplexTypeSource:
		return source.Global.Name, true
	case *schemaElementSource:
		return source.Global.Name, true
	case *schemaAttributeSource:
		return source.Global.Name, true
	case *schemaGroupSource:
		return source.Global.Name, true
	case *schemaAttributeGroupSource:
		return source.Global.Name, true
	case *schemaNotationSource:
		return source.Global.Name, true
	default:
		return lexicalAttribute{}, false
	}
}

// schemaAttribute is the normalized expanded attribute representation retained
// by the semantic source document. Namespace declarations are consumed by the
// namespace stack and are deliberately not retained here.
type schemaAttribute struct {
	Name  xml.Name
	Value string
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

type schemaSyntaxNode struct {
	doc  *schemaDocument
	Name xml.Name
	// scope is the reader positioned on this start tag. It resolves the
	// prefixes in scope there, so the node is read only while the reader is
	// on that tag.
	scope  *xmlstream.Reader
	Attrs  []schemaAttribute
	Line   int
	Column int
}

func (n *schemaSyntaxNode) schemaLocation() (path string, line int, column int) {
	if n.doc == nil {
		return "", 0, 0
	}
	return n.doc.name, n.Line, n.Column
}

// parseSchemaDocument parses one source with the caller-owned parser. The
// parser is detached before this function returns and may be reused.
func parseSchemaDocument(name, key string, input io.Reader, limits compileLimits, parser *xmlstream.Reader, patterns *schemaPatterns) (*schemaDocument, error) {
	doc, err := parseTypedSchemaSourceDocument(name, key, input, limits, parser, patterns)
	if err != nil {
		return nil, err
	}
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

func (n *schemaSyntaxNode) attr(local string) (string, bool) {
	for _, a := range n.Attrs {
		if a.Name.Space == "" && a.Name.Local == local {
			return a.Value, true
		}
	}
	return "", false
}

func (n *schemaSyntaxNode) resolveQName(lexical string) (xml.Name, error) {
	parts, err := checkSchemaQNamePartsSyntax(n, lexical)
	if err != nil {
		return xml.Name{}, err
	}
	if parts.Prefix == "" {
		ns, _ := n.scope.Lookup("")
		return xml.Name{Space: ns, Local: parts.Local}, nil
	}
	ns, ok := n.scope.Lookup(parts.Prefix)
	if !ok {
		return xml.Name{}, schemaCompileAt(n, xsderrors.CodeSchemaReference, "unbound QName prefix "+diagnostictext.Quote(parts.Prefix))
	}
	return xml.Name{Space: ns, Local: parts.Local}, nil
}
