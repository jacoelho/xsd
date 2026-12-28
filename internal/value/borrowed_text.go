package value

import (
	"slices"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/uriref"
)

// ValidateBytes is Validate for borrowed text. The input is borrowed for the
// call and is never retained by the result or program.
func (p *Program) ValidateBytes(id TypeID, lexical []byte, resolver Resolver, needs Needs, limits EvaluationLimits, scratch *Scratch) (Value, error) {
	budget, err := newEvaluationBudget(limits)
	if err != nil {
		return Value{}, err
	}
	t, ok := p.typeDef(id)
	if !ok {
		return Value{}, ErrMetadata
	}
	if needs == 0 {
		handled, err := p.evalBytes(t, lexical, scratch, &budget)
		if err != nil {
			return Value{}, describeTypeValueFailure(p, id, t, lexical, nil, err)
		}
		if handled {
			return Value{typeID: id}, nil
		}
	}
	return p.validateValueWithBudget(id, t, string(lexical), &evaluationRequest{
		resolver: resolver, needs: needs, scratch: scratch, budget: &budget,
	})
}

// AdmitBytes is ValidateBytes for a caller that reads nothing of the value. It
// returns whether it decided the value, and err rejects a decided one. It
// decides, and charges, what ValidateBytes does without a projection, but only
// for a type that is read from borrowed text and resolves no QName. It charges
// nothing for any other type.
func (p *Program) AdmitBytes(id TypeID, lexical []byte, limits EvaluationLimits, scratch *Scratch) (decided bool, err error) {
	t, ok := p.typeDef(id)
	if !ok {
		return true, ErrMetadata
	}
	if !t.inputs.BorrowedText || t.inputs.NeedsQName {
		return false, nil
	}
	budget, err := newEvaluationBudget(limits)
	if err != nil {
		return true, err
	}
	handled, err := p.evalBytes(t, lexical, scratch, &budget)
	if err != nil {
		return true, describeTypeValueFailure(p, id, t, lexical, nil, err)
	}
	if !handled {
		_, err = p.validateValueWithBudget(id, t, string(lexical), &evaluationRequest{scratch: scratch, budget: &budget})
	}
	return true, err
}

// evalBytes decides a value of type t from the borrowed bytes, or reports
// false to leave it to the typed evaluator. It charges the budget only for a
// visit it makes, so a value it leaves untried costs what Validate charges.
func (p *Program) evalBytes(t *typeDef, lexical []byte, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	if t.inputs.UnconstrainedString {
		return true, budget.charge(lexicalLength(len(lexical)))
	}
	switch t.variety { //nolint:exhaustive // default rejects varietyDiscarded.
	case Atomic:
		return validateAtomicBytesFast(t, lexical, scratch, budget)
	case Union:
		return p.evalUnionBytes(t, lexical, scratch, budget)
	case List:
		return evalListBytes(t, lexical, budget)
	default:
		return true, ErrMetadata
	}
}

func evalListBytes(t *typeDef, lexical []byte, budget *evaluationBudget) (bool, error) {
	if t.facets.raw != rawPlanNMTokens {
		return false, nil
	}
	if err := budget.charge(lexicalLength(len(lexical))); err != nil {
		return true, err
	}
	return true, scanNMTokensListBytes(t, lexical, budget)
}

func (p *Program) evalUnionBytes(t *typeDef, lexical []byte, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	if !probesBorrowedText(t) || hasXMLWhitespaceBytes(lexical) {
		return false, nil
	}
	if err := budget.charge(lexicalLength(len(lexical))); err != nil {
		return true, err
	}
	var first, unsupported error
	for _, member := range t.union {
		handled, err := p.evalBytes(p.recordedTypeDef(member), lexical, scratch, budget)
		if !handled {
			return false, nil
		}
		if err == nil {
			return true, nil
		}
		if terminalEvaluationError(err) {
			return true, err
		}
		first, unsupported = rememberUnionError(err, first, unsupported)
	}
	return true, unionFailure(first, unsupported)
}

// validateAtomicBytesFast validates lexical against an atomic type from the
// borrowed bytes. It leaves a value to the typed evaluator when the type
// has no raw plan or a check needs a normalized spelling outside lexical.
//
// Raw validation is entered after pkg/xmlstream has admitted the
// document's UTF-8 and XML 1.0 character set. Rechecking every byte here
// would turn the borrowed fast path into a second XML scanner, especially
// for long string attributes.
func validateAtomicBytesFast(t *typeDef, lexical []byte, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	f := &t.facets
	if f.raw == rawPlanNone || f.raw == rawPlanNMTokens {
		return false, nil
	}
	text := trimCollapsedBytes(t.whitespace, lexical)
	if needsWhitespaceNormalization(t) && hasXMLWhitespaceBytes(text) {
		return false, nil
	}
	if err := budget.charge(lexicalLength(len(lexical))); err != nil {
		return true, err
	}
	var err error
	switch f.raw { //nolint:exhaustive // rawPlanNone and rawPlanNMTokens returned above.
	case rawPlanString:
		err = validateStringText(t, text)
	case rawPlanAnyURI:
		err = validateAnyURIText(f, text)
	case rawPlanPrimitive:
		err = validatePrimitiveLexicalBytes(t.primitive, text)
	case rawPlanDecimal:
		err = validateDecimalText(f, text)
	case rawPlanInteger:
		err = validateIntegerText(f, text)
	}
	if err != nil {
		return true, err
	}
	return true, applyTextFacetsBytes(f, text, scratch, budget)
}

func trimCollapsedBytes(mode WhitespaceMode, lexical []byte) []byte {
	if mode != WhitespaceCollapse {
		return lexical
	}
	return lex.TrimXMLWhitespace(lexical)
}

// Most scanners reject internal whitespace even after collapse. Base64
// ignores it, but a pattern reads the collapsed spelling.
func needsWhitespaceNormalization(t *typeDef) bool {
	switch t.facets.raw { //nolint:exhaustive // Other scanners can read the trimmed bytes directly.
	case rawPlanString:
		return t.builtin == builtinNoLexical && t.whitespace != WhitespacePreserve
	case rawPlanAnyURI:
		return true
	case rawPlanPrimitive:
		return t.primitive == primitiveBase64Binary && t.facets.patterns != nil
	}
	return false
}

func applyTextFacetsBytes(f *facetProgram, text []byte, scratch *Scratch, budget *evaluationBudget) error {
	if f.patterns == nil && f.enumeration == nil {
		return nil
	}
	return applyPatternAndEnumerationBytes(f, text, scratch, budget)
}

func applyPatternAndEnumerationBytes(f *facetProgram, text []byte, scratch *Scratch, budget *evaluationBudget) error {
	if f.patterns != nil {
		if err := applyPatternFacets(f.patterns, text, scratch, budget); err != nil {
			return err
		}
	}
	if f.enumeration != nil && !holdsKey(f.enumeration, text) {
		return errEnumerationFacet
	}
	return nil
}

func validateStringText(t *typeDef, lexical []byte) error {
	if err := validateStringLexical(t.builtin, lexical); err != nil {
		return err
	}
	f := &t.facets
	if f.present&(FacetLength|FacetMinLength|FacetMaxLength) == 0 {
		return nil
	}
	length, err := checkedUint32(lex.RuneCount(lexical), errStringLengthLimit)
	if err != nil {
		return err
	}
	if lengthFacetViolation(f, length) {
		return errLengthFacet
	}
	return nil
}

// validateAnyURIText checks text as parseAnyURIValue does and applies the
// length facets to its character count.
func validateAnyURIText(f *facetProgram, text []byte) error {
	characters, err := uriref.Check(text)
	if err != nil {
		return err
	}
	if f.present&(FacetLength|FacetMinLength|FacetMaxLength) == 0 {
		return nil
	}
	length, err := checkedUint32(characters, errAnyURILengthLimit)
	if err != nil {
		return err
	}
	if lengthFacetViolation(f, length) {
		return errLengthFacet
	}
	return nil
}

// validatePrimitiveLexicalBytes checks text against the lexical space of a
// primitive that rawLexicalKind gives rawPlanPrimitive.
func validatePrimitiveLexicalBytes(primitive primitiveKind, text []byte) error {
	switch primitive {
	case primitiveBoolean:
		_, err := ParseBooleanValue(text)
		return err
	case primitiveFloat, primitiveDouble:
		return validateFloatLexical(text)
	case primitiveDuration:
		return validateDurationLexical(text)
	case primitiveDateTime, primitiveTime, primitiveDate, primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return validateTemporalLexical(primitive, text)
	case primitiveHexBinary:
		_, err := hexBinaryLength(text)
		return err
	case primitiveBase64Binary:
		_, err := base64BinaryLength(text)
		return err
	case primitiveString, primitiveDecimal, primitiveAnyURI, primitiveQName, primitiveNotation:
	}
	return ErrMetadata
}

func hasXMLWhitespaceBytes(raw []byte) bool {
	return slices.ContainsFunc(raw, lex.IsXMLWhitespaceByte)
}

func prepareRawBuiltinValuePlans(definitions *[BuiltinTypeCount]typeDef) {
	for id := range definitions {
		t := &definitions[id]
		var item *typeDef
		if t.listItem != NoType && t.listItem < BuiltinTypeCount {
			item = &definitions[t.listItem]
		}
		prepareRawValuePlan(t, item)
	}
}

// prepareRawValuePlan records how t's values validate from borrowed text. An
// atomic type qualifies when its lexical space has a scanner over text and
// every facet it carries has a check on that text; any other atomic type
// keeps rawPlanNone and the typed evaluator.
func prepareRawValuePlan(t, item *typeDef) {
	t.facets.raw = rawPlanNone
	switch t.variety { //nolint:exhaustive // unions select a member; they have no plan of their own.
	case List:
		if rawNMTokensPlan(t, item) {
			t.facets.raw = rawPlanNMTokens
		}
	case Atomic:
		if kind := rawLexicalKind(t); t.facets.present&^rawTextFacets(t, kind) == 0 {
			t.facets.raw = kind
		}
	}
}

// rawLexicalKind returns the scanner for t's lexical space, or rawPlanNone
// when the space depends on context (QName, NOTATION, ENTITY) or values
// carry document identity.
func rawLexicalKind(t *typeDef) rawEvaluationKind {
	if t.carriers != 0 {
		return rawPlanNone
	}
	switch t.primitive {
	case primitiveString:
		switch t.builtin { //nolint:exhaustive // every other built-in rule keeps the typed evaluator.
		case builtinNoLexical, builtinNameLexical, builtinNCNameLexical, builtinNMTOKENLexical, builtinLanguageLexical:
			return rawPlanString
		}
	case primitiveAnyURI:
		return rawPlanAnyURI
	case primitiveDecimal:
		switch t.builtin { //nolint:exhaustive // every other built-in rule belongs to a string type.
		case builtinNoLexical:
			return rawPlanDecimal
		case builtinIntegerLexical:
			return rawPlanInteger
		}
	case primitiveBoolean, primitiveFloat, primitiveDouble, primitiveDuration,
		primitiveDate, primitiveDateTime, primitiveTime,
		primitiveGYearMonth, primitiveGYear, primitiveGMonthDay,
		primitiveGDay, primitiveGMonth, primitiveHexBinary, primitiveBase64Binary:
		return rawPlanPrimitive
	case primitiveQName, primitiveNotation:
	}
	return rawPlanNone
}

// rawTextFacets returns the facets a type of this kind checks on borrowed
// text. Pattern facets read the normal form of any lexical space; the others
// have a text-level check only where the value space is the text (string and
// anyURI lengths and enumerations) or decimal digits. An enumeration reads the
// normal form, which validateAtomicBytesFast has when it reaches the facets.
func rawTextFacets(t *typeDef, kind rawEvaluationKind) FacetMask {
	supported := FacetPattern
	switch kind {
	case rawPlanString, rawPlanAnyURI:
		supported |= FacetLength | FacetMinLength | FacetMaxLength
		if textEnumerationBytesSupported(t.facets.enumeration, t.primitive) {
			supported |= FacetEnumeration
		}
	case rawPlanDecimal, rawPlanInteger:
		supported |= FacetTotalDigits | FacetFractionDigits | rawBoundFacets(&t.facets, kind)
	case rawPlanPrimitive:
	case rawPlanNone, rawPlanNMTokens:
		return 0
	}
	return supported
}

func rawNMTokensPlan(t, item *typeDef) bool {
	if t.variety != List || t.carriers != 0 || t.whitespace != WhitespaceCollapse ||
		t.facets.present&^FacetMinLength != 0 {
		return false
	}
	if item.variety != Atomic || item.primitive != primitiveString || item.builtin != builtinNMTOKENLexical ||
		item.carriers != 0 || item.whitespace != WhitespaceCollapse || item.facets.present != 0 {
		return false
	}
	return true
}

// textEnumerationBytesSupported reports whether group, when a type has one,
// is text-keyed by kind, string or anyURI, so the normal form of a value is
// its key.
func textEnumerationBytesSupported(group *enumerationGroup, kind primitiveKind) bool {
	return group == nil || group.text && group.textKind == kind
}

func scanNMTokensListBytes(t *typeDef, lexical []byte, budget *evaluationBudget) error {
	var count uint32
	start := 0
	for start < len(lexical) {
		field, next, ok := lex.NextXMLField(lexical, start)
		if !ok {
			break
		}
		if count == ^uint32(0) {
			return ErrLimit
		}
		count++
		if err := budget.charge(lexicalLength(len(field))); err != nil {
			return err
		}
		if !lex.IsNMTOKEN(field) {
			return errInvalidNMTOKEN
		}
		start = next
	}
	if !nmtokensLengthAllowed(t, count) {
		return errLengthFacet
	}
	return nil
}

func nmtokensLengthAllowed(t *typeDef, count uint32) bool {
	return !t.facets.minLength.Present || count >= t.facets.minLength.Value
}

// rawEvaluationKind names the scanner that admits a type's values from
// borrowed text. rawPlanNone leaves the type to the typed evaluator.
type rawEvaluationKind uint8

const (
	rawPlanNone rawEvaluationKind = iota
	rawPlanString
	rawPlanAnyURI
	rawPlanPrimitive
	rawPlanDecimal
	rawPlanInteger
	rawPlanNMTokens
)

// scansBorrowedText reports whether evalBytes decides a value of t, an atomic
// or list type, without the typed evaluator.
func scansBorrowedText(t *typeDef) bool {
	return t.facets.raw != rawPlanNone
}

// probesBorrowedText reports whether evalUnionBytes tries the members of
// union t on borrowed text. A union that projects identity or carries a
// facet goes to the typed evaluator, which keeps the selected member's value.
func probesBorrowedText(t *typeDef) bool {
	return t.carriers == 0 && t.facets.present == 0
}

// readsBorrowedText reports whether evalBytes decides a value of t, the type
// being completed, without the typed evaluator. evalUnionBytes leaves a value
// to the typed evaluator as soon as a member it tries does, and it tries the
// first member, firstMember of a union t, for every value. That member is
// committed, so its answer is stored.
func readsBorrowedText(t, firstMember *typeDef) bool {
	if t.variety != Union {
		return scansBorrowedText(t)
	}
	return probesBorrowedText(t) && firstMember.inputs.BorrowedText
}
