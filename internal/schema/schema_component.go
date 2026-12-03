package schema

import (
	"github.com/jacoelho/xsd/xsderrors"
)

// schemaComponentKind identifies named schema components for compile-time
// reference diagnostics.
type schemaComponentKind uint8

const (
	schemaComponentSimpleTypeLabel     = "simple type"
	schemaComponentComplexTypeLabel    = "complex type"
	schemaComponentAttributeLabel      = "attribute"
	schemaComponentElementLabel        = "element"
	schemaComponentAttributeGroupLabel = "attribute group"
	schemaComponentModelGroupLabel     = "model group"
	schemaComponentTypeLabel           = "type"
	schemaComponentLabel               = "schema component"
	elementDeclarationLabel            = "element declaration"
	attributeDeclarationLabel          = "attribute declaration"
	attributeUseLabel                  = "attribute use"
)

const (
	// schemaComponentSimpleType identifies global simple type declarations.
	schemaComponentSimpleType schemaComponentKind = iota
	// schemaComponentComplexType identifies global complex type declarations.
	schemaComponentComplexType
	// schemaComponentAttribute identifies global attribute declarations.
	schemaComponentAttribute
	// schemaComponentElement identifies global element declarations.
	schemaComponentElement
	// schemaComponentAttributeGroup identifies global attribute group declarations.
	schemaComponentAttributeGroup
	// schemaComponentModelGroup identifies global model group declarations.
	schemaComponentModelGroup
	// schemaComponentType identifies global type references that may resolve to simple or complex types.
	schemaComponentType
)

func (k schemaComponentKind) missingLabel() string {
	switch k {
	case schemaComponentSimpleType:
		return schemaComponentSimpleTypeLabel
	case schemaComponentComplexType:
		return schemaComponentComplexTypeLabel
	case schemaComponentAttribute:
		return schemaComponentAttributeLabel
	case schemaComponentElement:
		return schemaComponentElementLabel
	case schemaComponentAttributeGroup:
		return schemaComponentAttributeGroupLabel
	case schemaComponentModelGroup:
		return schemaComponentModelGroupLabel
	case schemaComponentType:
		return schemaComponentTypeLabel
	default:
		return schemaComponentLabel
	}
}

// addSchemaComponent inserts one named schema component and rejects duplicates.
func addSchemaComponent[T any](names *nameTable, components map[QName]T, name QName, component T) error {
	if _, exists := components[name]; exists {
		return xsderrors.New(xsderrors.CodeSchemaDuplicate, "duplicate schema component "+names.Format(name), nil)
	}
	components[name] = component
	return nil
}

// schemaComponentCycleError reports recursive compilation of the type
// definition component, a diagnostic label such as `simple type "T"`.
func schemaComponentCycleError(component string) error {
	return xsderrors.New(xsderrors.CodeSchemaReference, "cyclic "+component, nil)
}

// schemaComponentRecursionError reports a recursive reference to one named
// schema component.
func schemaComponentRecursionError(kind schemaComponentKind, label string) error {
	msg := "recursive " + kind.missingLabel()
	if label == "" {
		return xsderrors.New(xsderrors.CodeSchemaReference, msg, nil)
	}
	return xsderrors.New(xsderrors.CodeSchemaReference, msg+" "+label, nil)
}

// schemaComponentMissingError reports an unknown named schema component.
func schemaComponentMissingError(kind schemaComponentKind, label string) error {
	return xsderrors.New(xsderrors.CodeSchemaReference, "unknown "+kind.missingLabel()+" "+label, nil)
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
