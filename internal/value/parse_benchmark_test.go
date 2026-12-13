package value

import (
	"strings"
	"testing"
)

func BenchmarkParseDecimal(b *testing.B) {
	for b.Loop() {
		v, err := parseDecimalValue("+000000000123456789.0000000012300", builtinNoLexical)
		if err != nil {
			b.Fatal(err)
		}
		if got := v.canonicalText(); got != "123456789.00000000123" {
			b.Fatalf("canonical decimal = %q", got)
		}
	}
}

func BenchmarkParseXSDDate(b *testing.B) {
	for b.Loop() {
		if _, err := parseDateValue("12026-05-18+14:00"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseXSDDateTime(b *testing.B) {
	for b.Loop() {
		if _, err := parseDateTimeValue("-12026-05-18T23:59:59.123456789123+14:00"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseXSDTime(b *testing.B) {
	for b.Loop() {
		if _, _, err := parseTimeOnDay("23:59:59.123456789123-14:00"); err != nil {
			b.Fatal(err)
		}
	}
}

const longTokenPrefix = 4096

func BenchmarkLexicalTokenComparisons(b *testing.B) {
	for _, tc := range []struct {
		name, raw     string
		want, invalid bool
	}{
		{"BooleanBytesTrue", "true", true, false},
		{"BooleanBytesFalse", "false", false, false},
		{"BooleanBytesMalformed", "falsx", false, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			raw := []byte(tc.raw)
			b.ReportAllocs()
			for b.Loop() {
				got, err := ParseBooleanValue(raw)
				if got != tc.want || (err != nil) != tc.invalid {
					b.Fatalf("unexpected boolean result: %t,%v", got, err)
				}
			}
			if tc.invalid {
				b.ReportMetric(1, "errors/op")
			}
		})
	}
	for _, tc := range []struct {
		name, raw string
		invalid   bool
	}{
		{"FloatBytesINF", "INF", false},
		{"FloatBytesNegINF", "-INF", false},
		{"FloatBytesNaN", "NaN", false},
		{"FloatBytesFinite32", "1.234567E+10", false},
		{"FloatBytesFinite64", "-1.23456789012345E-20", false},
		{"FloatBytesMalformedShort", "INX", true},
		{"FloatBytesMalformedLong", strings.Repeat("1", longTokenPrefix) + "X", true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			raw := []byte(tc.raw)
			b.ReportAllocs()
			for b.Loop() {
				if err := validateFloatLexical(raw); (err != nil) != tc.invalid {
					b.Fatalf("unexpected float result: %v", err)
				}
			}
			if tc.invalid {
				b.ReportMetric(1, "errors/op")
			}
		})
	}
	b.Run("BooleanStringTokens", func(b *testing.B) {
		tokens := [...]string{"true", "false"}
		expected := [...]bool{true, false}
		i := 0
		b.ReportAllocs()
		for b.Loop() {
			got, err := ParseBooleanValue(tokens[i])
			if err != nil || got != expected[i] {
				b.Fatalf("unexpected boolean result: %t,%v", got, err)
			}
			i++
			if i == len(tokens) {
				i = 0
			}
		}
	})
	b.Run("FloatStringSpecials", func(b *testing.B) {
		tokens := [...]string{"INF", "-INF", "NaN"}
		i := 0
		b.ReportAllocs()
		for b.Loop() {
			if err := validateFloatLexical(tokens[i]); err != nil {
				b.Fatal(err)
			}
			i++
			if i == len(tokens) {
				i = 0
			}
		}
	})
}
