package schema

import (
	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

func schemaLexicalAttributeSyntax(n *schemaSyntaxNode, name string) lexicalAttribute {
	value, present := n.attr(name)
	return lexicalAttribute{Value: value, Present: present}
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
		switch {
		case xmlstream.IsExpandedNamespaceName(attr.Name):
		case attr.Name.Space == "":
			err = checkSchemaAttributeSyntax(n, attr, placement, admitted)
		case attr.Name.Space == vocab.XSDNamespaceURI:
			err = schemaCompileAt(n, xsderrors.CodeSchemaInvalidAttribute, "schema namespace attribute "+diagnostictext.Quote(attr.Name.Local)+" is not allowed")
		case attr.Name.Space == vocab.XMLNamespaceURI:
			err = admitXMLAttribute(n, attr, admitted.values)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func admitXMLAttribute(n *schemaSyntaxNode, attr schemaAttribute, values *admittedValues) error {
	switch {
	case attr.Name.Local == vocab.XMLAttrBase:
		base, err := uriref.Parse(attr.Value)
		if err != nil {
			return schemaCompileAt(n, xsderrors.CodeSchemaReference, "invalid xml:base: "+err.Error())
		}
		values.xmlBase = optionalURI{Reference: base, Present: true}
	case attr.Name.Local == vocab.XMLAttrLang && n.Name.Local == vocab.XSDElemDocumentation:
		if !lex.IsLanguage(lex.CollapseXMLWhitespace(attr.Value)) {
			return schemaCompileAt(n, xsderrors.CodeSchemaInvalidAttribute, "invalid xml:lang on xs:documentation")
		}
	}
	return nil
}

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

func admitXPathAttribute(n *schemaSyntaxNode, value string, admitted startTagAttributes) error {
	if lex.TrimXMLWhitespaceString(value) == "" {
		return schemaCompileAt(n, xsderrors.CodeSchemaIdentity, diagnostictext.Quote(n.Name.Local)+" xpath is empty")
	}
	return admitIdentityXPath(n, value, admitted.values)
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
	value := lex.CollapseXMLWhitespace(attr.Value)
	if attr.Name.Local != vocab.XSDAttrSchemaLocation {
		if _, err := uriref.Check(value); err != nil {
			return schemaCompileAt(n, xsderrors.CodeSchemaInvalidAttribute, "invalid "+diagnostictext.Quote(attr.Name.Local)+": "+err.Error())
		}
		return nil
	}
	location, err := uriref.Parse(value)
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
