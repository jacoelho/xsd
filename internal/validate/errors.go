package validate

import (
	"encoding/xml"
	"errors"
	"strconv"
	"strings"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

// Message construction belongs here; assessment and recovery stay with their
// state owners. Call diagnostic formatting only after a check has failed.
const (
	elementNotNillableMessage         = "xsi:nil is not allowed because the element declaration is not nillable"
	msgNilledFixed                    = "xsi:nil cannot be true because the element has a fixed value"
	msgAbstractType                   = "the selected complex type is abstract; use a concrete derived xsi:type"
	msgNilledContent                  = "an element with xsi:nil=\"true\" must have no text or child elements"
	msgSimpleTypeChild                = "child elements are not allowed because the element has a simple type"
	msgSimpleContentChild             = "child elements are not allowed because the element has simple content"
	msgEmptyText                      = "character data, including whitespace, is not allowed because the content type is empty"
	msgElementOnlyText                = "non-whitespace character data is not allowed because the content type is element-only"
	msgAbstractElement                = "the element declaration is abstract; use a concrete substitution-group member"
	msgSessionInUse                   = "validation session is already in use"
	msgEngineNotCompiled              = "validation engine was not created by Compile or CompileWithOptions"
	msgSessionNotCreated              = "validation session was not created by Engine.NewSession"
	msgReaderNil                      = "instance reader is nil"
	msgInstanceUTF8                   = "instance documents must be UTF-8"
	msgExternalEntity                 = "external or undeclared entity resolution is not supported"
	msgTextOutsideRoot                = "text outside root element"
	msgCDATAOutsideRoot               = "CDATA section outside root element"
	msgReferenceOutsideRoot           = "reference outside root element"
	msgMultipleRoots                  = "multiple root elements"
	msgNoRoot                         = "instance document has no root element"
	msgUnclosedElement                = "unclosed element"
	msgSimpleValueLimit               = "simple value validation limit exceeded"
	msgInvalidSimpleContent           = "invalid simple content"
	msgInvalidXSINil                  = "invalid xsi:nil value"
	msgInvalidXSIType                 = "invalid xsi:type"
	msgContentExpectationMetadata     = "content expectation metadata is invalid"
	optionMaxInstanceBytes            = "MaxInstanceBytes"
	optionMaxInstanceTokenBytes       = "MaxInstanceTokenBytes"
	optionMaxInstanceAttributes       = "MaxInstanceAttributes"
	optionMaxInstanceDepth            = "MaxInstanceDepth"
	optionMaxInstancePatternWork      = "MaxInstancePatternWork"
	optionMaxInstanceTotalPatternWork = "MaxInstanceTotalPatternWork"
	optionMaxInstanceValueWork        = "MaxInstanceValueWork"
	optionMaxInstanceTextBytes        = "MaxInstanceTextBytes"
	optionMaxIdentityScopes           = "MaxIdentityScopes"
	optionMaxIdentityEntries          = "MaxIdentityEntries"
	optionMaxIdentityTupleBytes       = "MaxIdentityTupleBytes"
	optionMaxErrors                   = "MaxErrors"
)

func validation(ctx startContext, code xsderrors.Code, msg string) error {
	return xsderrors.WithLocation(ctx.PathString(), ctx.Line, ctx.Column, xsderrors.Validation(code, msg, nil))
}

// unlocated reports whether err is directly a non-internal diagnostic with
// neither path nor line. errors.Join values are not inspected; a site that
// joins diagnostics must locate them before joining.
func unlocated(err error) bool {
	diagnostic, ok := err.(*xsderrors.Error) //nolint:errorlint // Only a direct diagnostic can be decorated; wrappers and aggregates keep their structure.
	return ok && diagnostic != nil &&
		diagnostic.Category() != xsderrors.CategoryInternal &&
		diagnostic.Path() == "" && diagnostic.Line() == 0
}

// locatePendingStart locates an unlocated diagnostic on the admitted start
// that is not committed yet. The path is projected from the document-owned
// parent path, so diagnostics about the parent's content stay located on the
// parent by the sites that locate them. mode is the assessment mode selected
// for the start; the commit renders the same segment from the same mode. A
// fatal failure that precedes selection passes elementWildcardSkipped and so
// renders the lexical segment even for an unknown namespaced element that
// selection would have assessed: an element is expanded only once selected as
// assessed, and such a failure ends the document, so no later path renders the
// element.
func (s *session) locatePendingStart(err error, mode elementMode) error {
	if !unlocated(err) {
		return err
	}
	location, locationErr := s.reader.StartLocation()
	if locationErr != nil {
		return xsderrors.InternalInvariant("element-start diagnostic requires an admitted XML start", locationErr)
	}
	return xsderrors.WithLocation(s.doc.pathStringWithChild(location.Name, expandedInstancePath(mode, s.runtimeName(location.Name))), location.Line, location.Column, err)
}

// locateCurrent locates an unlocated diagnostic on the current document path
// at the given position.
func (s *session) locateCurrent(err error, line, col int) error {
	if !unlocated(err) {
		return err
	}
	return xsderrors.WithLocation(s.doc.PathString(), line, col, err)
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

func unexpectedChildIssue(name schema.RuntimeName) validationIssue {
	return validationIssue{code: xsderrors.CodeValidationElement, message: "unexpected child element " + name.Quoted() + "; no child elements are allowed here"}
}
func strictMissingChildIssue(name schema.RuntimeName) validationIssue {
	return validationIssue{code: xsderrors.CodeValidationElement, message: "element " + name.Quoted() + " matches a strict wildcard, but no global element declaration or xsi:type is available"}
}
func nilledContentIssue() validationIssue {
	return validationIssue{code: xsderrors.CodeValidationNil, message: msgNilledContent}
}

func contentExpectationMessage(expected schema.ContentExpectations) string {
	var text strings.Builder
	text.WriteByte('[')
	for i := range expected.Len() {
		if i != 0 {
			text.WriteString(", ")
		}
		item, _ := expected.At(i)
		if item.IsWildcard {
			text.WriteString(item.WildcardDescription())
		} else {
			text.WriteString(diagnostictext.ExpandedName(item.Name.Namespace, item.Name.Local))
		}
	}
	if expected.More {
		if expected.Len() != 0 {
			text.WriteString(", ")
		}
		text.WriteString("...")
	}
	text.WriteByte(']')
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
func identityConstraintLabel(rt *schema.Schema, id schema.IdentityConstraintID) string {
	if name, ok := rt.DiagnosticIdentityName(id); ok {
		return "identity constraint " + diagnostictext.ExpandedName(name.Namespace, name.Local)
	}
	return "identity constraint"
}
func identityFieldMessage(rt *schema.Schema, id schema.IdentityConstraintID, index int, problem string) string {
	return identityConstraintLabel(rt, id) + ", field " + strconv.Itoa(index+1) + ": " + problem
}
func identityDuplicateMessage(rt *schema.Schema, id schema.IdentityConstraintID, path string) string {
	return "duplicate value for " + identityConstraintLabel(rt, id) + "; first seen at " + path
}
func identityReferenceMessage(rt *schema.Schema, id schema.IdentityConstraintID) string {
	return "keyref value does not match any value of referenced " + identityConstraintLabel(rt, id)
}

func missingKeyFieldMessage(rt *schema.Schema, id schema.IdentityConstraintID, fields []identityFieldValue) string {
	for index, field := range fields {
		if field.state == identityFieldAbsent || field.state == identityFieldNilled {
			return identityFieldMessage(rt, id, index, "a key requires a value, but the selected node is absent or nilled")
		}
	}
	return identityConstraintLabel(rt, id) + ": a key field is missing"
}

const (
	msgIdentityMultipleNodes = "selects multiple nodes; at most one is allowed"
	msgIdentityNoSimpleValue = "selects a node without a simple value"
	msgIdentityNillableKey   = "a key field must not select a nillable element declaration"
	msgMultipleIDAttributes  = "an element must not have more than one attribute of type xs:ID"
	msgWildcardIDDeclaredUse = "wildcard ID attribute conflicts with a declared ID attribute use"
)

func simpleTypeAttributeMessage(name schema.RuntimeName) string {
	return "attribute " + name.Quoted() + " is not allowed because the element has a simple type"
}
func unavailableAttributeTypeMessage(name schema.RuntimeName) string {
	return "attribute " + name.Quoted() + " has a type whose schema declaration was not loaded"
}
func requiredAttributeMessage(quotedName string) string {
	return "missing required attribute " + quotedName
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

func (s *session) unexpectedContentIssue(parent *frame, name schema.RuntimeName) (validationIssue, error) {
	scratch := s.contentScratch(parent)
	expected, valid := s.rt.ExpectedContent(parent.Content, &scratch, schema.ExpectedNextChild)
	if !valid {
		return validationIssue{}, xsderrors.InternalInvariant(msgContentExpectationMetadata, nil)
	}
	if expected.Len() == 0 && !expected.More {
		return unexpectedChildIssue(name), nil
	}
	return validationIssue{code: xsderrors.CodeValidationElement, message: "unexpected child element " + name.Quoted() + "; expected next child " + contentExpectationMessage(expected)}, nil
}

func (s *session) incompleteContentError(ctx startContext, parent *frame) error {
	scratch := s.contentScratch(parent)
	expected, valid := s.rt.ExpectedContent(parent.Content, &scratch, schema.MissingRequiredContent)
	if !valid {
		return xsderrors.InternalInvariant(msgContentExpectationMetadata, nil)
	}
	return validation(ctx, xsderrors.CodeValidationContent, "content is incomplete; expected next child "+contentExpectationMessage(expected))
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
		if ctx.document != nil || ctx.Path != "" || ctx.Line > 0 {
			return xsderrors.WithLocation(ctx.PathString(), ctx.Line, ctx.Column, err)
		}
		return err
	}
	return nil
}

func simpleValueError(ctx startContext, code xsderrors.Code, message string, err error, eval value.EvaluationLimits) error {
	if terminalErr := terminalValueError(ctx, err, eval); terminalErr != nil {
		return terminalErr
	}
	return validation(ctx, code, message+": "+err.Error())
}

func optionError(msg string) error {
	return xsderrors.Validation(xsderrors.CodeValidationOption, msg, nil)
}

func abstractElementMessage(rt *schema.Schema, id schema.ElementID) string {
	if name, ok := rt.DiagnosticElementName(id); ok {
		return "element " + diagnostictext.ExpandedName(name.Namespace, name.Local) + " is abstract; use a concrete substitution-group member"
	}
	return msgAbstractElement
}
func elementStartDiagnosticIssue(rt *schema.Schema, start *schemaStart, issue validationIssue) validationIssue {
	if issue.code == xsderrors.CodeValidationType {
		issue.message = "complex type " + typeDiagnosticLabel(rt, start.selected.Type) + " is abstract; use a concrete derived xsi:type"
		return issue
	}
	if name, ok := rt.DiagnosticElementName(start.element); ok {
		issue.message = "element " + diagnostictext.ExpandedName(name.Namespace, name.Local) + ": " + issue.message
	}
	return issue
}
func unavailableElementTypeMessage(rt *schema.Schema, id schema.TypeID) string {
	return "element type " + typeDiagnosticLabel(rt, id) + " is unavailable because its schema declaration was not loaded"
}

// readerLimitOption maps every reader limit to the instance option that
// configured it, and reports false for a limit the reader does not define.
func readerLimitOption(limit xmlstream.Limit, limits Limits) (option string, configured int64, ok bool) {
	switch limit {
	case xmlstream.LimitInputBytes:
		return optionMaxInstanceBytes, limits.InstanceBytes, true
	case xmlstream.LimitTokenBytes:
		return optionMaxInstanceTokenBytes, limits.InstanceTokenBytes, true
	case xmlstream.LimitAttrs:
		return optionMaxInstanceAttributes, int64(limits.InstanceAttributes), true
	case xmlstream.LimitDepth:
		return optionMaxInstanceDepth, int64(limits.InstanceDepth), true
	}
	return "", 0, false
}
