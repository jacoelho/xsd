package schema

import (
	"encoding/xml"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// compileElementParticle compiles the local xs:element or element reference
// n. It reports false when n has minOccurs and maxOccurs 0: the item then
// corresponds to no particle and no element declaration (Structures §3.3.2),
// so the declaration's own ref and type are neither resolved nor
// import-authorized and its value constraint is not checked. The definitions
// nested in it keep their own mapping and are compiled (compileAbsentElement).
func (c *compiler) compileElementParticle(ctx *schemaSetDocument, n *schemaNode) (contentParticle, bool, error) {
	occurs, err := particleOccurrence(n)
	if err != nil {
		return contentParticle{}, false, err
	}
	if occurs.IsAbsent() {
		return contentParticle{}, false, c.compileAbsentElement(ctx, n)
	}
	id, err := c.compileElementParticleDeclaration(ctx, n)
	if err != nil {
		return contentParticle{}, false, err
	}
	return elementParticle(id, occurs), true, nil
}

// compileAbsentElement compiles the definitions nested in the zero-count
// xs:element n: its inline type definition, which maps on its own as for a
// prohibited attribute (I-008), and its identity constraints, which map to
// identity-constraint definitions whatever their parent maps to (Structures
// §3.11.2). No element declaration has that type or owns those constraints:
// an inline simple type is checked and dropped (compileUnheldSimpleType), and
// detachUnreachableComponents detaches an inline complex type and the
// identity constraints.
func (c *compiler) compileAbsentElement(ctx *schemaSetDocument, n *schemaNode) error {
	if simple := n.firstXS(vocab.XSDElemSimpleType); simple != nil {
		if err := c.compileUnheldSimpleType(ctx, simple); err != nil {
			return err
		}
	}
	if complexType := n.firstXS(vocab.XSDElemComplexType); complexType != nil {
		name, err := localElementName(ctx, n)
		if err != nil {
			return err
		}
		if _, err := c.reserveAnonymousComplexType(ctx, complexType, absentElementComplexTypeLabel(name)); err != nil {
			return err
		}
	}
	identities, err := c.declaredIdentityConstraints(ctx, n)
	if err != nil {
		return err
	}
	return c.compileDeclaredIdentityConstraints(ctx, identities, NoElement)
}

func (c *compiler) compileElementParticleDeclaration(ctx *schemaSetDocument, n *schemaNode) (ElementID, error) {
	source, err := requiredSemanticSource[*schemaElementSource](n)
	if err != nil {
		return NoElement, err
	}
	if !source.Ref.Lexical.Present {
		return c.compileLocalElement(ctx, n)
	}
	q, err := c.referenceQName(ctx, n, source.Ref.Name)
	if err != nil {
		return NoElement, err
	}
	id, err := c.compileElementByQName(q)
	return id, withSchemaCompileLocation(n, err)
}

func (c *compiler) compileElementByQName(q QName) (result ElementID, err error) {
	raw, exists := c.elementComponents[q]
	if err = c.spendComponentDependency(raw.sourceNode()); err != nil {
		return NoElement, err
	}
	if id, ok := c.rt.GlobalElements[q]; ok {
		if err = c.reuseComponent(c.rt.Elements[id].dependencyDepth); err != nil {
			return NoElement, err
		}
		return id, nil
	}
	if !exists {
		return NoElement, schemaComponentMissingError(schemaComponentElement, c.rt.Names.Format(q))
	}
	scope, err := c.enterComponent(raw.sourceNode())
	if err != nil {
		return NoElement, err
	}
	defer scope.leave(&err)
	id, err := c.registerGlobalElement(q, elementDecl{Name: q, Type: complexRef(c.rt.AnyType)})
	if err != nil {
		return NoElement, err
	}
	decl, pending, err := c.compileElementDecl(raw.ctx, raw.sourceNode(), id, q)
	if err != nil {
		return NoElement, err
	}
	c.completeElement(id, decl)
	c.rt.Elements[id].dependencyDepth = scope.dependencyDepth()
	c.addPendingElementConstraint(id, raw.sourceNode(), pending)
	return id, nil
}

func (c *compiler) compileLocalElement(ctx *schemaSetDocument, n *schemaNode) (result ElementID, err error) {
	if err = c.spendComponentDependency(n); err != nil {
		return NoElement, err
	}
	scope, err := c.enterComponent(n)
	if err != nil {
		return NoElement, err
	}
	defer scope.leave(&err)
	name, err := localElementName(ctx, n)
	if err != nil {
		return NoElement, err
	}
	q, err := c.rt.internQName(name.Namespace, name.Local)
	if err != nil {
		return NoElement, err
	}
	id, err := c.addElement(elementDecl{Name: q, Type: complexRef(c.rt.AnyType)})
	if err != nil {
		return NoElement, err
	}
	decl, pending, err := c.compileElementDecl(ctx, n, id, q)
	if err != nil {
		return NoElement, err
	}
	c.completeElement(id, decl)
	c.rt.Elements[id].dependencyDepth = scope.dependencyDepth()
	c.addPendingElementConstraint(id, n, pending)
	return id, nil
}

// localElementName returns the expanded name of the local element
// declaration n, qualified as its form says.
func localElementName(ctx *schemaSetDocument, n *schemaNode) (ExpandedName, error) {
	source, err := requiredSemanticSource[*schemaElementSource](n)
	if err != nil {
		return ExpandedName{}, err
	}
	name := ExpandedName{Local: source.Global.Name.Value}
	if source.Form.or(ctx.doc.defaults.ElementQualified) {
		name.Namespace = ctx.effectiveTargetNS
	}
	return name, nil
}

// pendingElementConstraint is an unvalidated element value constraint that
// waits for the declaration's type to finalize.
type pendingElementConstraint struct {
	node       *schemaNode
	constraint *valueConstraint
	element    ElementID
}

func (c *compiler) compileElementDecl(ctx *schemaSetDocument, n *schemaNode, id ElementID, q QName) (elementDecl, *valueConstraint, error) {
	source, err := requiredSemanticSource[*schemaElementSource](n)
	if err != nil {
		return elementDecl{}, nil, err
	}
	identities, err := c.declaredIdentityConstraints(ctx, n)
	if err != nil {
		return elementDecl{}, nil, err
	}
	typ, err := c.compileElementDeclType(ctx, n, source, q)
	if err != nil {
		return elementDecl{}, nil, err
	}
	decl := elementDecl{
		Name:                         q,
		Type:                         typ,
		Nillable:                     source.Nillable.Value,
		Abstract:                     source.Abstract.Value,
		SubstitutionGroupAffiliation: NoElement,
		Block:                        source.Block.or(ctx.doc.defaults.BlockDefault, elementBlockDerivation().Allowed),
		Final:                        source.Final.or(ctx.doc.defaults.FinalDefault, elementFinalDerivation().Allowed),
	}
	constraint, err := sourceValueConstraint(n, source.Default, source.Fixed)
	if err != nil {
		return elementDecl{}, nil, err
	}
	if err := c.compileDeclaredIdentityConstraints(ctx, identities, id); err != nil {
		return elementDecl{}, nil, err
	}
	decl.Identity = declaredIdentityConstraintIDs(identities)
	return decl, constraint, nil
}

func (c *compiler) compileElementDeclType(ctx *schemaSetDocument, n *schemaNode, source *schemaElementSource, q QName) (TypeID, error) {
	typ, err := c.compileElementDeclTypeDefinition(ctx, n, source, q)
	if err != nil {
		return TypeID{}, err
	}
	if simple, ok := typ.simpleID(); ok {
		if err := c.admitNotationTypeUse(n, simple); err != nil {
			return TypeID{}, err
		}
	}
	return typ, nil
}

func (c *compiler) compileElementDeclTypeDefinition(ctx *schemaSetDocument, n *schemaNode, source *schemaElementSource, q QName) (TypeID, error) {
	definition := elementTypeDefinitionOf(n, source)
	switch {
	case definition.named:
		return c.compileElementTypeAttribute(ctx, n, source.Type.Name)
	case definition.simple != nil:
		id, err := c.compileAnonymousSimple(ctx, definition.simple)
		return simpleRef(id), err
	case definition.complex != nil:
		id, err := c.reserveAnonymousComplexType(ctx, definition.complex, elementComplexTypeLabel(q))
		return complexRef(id), err
	default:
		return complexRef(c.rt.AnyType), nil
	}
}

// elementTypeDefinition is the source of an element declaration's {type
// definition}: its type attribute, or else its anonymous simple or complex
// type. A declaration with none takes the type of its substitution group head
// (propagateInheritedTypes), or else xs:anyType.
type elementTypeDefinition struct {
	simple  *schemaNode
	complex *schemaNode
	named   bool
}

func elementTypeDefinitionOf(n *schemaNode, source *schemaElementSource) elementTypeDefinition {
	if source.Type.Lexical.Present {
		return elementTypeDefinition{named: true}
	}
	return elementTypeDefinition{simple: n.firstXS(vocab.XSDElemSimpleType), complex: n.firstXS(vocab.XSDElemComplexType)}
}

func (d elementTypeDefinition) absent() bool {
	return !d.named && d.simple == nil && d.complex == nil
}

func (c *compiler) addPendingElementConstraint(id ElementID, n *schemaNode, constraint *valueConstraint) {
	if constraint == nil {
		return
	}
	c.pendingElementConstraints = append(c.pendingElementConstraints, pendingElementConstraint{
		node: n, constraint: constraint, element: id,
	})
}

func (c *compiler) compileElementTypeAttribute(ctx *schemaSetDocument, n *schemaNode, name xml.Name) (TypeID, error) {
	typeQName, err := c.referenceQName(ctx, n, name)
	if err != nil {
		return TypeID{}, err
	}
	switch {
	case c.simpleTypeQNameKnown(typeQName):
		id, compileErr := c.compileSimpleByQName(typeQName)
		if compileErr != nil {
			return TypeID{}, withSchemaCompileLocation(n, compileErr)
		}
		return simpleRef(id), nil
	case c.complexTypeQNameKnown(typeQName):
		id, reserveErr := c.reserveNamedComplexType(typeQName)
		if reserveErr != nil {
			return TypeID{}, withSchemaCompileLocation(n, reserveErr)
		}
		return complexRef(id), nil
	}
	missing, err := c.unresolvedTypeReference(n, typeQName, schemaComponentType)
	if err != nil {
		return TypeID{}, err
	}
	return simpleRef(missing), nil
}

func (c *compiler) validateElementValueConstraints(decl *elementDecl, n *schemaNode) error {
	constraint := decl.ValueConstraint
	if constraint == nil {
		return xsderrors.InternalInvariant("pending element value constraint is nil", nil)
	}
	simpleID, err := elementValueConstraintType(&c.rt, c.contentAnalysis, decl.Type)
	if err != nil {
		return schemaValueError(c.limits, xsderrors.CodeSchemaInvalidAttribute, "invalid element value constraint", err)
	}
	if simpleID == NoSimpleType {
		decl.ValueConstraint = mixedContentConstraint(constraint)
		return nil
	}
	validated, err := c.typedValueConstraint(simpleID, constraint, n, decl.Name, valueConstraintOwnerElementDeclaration)
	if err != nil {
		return err
	}
	decl.ValueConstraint = validated
	return nil
}

// mixedContentConstraint builds the constraint for an emptiable mixed-content
// element, whose default or fixed text is used verbatim: the lexical form is
// its own canonical form and the value is untyped.
func mixedContentConstraint(constraint *valueConstraint) *valueConstraint {
	lexical := constraint.Lexical
	return &valueConstraint{
		Lexical: lexical,
		Value:   value.NewUntypedValue(lexical),
		Fixed:   constraint.Fixed,
	}
}
