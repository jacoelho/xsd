package value

// validateTemporalLexical validates raw as a schema-independent temporal
// primitive lexical value. It does not build canonical values or compare
// facets. Each kind has one scanner, which the typed parser of the kind also
// reads, so the borrowed and typed paths admit one lexical space.
func validateTemporalLexical[T byteText](kind primitiveKind, raw T) error {
	switch kind {
	case primitiveDate:
		_, _, err := scanDate(raw)
		return err
	case primitiveDateTime:
		_, _, err := scanDateTime(raw)
		return err
	case primitiveTime:
		_, err := scanTime(raw, 0)
		return err
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		_, _, err := scanGValue(kind, raw)
		return err
	case primitiveString, primitiveBoolean, primitiveDecimal, primitiveFloat, primitiveDouble, primitiveDuration,
		primitiveHexBinary, primitiveBase64Binary, primitiveAnyURI, primitiveQName, primitiveNotation:
		return ErrMetadata
	}
	return ErrMetadata
}

// dateYear locates the year of a lexical value: its digits are
// s[digitsStart:digitsEnd], negative when neg.
type dateYear struct {
	digitsStart int
	digitsEnd   int
	neg         bool
}

type dateFields struct {
	year  dateYear
	month int
	day   int
}

type timeFields struct {
	tz     xsdTimezone
	frac   fractionDigits
	hour   int
	minute int
	second int
}

// fractionDigits locates the fraction digits of a lexical time without
// trailing zeroes: s[start:end], empty for a zero fraction.
type fractionDigits struct {
	start int
	end   int
}

type xsdTimezone struct {
	minutes int
	present bool
}

func scanDate[T byteText](s T) (dateFields, xsdTimezone, error) {
	date, next, err := scanDatePart(s)
	if err != nil {
		return dateFields{}, xsdTimezone{}, err
	}
	tz, err := scanTimezoneToEnd(s, next, errInvalidDate)
	if err != nil {
		return dateFields{}, xsdTimezone{}, err
	}
	return date, tz, nil
}

func scanDateTime[T byteText](s T) (dateFields, timeFields, error) {
	date, next, err := scanDatePart(s)
	if err != nil {
		return dateFields{}, timeFields{}, err
	}
	if next >= len(s) || s[next] != 'T' {
		return dateFields{}, timeFields{}, errInvalidDateTime
	}
	clock, err := scanTime(s, next+1)
	if err != nil {
		return dateFields{}, timeFields{}, errInvalidDateTime
	}
	return date, clock, nil
}

// scanTime scans the time that starts at i and runs to the end of s.
func scanTime[T byteText](s T, i int) (timeFields, error) {
	hour, next, ok := parseTwoDateDigits(s, i)
	if !ok || next >= len(s) || s[next] != ':' {
		return timeFields{}, errInvalidTime
	}
	minute, next, ok := parseTwoDateDigits(s, next+1)
	if !ok || next >= len(s) || s[next] != ':' {
		return timeFields{}, errInvalidTime
	}
	second, next, ok := parseTwoDateDigits(s, next+1)
	if !ok {
		return timeFields{}, errInvalidTime
	}
	frac, next, err := scanFraction(s, next)
	if err != nil {
		return timeFields{}, err
	}
	tz, err := scanTimezoneToEnd(s, next, errInvalidTime)
	if err != nil {
		return timeFields{}, err
	}
	if !validTimeClock(hour, minute, second, frac.end > frac.start) {
		return timeFields{}, errInvalidTime
	}
	return timeFields{tz: tz, frac: frac, hour: hour, minute: minute, second: second}, nil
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

// scanFraction scans the fraction of seconds at i, if any, and returns the
// digits it keeps and where the fraction ends.
func scanFraction[T byteText](s T, i int) (frac fractionDigits, next int, err error) {
	if i < len(s) && s[i] == '.' {
		i++
		frac = fractionDigits{start: i, end: i}
		for next = i; next < len(s) && isASCIIDigit(s[next]); next++ {
			if s[next] != '0' {
				frac.end = next + 1
			}
		}
		if next == i {
			err = errInvalidTime
		}
		return frac, next, err
	}
	return fractionDigits{start: i, end: i}, i, nil
}

// scanGValue scans s as a value of g* kind. The fields a kind lacks are 1,
// and the year of a kind without one is left unset.
func scanGValue[T byteText](kind primitiveKind, s T) (dateFields, xsdTimezone, error) {
	//nolint:exhaustive // Only the five g* primitives are valid; any other kind is a corrupt program.
	switch kind {
	case primitiveGYearMonth:
		return scanGYearMonth(s)
	case primitiveGYear:
		return scanGYear(s)
	case primitiveGMonthDay:
		return scanGMonthDay(s)
	case primitiveGDay:
		return scanGDay(s)
	case primitiveGMonth:
		return scanGMonth(s)
	default:
		return dateFields{}, xsdTimezone{}, ErrMetadata
	}
}

func scanGYearMonth[T byteText](s T) (dateFields, xsdTimezone, error) {
	year, next, err := scanYear(s)
	if err != nil {
		return dateFields{}, xsdTimezone{}, err
	}
	if next >= len(s) || s[next] != '-' {
		return dateFields{}, xsdTimezone{}, errInvalidGYearMonth
	}
	month, next, ok := parseTwoDateDigits(s, next+1)
	if !ok || month < 1 || month > 12 {
		return dateFields{}, xsdTimezone{}, errInvalidGYearMonth
	}
	tz, err := scanTimezoneToEnd(s, next, errInvalidGYearMonth)
	if err != nil {
		return dateFields{}, xsdTimezone{}, err
	}
	return dateFields{year: year, month: month, day: 1}, tz, nil
}

func scanGYear[T byteText](s T) (dateFields, xsdTimezone, error) {
	year, next, err := scanYear(s)
	if err != nil {
		return dateFields{}, xsdTimezone{}, err
	}
	tz, err := scanTimezoneToEnd(s, next, errInvalidGYear)
	if err != nil {
		return dateFields{}, xsdTimezone{}, err
	}
	return dateFields{year: year, month: 1, day: 1}, tz, nil
}

func scanGMonthDay[T byteText](s T) (dateFields, xsdTimezone, error) {
	if !hasTemporalPrefix(s, "--") {
		return dateFields{}, xsdTimezone{}, errInvalidGMonthDay
	}
	month, next, ok := parseTwoDateDigits(s, 2)
	if !ok || next >= len(s) || s[next] != '-' {
		return dateFields{}, xsdTimezone{}, errInvalidGMonthDay
	}
	day, next, ok := parseTwoDateDigits(s, next+1)
	if !ok || month < 1 || month > 12 || day < 1 || day > daysInMonthForLeap(month, true) {
		return dateFields{}, xsdTimezone{}, errInvalidGMonthDay
	}
	tz, err := scanTimezoneToEnd(s, next, errInvalidGMonthDay)
	if err != nil {
		return dateFields{}, xsdTimezone{}, err
	}
	return dateFields{month: month, day: day}, tz, nil
}

func scanGDay[T byteText](s T) (dateFields, xsdTimezone, error) {
	if !hasTemporalPrefix(s, "---") {
		return dateFields{}, xsdTimezone{}, errInvalidGDay
	}
	day, next, ok := parseTwoDateDigits(s, 3)
	if !ok || day < 1 || day > 31 {
		return dateFields{}, xsdTimezone{}, errInvalidGDay
	}
	tz, err := scanTimezoneToEnd(s, next, errInvalidGDay)
	if err != nil {
		return dateFields{}, xsdTimezone{}, err
	}
	return dateFields{month: 1, day: day}, tz, nil
}

func scanGMonth[T byteText](s T) (dateFields, xsdTimezone, error) {
	if !hasTemporalPrefix(s, "--") {
		return dateFields{}, xsdTimezone{}, errInvalidGMonth
	}
	month, next, ok := parseTwoDateDigits(s, 2)
	if !ok || month < 1 || month > 12 {
		return dateFields{}, xsdTimezone{}, errInvalidGMonth
	}
	tz, err := scanTimezoneToEnd(s, next, errInvalidGMonth)
	if err != nil {
		return dateFields{}, xsdTimezone{}, err
	}
	return dateFields{month: month, day: 1}, tz, nil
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

// scanDatePart scans the date that starts s, as in xs:date and xs:dateTime,
// and returns where it ends.
func scanDatePart[T byteText](s T) (dateFields, int, error) {
	year, next, err := scanYear(s)
	if err != nil {
		return dateFields{}, 0, err
	}
	if next >= len(s) || s[next] != '-' {
		return dateFields{}, 0, errInvalidDatePart
	}
	month, next, ok := parseTwoDateDigits(s, next+1)
	if !ok || next >= len(s) || s[next] != '-' {
		return dateFields{}, 0, errInvalidDatePart
	}
	day, next, ok := parseTwoDateDigits(s, next+1)
	if !ok || month < 1 || month > 12 || day < 1 ||
		day > daysInMonthForLeap(month, month == 2 && isLeapYear(s[year.digitsStart:year.digitsEnd])) {
		return dateFields{}, 0, errInvalidDatePart
	}
	return dateFields{year: year, month: month, day: day}, next, nil
}

func scanYear[T byteText](s T) (dateYear, int, error) {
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

// isLeapYear reports whether the year of magnitude digits is a leap year.
func isLeapYear[T byteText](digits T) bool {
	return leapYearRule(yearDigitsMod(digits, 400), yearDigitsMod(digits, 100), yearDigitsMod(digits, 4))
}

func leapYearRule(mod400, mod100, mod4 int) bool {
	return mod400 == 0 || mod4 == 0 && mod100 != 0
}

func yearDigitsMod[T byteText](digits T, m int) int {
	out := 0
	for i := range len(digits) {
		out = (out*10 + int(digits[i]-'0')) % m
	}
	return out
}

func scanTimezoneToEnd[T byteText](s T, i int, trailing error) (xsdTimezone, error) {
	tz, next, err := scanTimezone(s, i)
	if err != nil {
		return xsdTimezone{}, err
	}
	if next != len(s) {
		return xsdTimezone{}, trailing
	}
	return tz, nil
}

func scanTimezone[T byteText](s T, i int) (xsdTimezone, int, error) {
	if i == len(s) {
		return xsdTimezone{}, i, nil
	}
	if s[i] == 'Z' {
		return xsdTimezone{present: true}, i + 1, nil
	}
	if s[i] != '+' && s[i] != '-' {
		return xsdTimezone{}, i, errInvalidTimezone
	}
	if i+6 > len(s) || s[i+3] != ':' {
		return xsdTimezone{}, i, errInvalidTimezone
	}
	hour, _, ok1 := parseTwoDateDigits(s, i+1)
	minute, _, ok2 := parseTwoDateDigits(s, i+4)
	if !ok1 || !ok2 || !validTimezoneFields(hour, minute) {
		return xsdTimezone{}, i, errInvalidTimezone
	}
	offset := hour*60 + minute
	if s[i] == '-' {
		offset = -offset
	}
	return xsdTimezone{minutes: offset, present: true}, i + 6, nil
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func validTimezoneFields(hour, minute int) bool {
	return hour <= 14 && minute <= 59 && (hour < 14 || minute == 0)
}
