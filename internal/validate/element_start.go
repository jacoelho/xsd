package validate

import (
	"encoding/xml"
	"errors"
	"slices"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

// start assesses one element start. An error ends the document: the session
// is reset before it validates again, so no owner restores what the start
// changed. A semantic stop (MaxErrors reached) keeps the element on the XML
// stack for the syntax-only remainder; validateTokens then discards semantic
// state. A failure that still lacks a location is located on the admitted
// start before the element joins the XML stack, and by validateTokens on the
// current element afterwards.
func (s *session) start(line, col int, attrs []xmlstream.Attr) error {
	if s.doc.syntaxOnly {
		return s.doc.syntaxStart(&s.reader, s.limits)
	}
	se, err := s.doc.prepareStart(&s.reader, s.limits)
	if err != nil {
		return err
	}
	xsiFlags := xsiStartAttributeFlagsFor(attrs)
	// Resolved here: a helper around ResolveSymbols is too large to inline
	// and costs every element start a call.
	namespace, local := s.reader.StartSymbols()
	rn := s.rt.ResolveSymbols(namespace, local, se.name.Space, se.name.Local)
	var start schemaStart
	if err = s.startType(rn, attrs, xsiFlags, line, col, &start); err != nil {
		return s.failPendingStart(se, elementWildcardSkipped, err)
	}
	nilled, err := s.assessElementStart(&start, attrs, xsiFlags)
	if err != nil {
		return s.failPendingStart(se, start.mode, err)
	}
	var schemaFrame *frame
	if expandedInstancePath(start.mode, rn) == xmlPathExpanded {
		schemaFrame = s.doc.commitExpandedStart(se, s.reader.StartNamespaceDeclaration())
	} else {
		schemaFrame = s.doc.commitStart(se)
	}
	s.fillSchemaFrame(schemaFrame, &start, nilled)
	if err = s.startFrameIdentity(rn, schemaFrame, line, col); err != nil {
		return err
	}
	return s.validateStartAttributes(&start, attrs, line, col)
}

// failPendingStart handles a failure before the element joins the XML stack.
// mode is the assessment mode selected for the start; before selection
// callers pass elementWildcardSkipped. A semantic stop commits the element,
// which the syntax-only remainder must find on the XML stack.
func (s *session) failPendingStart(se preparedXMLStart, mode elementMode, err error) error {
	if errors.Is(err, errSemanticStop) {
		s.doc.commitStart(se)
		return err
	}
	return s.locatePendingStart(err, mode)
}

func (s *session) assessElementStart(
	start *schemaStart,
	attrs []xmlstream.Attr,
	flags xsiStartAttributeFlags,
) (bool, error) {
	if start.mode != elementAssessed {
		return false, nil
	}
	if err := s.initialElementAssessment(start); err != nil {
		return false, err
	}
	// Initial assessment may replace the start, so read it after.
	selected := &start.selected
	if !flags.xsiNil && !flags.xsiType {
		if !abstractComplexType(selected.Type, selected.Info) {
			return false, nil
		}
		issue := elementStartDiagnosticIssue(s.rt, start, abstractTypeIssue)
		err := validation(startContext{}, issue.code, issue.message)
		return false, s.recoverElementStartAssessment(start, err)
	}
	state := elementEffectiveState{declaration: start.declaration, typeID: selected.Type, typeInfo: selected.Info}
	return s.assessXSIElementStart(start, attrs, flags, state)
}

// assessXSIElementStart assesses xsi:nil, then xsi:type. Each keeps its
// successful result when the other fails, and each owns its own diagnostic;
// identity capture of the same attributes never repeats them.
func (s *session) assessXSIElementStart(
	start *schemaStart,
	attrs []xmlstream.Attr,
	flags xsiStartAttributeFlags,
	state elementEffectiveState,
) (bool, error) {
	nilValue, typeValue, err := s.xsiStartValues(attrs)
	if err != nil {
		return false, err
	}
	if flags.xsiNil {
		var nilValid bool
		state.nil.value, nilValid = parseXSINil(nilValue)
		state.nil.specified = true
		if !nilValid {
			err := xsderrors.New(xsderrors.CodeValidationNil, invalidNilMessage(nilValue), nil)
			if err = s.recoverElementStartAssessment(start, err); err != nil {
				return false, err
			}
		}
	}
	if flags.xsiType {
		info, complete, err := s.assessXSIType(start, xsiTypeAssessment{
			declaration: state.declaration,
			lexical:     typeValue,
			typeInfo:    state.typeInfo,
		})
		if complete {
			return state.nilled(), err
		}
		state.typeID = start.selected.Type
		state.typeInfo = info
	}
	return s.completeElementStartAssessment(start, state)
}

// xsiStartValues materializes the xsi:nil and xsi:type lexical values.
func (s *session) xsiStartValues(attrs []xmlstream.Attr) (nilValue, typeValue string, err error) {
	for i := range attrs {
		a := &attrs[i]
		xsi := xsiAttributeOf(a.Name)
		if xsi != xsiNilAttribute && xsi != xsiTypeAttribute {
			continue
		}
		lexical, err := s.attributeValue(a)
		if err != nil {
			return "", "", err
		}
		if xsi == xsiNilAttribute {
			nilValue = lexical
		} else {
			typeValue = lexical
		}
	}
	return nilValue, typeValue, nil
}

func (s *session) completeElementStartAssessment(start *schemaStart, state elementEffectiveState) (bool, error) {
	startIssue := state.issue()
	if startIssue == noElementStartIssue {
		return state.nilled(), nil
	}
	issue := elementStartDiagnosticIssue(s.rt, start, startIssue)
	err := validation(startContext{}, issue.code, issue.message)
	return state.nilled(), s.recoverElementStartAssessment(start, err)
}

type startDeclaration struct {
	block    schema.DerivationMask
	present  bool
	abstract bool
	nillable bool
	fixed    bool
}

type assessedNilValue struct {
	value     bool
	specified bool
}

type elementEffectiveState struct {
	declaration startDeclaration
	nil         assessedNilValue
	typeID      schema.TypeID
	typeInfo    schema.TypeInfo
}

// elementStartIssue is what makes an element start's effective type or
// xsi:nil invalid; elementStartDiagnosticIssue renders it.
type elementStartIssue uint8

const (
	noElementStartIssue elementStartIssue = iota
	abstractTypeIssue
	notNillableIssue
	nilledFixedIssue
)

func (state elementEffectiveState) issue() elementStartIssue {
	if abstractComplexType(state.typeID, state.typeInfo) {
		return abstractTypeIssue
	}
	if state.nil.specified && state.declaration.present && !state.declaration.nillable {
		return notNillableIssue
	}
	if state.nilled() && state.declaration.fixed {
		return nilledFixedIssue
	}
	return noElementStartIssue
}

// nilled reports whether the element is nilled. Only a governing element
// declaration can nil an element (cvc-elt 3.2); without one, xsi:nil is
// checked as an xs:boolean and the element is assessed by its type alone.
// See I-018 in docs/spec/INTERPRETATIONS.md.
func (state elementEffectiveState) nilled() bool {
	return state.nil.value && state.declaration.present
}

func abstractComplexType(typeID schema.TypeID, info schema.TypeInfo) bool {
	return typeID.IsComplex() && info.Abstract
}

// expandedInstancePath selects an expanded {namespace}local path segment for an
// assessed element whose namespaced name the schema does not know, so its own
// and its descendants' diagnostics stay unambiguous without prefixes. Known
// names and skipped wildcard content keep lexical segments.
func expandedInstancePath(mode elementMode, rn schema.RuntimeName) xmlPathMode {
	_, known := rn.QName()
	if mode == elementAssessed && !known && rn.Namespace() != "" {
		return xmlPathExpanded
	}
	return xmlPathLexical
}

func (s *session) startFrameIdentity(rn schema.RuntimeName, f *frame, line, col int) error {
	if !s.doc.identity.hasConstraints() {
		return nil
	}
	return s.startConstrainedFrameIdentity(rn, f, line, col)
}

func (s *session) startConstrainedFrameIdentity(rn schema.RuntimeName, f *frame, line, col int) error {
	return s.doc.identity.startElement(identityElementStart{
		name:    rn,
		element: f.element,
		mode:    f.mode,
		context: s.startContext(line, col),
	})
}

func (s *session) validateStartAttributes(start *schemaStart, attrs []xmlstream.Attr, line, col int) error {
	switch start.mode {
	case elementAssessed:
		if len(attrs) == 0 && start.selected.EmptyAttributesComplete {
			return nil
		}
		s.doc.identity.beginAttributes()
		return s.validateAttributes(start.selected.Type, attrs, line, col)
	case elementWildcardSkipped:
		return nil
	default:
		return xsderrors.InternalInvariant("element assessment mode is invalid", nil)
	}
}

func (s *session) initialElementAssessment(start *schemaStart) error {
	if !start.selected.Info.Unavailable {
		if start.declaration.present && start.declaration.abstract {
			// An abstract declaration still governs: its type assesses the content.
			err := xsderrors.New(xsderrors.CodeValidationElement, abstractElementMessage(s.rt, start.element), nil)
			return s.recoverElementStartAssessment(start, err)
		}
		return nil
	}
	// An unavailable type acts as if the declaration were absent (Structures
	// §5.3, cvc-elt clause 1), so its abstract flag, nillability, value
	// constraint, and identity constraints no longer apply and the element is
	// assessed laxly as anyType. A present xsi:type is then resolved against
	// anyType and assesses the element when it resolves. The type origin is
	// kept so a root xsi:type is not resolved again.
	message := unavailableElementTypeMessage(s.rt, start.selected.Type)
	*start = schemaStart{element: schema.NoElement, selected: s.rt.AnyTypeStart(), mode: elementAssessed, typeOrigin: start.typeOrigin}
	err := xsderrors.New(xsderrors.CodeValidationElement, message, nil)
	return s.recoverElementStartAssessment(start, err)
}

type xsiTypeAssessment struct {
	lexical     string
	declaration startDeclaration
	typeInfo    schema.TypeInfo
}

func (s *session) assessXSIType(start *schemaStart, assessment xsiTypeAssessment) (schema.TypeInfo, bool, error) {
	var override schema.TypeStart
	if start.typeOrigin == selectedTypeRootXSI {
		start.typeOrigin = selectedTypeDefault
		override = start.selected
	} else {
		typ, err := resolveXSIType(s.rt, assessment.lexical, s.qnameResolver())
		if err != nil {
			return s.recoverXSITypeError(start, assessment.typeInfo, err)
		}
		if !s.rt.TypeStart(typ, start.element, &override) {
			return assessment.typeInfo, true, xsderrors.InternalInvariant("start type metadata is invalid", nil)
		}
	}
	if override.Info.Unavailable {
		// Like any rejected override, the governing type remains selected.
		err := xsderrors.New(xsderrors.CodeValidationElement, unavailableElementTypeMessage(s.rt, override.Type), nil)
		return s.recoverXSITypeError(start, assessment.typeInfo, err)
	}
	if err := validateXSITypeOverride(s.rt, xsiTypeOverrideInput{
		declaration:   assessment.declaration,
		declared:      start.selected.Type,
		declaredBlock: assessment.typeInfo.Block,
		override:      override.Type,
	}); err != nil {
		return s.recoverXSITypeError(start, assessment.typeInfo, err)
	}
	start.selected = override
	return override.Info, false, nil
}

func (s *session) recoverXSITypeError(start *schemaStart, info schema.TypeInfo, err error) (schema.TypeInfo, bool, error) {
	err = s.recoverElementStartAssessment(start, err)
	return info, err != nil, err
}

// recoverElementStartAssessment is the location boundary for start assessment,
// which returns unlocated failures: it attaches the admitted start's path and
// token position, marks the start invalid, and records the diagnostic.
func (s *session) recoverElementStartAssessment(start *schemaStart, err error) error {
	err = s.locatePendingStart(err, start.mode)
	if assessmentFailure(err) {
		start.invalid = true
	}
	return s.recover(err)
}

// selectedTypeOrigin is a transient origin on the canonical selected start
// state, so root selection does not resolve xsi:type twice. Rejected: a
// separate root-start flag result, because its sole consumer immediately
// translated it into the selected state; and resolving all XSI types eagerly,
// because undeclared-root selection and declared-start nil/type assessment
// have different diagnostic precedence.
type selectedTypeOrigin uint8

const (
	selectedTypeDefault selectedTypeOrigin = iota
	selectedTypeRootXSI
)

// schemaStart is the assessment selected for one element start. selected is
// the type that assesses the element together with its start data, so a type
// selection replaces both at once.
type schemaStart struct {
	selected    schema.TypeStart
	element     schema.ElementID
	declaration startDeclaration
	mode        elementMode
	typeOrigin  selectedTypeOrigin
	invalid     bool
}

func undeclaredSchemaStart(anyType schema.TypeStart) schemaStart {
	return schemaStart{element: schema.NoElement, selected: anyType, mode: elementAssessed}
}

// declareStart makes start the assessed start of an element governed by
// declaration element at its declared type. It reports false, leaving start
// unspecified, when the schema publishes no start for element.
func (s *session) declareStart(start *schemaStart, element schema.ElementID) bool {
	declaration, ok := s.rt.ElementStart(element, &start.selected)
	start.element = element
	start.declaration = startDeclaration{
		present:  true,
		block:    declaration.Block,
		abstract: declaration.Abstract,
		nillable: declaration.Nillable,
		fixed:    declaration.Fixed,
	}
	start.mode = elementAssessed
	start.typeOrigin = selectedTypeDefault
	start.invalid = false
	return ok
}

// Root selection must resolve xsi:type before common nil/type assessment.
// Its origin is consumed during that start and never retained in a frame.
func rootXSITypeStart(selected schema.TypeStart) schemaStart {
	return schemaStart{element: schema.NoElement, selected: selected, mode: elementAssessed, typeOrigin: selectedTypeRootXSI}
}

func wildcardSkippedSchemaStart() schemaStart {
	return schemaStart{element: schema.NoElement, mode: elementWildcardSkipped}
}

// startType selects the assessment of the start into the caller-owned start
// and, for a child, advances the parent: its content model takes the child and
// a recovered content failure invalidates its assessment.
func (s *session) startType(rn schema.RuntimeName, attrs []xmlstream.Attr, flags xsiStartAttributeFlags, line, col int, start *schemaStart) error {
	parent, ok := s.doc.current()
	if !ok {
		return s.rootStartType(rn, attrs, line, col, start)
	}
	if err := s.acceptChild(parent, rn, flags, line, col, start); err != nil {
		invalidatesParent := assessmentFailure(err)
		if recoverErr := s.recover(err); recoverErr != nil {
			return recoverErr
		}
		if invalidatesParent {
			parent.assessmentInvalid = true
		}
	}
	parent.hasChild = true
	return nil
}

// xsiTypeIndex returns the index of the xsi:type attribute, or -1.
func xsiTypeIndex(attrs []xmlstream.Attr) int {
	for i := range attrs {
		if xsiAttributeOf(attrs[i].Name) == xsiTypeAttribute {
			return i
		}
	}
	return -1
}

func (s *session) rootStartType(rn schema.RuntimeName, attrs []xmlstream.Attr, line, col int, start *schemaStart) error {
	if id, ok := s.rt.GlobalElement(rn); ok {
		if !s.declareStart(start, id) {
			return xsderrors.InternalInvariant("global element declaration metadata is invalid", nil)
		}
		return nil
	}
	if i := xsiTypeIndex(attrs); i >= 0 {
		return s.selectRootXSIType(&attrs[i], start)
	}
	err := validation(s.startContext(line, col), xsderrors.CodeValidationRoot, undeclaredRootMessage(xml.Name{Space: rn.Namespace(), Local: rn.Local()}))
	if recoverErr := s.recover(err); recoverErr != nil {
		return recoverErr
	}
	*start = undeclaredSchemaStart(s.rt.AnyTypeStart())
	start.invalid = true
	return nil
}

func (s *session) selectRootXSIType(attr *xmlstream.Attr, start *schemaStart) error {
	lexical, err := s.attributeValue(attr)
	if err != nil {
		return err
	}
	typ, err := resolveXSIType(s.rt, lexical, s.qnameResolver())
	if err != nil {
		// The failed hint is consumed here; anyType assesses the root laxly.
		*start = rootXSITypeStart(s.rt.AnyTypeStart())
		return s.recoverElementStartAssessment(start, err)
	}
	var selected schema.TypeStart
	if !s.rt.TypeStart(typ, schema.NoElement, &selected) {
		return xsderrors.InternalInvariant("start type metadata is invalid", nil)
	}
	*start = rootXSITypeStart(selected)
	return nil
}

// fillSchemaFrame fills f, the zero frame of the element start just
// committed, in place.
func (s *session) fillSchemaFrame(f *frame, start *schemaStart, nilled bool) {
	bitBase := len(s.doc.allBits)
	f.bitBase = bitBase
	f.textStart = len(s.doc.text)
	f.mode = start.mode
	if start.mode != elementAssessed {
		f.element = schema.NoElement
		f.simpleContent = schema.NoSimpleType
		return
	}
	read := &start.selected.Frame
	if bitLen := read.Content.AllBitLen(); bitLen > 0 {
		s.doc.allBits = slices.Grow(s.doc.allBits, bitLen)
		s.doc.allBits = s.doc.allBits[:bitBase+bitLen]
		clear(s.doc.allBits[bitBase:])
		f.bitLen = bitLen
	}
	f.element = start.element
	f.typ = start.selected.Type
	f.content = read.Content.ContentState()
	f.textContent = read.TextContent
	f.simpleContent = read.SimpleContent
	f.nilled = nilled
	f.nillable = start.declaration.nillable
	f.assessmentInvalid = start.invalid
}
