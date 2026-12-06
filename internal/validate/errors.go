package validate

import (
	"encoding/xml"
	"errors"
	"strconv"
	"strings"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

// Message construction belongs here; assessment and recovery stay with their
// state owners. Call diagnostic formatting only after a check has failed.
const (
	msgElementNotNillable         = "xsi:nil is not allowed because the element declaration is not nillable"
	msgNilledFixed                = "xsi:nil cannot be true because the element has a fixed value"
	msgNilledContent              = "an element with xsi:nil=\"true\" must have no text or child elements"
	msgSimpleTypeChild            = "child elements are not allowed because the element has a simple type"
	msgSimpleContentChild         = "child elements are not allowed because the element has simple content"
	msgEmptyText                  = "character data, including whitespace, is not allowed because the content type is empty"
	msgElementOnlyText            = "non-whitespace character data is not allowed because the content type is element-only"
	msgSessionInUse               = "validation session is already in use"
	msgEngineNotCompiled          = "validation engine was not created by Compile or CompileWithOptions"
	msgSessionNotCreated          = "validation session was not created by Engine.NewSession"
	msgReaderNil                  = "instance reader is nil"
	msgInstanceUTF8               = "instance documents must be UTF-8"
	msgExternalEntity             = "external or undeclared entity resolution is not supported"
	msgTextOutsideRoot            = "text outside root element"
	msgCDATAOutsideRoot           = "CDATA section outside root element"
	msgReferenceOutsideRoot       = "reference outside root element"
	msgMultipleRoots              = "multiple root elements"
	msgNoRoot                     = "instance document has no root element"
	msgUnclosedElement            = "unclosed element"
	msgSimpleValueLimit           = "simple value validation limit exceeded"
	msgInvalidSimpleContent       = "invalid simple content"
	msgContentExpectationMetadata = "content expectation metadata is invalid"
)

func validation(ctx startContext, code xsderrors.Code, msg string) error {
	return locatedValidation(ctx.document.pathString(), ctx.line, ctx.column, code, msg)
}

func locatedValidation(path string, line, column int, code xsderrors.Code, msg string) error {
	return xsderrors.WithLocation(path, line, column, xsderrors.New(code, msg, nil))
}

func invalidAttributeMessage(name schema.RuntimeName) string {
	return "invalid attribute " + name.Quoted()
}
func invalidWildcardAttributeMessage(name schema.RuntimeName) string {
	return "invalid wildcard attribute " + name.Quoted()
}
func undeclaredAttributeMessage(name schema.RuntimeName) string {
	return "attribute " + name.Quoted() + " is not allowed by the element's attribute declarations or wildcard"
}
func strictAttributeMessage(name schema.RuntimeName) string {
	return "attribute " + name.Quoted() + " matches a strict wildcard, but no global attribute declaration is available"
}
func fixedAttributeMessage(name schema.RuntimeName, actual, expected string) string {
	return "attribute " + name.Quoted() + " has value " + diagnostictext.Quote(actual) + "; expected fixed value " + diagnostictext.Quote(expected)
}
func fixedElementMessage[T ~string | ~[]byte](actual T, expected string) string {
	return "element value " + diagnostictext.Quote(actual) + " does not match fixed value " + diagnostictext.Quote(expected)
}
func invalidNilMessage(actual string) string {
	return "xsi:nil has value " + diagnostictext.Quote(actual) + "; expected one of [\"true\", \"false\", \"1\", \"0\"]"
}
func invalidURIMessage(attribute, actual string) string {
	return "invalid " + attribute + " URI " + diagnostictext.Quote(actual)
}
func optionNegativeMessage(name string, actual int64) string {
	return name + " must be non-negative; got " + strconv.FormatInt(actual, 10)
}
func limitMessage(name, option string, observed, configured int64) string {
	return name + " limit exceeded: " + strconv.FormatInt(observed, 10) + " exceeds " + option + "=" + strconv.FormatInt(configured, 10)
}

type validationIssue struct {
	code    xsderrors.Code
	message string
}

func (i validationIssue) present() bool {
	return i.code != ""
}

func unexpectedChildIssue(name schema.RuntimeName) validationIssue {
	return validationIssue{code: xsderrors.CodeValidationElement, message: "unexpected child element " + name.Quoted() + "; no child elements are allowed here"}
}
func strictMissingChildIssue(name schema.RuntimeName) validationIssue {
	return validationIssue{code: xsderrors.CodeValidationElement, message: "element " + name.Quoted() + " matches a strict wildcard, but no global element declaration or xsi:type is available"}
}
func nilledContentIssue() validationIssue {
	return validationIssue{code: xsderrors.CodeValidationNil, message: msgNilledContent}
}

func contentExpectationMessage(rt *schema.Schema, expected schema.ContentExpectations) string {
	alternative := func(index int) string {
		item, _ := expected.At(index)
		if item.IsWildcard {
			return rt.WildcardDescription(item)
		}
		return diagnostictext.ExpandedName(item.Name.Namespace, item.Name.Local)
	}
	var text strings.Builder
	if expected.More {
		diagnostictext.WriteTruncatedList(&text, expected.Len(), alternative)
	} else {
		diagnostictext.WriteList(&text, expected.Len(), alternative)
	}
	return text.String()
}
func invalidXSITypeQNameMessage(lexical string) string {
	return "xsi:type value " + diagnostictext.Quote(lexical) + " is not a valid QName or uses an undeclared namespace prefix"
}

func unknownXSITypeMessage(lexical string, name value.ExpandedName) string {
	return "xsi:type " + diagnostictext.Quote(lexical) + " resolves to " + diagnostictext.ExpandedName(name.Namespace, name.Local) + ", but no global type declaration is available"
}
func typeDiagnosticLabel(rt *schema.Schema, id schema.TypeID) string {
	if name, ok := rt.DiagnosticTypeName(id); ok {
		return diagnostictext.ExpandedName(name.Namespace, name.Local)
	}
	return "(anonymous)"
}
func xsiTypeDerivationMessage(rt *schema.Schema, actual, declared schema.TypeID) string {
	return "xsi:type " + typeDiagnosticLabel(rt, actual) + " is not validly derived from declared type " + typeDiagnosticLabel(rt, declared)
}
func xsiTypeBlockedByDeclarationMessage(rt *schema.Schema, actual schema.TypeID, method string) string {
	return "xsi:type " + typeDiagnosticLabel(rt, actual) + " uses " + method + ", which the element declaration blocks"
}
func xsiTypeBlockedByTypeMessage(rt *schema.Schema, actual, declared schema.TypeID, method string) string {
	return "xsi:type " + typeDiagnosticLabel(rt, actual) + " uses " + method + ", which declared type " + typeDiagnosticLabel(rt, declared) + " blocks"
}

// identityConstraintName returns the name of the constraint id for a
// diagnostic. Every identity constraint has a name, so a missing one is an
// internal invariant.
func identityConstraintName(rt *schema.Schema, id schema.IdentityConstraintID) (schema.ExpandedName, error) {
	name, ok := rt.DiagnosticIdentityName(id)
	if !ok {
		return schema.ExpandedName{}, xsderrors.InternalInvariant("identity constraint name is missing", nil)
	}
	return name, nil
}
func identityConstraintLabel(name schema.ExpandedName) string {
	return "identity constraint " + diagnostictext.ExpandedName(name.Namespace, name.Local)
}
func identityFieldMessage(constraint schema.ExpandedName, index int, problem string) string {
	return identityConstraintLabel(constraint) + ", field " + strconv.Itoa(index+1) + ": " + problem
}
func identityDuplicateMessage(constraint schema.ExpandedName, path string) string {
	return "duplicate value for " + identityConstraintLabel(constraint) + "; first seen at " + path
}
func identityReferenceMessage(constraint schema.ExpandedName) string {
	return "keyref value does not match any value of referenced " + identityConstraintLabel(constraint)
}

const (
	msgIdentityAbsentKeyField = "a key requires a value, but the selected node is absent or nilled"
	msgIdentityMultipleNodes  = "selects multiple nodes; at most one is allowed"
	msgIdentityNoSimpleValue  = "selects a node without a simple value"
	msgIdentityNillableKey    = "a key field must not select a nillable element declaration"
	msgMultipleIDAttributes   = "an element must not have more than one attribute of type xs:ID"
	msgWildcardIDDeclaredUse  = "wildcard ID attribute conflicts with a declared ID attribute use"
)

func simpleTypeAttributeMessage(name schema.RuntimeName) string {
	return "attribute " + name.Quoted() + " is not allowed because the element has a simple type"
}
func unavailableAttributeTypeMessage(name schema.RuntimeName) string {
	return "attribute " + name.Quoted() + " has a type whose schema declaration was not loaded"
}
func requiredAttributeMessage(name schema.ExpandedName) string {
	return "missing required attribute " + diagnostictext.ExpandedName(name.Namespace, name.Local)
}
func undeclaredRootMessage(name xml.Name) string {
	return "root element " + diagnostictext.ExpandedName(name.Space, name.Local) + " has no global declaration in the compiled schema"
}
func fixedChildContentMessage(expected string) string {
	return "element has child content but requires fixed value " + diagnostictext.Quote(expected)
}
func unresolvedIDREFMessage(lexical string) string {
	return "IDREF " + diagnostictext.Quote(lexical) + " does not match any xs:ID value in the document"
}
func duplicateIDMessage(lexical, path string) string {
	return "duplicate ID " + diagnostictext.Quote(lexical) + "; first seen at " + path
}

func attributeValidation(ctx startContext, msg string) error {
	return validation(ctx, xsderrors.CodeValidationAttribute, msg)
}

// terminalValueError preserves operational failures before ordinary value errors
// are rendered with an assessment-specific code and message.
func terminalValueError(ctx startContext, err error, eval value.EvaluationLimits) error {
	if errors.Is(err, value.ErrMetadata) {
		return xsderrors.InternalInvariant("simple value metadata is invalid", err)
	}
	if errors.Is(err, value.ErrPatternTotalLimit) {
		return validation(ctx, xsderrors.CodeValidationLimit, msgSimpleValueLimit+": "+optionMaxInstanceTotalPatternWork+"="+strconv.FormatUint(eval.PatternTotal.Limit(), 10))
	}
	if errors.Is(err, value.ErrPatternLimit) {
		return validation(ctx, xsderrors.CodeValidationLimit, msgSimpleValueLimit+": "+optionMaxInstancePatternWork+"="+strconv.FormatUint(eval.PatternWork, 10))
	}
	if errors.Is(err, value.ErrLimit) {
		return validation(ctx, xsderrors.CodeValidationLimit, msgSimpleValueLimit+": "+optionMaxInstanceValueWork+"="+strconv.FormatUint(eval.Work, 10))
	}
	if xsderrors.IsUnsupported(err) {
		// WithLocation fills a direct diagnostic only, so a wrapper or
		// join keeps its structure and causes.
		return xsderrors.WithLocation(ctx.document.pathString(), ctx.line, ctx.column, err)
	}
	return nil
}

func simpleValueError(ctx startContext, message string, err error, eval value.EvaluationLimits) error {
	if terminalErr := terminalValueError(ctx, err, eval); terminalErr != nil {
		return terminalErr
	}
	return validation(ctx, xsderrors.CodeValidationFacet, message+": "+err.Error())
}

func optionError(msg string) error {
	return xsderrors.New(xsderrors.CodeValidationOption, msg, nil)
}

// abstractElementError returns the diagnostic of an element governed by the
// abstract declaration id. Every element declaration has a name, so a missing
// one is an internal invariant.
func abstractElementError(rt *schema.Schema, id schema.ElementID) error {
	name, ok := rt.DiagnosticElementName(id)
	if !ok {
		return xsderrors.InternalInvariant("abstract element declaration name is missing", nil)
	}
	return xsderrors.New(xsderrors.CodeValidationElement, "element "+diagnostictext.ExpandedName(name.Namespace, name.Local)+" is abstract; use a concrete substitution-group member", nil)
}

// elementStartIssueError returns the diagnostic of startIssue, or nil for
// noElementStartIssue. The xsi:nil issues arise only under an element
// declaration and name it; a missing name is an internal invariant.
func elementStartIssueError(rt *schema.Schema, start *schemaStart, startIssue elementStartIssue) error {
	var message string
	switch startIssue {
	case abstractTypeIssue:
		return xsderrors.New(xsderrors.CodeValidationType, "complex type "+typeDiagnosticLabel(rt, start.selected.Type)+" is abstract; use a concrete derived xsi:type", nil)
	case notNillableIssue:
		message = msgElementNotNillable
	case nilledFixedIssue:
		message = msgNilledFixed
	case noElementStartIssue:
		return nil
	}
	name, ok := rt.DiagnosticElementName(start.element)
	if !ok {
		return xsderrors.InternalInvariant("nil-assessed element declaration name is missing", nil)
	}
	return xsderrors.New(xsderrors.CodeValidationNil, "element "+diagnostictext.ExpandedName(name.Namespace, name.Local)+": "+message, nil)
}
func unavailableElementTypeMessage(rt *schema.Schema, id schema.TypeID) string {
	return "element type " + typeDiagnosticLabel(rt, id) + " is unavailable because its schema declaration was not loaded"
}
