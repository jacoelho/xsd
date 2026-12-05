package schema

import (
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// index scans each plan document once per effective-namespace context, so a
// chameleon document is rescanned for every including context. The repetition
// is bounded by the admitted target-context and instantiated-node limits.
func (c *compiler) index() error {
	for i := range c.plan.documents {
		document := &c.plan.documents[i]
		if err := c.indexSchemaDocument(document); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) indexSchemaDocument(ctx *schemaSetDocument) error {
	doc := ctx.doc
	for child := range doc.root.xsdChildren() {
		name, global := schemaGlobalName(&child.semantic)
		if !global {
			continue
		}
		if err := c.indexTopLevelSchemaDeclaration(ctx, name, child); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) indexTopLevelSchemaDeclaration(ctx *schemaSetDocument, name lexicalAttribute, child *schemaNode) error {
	// Top-level shape and declaration attributes were validated before the
	// immutable source node was published, so indexing only registers the
	// declaration.
	if !name.Present {
		return withSchemaCompileLocation(child, xsderrors.InternalInvariant("top-level schema component has no name", nil))
	}
	if child.local == vocab.XSDElemNotation {
		return c.indexNotation(ctx, child, name.Value)
	}
	q, err := c.rt.internQName(ctx.effectiveTargetNS, name.Value)
	if err != nil {
		return withSchemaCompileLocation(child, err)
	}
	return c.indexNamedTopLevelSchemaChild(child, q, schemaComponent{ctx: ctx, node: child})
}

func (c *compiler) indexNamedTopLevelSchemaChild(child *schemaNode, q QName, component schemaComponent) error {
	switch child.local {
	case vocab.XSDElemSimpleType:
		return c.indexType(child, q, component, c.simpleComponents)
	case vocab.XSDElemComplexType:
		return c.indexType(child, q, component, c.complexComponents)
	case vocab.XSDElemElement:
		return withSchemaCompileLocation(child, addSchemaComponent(&c.rt.Names, c.elementComponents, q, component))
	case vocab.XSDElemAttribute:
		return withSchemaCompileLocation(child, c.indexGlobalAttribute(q, component))
	case vocab.XSDElemGroup:
		return c.indexModelGroup(child, q, component)
	case vocab.XSDElemAttributeGroup:
		return withSchemaCompileLocation(child, addSchemaComponent(&c.rt.Names, c.attributeGroupComponents, q, component))
	}
	return withSchemaCompileLocation(child, xsderrors.InternalInvariant("named top-level schema component has no symbol space", nil))
}

// indexType runs before any declaration is compiled, so a name GlobalTypes
// already holds is a built-in's.
func (c *compiler) indexType(child *schemaNode, q QName, component schemaComponent, dst map[QName]schemaComponent) error {
	if _, builtin := c.rt.GlobalTypes[q]; builtin {
		if _, exists := c.builtinRedeclarations[q]; exists {
			return withSchemaCompileLocation(child, schemaTypeNameConflictError(c.rt.Names.Format(q)))
		}
		if c.builtinRedeclarations == nil {
			c.builtinRedeclarations = make(map[QName]schemaComponent)
		}
		c.builtinRedeclarations[q] = component
		return nil
	}
	if _, exists := dst[q]; exists {
		return withSchemaCompileLocation(child, addSchemaComponent(&c.rt.Names, dst, q, component))
	}
	if c.typeQNameKnown(q) {
		return withSchemaCompileLocation(child, schemaTypeNameConflictError(c.rt.Names.Format(q)))
	}
	return withSchemaCompileLocation(child, addSchemaComponent(&c.rt.Names, dst, q, component))
}

func (c *compiler) typeQNameKnown(q QName) bool {
	return c.simpleTypeQNameKnown(q) || c.complexTypeQNameKnown(q)
}

func (c *compiler) simpleTypeQNameKnown(q QName) bool {
	if c.rt.GlobalTypes[q].isSimple() {
		return true
	}
	_, ok := c.simpleComponents[q]
	return ok
}

func (c *compiler) complexTypeQNameKnown(q QName) bool {
	if c.rt.GlobalTypes[q].IsComplex() {
		return true
	}
	_, ok := c.complexComponents[q]
	return ok
}

func (c *compiler) indexModelGroup(child *schemaNode, q QName, component schemaComponent) error {
	if _, err := topLevelGroupModel(child); err != nil {
		return err
	}
	return withSchemaCompileLocation(child, addSchemaComponent(&c.rt.Names, c.groupComponents, q, component))
}

func (c *compiler) indexNotation(ctx *schemaSetDocument, n *schemaNode, name string) error {
	q, err := c.rt.internQName(ctx.effectiveTargetNS, name)
	if err != nil {
		return withSchemaCompileLocation(n, err)
	}
	return withSchemaCompileLocation(n, addNotation(&c.rt.Names, c.rt.Notations, q))
}
