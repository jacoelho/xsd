package schema

import (
	"errors"

	"github.com/jacoelho/xsd/xsderrors"
)

// checkNotationTypeUse admits an actual value type, not an atomic restriction
// base or an enumeration literal. Constructor edges are admitted independently,
// so completed list and union types require no repeated descendant walk.
func checkNotationTypeUse(build *schemaBuild, id SimpleTypeID) error {
	if !validSimpleTypeID(id, len(build.SimpleTypes)) || !validSimpleTypeID(id, len(build.simpleTypeUnavailable)) {
		return newBuildDefect("NOTATION use references invalid simple type")
	}
	if build.simpleTypeUnavailable[id] {
		return nil
	}
	bare, ok := build.valueBuilder.NotationWithoutEnumeration(id)
	if !ok {
		return newBuildDefect("NOTATION use has no completed value definition")
	}
	if bare {
		return errors.New("NOTATION type use requires enumeration")
	}
	return nil
}

func (c *compiler) admitNotationTypeUse(node *schemaNode, id SimpleTypeID) error {
	return withSchemaCompileLocation(node, compileRuleError(xsderrors.CodeSchemaFacet, "", checkNotationTypeUse(&c.rt, id)))
}
