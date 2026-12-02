package value

// Aliases expose unexported identifiers to the external value_test package.

const (
	OrderedFacetEqual   = orderedFacetEqual
	OrderedFacetLess    = orderedFacetLess
	PrimitiveAnyURI     = primitiveAnyURI
	PrimitiveFloat      = primitiveFloat
	PrimitiveGDay       = primitiveGDay
	PrimitiveGMonth     = primitiveGMonth
	PrimitiveGMonthDay  = primitiveGMonthDay
	PrimitiveGYear      = primitiveGYear
	PrimitiveGYearMonth = primitiveGYearMonth
	PrimitiveString     = primitiveString
)

type (
	OrderedFacetRelation = orderedFacetRelation
	PrimitiveKind        = primitiveKind
)

var (
	PrimitiveIdentityKey  = primitiveIdentityKey
	CompareTemporalValues = compareTemporalValues
	CompareTimePartial    = compareTimePartial
	ParseDateTimeValue    = parseDateTimeValue
	ParseTimeValue        = parseTimeValue
)

// DateTimeTemporal returns the ordered value of v, which ParseDateTimeValue
// returned.
func DateTimeTemporal(v dateTimeValue) temporalValue { return v.temporal() }
