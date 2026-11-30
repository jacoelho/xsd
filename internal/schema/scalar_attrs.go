package schema

import (
	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/uriref"
	valuepkg "github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// lexicalAttribute keeps an XML attribute's lexical value and presence state
// together after raw-node lookup.
type lexicalAttribute struct {
	Value   string
	Present bool
}

// optionalBool is a boolean-valued attribute as its start tag admitted it:
// nillable, abstract, mixed, or a form, whose Value reports qualified.
type optionalBool struct {
	Value   bool
	Present bool
}

// or returns the admitted value, or def when the attribute is absent.
func (b optionalBool) or(def bool) bool {
	if b.Present {
		return b.Value
	}
	return def
}

// optionalDerivation is a block or final attribute as its start tag admitted
// it.
type optionalDerivation struct {
	Mask    DerivationMask
	Present bool
}

// or returns the admitted set, or when the attribute is absent the schema
// default def restricted to allowed, the derivation class of the attribute.
func (d optionalDerivation) or(def, allowed DerivationMask) DerivationMask {
	if d.Present {
		return d.Mask
	}
	return def & allowed
}

// optionalURI is a URI-reference attribute as its start tag admitted it.
type optionalURI struct {
	Reference uriref.Reference
	Present   bool
}

// parseBooleanValue parses the value of the XML Schema boolean attribute
// name.
func parseBooleanValue(name, value string) (bool, error) {
	parsed, err := valuepkg.ParseBooleanValue(lex.TrimXMLWhitespaceString(value))
	if err != nil {
		return false, xsderrors.SchemaCompile(xsderrors.CodeSchemaInvalidAttribute, "invalid boolean attribute "+diagnostictext.Quote(name), nil)
	}
	return parsed, nil
}

// schemaDefaults is the parsed xs:schema default state used by compilation.
type schemaDefaults struct {
	TargetNamespace    string
	BlockDefault       DerivationMask
	FinalDefault       DerivationMask
	ElementQualified   bool
	AttributeQualified bool
}

const (
	elementFormInvalidPrefix   = "invalid element form value "
	attributeFormInvalidPrefix = "invalid attribute form "
)

// parseFormDefault parses the elementFormDefault or attributeFormDefault
// attribute named name and reports whether it is qualified.
func parseFormDefault(name, value string) (bool, error) {
	return parseForm(value, "invalid "+diagnostictext.Quote(name)+" value ")
}

// parseForm reports whether a form value is qualified. invalidPrefix starts
// the diagnostic of a value that is neither form.
func parseForm(value, invalidPrefix string) (bool, error) {
	switch value {
	case vocab.XSDValueQualified:
		return true, nil
	case vocab.XSDValueUnqualified:
		return false, nil
	default:
		return false, xsderrors.SchemaCompile(xsderrors.CodeSchemaInvalidAttribute, invalidPrefix+diagnostictext.Quote(value), nil)
	}
}
