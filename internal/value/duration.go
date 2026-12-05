package value

import (
	"strings"
)

// durationValue stores independent month and second coordinates. Ordinary
// durations stay inline; promotion preserves arbitrary precision within the
// caller's lexical byte bound. All retained promoted values are immutable.
//
// Two durations are equal when their coordinates are. The order also ranks
// some distinct durations equal, such as P400Y and P146097D, so equality is
// not derived from compareDurationValues (Duration equality and order in
// docs/spec/INTERPRETATIONS.md).
type durationValue struct {
	large        *durationLarge
	frac         string
	months       int64
	seconds      int64
	negativeFrac bool
}

type durationLarge struct {
	months  durationInteger
	seconds durationInteger
}

func (d durationValue) coordinates() (months, seconds durationInteger) {
	if d.large != nil {
		return d.large.months, d.large.seconds
	}
	return durationInteger{small: d.months}, durationInteger{small: d.seconds}
}

// validateDurationLexical accepts the lexical space parseDurationLexical
// parses without building the value, so borrowed text is never copied into a
// fraction or a promoted integer.
func validateDurationLexical[T byteText](raw T) error {
	i := 0
	if len(raw) != 0 && raw[0] == '-' {
		i++
	}
	if i >= len(raw) || raw[i] != 'P' {
		return errInvalidDuration
	}
	i++
	var state durationParser
	for i < len(raw) {
		next, ok := scanDurationComponent(&state, raw, i)
		if !ok {
			return errInvalidDuration
		}
		i = next
	}
	if !state.seen || state.time && state.stage == 3 {
		return errInvalidDuration
	}
	return nil
}

// scanDurationComponent admits the time separator or one designated number at
// start in the designator order state has reached, and returns where the next
// component starts.
func scanDurationComponent[T byteText](state *durationParser, raw T, start int) (int, bool) {
	if raw[start] == 'T' {
		if state.time {
			return start, false
		}
		state.time, state.stage = true, 3
		return start + 1, true
	}
	end, hasFrac := scanDurationNumber(raw, start)
	if end == start || end == len(raw) {
		return start, false
	}
	stage, _ := state.unit(raw[end])
	if stage <= state.stage || hasFrac && raw[end] != 'S' {
		return start, false
	}
	state.stage, state.seen = stage, true
	return end + 1, true
}

// scanDurationNumber returns the end of the number at start and whether it has
// a fraction. The end is start when no number is there, including a fraction
// without digits.
func scanDurationNumber[T byteText](raw T, start int) (end int, hasFrac bool) {
	i := start
	for i < len(raw) && isASCIIDigit(raw[i]) {
		i++
	}
	if i == start || i == len(raw) || raw[i] != '.' {
		return i, false
	}
	fracStart := i + 1
	end = fracStart
	for end < len(raw) && isASCIIDigit(raw[end]) {
		end++
	}
	if end == fracStart {
		return start, false
	}
	return end, true
}

// parseDurationLexical parses the XSD 1.0 duration lexical space in linear
// work and storage bounded by the lexical input length.
//
//nolint:gocognit // One pass owns lexical state and malformed-input exits; helper splitting regressed the measured hot path.
func parseDurationLexical[T byteText](raw T) (durationValue, error) {
	i := 0
	negative := len(raw) != 0 && raw[0] == '-'
	if negative {
		i++
	}
	if i >= len(raw) || raw[i] != 'P' {
		return durationValue{}, errInvalidDuration
	}
	i++
	var state durationParser
	// Keep the scanner and accumulator in this single path. Splitting the
	// ordinary lexical path across generic helpers makes the compiler lose the
	// no-allocation string specialization before it reaches the large-value
	// fallback.
	for i < len(raw) {
		if raw[i] == 'T' {
			if state.time {
				return durationValue{}, errInvalidDuration
			}
			state.time, state.stage = true, 3
			i++
			continue
		}
		start := i
		var whole durationWhole
		for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
			whole.add(int64(raw[i] - '0'))
			i++
		}
		if start == i {
			return durationValue{}, errInvalidDuration
		}
		var wholeValue durationInteger
		if whole.large {
			wholeValue = newDurationInteger(string(raw[start:i]))
		} else {
			wholeValue = durationInteger{small: whole.value}
		}
		frac := ""
		hasFrac := false
		if i < len(raw) && raw[i] == '.' {
			hasFrac = true
			i++
			fracStart := i
			for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
				i++
			}
			if i == fracStart {
				return durationValue{}, errInvalidDuration
			}
			end := i
			for end > fracStart && raw[end-1] == '0' {
				end--
			}
			frac = string(raw[fracStart:end])
		}
		if i == len(raw) {
			return durationValue{}, errInvalidDuration
		}
		designator := raw[i]
		i++
		stage, factor := state.unit(designator)
		if stage <= state.stage || hasFrac && designator != 'S' {
			return durationValue{}, errInvalidDuration
		}
		if stage < 3 {
			addDurationUnit(&state.months, wholeValue, factor)
		} else {
			addDurationUnit(&state.seconds, wholeValue, factor)
		}
		state.stage, state.seen = stage, true
		if hasFrac {
			state.frac = frac
		}
	}
	if !state.seen || state.time && state.stage == 3 {
		return durationValue{}, errInvalidDuration
	}
	months, seconds := state.months, state.seconds
	if negative {
		months, seconds = months.neg(), seconds.neg()
	}
	value := durationValue{frac: state.frac, negativeFrac: negative && state.frac != ""}
	if months.digits != "" || seconds.digits != "" {
		value.large = &durationLarge{months: months, seconds: seconds}
	} else {
		value.months, value.seconds = months.small, seconds.small
	}
	return value, nil
}

type durationWhole struct {
	value int64
	large bool
}

func (w *durationWhole) add(digit int64) {
	if !w.large {
		const maxBeforeDigit = durationMaxInt / 10
		if w.value > maxBeforeDigit || w.value == maxBeforeDigit && digit > 7 {
			w.large = true
		}
	}
	if !w.large {
		w.value = w.value*10 + digit
	}
}

type durationParser struct {
	frac    string
	months  durationInteger
	seconds durationInteger
	stage   int
	time    bool
	seen    bool
}

func (p *durationParser) unit(unit byte) (stage int, factor int64) {
	if p.time {
		switch unit {
		case 'H':
			return 4, 3600
		case 'M':
			return 5, 60
		case 'S':
			return 6, 1
		default:
			return 0, 0
		}
	}
	switch unit {
	case 'Y':
		return 1, 12
	case 'M':
		return 2, 1
	case 'D':
		return 3, 86400
	default:
		return 0, 0
	}
}

// equalDurationValues compares the two independent value-space coordinates.
func equalDurationValues(a, b durationValue) bool {
	am, as := a.coordinates()
	bm, bs := b.coordinates()
	return compareDurationInteger(am, bm) == 0 && compareDurationInteger(as, bs) == 0 &&
		a.negativeFrac == b.negativeFrac && a.frac == b.frac
}

// appendDurationEnumerationKey appends the coordinates equalDurationValues
// compares.
func appendDurationEnumerationKey(b []byte, d *durationValue) []byte {
	months, seconds := d.coordinates()
	b = appendKeyDurationInteger(b, months)
	b = appendKeyDurationInteger(b, seconds)
	b = appendKeyBool(b, d.negativeFrac)
	return appendKeyText(b, d.frac)
}

func durationIdentityCanonical(value durationValue) string {
	months, seconds := value.coordinates()
	sign := "+"
	if value.negativeFrac {
		sign = "-"
	}
	return months.text() + "\x1f" + seconds.text() + "\x1f" + sign + value.frac
}

// compareDurationValues implements the four-reference-date partial order in
// XSD 1.0 Part 2 §3.2.6.2. Gregorian cycles avoid intermediate year overflow.
func compareDurationValues(a, b durationValue) orderedFacetRelation {
	am, as := a.coordinates()
	bm, bs := b.coordinates()
	months := compareDurationInteger(am, bm)
	seconds := compareDurationSeconds(as, bs, a, b)
	if months == 0 {
		return orderedFacetRelationFromInt(seconds)
	}
	if seconds == 0 || months == seconds {
		return orderedFacetRelationFromInt(months)
	}
	return compareDurationReferences(a, b)
}

func compareDurationSeconds(as, bs durationInteger, a, b durationValue) int {
	if n := compareDurationInteger(as, bs); n != 0 {
		return n
	}
	if a.negativeFrac != b.negativeFrac {
		if a.negativeFrac {
			return -1
		}
		return 1
	}
	n := compareFraction(a.frac, b.frac)
	if a.negativeFrac {
		return -n
	}
	return n
}

func compareDurationReferences(a, b durationValue) orderedFacetRelation {
	refs := [...]struct{ year, month int64 }{{1696, 9}, {1697, 2}, {1903, 3}, {1903, 7}}
	var relation int
	for i, ref := range refs {
		av, af := durationAtReference(a, ref.year, ref.month)
		bv, bf := durationAtReference(b, ref.year, ref.month)
		n := compareDurationInteger(av, bv)
		if n == 0 {
			n = compareFraction(af, bf)
		}
		if i > 0 && n != relation {
			return orderedFacetIncomparable
		}
		relation = n
	}
	return orderedFacetRelationFromInt(relation)
}

func durationAtReference(d durationValue, year, month int64) (durationInteger, string) {
	months, seconds := d.coordinates()
	months = months.add(durationInteger{small: year*12 + month - 1})
	cycles, remainder := months.divFloor(4800)
	y, m := remainder/12, remainder%12
	// Each cycle starts on January 1 of a year divisible by 400, so y is
	// the year's offset within its 400-year cycle.
	days := y*365 + (y+3)/4 - (y+99)/100 + (y+399)/400
	beforeMonth := [...]int64{0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334}
	days += beforeMonth[m]
	if m >= 2 && leapYearRule(int(y%400), int(y%100), int(y%4)) {
		days++
	}
	point := cycles.mul(146097).add(durationInteger{small: days}).mul(86400).add(seconds)
	if !d.negativeFrac {
		return point, d.frac
	}
	return point.add(durationInteger{small: -1}), complementDurationFraction(d.frac)
}

func complementDurationFraction(frac string) string {
	out := make([]byte, len(frac))
	carry := byte(1)
	for i := len(frac) - 1; i >= 0; i-- {
		digit := '9' - frac[i] + carry
		out[i], carry = digit%10+'0', digit/10
	}
	return strings.TrimRight(string(out), "0")
}
