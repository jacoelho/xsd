package schema

import (
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

func identityConstraintNodes(n *schemaNode) []*schemaNode {
	var nodes []*schemaNode
	for child := range n.xsdChildren() {
		switch child.local {
		case vocab.XSDElemKey, vocab.XSDElemKeyref, vocab.XSDElemUnique:
			nodes = append(nodes, child)
		}
	}
	return nodes
}

// declareAllIdentityConstraints declares every identity constraint of every
// plan document context, in plan order, before any component compiles.
// Identity-constraint names are one schema-wide symbol space (Structures
// §3.11.1), so every name is declared before a keyref refer resolves against
// them, wherever the keyref and the referenced constraint are written. A
// constraint is declared once per document context: a group referenced twice
// shares its constraints, and a chameleon document declares its constraints
// once in each including namespace. Declaration interns the namespace of a
// constraint, the one lookup of that name the constraint is charged for, and
// keys the constraint by the namespace ID and its local name. The local name
// is interned when the element holding it compiles, or before global elements
// compile (nameAllIdentityConstraints), so it takes its name ID in compilation
// order, as other component names do.
func (c *compiler) declareAllIdentityConstraints() error {
	for i := range c.plan.documents {
		ctx := &c.plan.documents[i]
		if err := c.declareIdentityConstraintsInTree(ctx, ctx.doc.root); err != nil {
			return err
		}
	}
	return nil
}

// declareIdentityConstraintsInTree declares the constraints of each element
// in the tree under n before those of the elements it contains, the order in
// which elements compile and name them.
func (c *compiler) declareIdentityConstraintsInTree(ctx *schemaSetDocument, n *schemaNode) error {
	if n.local == vocab.XSDElemElement {
		for _, node := range identityConstraintNodes(n) {
			if err := c.declareIdentityConstraint(ctx, node); err != nil {
				return err
			}
		}
	}
	for child := range n.xsdChildren() {
		if err := c.declareIdentityConstraintsInTree(ctx, child); err != nil {
			return err
		}
	}
	return nil
}

// declareIdentityConstraint declares node in ctx. The walk visits each
// (context, node) once, so a second declaration is an invariant violation, not
// a duplicate name.
func (c *compiler) declareIdentityConstraint(ctx *schemaSetDocument, node *schemaNode) error {
	key := nodeKey(ctx, node)
	if _, declared := c.identityDeclared[key]; declared {
		return withSchemaCompileLocation(node, xsderrors.InternalInvariant("identity constraint declared twice in one document context", nil))
	}
	source, err := requiredSemanticSource[*schemaIdentitySource](node)
	if err != nil {
		return err
	}
	namespace, err := c.rt.nameInterner().InternNamespace(ctx.effectiveTargetNS)
	if err != nil {
		return withSchemaCompileLocation(node, err)
	}
	name := declaredIdentityName{namespace: namespace, local: source.Name.Value}
	if duplicateErr := c.checkIdentityConstraintNameAvailable(name); duplicateErr != nil {
		return withSchemaCompileLocation(node, duplicateErr)
	}
	id, err := c.reserveIdentity(name, node)
	if err != nil {
		return withSchemaCompileLocation(node, err)
	}
	if c.identityDeclared == nil {
		c.identityDeclared = make(map[schemaNodeKey]IdentityConstraintID)
	}
	c.identityDeclared[key] = id
	return nil
}

// nameAllIdentityConstraints interns the names of the identity constraints no
// element compilation has named yet, in declaration order, before global
// elements compile.
func (c *compiler) nameAllIdentityConstraints() error {
	for id := range c.identityDeclarations {
		if err := c.nameIdentityConstraint(IdentityConstraintID(id)); err != nil {
			return err
		}
	}
	return nil
}

// declaredIdentityConstraint pairs an identity-constraint node with the ID
// declareAllIdentityConstraints gave it.
type declaredIdentityConstraint struct {
	node *schemaNode
	id   IdentityConstraintID
}

// declaredIdentityConstraints returns the identity constraints of element n
// with the IDs declareAllIdentityConstraints gave them in ctx, interning their
// names, as n compiles.
func (c *compiler) declaredIdentityConstraints(ctx *schemaSetDocument, n *schemaNode) ([]declaredIdentityConstraint, error) {
	nodes := identityConstraintNodes(n)
	if len(nodes) == 0 {
		return nil, nil
	}
	declared := make([]declaredIdentityConstraint, 0, len(nodes))
	for _, node := range nodes {
		id, ok := c.identityDeclared[nodeKey(ctx, node)]
		if !ok {
			return nil, withSchemaCompileLocation(node, xsderrors.InternalInvariant("identity constraint was not declared before compilation", nil))
		}
		if err := c.nameIdentityConstraint(id); err != nil {
			return nil, err
		}
		declared = append(declared, declaredIdentityConstraint{node: node, id: id})
	}
	return declared, nil
}

func (c *compiler) compileDeclaredIdentityConstraints(ctx *schemaSetDocument, declared []declaredIdentityConstraint, declarer ElementID) error {
	for _, d := range declared {
		ic, err := c.compileIdentityConstraint(ctx, d.node, c.rt.Identities[d.id].Name)
		if err != nil {
			return err
		}
		ic.Declarer = declarer
		c.rt.Identities[d.id] = ic
	}
	return nil
}

func declaredIdentityConstraintIDs(declared []declaredIdentityConstraint) []IdentityConstraintID {
	if len(declared) == 0 {
		return nil
	}
	ids := make([]IdentityConstraintID, len(declared))
	for i, d := range declared {
		ids[i] = d.id
	}
	return ids
}

func (c *compiler) validateIdentityReferences() error {
	for id := range c.rt.Identities {
		if err := c.validateIdentityReference(IdentityConstraintID(id)); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) validateIdentityReference(id IdentityConstraintID) (err error) {
	scope, err := c.enterComponent(c.identitySources[id])
	if err != nil {
		return err
	}
	defer scope.leave(&err)
	return validateKeyrefReference(c.rt.Identities, c.rt.Identities[id])
}

// compileIdentityConstraint builds the identity constraint n from the paths
// its selector and fields admitted at their start tags (admitIdentityXPath),
// interning their name tests here, after the keyref refer, as each other
// component's names are interned when it compiles.
func (c *compiler) compileIdentityConstraint(ctx *schemaSetDocument, n *schemaNode, name QName) (identityConstraintSpec, error) {
	empty := identityConstraintSpec{Refer: noIdentityConstraint}
	syntax, err := identityConstraintChildren(n)
	if err != nil {
		return empty, err
	}
	refer, err := c.compileIdentityRefer(ctx, n)
	if err != nil {
		return empty, err
	}
	paths, err := c.identityPaths(n, syntax)
	if err != nil {
		return empty, err
	}
	kind, kindErr := identityConstraintKindForLocal(n.local)
	if kindErr != nil {
		return empty, withSchemaCompileLocation(n, kindErr)
	}
	return newIdentityConstraint(kind, name, refer, paths.selector, paths.fields), nil
}

func (c *compiler) compileIdentityRefer(ctx *schemaSetDocument, n *schemaNode) (IdentityConstraintID, error) {
	if n.local != vocab.XSDElemKeyref {
		return noIdentityConstraint, nil
	}
	typed, err := requiredSemanticSource[*schemaIdentitySource](n)
	if err != nil {
		return noIdentityConstraint, err
	}
	q, err := c.referenceQName(ctx, n, typed.Refer.Name)
	if err != nil {
		return noIdentityConstraint, err
	}
	refer, err := c.resolveIdentityConstraintRefer(q)
	if err != nil {
		return noIdentityConstraint, withSchemaCompileLocation(n, err)
	}
	return refer, nil
}

// identityConstraintPaths are the interned selector and field paths of one
// identity constraint node.
type identityConstraintPaths struct {
	selector []identityPath
	fields   []identityField
}

// identityPaths returns the interned paths of the selector and fields of the
// identity constraint n, interning their admitted name tests into this
// compiler's name table the first time n compiles. The node's document is
// immutable and may be shared, so the paths are kept in compiler state, once
// per node: they do not depend on the document context, and the constraint
// compiled from n in each chameleon context shares them.
func (c *compiler) identityPaths(n *schemaNode, syntax identityConstraintSyntax) (identityConstraintPaths, error) {
	key := nodeKey(nil, n)
	if paths, ok := c.identityPathsByNode[key]; ok {
		return paths, nil
	}
	selector, err := identityXPathOf(syntax.selector)
	if err != nil {
		return identityConstraintPaths{}, err
	}
	paths := identityConstraintPaths{fields: make([]identityField, len(syntax.fields))}
	if paths.selector, err = selector.selectorPaths(c.rt.nameInterner()); err != nil {
		return identityConstraintPaths{}, withSchemaCompileLocation(syntax.selector, err)
	}
	for i, node := range syntax.fields {
		field, err := identityXPathOf(node)
		if err != nil {
			return identityConstraintPaths{}, err
		}
		if paths.fields[i].Paths, err = field.fieldPaths(c.rt.nameInterner()); err != nil {
			return identityConstraintPaths{}, withSchemaCompileLocation(node, err)
		}
	}
	if c.identityPathsByNode == nil {
		c.identityPathsByNode = make(map[schemaNodeKey]identityConstraintPaths, len(c.identityDeclarations))
	}
	c.identityPathsByNode[key] = paths
	return paths, nil
}

// identityXPathOf returns the path the selector or field n admitted. Every
// selector and field admits one at its start tag, so a missing path is an
// internal invariant.
func identityXPathOf(n *schemaNode) (identityXPathSyntax, error) {
	source, err := requiredSemanticSource[*schemaIdentityXPathSource](n)
	if err != nil {
		return identityXPathSyntax{}, err
	}
	if len(source.XPath.items) == 0 {
		return identityXPathSyntax{}, withSchemaCompileLocation(n, xsderrors.InternalInvariant("identity "+n.local+" has no admitted paths", nil))
	}
	return source.XPath, nil
}

type identityConstraintSyntax struct {
	selector *schemaNode
	fields   []*schemaNode
}
