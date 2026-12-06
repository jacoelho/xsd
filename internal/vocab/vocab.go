// Package vocab names the XML, XML Schema and XSI vocabulary: namespace
// names, element, attribute and facet names, and fixed attribute values. It
// holds constants only; the rules that read the names belong to the packages
// that apply them.
package vocab

// Namespace URIs.
const (
	EmptyNamespaceURI = ""
	XSDNamespaceURI   = "http://www.w3.org/2001/XMLSchema"
	XSINamespaceURI   = "http://www.w3.org/2001/XMLSchema-instance"
	XMLNamespaceURI   = "http://www.w3.org/XML/1998/namespace"
	XMLNSNamespaceURI = "http://www.w3.org/2000/xmlns/"
)

// XML names and values.
const (
	XMLVersion10 = "1.0"
	XMLPrefix    = "xml"
	XMLAttrBase  = "base"
	XMLAttrLang  = "lang"
	XMLAttrSpace = "space"
	XMLNSPrefix  = "xmlns"

	XMLValueDefault  = "default"
	XMLValuePreserve = "preserve"
)

// XSI attribute names.
const (
	XSIAttrNil                       = "nil"
	XSIAttrNoNamespaceSchemaLocation = "noNamespaceSchemaLocation"
	XSIAttrSchemaLocation            = "schemaLocation"
	XSIAttrType                      = "type"
)

// XSD element names.
const (
	XSDElemAll            = "all"
	XSDElemAnnotation     = "annotation"
	XSDElemAny            = "any"
	XSDElemAnyAttribute   = "anyAttribute"
	XSDElemAppinfo        = "appinfo"
	XSDElemAttribute      = "attribute"
	XSDElemAttributeGroup = "attributeGroup"
	XSDElemChoice         = "choice"
	XSDElemComplexContent = "complexContent"
	XSDElemComplexType    = "complexType"
	XSDElemDocumentation  = "documentation"
	XSDElemElement        = "element"
	XSDElemExtension      = "extension"
	XSDElemField          = "field"
	XSDElemGroup          = "group"
	XSDElemImport         = "import"
	XSDElemInclude        = "include"
	XSDElemKey            = "key"
	XSDElemKeyref         = "keyref"
	XSDElemList           = "list"
	XSDElemNotation       = "notation"
	XSDElemRedefine       = "redefine"
	XSDElemRestriction    = "restriction"
	XSDElemSchema         = "schema"
	XSDElemSelector       = "selector"
	XSDElemSequence       = "sequence"
	XSDElemSimpleContent  = "simpleContent"
	XSDElemSimpleType     = "simpleType"
	XSDElemUnion          = "union"
	XSDElemUnique         = "unique"
)

// XSD 1.1 element names.
const (
	XSDElemAlternative        = "alternative"
	XSDElemAssert             = "assert"
	XSDElemAssertion          = "assertion"
	XSDElemDefaultOpenContent = "defaultOpenContent"
	XSDElemExplicitTimezone   = "explicitTimezone"
	XSDElemOpenContent        = "openContent"
	XSDElemOverride           = "override"
)

// XSD attribute names.
const (
	XSDAttrAbstract             = "abstract"
	XSDAttrAttributeFormDefault = "attributeFormDefault"
	XSDAttrBase                 = "base" //nolint:goconst // XML and XSD names are separate namespace vocabulary.
	XSDAttrBlock                = "block"
	XSDAttrBlockDefault         = "blockDefault"
	XSDAttrDefault              = "default" //nolint:goconst // XML and XSD values are separate namespace vocabulary.
	XSDAttrElementFormDefault   = "elementFormDefault"
	XSDAttrFinal                = "final"
	XSDAttrFinalDefault         = "finalDefault"
	XSDAttrFixed                = "fixed"
	XSDAttrForm                 = "form"
	XSDAttrID                   = "id"
	XSDAttrItemType             = "itemType"
	XSDAttrMaxOccurs            = "maxOccurs"
	XSDAttrMemberTypes          = "memberTypes"
	XSDAttrMinOccurs            = "minOccurs"
	XSDAttrMixed                = "mixed"
	XSDAttrName                 = "name"
	XSDAttrNamespace            = "namespace"
	XSDAttrNillable             = "nillable"
	XSDAttrProcessContents      = "processContents"
	XSDAttrPublic               = "public"
	XSDAttrRef                  = "ref"
	XSDAttrRefer                = "refer"
	XSDAttrSchemaLocation       = "schemaLocation" //nolint:goconst // XSD and XSI names are separate namespace vocabulary.
	XSDAttrSource               = "source"
	XSDAttrSubstitutionGroup    = "substitutionGroup"
	XSDAttrSystem               = "system"
	XSDAttrTargetNamespace      = "targetNamespace"
	XSDAttrType                 = "type" //nolint:goconst // XSD and XSI names are separate namespace vocabulary.
	XSDAttrUse                  = "use"
	XSDAttrValue                = "value"
	XSDAttrVersion              = "version"
	XSDAttrXPath                = "xpath"
)

// XSD 1.1 attribute names.
const (
	XSDAttrDefaultAttributes      = "defaultAttributes"
	XSDAttrDefaultAttributesApply = "defaultAttributesApply"
	XSDAttrInheritable            = "inheritable"
	XSDAttrNotNamespace           = "notNamespace"
	XSDAttrNotQName               = "notQName"
	XSDAttrXPathDefaultNamespace  = "xpathDefaultNamespace"
)

// XSD facet names.
const (
	XSDFacetEnumeration    = "enumeration"
	XSDFacetFractionDigits = "fractionDigits"
	XSDFacetLength         = "length"
	XSDFacetMaxExclusive   = "maxExclusive"
	XSDFacetMaxInclusive   = "maxInclusive"
	XSDFacetMaxLength      = "maxLength"
	XSDFacetMinExclusive   = "minExclusive"
	XSDFacetMinInclusive   = "minInclusive"
	XSDFacetMinLength      = "minLength"
	XSDFacetPattern        = "pattern"
	XSDFacetTotalDigits    = "totalDigits"
	XSDFacetWhiteSpace     = "whiteSpace"
)

// XSD attribute and type values.
const (
	XSDValueQualified     = "qualified"
	XSDValueUnqualified   = "unqualified"
	XSDValueAnyType       = "anyType"
	XSDWhitespaceCollapse = "collapse"
	XSDWhitespacePreserve = "preserve" //nolint:goconst // XML and XSD values are separate namespace vocabulary.
	XSDWhitespaceReplace  = "replace"
)
