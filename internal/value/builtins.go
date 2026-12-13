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
	// BuiltinTypeCount is the fixed number of XSD simple types.
	BuiltinTypeCount
)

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
	variety    Variety
	primitive  primitiveKind
	whitespace WhitespaceMode
	builtin    builtinKind
	carriers   identityCarriers
}

// builtinMetadata holds the record of each builtin at its TypeID.
var builtinMetadata = [BuiltinTypeCount]builtinMeta{
	AnySimpleTypeID:           {name: "anySimpleType", base: NoType, primitive: primitiveString, whitespace: WhitespacePreserve},
	BuiltinString:             {name: "string", base: AnySimpleTypeID, primitive: primitiveString, whitespace: WhitespacePreserve},
	BuiltinNormalizedString:   {name: "normalizedString", base: BuiltinString, primitive: primitiveString, whitespace: WhitespaceReplace},
	BuiltinToken:              {name: "token", base: BuiltinNormalizedString, primitive: primitiveString, whitespace: WhitespaceCollapse},
	BuiltinLanguage:           {name: "language", base: BuiltinToken, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinLanguageLexical},
	BuiltinName:               {name: "Name", base: BuiltinToken, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinNameLexical},
	BuiltinNCName:             {name: "NCName", base: BuiltinName, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinNCNameLexical},
	BuiltinBoolean:            {name: "boolean", base: AnySimpleTypeID, primitive: primitiveBoolean, whitespace: WhitespaceCollapse},
	BuiltinDecimal:            {name: "decimal", base: AnySimpleTypeID, primitive: primitiveDecimal, whitespace: WhitespaceCollapse},
	BuiltinInteger:            integerBuiltin("integer", BuiltinDecimal, "", ""),
	BuiltinNonPositiveInteger: integerBuiltin("nonPositiveInteger", BuiltinInteger, "", "0"),
	BuiltinNegativeInteger:    integerBuiltin("negativeInteger", BuiltinNonPositiveInteger, "", "-1"),
	BuiltinNonNegativeInteger: integerBuiltin("nonNegativeInteger", BuiltinInteger, "0", ""),
	BuiltinPositiveInteger:    integerBuiltin("positiveInteger", BuiltinNonNegativeInteger, "1", ""),
	BuiltinLong:               integerBuiltin("long", BuiltinInteger, "-9223372036854775808", "9223372036854775807"),
	BuiltinInt:                integerBuiltin("int", BuiltinLong, "-2147483648", "2147483647"),
	BuiltinShort:              integerBuiltin("short", BuiltinInt, "-32768", "32767"),
	BuiltinByte:               integerBuiltin("byte", BuiltinShort, "-128", "127"),
	BuiltinUnsignedLong:       integerBuiltin("unsignedLong", BuiltinNonNegativeInteger, "0", "18446744073709551615"),
	BuiltinUnsignedInt:        integerBuiltin("unsignedInt", BuiltinUnsignedLong, "0", "4294967295"),
	BuiltinUnsignedShort:      integerBuiltin("unsignedShort", BuiltinUnsignedInt, "0", "65535"),
	BuiltinUnsignedByte:       integerBuiltin("unsignedByte", BuiltinUnsignedShort, "0", "255"),
	BuiltinFloat:              {name: "float", base: AnySimpleTypeID, primitive: primitiveFloat, whitespace: WhitespaceCollapse},
	BuiltinDouble:             {name: "double", base: AnySimpleTypeID, primitive: primitiveDouble, whitespace: WhitespaceCollapse},
	BuiltinDuration:           {name: "duration", base: AnySimpleTypeID, primitive: primitiveDuration, whitespace: WhitespaceCollapse},
	BuiltinDate:               {name: "date", base: AnySimpleTypeID, primitive: primitiveDate, whitespace: WhitespaceCollapse},
	BuiltinDateTime:           {name: "dateTime", base: AnySimpleTypeID, primitive: primitiveDateTime, whitespace: WhitespaceCollapse},
	BuiltinTime:               {name: "time", base: AnySimpleTypeID, primitive: primitiveTime, whitespace: WhitespaceCollapse},
	BuiltinGYearMonth:         {name: "gYearMonth", base: AnySimpleTypeID, primitive: primitiveGYearMonth, whitespace: WhitespaceCollapse},
	BuiltinGYear:              {name: "gYear", base: AnySimpleTypeID, primitive: primitiveGYear, whitespace: WhitespaceCollapse},
	BuiltinGMonthDay:          {name: "gMonthDay", base: AnySimpleTypeID, primitive: primitiveGMonthDay, whitespace: WhitespaceCollapse},
	BuiltinGDay:               {name: "gDay", base: AnySimpleTypeID, primitive: primitiveGDay, whitespace: WhitespaceCollapse},
	BuiltinGMonth:             {name: "gMonth", base: AnySimpleTypeID, primitive: primitiveGMonth, whitespace: WhitespaceCollapse},
	BuiltinAnyURI:             {name: "anyURI", base: AnySimpleTypeID, primitive: primitiveAnyURI, whitespace: WhitespaceCollapse},
	BuiltinHexBinary:          {name: "hexBinary", base: AnySimpleTypeID, primitive: primitiveHexBinary, whitespace: WhitespaceCollapse},
	BuiltinBase64Binary:       {name: "base64Binary", base: AnySimpleTypeID, primitive: primitiveBase64Binary, whitespace: WhitespaceCollapse},
	BuiltinQName:              {name: "QName", base: AnySimpleTypeID, primitive: primitiveQName, whitespace: WhitespaceCollapse},
	BuiltinNotation:           {name: "NOTATION", base: AnySimpleTypeID, primitive: primitiveNotation, whitespace: WhitespaceCollapse},
	BuiltinID:                 {name: "ID", base: BuiltinNCName, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinNCNameLexical, carriers: carriesID},
	BuiltinIDREF:              {name: "IDREF", base: BuiltinNCName, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinNCNameLexical, carriers: carriesIDREF},
	BuiltinIDREFS:             listBuiltin("IDREFS", BuiltinIDREF),
	BuiltinNMTOKEN:            {name: "NMTOKEN", base: BuiltinToken, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinNMTOKENLexical},
	BuiltinNMTOKENS:           listBuiltin("NMTOKENS", BuiltinNMTOKEN),
	BuiltinENTITY:             {name: "ENTITY", base: BuiltinNCName, primitive: primitiveString, whitespace: WhitespaceCollapse, builtin: builtinEntity},
	BuiltinENTITIES:           listBuiltin("ENTITIES", BuiltinENTITY),
}

func integerBuiltin(name string, base TypeID, minInclusive, maxInclusive string) builtinMeta {
	return builtinMeta{
		name: name, base: base, primitive: primitiveDecimal, builtin: builtinIntegerLexical,
		whitespace: WhitespaceCollapse, min: minInclusive, max: maxInclusive,
	}
}

func listBuiltin(name string, item TypeID) builtinMeta {
	return builtinMeta{
		name: name, base: AnySimpleTypeID, variety: List, listItem: item,
		primitive: primitiveString, whitespace: WhitespaceCollapse,
	}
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
			holdsList:  m.variety == List,
			base:       m.base,
			listItem:   NoType,
			facets:     builtinFacetProgram(m),
		}
		if m.variety == List {
			definitions[id].listItem = m.listItem
			definitions[id].carriers = builtinMetadata[m.listItem].carriers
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
	if m.builtin == builtinIntegerLexical {
		f.present |= FacetFractionDigits
		f.fractionDigits = CardinalityFacet{Present: true}
	}
	if m.variety == List {
		f.present |= FacetMinLength
		f.minLength = CardinalityFacet{Value: 1, Present: true}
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
	d, err := parseDecimalValue(text, builtinIntegerLexical)
	if err != nil {
		panic("builtin bound " + text + ": " + err.Error())
	}
	return &boundValue{value: atomicValue{kind: primitiveDecimal, decimal: d}}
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
