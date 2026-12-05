package value

// validateTemporalLexical validates raw as a schema-independent temporal
// primitive lexical value. It does not build canonical values or compare facets.
//
// These admission scanners and the typed parsers share semantic predicates
// such as parseDateYear but not indexing or output transport. Rejected: shared
// temporal parts with optional output destinations, because matched baseline
// measurements still showed raw and typed regressions. This does not reject
// shared parsers in general.
func validateTemporalLexical[T byteText](kind primitiveKind, raw T) error {
	switch kind {
	case primitiveDate:
		return validateDateLexical(raw)
	case primitiveDateTime:
		return validateDateTimeLexical(raw)
	case primitiveTime:
		return validateTimeLexical(raw)
	case primitiveGYearMonth:
		return validateGYearMonthLexical(raw)
	case primitiveGYear:
		return validateGYearLexical(raw)
	case primitiveGMonthDay:
		return validateGMonthDayLexical(raw)
	case primitiveGDay:
		return validateGDayLexical(raw)
	case primitiveGMonth:
		return validateGMonthLexical(raw)
	case primitiveString, primitiveBoolean, primitiveDecimal, primitiveFloat, primitiveDouble, primitiveDuration,
		primitiveHexBinary, primitiveBase64Binary, primitiveAnyURI, primitiveQName, primitiveNotation:
		return errInvalidTemporalPrimitive
	default:
	}
	return errInvalidTemporalPrimitive
}

func validateDateTimeLexical[T byteText](raw T) error {
	_, next, err := parseDatePart(raw)
	if err != nil {
		return err
	}
	if next >= len(raw) || raw[next] != 'T' {
		return errInvalidDateTime
	}
	if err := validateTimeLexical(raw[next+1:]); err != nil {
		return errInvalidDateTime
	}
	return nil
}

func validateTimeLexical[T byteText](raw T) error {
	clock, err := parseTimeClock(raw)
	if err != nil {
		return err
	}
	nonZeroFraction, next, err := parseTimeFraction(raw, clock.next)
	if err != nil {
		return err
	}
	if err := validateTimezoneToEnd(raw, next, errInvalidTime); err != nil {
		return err
	}
	if !validTimeClock(clock.hour, clock.minute, clock.second, nonZeroFraction) {
		return errInvalidTime
	}
	return nil
}

type timeClock struct {
	hour   int
	minute int
	second int
	next   int
}

func parseTimeClock[T byteText](raw T) (timeClock, error) {
	hour, next, ok := parseTwoDateDigits(raw, 0)
	if !ok || next >= len(raw) || raw[next] != ':' {
		return timeClock{}, errInvalidTime
	}
	minute, next, ok := parseTwoDateDigits(raw, next+1)
	if !ok || next >= len(raw) || raw[next] != ':' {
		return timeClock{}, errInvalidTime
	}
	second, next, ok := parseTwoDateDigits(raw, next+1)
	if !ok {
		return timeClock{}, errInvalidTime
	}
	return timeClock{hour: hour, minute: minute, second: second, next: next}, nil
}

func validTimeClock(hour, minute, second int, nonZeroFraction bool) bool {
	if hour > 24 || minute > 59 {
		return false
	}
	if hour == 24 {
		return minute == 0 && second == 0 && !nonZeroFraction
	}
	return second <= 59
}

func parseTimeFraction[T byteText](raw T, i int) (bool, int, error) {
	if i == len(raw) || raw[i] != '.' {
		return false, i, nil
	}
	i++
	start := i
	nonZero := false
	for i < len(raw) && isASCIIDigit(raw[i]) {
		if raw[i] != '0' {
			nonZero = true
		}
		i++
	}
	if i == start {
		return false, 0, errInvalidTime
	}
	return nonZero, i, nil
}

func validateGYearMonthLexical[T byteText](raw T) error {
	_, next, err := parseDateYear(raw)
	if err != nil {
		return err
	}
	if next >= len(raw) || raw[next] != '-' {
		return errInvalidGYearMonth
	}
	month, next, ok := parseTwoDateDigits(raw, next+1)
	if !ok || month < 1 || month > 12 {
		return errInvalidGYearMonth
	}
	return validateTimezoneToEnd(raw, next, errInvalidGYearMonth)
}

func validateGYearLexical[T byteText](raw T) error {
	_, next, err := parseDateYear(raw)
	if err != nil {
		return err
	}
	return validateTimezoneToEnd(raw, next, errInvalidGYear)
}

func validateGMonthDayLexical[T byteText](raw T) error {
	if !hasTemporalPrefix(raw, "--") {
		return errInvalidGMonthDay
	}
	month, next, ok := parseTwoDateDigits(raw, 2)
	if !ok || next >= len(raw) || raw[next] != '-' {
		return errInvalidGMonthDay
	}
	day, next, ok := parseTwoDateDigits(raw, next+1)
	if !ok || month < 1 || month > 12 || day < 1 || day > daysInMonthForLeap(month, true) {
		return errInvalidGMonthDay
	}
	return validateTimezoneToEnd(raw, next, errInvalidGMonthDay)
}

func validateGDayLexical[T byteText](raw T) error {
	if !hasTemporalPrefix(raw, "---") {
		return errInvalidGDay
	}
	day, next, ok := parseTwoDateDigits(raw, 3)
	if !ok || day < 1 || day > 31 {
		return errInvalidGDay
	}
	return validateTimezoneToEnd(raw, next, errInvalidGDay)
}

func validateGMonthLexical[T byteText](raw T) error {
	if !hasTemporalPrefix(raw, "--") {
		return errInvalidGMonth
	}
	month, next, ok := parseTwoDateDigits(raw, 2)
	if !ok || month < 1 || month > 12 {
		return errInvalidGMonth
	}
	return validateTimezoneToEnd(raw, next, errInvalidGMonth)
}

func hasTemporalPrefix[T byteText](raw T, prefix string) bool {
	if len(raw) < len(prefix) {
		return false
	}
	for i := range prefix {
		if raw[i] != prefix[i] {
			return false
		}
	}
	return true
}

const dateTypeName = "date"

func validateDateLexical[T byteText](s T) error {
	_, next, err := parseDatePart(s)
	if err != nil {
		return err
	}
	return validateTimezoneToEnd(s, next, errInvalidDate)
}

type dateYear struct {
	digitsStart int
	digitsEnd   int
	neg         bool
}

func parseDatePart[T byteText](s T) (dateYear, int, error) {
	year, next, err := parseDateYear(s)
	if err != nil {
		return dateYear{}, 0, err
	}
	if next >= len(s) || s[next] != '-' {
		return dateYear{}, 0, errInvalidDatePart
	}
	month, next, ok := parseTwoDateDigits(s, next+1)
	if !ok || next >= len(s) || s[next] != '-' {
		return dateYear{}, 0, errInvalidDatePart
	}
	day, next, ok := parseTwoDateDigits(s, next+1)
	if !ok || month < 1 || month > 12 || day < 1 || day > daysInDateMonth(s, year, month) {
		return dateYear{}, 0, errInvalidDatePart
	}
	return year, next, nil
}

// parseDateYear is the one year grammar: the borrowed lexical scanners and the
// typed parsers (through parseXSDYear) both admit years here.
func parseDateYear[T byteText](s T) (dateYear, int, error) {
	i := 0
	if i >= len(s) {
		return dateYear{}, 0, errInvalidDatePart
	}
	neg := false
	if s[i] == '+' {
		return dateYear{}, 0, errInvalidDatePart
	}
	if s[i] == '-' {
		neg = true
		i++
	}
	start := i
	for i < len(s) && isASCIIDigit(s[i]) {
		i++
	}
	if i-start < 4 {
		return dateYear{}, 0, errInvalidDatePart
	}
	if i-start > 4 && s[start] == '0' {
		return dateYear{}, 0, errInvalidDatePart
	}
	if allZeroDateDigits(s, start, i) {
		return dateYear{}, 0, errInvalidDatePart
	}
	return dateYear{digitsStart: start, digitsEnd: i, neg: neg}, i, nil
}

func allZeroDateDigits[T byteText](s T, start, end int) bool {
	for i := start; i < end; i++ {
		if s[i] != '0' {
			return false
		}
	}
	return true
}

func parseTwoDateDigits[T byteText](s T, i int) (value, next int, valid bool) {
	const n = 2
	if i+n > len(s) {
		return 0, 0, false
	}
	out := 0
	for j := range n {
		c := s[i+j]
		if !isASCIIDigit(c) {
			return 0, 0, false
		}
		out = out*10 + int(c-'0')
	}
	return out, i + n, true
}

func daysInDateMonth[T byteText](s T, year dateYear, month int) int {
	leap := month == 2 && isDateLeapYear(s, year)
	return daysInMonthForLeap(month, leap)
}

func daysInMonthForLeap(month int, leap bool) int { //nolint:revive // Leap status is an intrinsic calendar fact, not an operation mode.
	switch month {
	case 2:
		if leap {
			return 29
		}
		return 28
	case 4, 6, 9, 11:
		return 30
	default:
		return 31
	}
}

func isDateLeapYear[T byteText](s T, y dateYear) bool {
	return leapYearRule(dateYearMod(s, y, 400), dateYearMod(s, y, 100), dateYearMod(s, y, 4))
}

func leapYearRule(mod400, mod100, mod4 int) bool {
	return mod400 == 0 || mod4 == 0 && mod100 != 0
}

func dateYearMod[T byteText](s T, y dateYear, m int) int {
	out := 0
	for i := y.digitsStart; i < y.digitsEnd; i++ {
		out = (out*10 + int(s[i]-'0')) % m
	}
	return out
}

func validateTimezoneToEnd[T byteText](s T, i int, trailing error) error {
	next, err := parseTimezoneEnd(s, i)
	if err != nil {
		return err
	}
	if next != len(s) {
		return trailing
	}
	return nil
}

func parseTimezoneEnd[T byteText](s T, i int) (int, error) {
	if i == len(s) {
		return i, nil
	}
	if s[i] == 'Z' {
		return i + 1, nil
	}
	if s[i] != '+' && s[i] != '-' {
		return i, errInvalidTimezone
	}
	if i+6 > len(s) || s[i+3] != ':' {
		return i, errInvalidTimezone
	}
	hour, _, ok1 := parseTwoDateDigits(s, i+1)
	minute, _, ok2 := parseTwoDateDigits(s, i+4)
	if !ok1 || !ok2 || !validTimezoneFields(hour, minute) {
		return i, errInvalidTimezone
	}
	return i + 6, nil
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func validTimezoneFields(hour, minute int) bool {
	return hour <= 14 && minute <= 59 && (hour < 14 || minute == 0)
}
