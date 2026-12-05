package value

import (
	"fmt"
)

// gValue is the value-space projection for xs:gYearMonth, xs:gYear,
// xs:gMonthDay, xs:gDay, and xs:gMonth.
type gValue struct {
	year    xsdYear
	instant xsdDateTimePoint
	tz      xsdTimezone
	month   int
	day     int
	kind    primitiveKind
}

// parseGValue parses s as one of the XML Schema g* primitive values.
func parseGValue(kind primitiveKind, s string) (gValue, error) {
	//nolint:exhaustive // Only the five g* primitives are valid; any other kind is a corrupt program.
	switch kind {
	case primitiveGYearMonth:
		year, month, tz, err := scanGYearMonth(s)
		if err != nil {
			return gValue{}, err
		}
		return newGValue(kind, year.in(s), month, 1, tz), nil
	case primitiveGYear:
		year, tz, err := scanGYear(s)
		if err != nil {
			return gValue{}, err
		}
		return newGValue(kind, year.in(s), 1, 1, tz), nil
	case primitiveGMonthDay:
		month, day, tz, err := scanGMonthDay(s)
		if err != nil {
			return gValue{}, err
		}
		return newGValue(kind, xsdYear{digits: "2000"}, month, day, tz), nil
	case primitiveGDay:
		day, tz, err := scanGDay(s)
		if err != nil {
			return gValue{}, err
		}
		return newGValue(kind, xsdYear{digits: "2000"}, 1, day, tz), nil
	case primitiveGMonth:
		month, tz, err := scanGMonth(s)
		if err != nil {
			return gValue{}, err
		}
		return newGValue(kind, xsdYear{digits: "2000"}, month, 1, tz), nil
	default:
		return gValue{}, ErrMetadata
	}
}

// canonicalText returns the XML Schema canonical lexical form for v.
func (v gValue) canonicalText() string {
	switch v.kind {
	case primitiveGYearMonth:
		return fmt.Sprintf("%s-%02d%s", formatYear(v.year), v.month, formatTimezoneSuffix(v.tz))
	case primitiveGYear:
		return formatYear(v.year) + formatTimezoneSuffix(v.tz)
	case primitiveGMonthDay:
		return fmt.Sprintf("--%02d-%02d%s", v.month, v.day, formatTimezoneSuffix(v.tz))
	case primitiveGDay:
		return fmt.Sprintf("---%02d%s", v.day, formatTimezoneSuffix(v.tz))
	case primitiveGMonth:
		return fmt.Sprintf("--%02d%s", v.month, formatTimezoneSuffix(v.tz))
	case primitiveString, primitiveBoolean, primitiveDecimal, primitiveFloat, primitiveDouble,
		primitiveDuration, primitiveDateTime, primitiveTime, primitiveDate,
		primitiveHexBinary, primitiveBase64Binary, primitiveAnyURI, primitiveQName, primitiveNotation:
		return ""
	}
	return ""
}

// identityCanonical returns the value-space identity projection for v. The
// lexical calendar fields are not sufficient here: a timezone can move a
// gMonthDay or gDay value across a calendar boundary while preserving the
// same normalized instant. Keep timezone presence separate because XML Schema
// treats a value with no timezone as unequal to one with a timezone, even when
// their normalized coordinates happen to match.
func (v gValue) identityCanonical() string {
	canonical := formatXSDDateTimePoint(v.instant)
	if v.tz.present {
		return canonical + "Z"
	}
	return canonical
}

// temporal returns the value v denotes: its normalized instant and timezone
// presence. The order, equality and enumeration key of a g* value are those
// of this temporalValue; the calendar fields and timezone offset of v serve
// canonical text only.
func (v gValue) temporal() temporalValue {
	return temporalValue{instant: v.instant, hasTZ: v.tz.present}
}

func newGValue(kind primitiveKind, year xsdYear, month, day int, tz xsdTimezone) gValue {
	instant := xsdDateTimePoint{year: year, month: month, day: day}
	if tz.present {
		instant = addMinutes(instant, -tz.minutes)
	}
	return gValue{instant: instant, tz: tz, year: year, kind: kind, month: month, day: day}
}

func formatTimezoneSuffix(tz xsdTimezone) string {
	if !tz.present {
		return ""
	}
	return formatTimezone(tz.minutes)
}
