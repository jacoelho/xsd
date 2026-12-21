package schema

import (
	"github.com/jacoelho/xsd/xsderrors"
)

// schemaComponentKind is the diagnostic label of a kind of named schema
// component.
type schemaComponentKind string

const (
	schemaComponentSimpleType     schemaComponentKind = "simple type"
	schemaComponentComplexType    schemaComponentKind = "complex type"
	schemaComponentAttribute      schemaComponentKind = "attribute"
	schemaComponentElement        schemaComponentKind = "element"
	schemaComponentAttributeGroup schemaComponentKind = "attribute group"
	schemaComponentModelGroup     schemaComponentKind = "model group"
	// schemaComponentType labels a type reference that may resolve to a
	// simple or a complex type.
	schemaComponentType schemaComponentKind = "type"
)

const (
	elementDeclarationLabel   = "element declaration"
	attributeDeclarationLabel = "attribute declaration"
	attributeUseLabel         = "attribute use"
)

func (k schemaComponentKind) label() string { return string(k) }

// addSchemaComponent inserts one named schema component and rejects duplicates.
func addSchemaComponent[T any](names *nameTable, components map[QName]T, name QName, component T) error {
	if _, exists := components[name]; exists {
		return xsderrors.New(xsderrors.CodeSchemaDuplicate, "duplicate schema component "+names.Format(name), nil)
	}
	components[name] = component
	return nil
}

// schemaComponentCycleError reports recursive compilation of the type
// definition component, a diagnostic label such as `simple type "T"`,
// located at definition, the component the cycle re-entered. A definition
// cycle is a property of a definition (ct-props-correct.3,
// st-props-correct.2), so it is located there and never at a reference.
func schemaComponentCycleError(definition schemaComponent, component string) error {
	return withSchemaCompileLocation(definition.node, xsderrors.New(xsderrors.CodeSchemaReference, "cyclic "+component, nil))
}

// schemaComponentRecursionError reports a recursive reference to one named
// schema component, located at definition, the group the cycle re-entered
// (mg-props-correct.2, ag-props-correct.3).
func schemaComponentRecursionError(definition schemaComponent, kind schemaComponentKind, label string) error {
	return withSchemaCompileLocation(definition.node, xsderrors.New(xsderrors.CodeSchemaReference, "recursive "+kind.label()+" "+label, nil))
}

// schemaComponentMissingError reports an unknown named schema component.
func schemaComponentMissingError(kind schemaComponentKind, label string) error {
	return xsderrors.New(xsderrors.CodeSchemaReference, "unknown "+kind.label()+" "+label, nil)
}

// schemaTypeNameConflictError reports a name already present in the shared
// simple/complex type symbol space.
func schemaTypeNameConflictError(label string) error {
	return xsderrors.New(xsderrors.CodeSchemaDuplicate, "duplicate type "+label, nil)
}

// addNotation inserts one top-level notation declaration and rejects
// duplicate notation names.
func addNotation(names *nameTable, notations map[QName]struct{}, name QName) error {
	if _, declared := notations[name]; declared {
		return xsderrors.New(xsderrors.CodeSchemaDuplicate, "duplicate notation "+names.Format(name), nil)
	}
	notations[name] = struct{}{}
	return nil
}
