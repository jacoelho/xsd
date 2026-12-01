package value

import (
	"fmt"
	"strings"
)

// gValue is the value-space projection for xs:gYearMonth, xs:gYear,
// xs:gMonthDay, xs:gDay, and xs:gMonth.
type gValue struct {
	year    xsdYear
	instant xsdDateTimePoint
	tz      xsdTimezone
	month   int
	day     int
	kind    PrimitiveKind
}

// parseGValue parses s as one of the XML Schema g* primitive values.
func parseGValue(kind PrimitiveKind, s string) (gValue, error) {
	//nolint:exhaustive // Only the five g* primitives are valid; all others share one error.
	switch kind {
	case primitiveGYearMonth:
		return parseGYearMonthValue(s)
	case primitiveGYear:
		return parseGYearValue(s)
	case primitiveGMonthDay:
		return parseGMonthDayValue(s)
	case primitiveGDay:
		return parseGDayValue(s)
	case primitiveGMonth:
		return parseGMonthValue(s)
	default:
		return gValue{}, errInvalidGPrimitive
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
	case PrimitiveString, PrimitiveBoolean, PrimitiveDecimal, PrimitiveFloat, PrimitiveDouble,
		PrimitiveDuration, PrimitiveDateTime, primitiveTime, primitiveDate,
		PrimitiveHexBinary, PrimitiveBase64Binary, PrimitiveAnyURI, PrimitiveQName, PrimitiveNotation:
		return ""
	default:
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

func parseGYearMonthValue(s string) (gValue, error) {
	year, next, err := parseXSDYear(s)
	if err != nil || next >= len(s) || s[next] != '-' {
		if err != nil {
			return gValue{}, err
		}
		return gValue{}, errInvalidGYearMonth
	}
	month, next, ok := parseTwoDateDigits(s, next+1)
	if !ok || month < 1 || month > 12 {
		return gValue{}, errInvalidGYearMonth
	}
	tz, err := parseXSDTimezoneToEnd(s, next, errInvalidGYearMonth)
	if err != nil {
		return gValue{}, err
	}
	return newGValue(primitiveGYearMonth, year, month, 1, tz), nil
}

func parseGYearValue(s string) (gValue, error) {
	year, next, err := parseXSDYear(s)
	if err != nil {
		return gValue{}, err
	}
	tz, err := parseXSDTimezoneToEnd(s, next, errInvalidGYear)
	if err != nil {
		return gValue{}, err
	}
	return newGValue(primitiveGYear, year, 1, 1, tz), nil
}

func parseGMonthDayValue(s string) (gValue, error) {
	if !strings.HasPrefix(s, "--") {
		return gValue{}, errInvalidGMonthDay
	}
	month, next, ok := parseTwoDateDigits(s, 2)
	if !ok || next >= len(s) || s[next] != '-' {
		return gValue{}, errInvalidGMonthDay
	}
	day, next, ok := parseTwoDateDigits(s, next+1)
	if !ok || month < 1 || month > 12 || day < 1 || day > daysInMonthForLeap(month, true) {
		return gValue{}, errInvalidGMonthDay
	}
	tz, err := parseXSDTimezoneToEnd(s, next, errInvalidGMonthDay)
	if err != nil {
		return gValue{}, err
	}
	return newGValue(primitiveGMonthDay, xsdYear{digits: "2000"}, month, day, tz), nil
}

func parseGDayValue(s string) (gValue, error) {
	if !strings.HasPrefix(s, "---") {
		return gValue{}, errInvalidGDay
	}
	day, next, ok := parseTwoDateDigits(s, 3)
	if !ok || day < 1 || day > 31 {
		return gValue{}, errInvalidGDay
	}
	tz, err := parseXSDTimezoneToEnd(s, next, errInvalidGDay)
	if err != nil {
		return gValue{}, err
	}
	return newGValue(primitiveGDay, xsdYear{digits: "2000"}, 1, day, tz), nil
}

func parseGMonthValue(s string) (gValue, error) {
	if !strings.HasPrefix(s, "--") {
		return gValue{}, errInvalidGMonth
	}
	month, next, ok := parseTwoDateDigits(s, 2)
	if !ok || month < 1 || month > 12 {
		return gValue{}, errInvalidGMonth
	}
	tz, err := parseXSDTimezoneToEnd(s, next, errInvalidGMonth)
	if err != nil {
		return gValue{}, err
	}
	return newGValue(primitiveGMonth, xsdYear{digits: "2000"}, month, 1, tz), nil
}

func newGValue(kind PrimitiveKind, year xsdYear, month, day int, tz xsdTimezone) gValue {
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
