package value

import (
	"errors"
	"math/rand/v2"
	"testing"
)

type lexicalScannerCase struct {
	name     string
	alphabet string
	length   int
	seeds    []string
	parse    func(string) error
	scan     func([]byte) error
}

func lexicalScannerCases() []lexicalScannerCase {
	const temporalAlphabet = "-+:TZ.012459"
	const temporalLength = 6
	temporal := func(kind primitiveKind) func([]byte) error {
		return func(raw []byte) error { return validateTemporalLexical(kind, raw) }
	}
	gValue := func(kind primitiveKind) func(string) error {
		return func(s string) error {
			_, err := parseGValue(kind, s)
			return err
		}
	}
	return []lexicalScannerCase{
		{
			name: "date", alphabet: temporalAlphabet, length: temporalLength, scan: temporal(primitiveDate),
			parse: func(s string) error { _, err := parseDateValue(s); return err },
			seeds: []string{"2000-02-29", "1900-02-28Z", "-0001-12-31+14:00", "12024-01-01-09:59", "0000-01-01"},
		},
		{
			name: "dateTime", alphabet: temporalAlphabet, length: temporalLength, scan: temporal(primitiveDateTime),
			parse: func(s string) error { _, err := parseDateTimeValue(s); return err },
			seeds: []string{"2000-02-29T24:00:00Z", "1999-12-31T23:59:59.0+14:00", "-0001-01-01T00:00:00.10-01:59"},
		},
		{
			name: "time", alphabet: temporalAlphabet, length: temporalLength, scan: temporal(primitiveTime),
			parse: func(s string) error { _, err := parseTimeValue(s); return err },
			seeds: []string{"24:00:00", "24:00:00.000Z", "19:59:59.10+14:00", "00:00:00-05:00", "12:00:60"},
		},
		{
			name: "gYearMonth", alphabet: temporalAlphabet, length: temporalLength, scan: temporal(primitiveGYearMonth),
			parse: gValue(primitiveGYearMonth), seeds: []string{"2000-12", "-10000-01Z", "0001-09+14:00"},
		},
		{
			name: "gYear", alphabet: temporalAlphabet, length: temporalLength, scan: temporal(primitiveGYear),
			parse: gValue(primitiveGYear), seeds: []string{"2000", "-0001Z", "10000-14:00", "0000"},
		},
		{
			name: "gMonthDay", alphabet: temporalAlphabet, length: temporalLength, scan: temporal(primitiveGMonthDay),
			parse: gValue(primitiveGMonthDay), seeds: []string{"--02-29", "--04-30Z", "--12-31+14:00"},
		},
		{
			name: "gDay", alphabet: temporalAlphabet, length: temporalLength, scan: temporal(primitiveGDay),
			parse: gValue(primitiveGDay), seeds: []string{"---01", "---31Z", "---29-09:00"},
		},
		{
			name: "gMonth", alphabet: temporalAlphabet, length: temporalLength, scan: temporal(primitiveGMonth),
			parse: gValue(primitiveGMonth), seeds: []string{"--01", "--12Z", "--09+14:00"},
		},
		{
			name: "duration", alphabet: "-PTYMDHS.10", length: 6, scan: validateDurationLexical[[]byte],
			parse: func(s string) error { _, err := parseDurationLexical(s); return err },
			seeds: []string{"P1Y2M3DT4H5M6.7S", "-PT0.000S", "PT9223372036854775808S", "P1DT1H"},
		},
	}
}

// TestLexicalScannerAcceptsWhatTheParserParses holds the borrowed-text
// scanner of each temporal and duration lexical space to the typed parser:
// both accept the same text and reject the rest with one error. It reads
// every text up to a length from an alphabet that spells each
// space, and random edits of valid and boundary forms.
func TestLexicalScannerAcceptsWhatTheParserParses(t *testing.T) {
	const editsPerSeed = 20000
	for _, tc := range lexicalScannerCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			check := func(text []byte) {
				parseErr := tc.parse(string(text))
				if scanErr := tc.scan(text); !errors.Is(scanErr, parseErr) {
					t.Errorf("scan(%q) = %v, parse = %v", text, scanErr, parseErr)
				}
			}
			text := make([]byte, 0, tc.length)
			var extend func()
			extend = func() {
				check(text)
				if len(text) == cap(text) {
					return
				}
				for i := range len(tc.alphabet) {
					text = append(text, tc.alphabet[i])
					extend()
					text = text[:len(text)-1]
				}
			}
			extend()
			rng := rand.New(rand.NewPCG(1, 2))
			for _, seed := range tc.seeds {
				check([]byte(seed))
				for range editsPerSeed {
					check(editLexical(rng, []byte(seed), tc.alphabet))
				}
			}
		})
	}
}

func editLexical(rng *rand.Rand, text []byte, alphabet string) []byte {
	for range 1 + rng.IntN(3) {
		at := rng.IntN(len(text) + 1)
		c := alphabet[rng.IntN(len(alphabet))]
		switch rng.IntN(4) {
		case 0:
			if at < len(text) {
				text[at] = c
			}
		case 1:
			text = append(text[:at], append([]byte{c}, text[at:]...)...)
		case 2:
			if at < len(text) {
				text = append(text[:at], text[at+1:]...)
			}
		default:
			text = text[:at]
		}
	}
	return text
}
