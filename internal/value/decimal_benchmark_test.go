package value

import (
	"strings"
	"testing"
)

func BenchmarkCanonicalMagnitude(b *testing.B) {
	parse := func(tb testing.TB, lexical string) decimalValue {
		tb.Helper()
		got, err := parseDecimalValue(lexical, builtinNoLexical)
		if err != nil {
			tb.Fatal(err)
		}
		return got
	}
	prefix := strings.Repeat("7", 1024)
	for _, test := range []struct {
		name, left, right string
		want              int
	}{
		{"CompareShortNegative", "-1", "-2", 1},
		{"CompareSignedZero", "-000.0000", "0", 0},
		{"CompareLongIntegerPrefix", prefix + "8", prefix + "9", -1},
	} {
		b.Run(test.name, func(b *testing.B) {
			left, right := parse(b, test.left), parse(b, test.right)
			if test.name == "CompareSignedZero" {
				right = decimalValue{}
			}
			if test.name == "CompareLongIntegerPrefix" && compareDecimalValues(parse(b, "-"+prefix+"8"), parse(b, "-"+prefix+"9")) != 1 {
				b.Fatal("negative long-prefix order")
			}
			for b.Loop() {
				if compareDecimalValues(left, right) != test.want {
					b.Fatal("decimal order")
				}
			}
		})
	}
	for _, test := range []struct {
		name, lexical, canonical, integer string
		negative                          bool
	}{
		{"ParseSignedZero", "-000.0000", "0.0", "", false},
		{"ParsePaddedNegativeInteger", "-" + strings.Repeat("0", 1024) + "1", "-1.0", "-1", true},
	} {
		b.Run(test.name, func(b *testing.B) {
			var got decimalValue
			var err error
			for b.Loop() {
				got, err = parseDecimalValue(test.lexical, builtinNoLexical)
				if err != nil {
					b.Fatal(err)
				}
			}
			if got.negative != test.negative || got.canonicalText() != test.canonical || test.integer != "" && got.integerCanonicalText() != test.integer {
				b.Fatal("parsed projections")
			}
		})
	}
	b.Run("CanonicalNegativeFraction", func(b *testing.B) {
		got := parse(b, "-.5000")
		for b.Loop() {
			if got.canonicalText() != "-0.5" {
				b.Fatal("fraction canonicalization")
			}
		}
	})
}
