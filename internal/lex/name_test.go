package lex

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNameTerminatorsAcrossByteRange(t *testing.T) {
	t.Parallel()
	for i := range 256 {
		b := byte(i)
		want := strings.IndexByte(" \t\n\r/>=", b) >= 0
		if got := IsNameTerminator(b); got != want {
			t.Errorf("IsNameTerminator(0x%02x) = %v, want %v", b, got, want)
		}
	}
}

func TestStringNameValidatorsRejectMalformedUTF8(t *testing.T) {
	t.Parallel()
	malformed := string([]byte{'n', 0xff})
	if IsXMLName(malformed) {
		t.Fatal("IsXMLName accepted malformed UTF-8")
	}
	if IsNCName(malformed) {
		t.Fatal("IsNCName accepted malformed UTF-8")
	}
	if IsNMTOKEN(malformed) {
		t.Fatal("IsNMTOKEN accepted malformed UTF-8")
	}
	if _, ok := SplitQName(malformed); ok {
		t.Fatal("SplitQName accepted malformed UTF-8")
	}

	validReplacement := "n\uFFFD"
	if !IsXMLName(validReplacement) || !IsNCName(validReplacement) || !IsNMTOKEN(validReplacement) {
		t.Fatal("name validators rejected an encoded U+FFFD")
	}
}

func TestXMLNameBytesAcceptUnicodeNames(t *testing.T) {
	t.Parallel()

	if !IsXMLName("é:name") {
		t.Fatal("IsXMLName rejected unicode XML name")
	}
	if !IsNCNameBytes([]byte("é_name")) {
		t.Fatal("IsNCNameBytes rejected unicode NCName")
	}
	if IsNCNameBytes([]byte("é:name")) {
		t.Fatal("IsNCNameBytes accepted colon")
	}
	if !IsNMTOKENBytes([]byte("é.name")) {
		t.Fatal("IsNMTOKENBytes rejected unicode token")
	}
}

func TestXMLNameRangesMatchNamePredicates(t *testing.T) {
	inRanges := func(ranges []RuneRange, r rune) bool {
		for _, rr := range ranges {
			if r >= rr.Lo && r <= rr.Hi {
				return true
			}
		}
		return false
	}
	start, name := XMLNameStartCharRanges(), XMLNameCharRanges()
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if got, want := inRanges(start, r), isXMLNameStartChar(r); got != want {
			t.Fatalf("XMLNameStartCharRanges contains %U = %v, isXMLNameStartChar = %v", r, got, want)
		}
		if got, want := inRanges(name, r), isXMLNameChar(r); got != want {
			t.Fatalf("XMLNameCharRanges contains %U = %v, isXMLNameChar = %v", r, got, want)
		}
	}
}

func TestASCIIXMLNamePredicatesAcrossByteRange(t *testing.T) {
	t.Parallel()
	const nameStart = ":_ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	const nameChar = nameStart + "-.0123456789"
	for i := range 256 {
		b := byte(i)
		if got, want := isASCIIXMLNameStart(b), strings.IndexByte(nameStart, b) >= 0; got != want {
			t.Errorf("isASCIIXMLNameStart(0x%02x) = %v, want %v", b, got, want)
		}
		if got, want := IsASCIIXMLNameChar(b), strings.IndexByte(nameChar, b) >= 0; got != want {
			t.Errorf("IsASCIIXMLNameChar(0x%02x) = %v, want %v", b, got, want)
		}
	}
}

func TestNMTOKENValidatorsAcceptOnlyXMLNameCharacters(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want bool
	}{
		{in: "", want: false},
		{in: "-1.:_a", want: true},
		{in: "é.name", want: true},
		{in: "a b", want: false},
		{in: "a<", want: false},
		{in: "a/", want: false},
		{in: "é b", want: false},
		{in: "é×", want: false},
		{in: "a\u00d7", want: false},
		{in: "é\xff", want: false},
		{in: "a\xc3", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			if got := IsNMTOKENBytes([]byte(tt.in)); got != tt.want {
				t.Errorf("IsNMTOKENBytes(%q) = %v, want %v", tt.in, got, tt.want)
			}
			if got := IsNMTOKEN(tt.in); got != tt.want {
				t.Errorf("IsNMTOKEN(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func BenchmarkNameBytes(b *testing.B) {
	for _, bench := range []struct {
		name  string
		input string
		valid func([]byte) bool
	}{
		{name: "NCNameASCII", input: "purchaseOrder-2026.07", valid: IsNCNameBytes},
		{name: "NCNameShortASCII", input: "id", valid: IsNCNameBytes},
		{name: "XMLNameASCIIColon", input: "po:purchaseOrder-2026", valid: IsXMLNameBytes},
		{name: "NCNameNonASCII", input: "commande-été-2026", valid: IsNCNameBytes},
	} {
		b.Run(bench.name, func(b *testing.B) {
			input := []byte(bench.input)
			for b.Loop() {
				nameBytesSink = bench.valid(input)
			}
		})
	}
}

var nameBytesSink bool
