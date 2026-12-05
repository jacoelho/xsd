package value

import (
	"slices"
	"unicode/utf8"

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
	return p.validateBorrowedBytes(id, lexical, resolver, needs, scratch, &budget)
}

// validateBorrowedBytes admits raw bytes and retains the accumulated work when
// an unsupported raw shape falls through to normalized evaluation.
func (p *Program) validateBorrowedBytes(id TypeID, lexical []byte, resolver Resolver, needs Needs, scratch *Scratch, budget *evaluationBudget) (Value, error) {
	if needs == 0 && (id == AnySimpleTypeID || id == BuiltinString) {
		if err := budget.charge(lexicalLength(len(lexical))); err != nil {
			return Value{}, err
		}
		return Value{typeID: id}, nil
	}
	if needs != 0 {
		return p.validateValueWithBudget(id, string(lexical), &evaluationRequest{
			resolver: resolver, needs: needs, scratch: scratch, budget: budget,
		})
	}
	handled, err := p.evalBytes(id, lexical, scratch, budget)
	if err != nil {
		return Value{}, describeValueFailure(p, id, lexical, nil, err)
	}
	if handled {
		return Value{typeID: id}, nil
	}
	return p.validateValueWithBudget(id, string(lexical), &evaluationRequest{
		resolver: resolver, needs: needs, scratch: scratch, budget: budget,
	})
}

// evalBytes decides a value of type id from the borrowed bytes, or reports
// false to leave it to the typed evaluator. It charges the budget only for a
// visit it makes, so a value it leaves untried costs what Validate charges.
func (p *Program) evalBytes(id TypeID, lexical []byte, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	t, ok := p.typeDef(id)
	if !ok {
		return true, ErrMetadata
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
		handled, err := p.evalBytes(member, lexical, scratch, budget)
		if !handled {
			return false, nil
		}
		if err == nil {
			return true, nil
		}
		if unionTerminalError(err) {
			return true, err
		}
		first, unsupported = rememberUnionError(err, first, unsupported)
	}
	return true, unionFailure(first, unsupported)
}

// validateAtomicBytesFast validates lexical against an atomic type from the
// borrowed bytes: the scanner of the type's raw plan admits the normal form,
// then facets apply in applyFacets order. It reports false when the type has
// no raw plan or the value's normal form is not a subslice of lexical; the
// typed evaluator then decides.
//
// Raw validation is entered after internal/xmlstream has admitted the
// document's UTF-8 and XML 1.0 character set. Rechecking every byte here
// would turn the borrowed fast path into a second XML scanner, especially
// for long string attributes.
func validateAtomicBytesFast(t *typeDef, lexical []byte, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	f := &t.facets
	if f.raw == rawPlanNone || f.raw == rawPlanNMTokens {
		return false, nil
	}
	text := trimCollapsedBytes(t.whitespace, lexical)
	if f.raw.scansWhitespaceFreeText(t.whitespace) && hasXMLWhitespaceBytes(text) {
		return false, nil
	}
	if err := budget.charge(lexicalLength(len(lexical))); err != nil {
		return true, err
	}
	var err error
	switch f.raw { //nolint:exhaustive // rawPlanNone and rawPlanNMTokens returned above.
	case rawPlanString:
		if f.present&(FacetLength|FacetMinLength|FacetMaxLength) != 0 {
			err = validateTextLengthBytes(f, text)
		}
	case rawPlanName, rawPlanAnyURI:
		err = validateNameOrAnyURIText(t, text)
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

// trimCollapsedBytes returns the collapsed form of lexical when trimming its
// ends yields it. Whitespace left inside is the caller's to judge: the numeric
// scanners reject it with the reason the typed evaluator gives for the
// collapsed text, and every other value then has no normal form within
// lexical.
func trimCollapsedBytes(mode WhitespaceMode, lexical []byte) []byte {
	if mode != WhitespaceCollapse {
		return lexical
	}
	return lex.TrimXMLWhitespace(lexical)
}

// scansWhitespaceFreeText reports a plan whose scanner, for a type of
// whitespace mode, reads text with no whitespace inside, so text that has
// some is the typed evaluator's to decide. base64Binary admits whitespace
// between its characters and anyURI admits spaces, so the normal form of such
// a value need not lie within the borrowed bytes; a name with whitespace
// inside is invalid; and a string that normalization changes inside has no
// normal form within the borrowed bytes.
func (k rawEvaluationKind) scansWhitespaceFreeText(mode WhitespaceMode) bool {
	return k == rawPlanName || k == rawPlanAnyURI || k == rawPlanPrimitive ||
		k == rawPlanString && mode != WhitespacePreserve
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
	if f.enumeration != nil && !f.enumeration.containsBytes(text) {
		return errEnumerationFacet
	}
	return nil
}

func validateTextLengthBytes(f *facetProgram, lexical []byte) error {
	if f.present&(FacetLength|FacetMinLength|FacetMaxLength) == 0 {
		return nil
	}
	// The stream has admitted UTF-8, so each non-continuation byte starts
	// exactly one character. Counting directly avoids a lexical copy.
	count := 0
	for _, b := range lexical {
		if utf8.RuneStart(b) {
			count++
		}
	}
	length, err := checkedUint32(count, errStringLengthLimit)
	if err != nil {
		return err
	}
	if lengthFacetViolation(f, length) {
		return errLengthFacet
	}
	return nil
}

// validateNameOrAnyURIText admits text, free of XML whitespace, to the lexical
// space of a type whose raw plan is rawPlanName or rawPlanAnyURI and applies
// its length facets.
func validateNameOrAnyURIText(t *typeDef, text []byte) error {
	if t.facets.raw == rawPlanAnyURI {
		return validateAnyURIText(&t.facets, text)
	}
	if err := validateNameLexicalBytes(t.builtin, text); err != nil {
		return err
	}
	return validateTextLengthBytes(&t.facets, text)
}

// validateNameLexicalBytes checks text against the built-in rule of a string
// type that rawLexicalKind gives rawPlanName, as validateBuiltinDerived does.
func validateNameLexicalBytes(builtin builtinKind, text []byte) error {
	switch builtin { //nolint:exhaustive // rawLexicalKind gives rawPlanName to these rules only.
	case builtinNameLexical:
		if !lex.IsXMLNameBytes(text) {
			return errInvalidName
		}
	case builtinNCNameLexical:
		if !lex.IsNCNameBytes(text) {
			return errInvalidNCName
		}
	case builtinNMTOKENLexical:
		if !lex.IsNMTOKENBytes(text) {
			return errInvalidNMTOKEN
		}
	default:
		return ErrMetadata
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
		return validateBooleanLexical(text)
	case primitiveFloat, primitiveDouble:
		return validateFloatLexical(text)
	case primitiveDuration:
		return validateDurationLexical(text)
	case primitiveDateTime, primitiveTime, primitiveDate, primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return validateTemporalLexical(primitive, text)
	case primitiveHexBinary:
		return validateHexBinaryLexical(text)
	case primitiveBase64Binary:
		return validateBase64BinaryLexical(text)
	case primitiveString, primitiveDecimal, primitiveAnyURI, primitiveQName, primitiveNotation:
	}
	return ErrMetadata
}

func hasXMLWhitespaceBytes(raw []byte) bool {
	return slices.ContainsFunc(raw, lex.IsXMLWhitespaceByte)
}

func prepareRawValuePlans(p *Program, t *typeDef) {
	var item *typeDef
	if t.listItem != NoType {
		item, _ = p.typeDef(t.listItem)
	}
	prepareRawValuePlan(t, item)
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
// when the space depends on context (QName, NOTATION), on a built-in string
// rule without a scanner over bytes (language, ENTITY), or on values that
// carry document identity.
func rawLexicalKind(t *typeDef) rawEvaluationKind {
	if t.carriers != 0 {
		return rawPlanNone
	}
	switch t.primitive {
	case primitiveString:
		switch t.builtin { //nolint:exhaustive // every other built-in rule keeps the typed evaluator.
		case builtinNoLexical:
			return rawPlanString
		case builtinNameLexical, builtinNCNameLexical, builtinNMTOKENLexical:
			return rawPlanName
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
	case rawPlanString, rawPlanName, rawPlanAnyURI:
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
		if !lex.IsNMTOKENBytes(field) {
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
	// rawPlanName scans a string type by its built-in name rule
	// (validateNameLexicalBytes).
	rawPlanName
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
// first member for every value. That member is committed, so its answer is
// stored.
func (p *Program) readsBorrowedText(t *typeDef) bool {
	if t.variety != Union {
		return scansBorrowedText(t)
	}
	first, ok := p.typeDef(t.union[0])
	return ok && probesBorrowedText(t) && first.inputs.BorrowedText
}
