package schema

import (
	"encoding/xml"

	"github.com/jacoelho/xsd/internal/diagnostictext"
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
	return n.doc.name, n.Line, n.Column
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
	ns, err := n.resolvePrefix(parts.Prefix)
	if err != nil {
		return xml.Name{}, err
	}
	return xml.Name{Space: ns, Local: parts.Local}, nil
}

// resolvePrefix returns the namespace that the scope of n binds to prefix.
func (n *schemaSyntaxNode) resolvePrefix(prefix string) (string, error) {
	ns, ok := n.scope.Lookup(prefix)
	if !ok {
		return "", schemaCompileAt(n, xsderrors.CodeSchemaReference, "unbound QName prefix "+diagnostictext.Quote(prefix))
	}
	return ns, nil
}
