package xsdregex

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkBitsetMatch(b *testing.B) {
	for _, shape := range []struct {
		name, pattern, unit, suffix string
	}{
		{"sparse", `(ab|ac)*z`, "ab", "z"},
		{"dense", `(a|aa|aaa|aaaa|aaaaa|aaaaaa)*b`, "a", "b"},
		{"ranges", `([a-fA-F0-9]|[0-9])+z`, "b7C0", "z"},
	} {
		for _, length := range []int{16, 4096} {
			b.Run(fmt.Sprintf("%s/%d", shape.name, length), func(b *testing.B) {
				pattern := mustCompileWithoutDFA(b, shape.pattern)
				if pattern.mode != modeBitset {
					b.Fatal("benchmark requires the general bitset NFA")
				}
				input := []byte(strings.Repeat(shape.unit, length/len(shape.unit)) + shape.suffix)
				b.Run("bytes", func(b *testing.B) {
					var scratch Scratch
					b.ReportAllocs()
					b.SetBytes(int64(len(input)))
					for b.Loop() {
						matched, _, err := pattern.Match(input, unlimitedWork, &scratch)
						if err != nil || !matched {
							b.Fatalf("match = %v, %v", matched, err)
						}
					}
				})
			})
		}
	}
}

func BenchmarkBitsetMatchUnicode(b *testing.B) {
	pattern := mustCompileWithoutDFA(b, `(a|aa|é)*b`)
	if pattern.mode != modeBitset {
		b.Fatal("benchmark requires the general bitset NFA")
	}
	input := []byte(strings.Repeat("éa", 512) + "b")
	b.Run("bytes", func(b *testing.B) {
		var scratch Scratch
		b.ReportAllocs()
		b.SetBytes(int64(len(input)))
		for b.Loop() {
			matched, _, err := pattern.Match(input, unlimitedWork, &scratch)
			if err != nil || !matched {
				b.Fatalf("match = %v, %v", matched, err)
			}
		}
	})
}
