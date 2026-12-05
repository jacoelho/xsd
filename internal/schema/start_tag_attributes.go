package schema

import (
	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

func schemaLexicalAttributeSyntax(n *schemaSyntaxNode, name string) lexicalAttribute {
	lexical, present := n.attr(name)
	return lexicalAttribute{Value: lexical, Present: present}
}

// checkSchemaAttributesSyntax checks every attribute of one start in
// start-tag order, so the first violating attribute is the one reported. Each
// unqualified attribute is checked against the XSD 1.0 vocabulary of its
// element in its placement before its value: a forbidden attribute is rejected
// whatever its value. QName-valued attributes are resolved into the QName
// projection of admitted; see admitSchemaQNameAttribute.
func checkSchemaAttributesSyntax(n *schemaSyntaxNode, placement schemaElementPlacement, admitted startTagAttributes) error {
	for _, attr := range n.Attrs {
		var err error
		switch attr.Name.Space {
		case "":
			err = checkSchemaAttributeSyntax(n, attr, placement, admitted)
		case vocab.XSDNamespaceURI:
			err = schemaCompileAt(n, xsderrors.CodeSchemaInvalidAttribute, "schema namespace attribute "+diagnostictext.Quote(attr.Name.Local)+" is not allowed")
		case vocab.XMLNamespaceURI:
			err = admitXMLAttribute(n, attr, admitted.values)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// admitXMLAttribute checks attr, an attribute of the XML namespace on an
// element of a schema document, against its declaration in the schema of the
// XML namespace that the schema for schemas imports, and admits xml:base into
// values. xs:schema and xs:documentation declare xml:lang, and every other
// element admits the three declared attributes through a lax ##other wildcard,
// which validates an attribute whose declaration it finds (I-060 in
// docs/spec/INTERPRETATIONS.md). Other attributes of the namespace have no
// declaration there and are admitted unread.
func admitXMLAttribute(n *schemaSyntaxNode, attr schemaAttribute, values *admittedValues) error {
	switch attr.Name.Local {
	case vocab.XMLAttrBase:
		base, err := uriref.Parse(attr.Value)
		if err != nil {
			return schemaCompileAt(n, xsderrors.CodeSchemaReference, "invalid xml:base: "+err.Error())
		}
		values.xmlBase = optionalURI{Reference: base, Present: true}
	case vocab.XMLAttrLang:
		if !lex.IsLanguage(attr.Value) {
			return schemaCompileAt(n, xsderrors.CodeSchemaInvalidAttribute, "invalid xml:lang "+diagnostictext.Quote(attr.Value))
		}
	case vocab.XMLAttrSpace:
		if attr.Value != xmlSpaceDefault && attr.Value != vocab.XMLValuePreserve {
			return schemaCompileAt(n, xsderrors.CodeSchemaInvalidAttribute, "invalid xml:space "+diagnostictext.Quote(attr.Value))
		}
	}
	return nil
}

const xmlSpaceDefault = "default"

func checkSchemaAttributeSyntax(n *schemaSyntaxNode, attr schemaAttribute, placement schemaElementPlacement, admitted startTagAttributes) error {
	if !schemaElementAttributeAllowed(n.Name.Local, attr.Name.Local) {
		return schemaAttributeNotAllowed(n, attr.Name.Local)
	}
	if err := misplacedSchemaAttributeError(n, attr.Name.Local, placement); err != nil {
		return err
	}
	return admitSchemaAttributeValue(n, attr, admitted)
}

// admitSchemaAttributeValue checks the value of attr, an unqualified attribute
// n may have in its placement, and admits it into admitted.
func admitSchemaAttributeValue(n *schemaSyntaxNode, attr schemaAttribute, admitted startTagAttributes) error {
	if err := withSchemaCompileLocation(n, validateSchemaNameAttribute(attr.Name.Local, attr.Value)); err != nil {
		return err
	}
	if attr.Name.Local == vocab.XSDAttrID && !admitted.ids.declare(attr.Value) {
		return schemaCompileAt(n, xsderrors.CodeSchemaInvalidAttribute, "duplicate schema id "+diagnostictext.Quote(attr.Value))
	}
	if attr.Name.Local == vocab.XSDAttrXPath {
		if err := admitXPathAttribute(n, attr.Value, admitted); err != nil {
			return err
		}
	}
	if err := withSchemaCompileLocation(n, admitLexicalAttributeValue(n.Name.Local, attr.Name.Local, attr.Value, admitted.values)); err != nil {
		return err
	}
	if err := withSchemaCompileLocation(n, admitParsedAttributeValue(n.Name.Local, attr, admitted)); err != nil {
		return err
	}
	if schemaNodeHasQNameAttr(n, attr.Name.Local) {
		return admitSchemaQNameAttribute(n, attr, admitted.values)
	}
	return admitSchemaAnyURIAttribute(n, attr, admitted.values)
}

func admitXPathAttribute(n *schemaSyntaxNode, lexical string, admitted startTagAttributes) error {
	if lexical == "" {
		return schemaCompileAt(n, xsderrors.CodeSchemaIdentity, diagnostictext.Quote(n.Name.Local)+" xpath is empty")
	}
	return admitIdentityXPath(n, lexical, admitted.values)
}

// admitParsedAttributeValue admits attr, an attribute of the XSD element
// named element, into admitted when its value is parsed at the tag: an
// occurrence bound, an attribute use mode, a facet value, or the fixed of a
// facet, which may precede or follow the facet's value.
func admitParsedAttributeValue(element string, attr schemaAttribute, admitted startTagAttributes) error {
	values := admitted.values
	switch attr.Name.Local {
	case vocab.XSDAttrMinOccurs, vocab.XSDAttrMaxOccurs:
		return values.occurrence.admitAttribute(attr.Name.Local, attr.Value)
	case vocab.XSDAttrUse:
		use, err := parseAttributeUseMode(attr.Value)
		values.use = use
		return invalidAttributeError(err)
	case vocab.XSDAttrValue:
		facet, err := admitFacetValue(element, attr.Value, admitted.patterns)
		facet.fixed = values.facet.fixed
		values.facet = facet
		return err
	case vocab.XSDAttrFixed:
		if !isFacetLocal(element) {
			return nil
		}
		fixed, err := parseBooleanValue(attr.Name.Local, attr.Value)
		values.facet.fixed = fixed
		return err
	}
	return nil
}

// admitSchemaAnyURIAttribute checks attr when n gives it the anyURI type, and
// admits a schemaLocation as the reference the loader resolves.
func admitSchemaAnyURIAttribute(n *schemaSyntaxNode, attr schemaAttribute, values *admittedValues) error {
	if !schemaAnyURIAttribute(n.Name.Local, attr.Name.Local) {
		return nil
	}
	if attr.Name.Local != vocab.XSDAttrSchemaLocation {
		if _, err := uriref.Check(attr.Value); err != nil {
			return schemaCompileAt(n, xsderrors.CodeSchemaInvalidAttribute, "invalid "+diagnostictext.Quote(attr.Name.Local)+": "+err.Error())
		}
		return nil
	}
	location, err := uriref.Parse(attr.Value)
	if err != nil {
		return schemaCompileAt(n, xsderrors.CodeSchemaReference, "invalid "+diagnostictext.Quote(attr.Name.Local)+": "+err.Error())
	}
	values.schemaLocation = optionalURI{Reference: location, Present: true}
	return nil
}

func schemaAttributeNotAllowed(n *schemaSyntaxNode, attr string) error {
	return schemaCompileAt(n, xsderrors.CodeSchemaInvalidAttribute, diagnostictext.Quote(n.Name.Local)+" cannot have attribute "+diagnostictext.Quote(attr))
}

func checkSchemaQNamePartsSyntax(n *schemaSyntaxNode, lexical string) (lex.QName, error) {
	parts, err := parseQNameParts(lexical)
	if err != nil {
		return lex.QName{}, withSchemaCompileLocation(n, err)
	}
	return parts, nil
}

// admitLexicalAttributeValue checks the value of attr, an unqualified
// attribute of the XSD element named element, against the lexical form the
// element gives it, and admits what it parses into values: a boolean, a form,
// a derivation set, a wildcard namespace list or a processContents mode. A
// target or import namespace is only checked not to be empty. An attribute
// with none of these forms passes. Start-tag admission decides these
// violations, and compilation reads the admitted values.
func admitLexicalAttributeValue(element, attr, lexical string, values *admittedValues) error {
	if rule, ok := derivationAttrRuleOf(element, attr); ok {
		mask, err := parseDerivationSet(lexical, rule.Label, rule.Allowed)
		admitted := optionalDerivation{Mask: mask, Present: true}
		switch attr {
		case vocab.XSDAttrBlock, vocab.XSDAttrBlockDefault:
			values.block = admitted
		default:
			values.final = admitted
		}
		return err
	}
	var err error
	switch attr {
	case vocab.XSDAttrNillable:
		values.nillable, err = admitBoolean(attr, lexical)
	case vocab.XSDAttrAbstract:
		values.abstract, err = admitBoolean(attr, lexical)
	case vocab.XSDAttrMixed:
		values.mixed, err = admitBoolean(attr, lexical)
	case vocab.XSDAttrForm:
		values.form, err = admitForm(element, lexical)
	case vocab.XSDAttrElementFormDefault:
		values.elementQualified, err = parseFormDefault(attr, lexical)
	case vocab.XSDAttrAttributeFormDefault:
		values.attributeQualified, err = parseFormDefault(attr, lexical)
	case vocab.XSDAttrProcessContents:
		values.process, err = parseWildcardProcessContents(lexical)
	case vocab.XSDAttrNamespace:
		err = admitNamespaceAttribute(element, lexical, values)
	case vocab.XSDAttrTargetNamespace:
		err = validateSchemaTargetNamespace(lexicalAttribute{Value: lexical, Present: true})
	}
	return err
}

func admitBoolean(name, lexical string) (optionalBool, error) {
	parsed, err := parseBooleanValue(name, lexical)
	return optionalBool{Value: parsed, Present: true}, err
}

func admitForm(element, lexical string) (optionalBool, error) {
	var invalidPrefix string
	switch element {
	case vocab.XSDElemElement:
		invalidPrefix = elementFormInvalidPrefix
	case vocab.XSDElemAttribute:
		invalidPrefix = attributeFormInvalidPrefix
	default:
		return optionalBool{}, nil
	}
	qualified, err := parseForm(lexical, invalidPrefix)
	return optionalBool{Value: qualified, Present: true}, err
}

func admitNamespaceAttribute(element, lexical string, values *admittedValues) error {
	var err error
	switch element {
	case vocab.XSDElemAny, vocab.XSDElemAnyAttribute:
		values.wildcardNamespace, err = parseWildcardNamespaceSyntax(lexical)
	case vocab.XSDElemImport:
		err = validateSchemaImportNamespace(lexicalAttribute{Value: lexical, Present: true})
	}
	return err
}

func schemaAnyURIAttribute(element, attr string) bool {
	switch element {
	case vocab.XSDElemSchema:
		return attr == vocab.XSDAttrTargetNamespace
	case vocab.XSDElemInclude:
		return attr == vocab.XSDAttrSchemaLocation
	case vocab.XSDElemImport:
		return attr == vocab.XSDAttrNamespace || attr == vocab.XSDAttrSchemaLocation
	case vocab.XSDElemAppinfo, vocab.XSDElemDocumentation:
		return attr == vocab.XSDAttrSource
	case vocab.XSDElemNotation:
		return attr == vocab.XSDAttrSystem
	default:
		return false
	}
}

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
func parseBooleanValue(name, lexical string) (bool, error) {
	parsed, err := value.ParseBooleanValue(lexical)
	if err != nil {
		return false, xsderrors.New(xsderrors.CodeSchemaInvalidAttribute, "invalid boolean attribute "+diagnostictext.Quote(name), nil)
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

// parseFormDefault parses the elementFormDefault or attributeFormDefault
// attribute named name and reports whether it is qualified.
func parseFormDefault(name, lexical string) (bool, error) {
	return parseForm(lexical, "invalid "+diagnostictext.Quote(name)+" value ")
}

// parseForm reports whether a form value is qualified. invalidPrefix starts
// the diagnostic of a value that is neither form.
func parseForm(lexical, invalidPrefix string) (bool, error) {
	switch lexical {
	case vocab.XSDValueQualified:
		return true, nil
	case vocab.XSDValueUnqualified:
		return false, nil
	default:
		return false, xsderrors.New(xsderrors.CodeSchemaInvalidAttribute, invalidPrefix+diagnostictext.Quote(lexical), nil)
	}
}

const (
	elementFormInvalidPrefix   = "invalid element form value "
	attributeFormInvalidPrefix = "invalid attribute form "
)
