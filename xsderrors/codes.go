package xsderrors

// Category identifies the operation class that produced an error.
type Category string

// Error categories.
const (
	CategorySchema      Category = "schema"
	CategoryUnsupported Category = "unsupported"
	CategoryValidation  Category = "validation"
	CategoryInternal    Category = "internal"
)

// Code is a stable machine-readable error code.
type Code string

// Category returns the category code belongs to in the public diagnostic
// catalog, or "" for a code the catalog does not list. Every listed code
// belongs to exactly one category.
func (c Code) Category() Category {
	return catalogEntry(c).category
}

// Error codes.
const (
	CodeSchemaRead             Code = "schema.read"
	CodeSchemaXML              Code = "schema.xml"
	CodeSchemaRoot             Code = "schema.root"
	CodeSchemaDuplicate        Code = "schema.duplicate"
	CodeSchemaReference        Code = "schema.reference"
	CodeSchemaFacet            Code = "schema.facet"
	CodeSchemaOccurrence       Code = "schema.occurrence"
	CodeSchemaContentModel     Code = "schema.content_model"
	CodeSchemaNoSources        Code = "schema.no_sources"
	CodeSchemaInvalidAttribute Code = "schema.invalid_attribute"
	CodeSchemaIdentity         Code = "schema.identity"
	CodeSchemaLimit            Code = "schema.limit"
	// CodeSchemaOption reports a compile option that is not a legal value,
	// such as a negative limit. No source was opened; it says nothing about
	// the schema.
	CodeSchemaOption              Code = "schema.option"
	CodeUnsupportedDTD            Code = "unsupported.dtd"
	CodeUnsupportedExternalEntity Code = "unsupported.external_entity"
	CodeUnsupportedEntity         Code = "unsupported.entity"
	CodeUnsupportedNonUTF8        Code = "unsupported.non_utf8"
	// CodeUnsupportedRedefine reports an xs:redefine element. Like
	// CodeUnsupportedXSD11 it is an opt-out by vocabulary: it is reported
	// wherever the element appears outside xs:appinfo and xs:documentation,
	// whatever its placement, attributes or content.
	CodeUnsupportedRedefine Code = "unsupported.xs_redefine"
	// CodeUnsupportedXMLVersion reports an XML declaration whose well-formed
	// version is not "1.0". A malformed version is an XML well-formedness error.
	CodeUnsupportedXMLVersion Code = "unsupported.xml_version"
	// CodeUnsupportedXSD11 reports that a schema document uses XSD 1.1
	// syntax: an XSD-namespace element, or an unqualified attribute of an
	// XSD-namespace element, that the XSD 1.1 schema for schemas adds over
	// XSD 1.0. It is reported wherever the name appears and whatever its value,
	// so it does not mean the use is valid XSD 1.1. Content of xs:appinfo and
	// xs:documentation is never inspected, and a root element other than
	// xs:schema is CodeSchemaRoot whatever it carries. XSD 1.1 relaxations of XSD 1.0
	// constraints and references to XSD 1.1 built-in types keep their XSD 1.0
	// schema diagnostics.
	CodeUnsupportedXSD11 Code = "unsupported.xsd_1_1"
	CodeValidationXML    Code = "validation.xml"
	// CodeValidationRead reports that the caller's instance reader returned an
	// error other than io.EOF itself or was nil; the document was not assessed.
	// Cause errors from the reader are preserved for errors.Is. It is
	// inconclusive, never a validity result.
	CodeValidationRead      Code = "validation.read"
	CodeValidationRoot      Code = "validation.root"
	CodeValidationElement   Code = "validation.element"
	CodeValidationAttribute Code = "validation.attribute"
	CodeValidationText      Code = "validation.text"
	CodeValidationType      Code = "validation.type"
	CodeValidationFacet     Code = "validation.facet"
	CodeValidationContent   Code = "validation.content"
	CodeValidationNil       Code = "validation.nil"
	CodeValidationIdentity  Code = "validation.identity"
	CodeValidationOption    Code = "validation.option"
	// CodeValidationSession reports a receiver that cannot run the call: a
	// Session already validating another document, or an Engine or Session
	// that Compile, CompileWithOptions or Engine.NewSession did not create. The
	// document was not read. It is inconclusive, never a validity result.
	CodeValidationSession Code = "validation.session"
	CodeValidationLimit   Code = "validation.limit"
	CodeInternalInvariant Code = "internal.invariant"
)

// codeEntry is the catalog row of one code: its category and whether it is
// semantic evidence of document invalidity.
type codeEntry struct {
	category   Category
	conclusive bool
}

// catalogEntry is the only list of codes besides their declarations, so a
// code cannot be added without its category and disposition. An unknown code
// belongs to no category.
func catalogEntry(code Code) codeEntry {
	switch code {
	case CodeSchemaRead,
		CodeSchemaRoot,
		CodeSchemaLimit,
		CodeSchemaOption,
		CodeSchemaXML,
		CodeSchemaDuplicate,
		CodeSchemaReference,
		CodeSchemaFacet,
		CodeSchemaOccurrence,
		CodeSchemaContentModel,
		CodeSchemaNoSources,
		CodeSchemaInvalidAttribute,
		CodeSchemaIdentity:
		return codeEntry{category: CategorySchema}
	case CodeUnsupportedDTD,
		CodeUnsupportedExternalEntity,
		CodeUnsupportedEntity,
		CodeUnsupportedNonUTF8,
		CodeUnsupportedRedefine,
		CodeUnsupportedXMLVersion,
		CodeUnsupportedXSD11:
		return codeEntry{category: CategoryUnsupported}
	case CodeValidationRoot,
		CodeValidationElement,
		CodeValidationAttribute,
		CodeValidationText,
		CodeValidationType,
		CodeValidationFacet,
		CodeValidationContent,
		CodeValidationNil,
		CodeValidationIdentity:
		return codeEntry{category: CategoryValidation, conclusive: true}
	case CodeValidationXML,
		CodeValidationRead,
		CodeValidationOption,
		CodeValidationSession,
		CodeValidationLimit:
		return codeEntry{category: CategoryValidation}
	case CodeInternalInvariant:
		return codeEntry{category: CategoryInternal}
	}
	return codeEntry{}
}
