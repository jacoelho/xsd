package value

// The builtin table is fixed XSD metadata. It is independent of any compiler
// or runtime allocation, so every program observes the same IDs and derived
// chains without copying builtin records into its user table.
const (
	// AnySimpleTypeID is the fixed ID of the generic XSD simple-type base.
	AnySimpleTypeID TypeID = iota
	BuiltinString
	BuiltinNormalizedString
	BuiltinToken
	BuiltinLanguage
	BuiltinName
	BuiltinNCName
	BuiltinBoolean
	BuiltinDecimal
	BuiltinInteger
	BuiltinNonPositiveInteger
	BuiltinNegativeInteger
	BuiltinNonNegativeInteger
	BuiltinPositiveInteger
	BuiltinLong
	BuiltinInt
	BuiltinShort
	BuiltinByte
	BuiltinUnsignedLong
	BuiltinUnsignedInt
	BuiltinUnsignedShort
	BuiltinUnsignedByte
	BuiltinFloat
	BuiltinDouble
	BuiltinDuration
	BuiltinDate
	BuiltinDateTime
	BuiltinTime
	BuiltinGYearMonth
	BuiltinGYear
	BuiltinGMonthDay
	BuiltinGDay
	BuiltinGMonth
	BuiltinAnyURI
	BuiltinHexBinary
	BuiltinBase64Binary
	BuiltinQName
	BuiltinNotation
	BuiltinID
	BuiltinIDREF
	BuiltinIDREFS
	BuiltinNMTOKEN
	BuiltinNMTOKENS
	BuiltinENTITY
	BuiltinENTITIES
)

// BuiltinTypeCount is the fixed number of XSD simple types.
const BuiltinTypeCount = BuiltinENTITIES + 1

// BuiltinTypeName returns the fixed local name for id.
func BuiltinTypeName(id TypeID) (string, bool) {
	if id >= BuiltinTypeCount {
		return "", false
	}
	return builtinMetadata[id].name, true
}

type builtinMeta struct {
	name       string
	min        string
	max        string
	base       TypeID
	listItem   TypeID
	minLength  uint32
	variety    Variety
	primitive  primitiveKind
	whitespace WhitespaceMode
	builtin    builtinKind
	carriers   identityCarriers
	fraction   bool
}

// Canonical primitive records precede their derived records. primitiveType
// skips anySimpleType because its string value space is not xs:string.
var builtinMetadata = [...]builtinMeta{
	{name: "anySimpleType", base: NoType, primitive: primitiveString, whitespace: WhitespacePreserve},
	{name: "string", base: AnySimpleTypeID, primitive: primitiveString, whitespace: WhitespacePreserve},
	{name: "normalizedString", base: BuiltinString, primitive: primitiveString, whitespace: WhitespaceReplace},
	{name: "token", base: BuiltinNormalizedString, primitive: primitiveString, whitespace: WhitespaceCollapse},
	{name: "language", base: BuiltinToken, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinLanguageLexical},
	{name: "Name", base: BuiltinToken, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinNameLexical},
	{name: "NCName", base: BuiltinName, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinNCNameLexical},
	{name: "boolean", base: AnySimpleTypeID, primitive: primitiveBoolean, whitespace: WhitespaceCollapse},
	{name: "decimal", base: AnySimpleTypeID, primitive: primitiveDecimal, whitespace: WhitespaceCollapse},
	{name: "integer", base: BuiltinDecimal, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, builtin: builtinIntegerLexical, fraction: true},
	{name: "nonPositiveInteger", base: BuiltinInteger, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, builtin: builtinIntegerLexical, max: "0", fraction: true},
	{name: "negativeInteger", base: BuiltinNonPositiveInteger, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, builtin: builtinIntegerLexical, max: "-1", fraction: true},
	{name: "nonNegativeInteger", base: BuiltinInteger, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, builtin: builtinIntegerLexical, min: "0", fraction: true},
	{name: "positiveInteger", base: BuiltinNonNegativeInteger, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, min: "1", fraction: true, builtin: builtinIntegerLexical},
	{name: "long", base: BuiltinInteger, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, min: "-9223372036854775808", max: "9223372036854775807", fraction: true, builtin: builtinIntegerLexical},
	{name: "int", base: BuiltinLong, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, min: "-2147483648", max: "2147483647", fraction: true, builtin: builtinIntegerLexical},
	{name: "short", base: BuiltinInt, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, min: "-32768", max: "32767", fraction: true, builtin: builtinIntegerLexical},
	{name: "byte", base: BuiltinShort, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, min: "-128", max: "127", fraction: true, builtin: builtinIntegerLexical},
	{name: "unsignedLong", base: BuiltinNonNegativeInteger, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, min: "0", max: "18446744073709551615", fraction: true, builtin: builtinIntegerLexical},
	{name: "unsignedInt", base: BuiltinUnsignedLong, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, min: "0", max: "4294967295", fraction: true, builtin: builtinIntegerLexical},
	{name: "unsignedShort", base: BuiltinUnsignedInt, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, min: "0", max: "65535", fraction: true, builtin: builtinIntegerLexical},
	{name: "unsignedByte", base: BuiltinUnsignedShort, primitive: primitiveDecimal, whitespace: WhitespaceCollapse, min: "0", max: "255", fraction: true, builtin: builtinIntegerLexical},
	{name: "float", base: AnySimpleTypeID, primitive: primitiveFloat, whitespace: WhitespaceCollapse},
	{name: "double", base: AnySimpleTypeID, primitive: primitiveDouble, whitespace: WhitespaceCollapse},
	{name: "duration", base: AnySimpleTypeID, primitive: primitiveDuration, whitespace: WhitespaceCollapse},
	{name: dateTypeName, base: AnySimpleTypeID, primitive: primitiveDate, whitespace: WhitespaceCollapse},
	{name: "dateTime", base: AnySimpleTypeID, primitive: primitiveDateTime, whitespace: WhitespaceCollapse},
	{name: "time", base: AnySimpleTypeID, primitive: primitiveTime, whitespace: WhitespaceCollapse},
	{name: "gYearMonth", base: AnySimpleTypeID, primitive: primitiveGYearMonth, whitespace: WhitespaceCollapse},
	{name: "gYear", base: AnySimpleTypeID, primitive: primitiveGYear, whitespace: WhitespaceCollapse},
	{name: "gMonthDay", base: AnySimpleTypeID, primitive: primitiveGMonthDay, whitespace: WhitespaceCollapse},
	{name: "gDay", base: AnySimpleTypeID, primitive: primitiveGDay, whitespace: WhitespaceCollapse},
	{name: "gMonth", base: AnySimpleTypeID, primitive: primitiveGMonth, whitespace: WhitespaceCollapse},
	{name: "anyURI", base: AnySimpleTypeID, primitive: primitiveAnyURI, whitespace: WhitespaceCollapse},
	{name: "hexBinary", base: AnySimpleTypeID, primitive: primitiveHexBinary, whitespace: WhitespaceCollapse},
	{name: "base64Binary", base: AnySimpleTypeID, primitive: primitiveBase64Binary, whitespace: WhitespaceCollapse},
	{name: "QName", base: AnySimpleTypeID, primitive: primitiveQName, whitespace: WhitespaceCollapse},
	{name: "NOTATION", base: AnySimpleTypeID, primitive: primitiveNotation, whitespace: WhitespaceCollapse},
	{name: "ID", base: BuiltinNCName, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinNCNameLexical, carriers: carriesID},
	{name: "IDREF", base: BuiltinNCName, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinNCNameLexical, carriers: carriesIDREF},
	{name: "IDREFS", base: AnySimpleTypeID, listItem: BuiltinIDREF, variety: List, primitive: primitiveString, whitespace: WhitespaceCollapse, carriers: carriesIDREF, minLength: 1},
	{name: "NMTOKEN", base: BuiltinToken, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinNMTOKENLexical},
	{name: "NMTOKENS", base: AnySimpleTypeID, listItem: BuiltinNMTOKEN, variety: List, primitive: primitiveString, whitespace: WhitespaceCollapse, minLength: 1},
	{name: "ENTITY", base: BuiltinNCName, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinEntity},
	{name: "ENTITIES", base: AnySimpleTypeID, listItem: BuiltinENTITY, variety: List, primitive: primitiveString, whitespace: WhitespaceCollapse, minLength: 1},
}

var builtinDefinitions = buildBuiltinDefinitions()

func buildBuiltinDefinitions() [BuiltinTypeCount]typeDef {
	var definitions [BuiltinTypeCount]typeDef
	for id, m := range builtinMetadata {
		definitions[id] = typeDef{
			variety:    m.variety,
			primitive:  m.primitive,
			whitespace: m.whitespace,
			builtin:    m.builtin,
			carriers:   m.carriers,
			needsQName: m.primitive == primitiveQName || m.primitive == primitiveNotation,
			base:       m.base,
			listItem:   NoType,
			facets:     builtinFacetProgram(m),
		}
		if m.variety == List {
			definitions[id].listItem = m.listItem
		}
	}
	prepareRawBuiltinValuePlans(&definitions)
	for id := range definitions {
		definitions[id].inputs = inputRequirements(&definitions[id], scansBorrowedText(&definitions[id]))
	}
	return definitions
}

func builtinTypeDef(id TypeID) (*typeDef, bool) {
	if id >= BuiltinTypeCount {
		return nil, false
	}
	return &builtinDefinitions[id], true
}

func builtinFacetProgram(m builtinMeta) facetProgram {
	f := facetProgram{}
	if m.fraction {
		f.present |= FacetFractionDigits
		f.fractionDigits = CardinalityFacet{Present: true}
	}
	if m.minLength != 0 {
		f.present |= FacetMinLength
		f.minLength = CardinalityFacet{Value: m.minLength, Present: true}
	}
	if m.min != "" {
		f.present |= FacetMinInclusive
		f.lower.effective = builtinBound(m.min)
	}
	if m.max != "" {
		f.present |= FacetMaxInclusive
		f.upper.effective = builtinBound(m.max)
	}
	return f
}

// builtinBound returns the bound that text, a row of builtinMetadata, states.
func builtinBound(text string) *boundValue {
	d, err := parseDecimalCanonical(text)
	if err != nil {
		panic("builtin bound " + text + ": " + err.Error())
	}
	return &boundValue{value: atomicValue{kind: primitiveDecimal, decimal: d}}
}

// primitiveType returns the canonical builtin ID for a primitive family.
func primitiveType(kind primitiveKind) TypeID {
	for id := BuiltinString; id < BuiltinTypeCount; id++ {
		if builtinMetadata[id].primitive == kind {
			return id
		}
	}
	return NoType
}

// builtinKind identifies lexical rules attached to XSD-derived built-ins.
type builtinKind uint8

const (
	// builtinNoLexical indicates that no derived builtin lexical rule applies.
	builtinNoLexical builtinKind = iota
	// builtinIntegerLexical applies integer-family lexical rules.
	builtinIntegerLexical
	// builtinNameLexical applies xs:Name lexical rules.
	builtinNameLexical
	// builtinNCNameLexical applies xs:NCName lexical rules.
	builtinNCNameLexical
	// builtinNMTOKENLexical applies xs:NMTOKEN lexical rules.
	builtinNMTOKENLexical
	// builtinLanguageLexical applies xs:language lexical rules.
	builtinLanguageLexical
	// builtinEntity applies xs:ENTITY lexical rules.
	builtinEntity
)
