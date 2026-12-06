package schema

import (
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// validateSchemaTargetNamespace validates the value of an xs:schema
// targetNamespace attribute.
func validateSchemaTargetNamespace(target string) error {
	if target == "" {
		return xsderrors.New(xsderrors.CodeSchemaInvalidAttribute, "schema targetNamespace cannot be empty", nil)
	}
	return nil
}

// validateSchemaImportNamespace validates the value of an xs:import namespace
// attribute.
func validateSchemaImportNamespace(namespace string) error {
	if namespace == "" {
		return xsderrors.New(xsderrors.CodeSchemaInvalidAttribute, "import namespace cannot be empty", nil)
	}
	return nil
}

// validateSchemaNameAttribute validates the NCName syntax of an unqualified
// id or name attribute; any other attribute passes.
func validateSchemaNameAttribute(attr, value string) error {
	switch {
	case attr == vocab.XSDAttrID && !lex.IsNCName(value):
		return xsderrors.New(xsderrors.CodeSchemaInvalidAttribute, "schema id must be NCName", nil)
	case attr == vocab.XSDAttrName && !lex.IsNCName(value):
		return xsderrors.New(xsderrors.CodeSchemaInvalidAttribute, "schema component name must be NCName", nil)
	}
	return nil
}
