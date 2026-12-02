package schema

import (
	"github.com/jacoelho/xsd/xsderrors"
)

// attributeWildcardBuilder owns compile-time attribute-wildcard construction.
// Its mode is how local uses and wildcards combine with inherited ones: none
// declares them without inheriting, extension appends uses and unions
// wildcards, restriction validates both against the inherited ones.
type attributeWildcardBuilder struct {
	wildcard          WildcardID
	inheritedWildcard WildcardID
	mode              derivationKind
}

// newAttributeWildcardBuilder creates a builder for local attribute wildcard
// declarations over an optional inherited wildcard.
func newAttributeWildcardBuilder(inherited WildcardID, mode derivationKind) attributeWildcardBuilder {
	return attributeWildcardBuilder{
		wildcard:          NoWildcard,
		inheritedWildcard: inherited,
		mode:              mode,
	}
}

// addGroup merges an attribute group's wildcard into the local declaration.
func (b *attributeWildcardBuilder) addGroup(c *compiler, id WildcardID) error {
	if id == NoWildcard {
		return nil
	}
	wildcard, err := requiredAttributeWildcard(c, id)
	if err != nil {
		return err
	}
	process := wildcard.Process
	if b.wildcard != NoWildcard {
		current, err := requiredAttributeWildcard(c, b.wildcard)
		if err != nil {
			return err
		}
		process = current.Process
	}
	return b.add(c, id, process)
}

// addAnyAttribute merges a local anyAttribute wildcard into the local
// declaration.
func (b *attributeWildcardBuilder) addAnyAttribute(c *compiler, id WildcardID) error {
	if id == NoWildcard {
		return nil
	}
	wildcard, err := requiredAttributeWildcard(c, id)
	if err != nil {
		return err
	}
	return b.add(c, id, wildcard.Process)
}

func (b *attributeWildcardBuilder) add(c *compiler, id WildcardID, process ProcessContents) error {
	if b.wildcard == NoWildcard {
		b.wildcard = id
		return nil
	}
	current, err := requiredAttributeWildcard(c, b.wildcard)
	if err != nil {
		return err
	}
	next, err := requiredAttributeWildcard(c, id)
	if err != nil {
		return err
	}
	intersection, err := intersectWildcard(current, next, process, c.dependencyWork.spend)
	if err != nil {
		return wildcardOperationError(err)
	}
	intersectionID, err := c.appendWildcard(intersection)
	if err != nil {
		return err
	}
	b.wildcard = intersectionID
	return nil
}

// finish returns the wildcard produced by the builder's derivation operation.
func (b *attributeWildcardBuilder) finish(c *compiler) (WildcardID, error) {
	switch b.mode {
	case derivationKindNone:
		return b.wildcard, nil
	case derivationKindExtension:
		return b.finishExtension(c)
	case derivationKindRestriction:
		return b.finishRestriction(c)
	default:
		return NoWildcard, xsderrors.InternalInvariant("unknown attribute derivation", nil)
	}
}

func (b *attributeWildcardBuilder) finishExtension(c *compiler) (WildcardID, error) {
	if b.inheritedWildcard == NoWildcard {
		return b.wildcard, nil
	}
	if b.wildcard == NoWildcard {
		return b.inheritedWildcard, nil
	}
	declared, err := requiredAttributeWildcard(c, b.wildcard)
	if err != nil {
		return NoWildcard, err
	}
	inherited, err := requiredAttributeWildcard(c, b.inheritedWildcard)
	if err != nil {
		return NoWildcard, err
	}
	union, err := unionWildcard(declared, inherited, declared.Process, c.dependencyWork.spend)
	if err != nil {
		return NoWildcard, wildcardOperationError(err)
	}
	return c.appendWildcard(union)
}

func (b *attributeWildcardBuilder) finishRestriction(c *compiler) (WildcardID, error) {
	if b.wildcard == NoWildcard {
		return NoWildcard, nil
	}
	if b.inheritedWildcard == NoWildcard {
		return NoWildcard, xsderrors.Schema(xsderrors.CodeSchemaInvalidAttribute, "attribute wildcard restriction requires base wildcard", nil)
	}
	declared, err := requiredAttributeWildcard(c, b.wildcard)
	if err != nil {
		return NoWildcard, err
	}
	inherited, err := requiredAttributeWildcard(c, b.inheritedWildcard)
	if err != nil {
		return NoWildcard, err
	}
	subset, err := wildcardNamespaceSubset(declared, inherited, c.dependencyWork.spend)
	if err != nil {
		return NoWildcard, err
	}
	if !subset {
		return NoWildcard, xsderrors.Schema(xsderrors.CodeSchemaInvalidAttribute, "attribute wildcard restriction is not subset of base", nil)
	}
	return b.wildcard, nil
}

// wildcardOperationError reports an inexpressible union or intersection as a
// schema error and returns a budget failure unchanged.
func wildcardOperationError(err error) error {
	return compileRuleError(xsderrors.CodeSchemaContentModel, "", err)
}

func requiredAttributeWildcard(c *compiler, id WildcardID) (wildcardComponent, error) {
	wildcard, ok := wildcardByID(c.rt.Wildcards, id)
	if !ok {
		return wildcardComponent{}, xsderrors.InternalInvariant("attribute wildcard references missing wildcard", nil)
	}
	return wildcard, nil
}
