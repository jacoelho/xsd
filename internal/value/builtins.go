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

type builtinMeta struct {
	name       string
	min        string
	max        string
	base       TypeID
	listItem   TypeID
	minLength  uint32
	variety    Variety
	primitive  PrimitiveKind
	whitespace WhitespaceMode
	builtin    builtinKind
	carriers   identityCarriers
	fraction   bool
}

// Canonical primitive records precede their derived records. primitiveType
// skips anySimpleType because its string value space is not xs:string.
var builtinMetadata = [...]builtinMeta{
	{name: "anySimpleType", base: NoType, primitive: PrimitiveString, whitespace: WhitespacePreserve},
	{name: "string", base: AnySimpleTypeID, primitive: PrimitiveString, whitespace: WhitespacePreserve},
	{name: "normalizedString", base: BuiltinString, primitive: PrimitiveString, whitespace: WhitespaceReplace},
	{name: "token", base: BuiltinNormalizedString, primitive: PrimitiveString, whitespace: WhitespaceCollapse},
	{name: "language", base: BuiltinToken, primitive: PrimitiveString, whitespace: WhitespaceCollapse, builtin: builtinLanguageLexical},
	{name: "Name", base: BuiltinToken, primitive: PrimitiveString, whitespace: WhitespaceCollapse, builtin: builtinNameLexical},
	{name: "NCName", base: BuiltinName, primitive: PrimitiveString, whitespace: WhitespaceCollapse, builtin: builtinNCNameLexical},
	{name: "boolean", base: AnySimpleTypeID, primitive: PrimitiveBoolean, whitespace: WhitespaceCollapse},
	{name: "decimal", base: AnySimpleTypeID, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse},
	{name: "integer", base: BuiltinDecimal, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, builtin: builtinIntegerLexical, fraction: true},
	{name: "nonPositiveInteger", base: BuiltinInteger, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, builtin: builtinIntegerLexical, max: "0", fraction: true},
	{name: "negativeInteger", base: BuiltinNonPositiveInteger, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, builtin: builtinIntegerLexical, max: "-1", fraction: true},
	{name: "nonNegativeInteger", base: BuiltinInteger, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, builtin: builtinIntegerLexical, min: "0", fraction: true},
	{name: "positiveInteger", base: BuiltinNonNegativeInteger, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, min: "1", fraction: true, builtin: builtinIntegerLexical},
	{name: "long", base: BuiltinInteger, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, min: "-9223372036854775808", max: "9223372036854775807", fraction: true, builtin: builtinIntegerLexical},
	{name: "int", base: BuiltinLong, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, min: "-2147483648", max: "2147483647", fraction: true, builtin: builtinIntegerLexical},
	{name: "short", base: BuiltinInt, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, min: "-32768", max: "32767", fraction: true, builtin: builtinIntegerLexical},
	{name: "byte", base: BuiltinShort, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, min: "-128", max: "127", fraction: true, builtin: builtinIntegerLexical},
	{name: "unsignedLong", base: BuiltinNonNegativeInteger, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, min: "0", max: "18446744073709551615", fraction: true, builtin: builtinIntegerLexical},
	{name: "unsignedInt", base: BuiltinUnsignedLong, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, min: "0", max: "4294967295", fraction: true, builtin: builtinIntegerLexical},
	{name: "unsignedShort", base: BuiltinUnsignedInt, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, min: "0", max: "65535", fraction: true, builtin: builtinIntegerLexical},
	{name: "unsignedByte", base: BuiltinUnsignedShort, primitive: PrimitiveDecimal, whitespace: WhitespaceCollapse, min: "0", max: "255", fraction: true, builtin: builtinIntegerLexical},
	{name: "float", base: AnySimpleTypeID, primitive: PrimitiveFloat, whitespace: WhitespaceCollapse},
	{name: "double", base: AnySimpleTypeID, primitive: PrimitiveDouble, whitespace: WhitespaceCollapse},
	{name: "duration", base: AnySimpleTypeID, primitive: PrimitiveDuration, whitespace: WhitespaceCollapse},
	{name: dateTypeName, base: AnySimpleTypeID, primitive: primitiveDate, whitespace: WhitespaceCollapse},
	{name: "dateTime", base: AnySimpleTypeID, primitive: PrimitiveDateTime, whitespace: WhitespaceCollapse},
	{name: "time", base: AnySimpleTypeID, primitive: primitiveTime, whitespace: WhitespaceCollapse},
	{name: "gYearMonth", base: AnySimpleTypeID, primitive: primitiveGYearMonth, whitespace: WhitespaceCollapse},
	{name: "gYear", base: AnySimpleTypeID, primitive: primitiveGYear, whitespace: WhitespaceCollapse},
	{name: "gMonthDay", base: AnySimpleTypeID, primitive: primitiveGMonthDay, whitespace: WhitespaceCollapse},
	{name: "gDay", base: AnySimpleTypeID, primitive: primitiveGDay, whitespace: WhitespaceCollapse},
	{name: "gMonth", base: AnySimpleTypeID, primitive: primitiveGMonth, whitespace: WhitespaceCollapse},
	{name: "anyURI", base: AnySimpleTypeID, primitive: PrimitiveAnyURI, whitespace: WhitespaceCollapse},
	{name: "hexBinary", base: AnySimpleTypeID, primitive: PrimitiveHexBinary, whitespace: WhitespaceCollapse},
	{name: "base64Binary", base: AnySimpleTypeID, primitive: PrimitiveBase64Binary, whitespace: WhitespaceCollapse},
	{name: "QName", base: AnySimpleTypeID, primitive: PrimitiveQName, whitespace: WhitespaceCollapse},
	{name: "NOTATION", base: AnySimpleTypeID, primitive: PrimitiveNotation, whitespace: WhitespaceCollapse},
	{name: "ID", base: BuiltinNCName, primitive: PrimitiveString, whitespace: WhitespaceCollapse, builtin: builtinNCNameLexical, carriers: carriesID},
	{name: "IDREF", base: BuiltinNCName, primitive: PrimitiveString, whitespace: WhitespaceCollapse, builtin: builtinNCNameLexical, carriers: carriesIDREF},
	{name: "IDREFS", base: AnySimpleTypeID, listItem: BuiltinIDREF, variety: List, primitive: PrimitiveString, whitespace: WhitespaceCollapse, carriers: carriesIDREF, minLength: 1},
	{name: "NMTOKEN", base: BuiltinToken, primitive: PrimitiveString, whitespace: WhitespaceCollapse, builtin: builtinNMTOKENLexical},
	{name: "NMTOKENS", base: AnySimpleTypeID, listItem: BuiltinNMTOKEN, variety: List, primitive: PrimitiveString, whitespace: WhitespaceCollapse, minLength: 1},
	{name: "ENTITY", base: BuiltinNCName, primitive: PrimitiveString, whitespace: WhitespaceCollapse, builtin: builtinEntity},
	{name: "ENTITIES", base: AnySimpleTypeID, listItem: BuiltinENTITY, variety: List, primitive: PrimitiveString, whitespace: WhitespaceCollapse, minLength: 1},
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
			needsQName: m.primitive == PrimitiveQName || m.primitive == PrimitiveNotation,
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
	return &boundValue{value: atomicValue{kind: PrimitiveDecimal, decimal: d}}
}

// primitiveType returns the canonical builtin ID for a primitive family.
func primitiveType(kind PrimitiveKind) TypeID {
	for id := BuiltinString; id < BuiltinTypeCount; id++ {
		if builtinMetadata[id].primitive == kind {
			return id
		}
	}
	return NoType
}

// BuiltinTypeName returns the fixed local name for id.
func BuiltinTypeName(id TypeID) (string, bool) {
	if id >= BuiltinTypeCount {
		return "", false
	}
	return builtinMetadata[id].name, true
}
