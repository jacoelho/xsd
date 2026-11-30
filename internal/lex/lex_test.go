package lex

import (
	"slices"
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

func TestXMLWhitespaceHelpers(t *testing.T) {
	t.Parallel()

	if got := TrimXMLWhitespaceString("\t\r a \n"); got != "a" {
		t.Fatalf("TrimXMLWhitespaceString() = %q, want %q", got, "a")
	}
	if got := TrimXMLWhitespaceString("\u00a0a\u00a0"); got != "\u00a0a\u00a0" {
		t.Fatalf("TrimXMLWhitespaceString() = %q, want NBSPs preserved", got)
	}
	if got := string(TrimXMLWhitespaceBytes([]byte("\t\r a \n"))); got != "a" {
		t.Fatalf("TrimXMLWhitespaceBytes() = %q, want %q", got, "a")
	}
	byteTests := []struct {
		name string
		in   []byte
		want bool
	}{
		{name: "empty", in: nil, want: true},
		{name: "xml whitespace", in: []byte(" \t\r\n"), want: true},
		{name: "text", in: []byte(" a "), want: false},
		{name: "unicode space", in: []byte("\u00a0"), want: false},
	}
	for _, tt := range byteTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := IsXMLWhitespaceBytes(tt.in); got != tt.want {
				t.Fatalf("IsXMLWhitespaceBytes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestXMLFieldSplittersSplitOnXMLWhitespace(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		in   string
		want []string
	}{
		{name: "empty"},
		{name: "only whitespace", in: " \t\r\n"},
		{name: "one field", in: "a", want: []string{"a"}},
		{name: "each whitespace character", in: " \ta\nb\rc ", want: []string{"a", "b", "c"}},
		{name: "whitespace run", in: "ab \t\n cd", want: []string{"ab", "cd"}},
		{name: "unicode space is field text", in: "a\u00a0b c", want: []string{"a\u00a0b", "c"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := slices.Collect(XMLFieldsSeq(tt.in)); !slices.Equal(got, tt.want) {
				t.Errorf("XMLFieldsSeq(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if got := XMLFieldCount(tt.in); got != len(tt.want) {
				t.Errorf("XMLFieldCount(%q) = %d, want %d", tt.in, got, len(tt.want))
			}
			var fromString, fromBytes []string
			for start := 0; ; {
				field, next, ok := NextXMLField(tt.in, start)
				if !ok {
					break
				}
				fromString = append(fromString, field)
				start = next
			}
			for start := 0; ; {
				field, next, ok := NextXMLField([]byte(tt.in), start)
				if !ok {
					break
				}
				fromBytes = append(fromBytes, string(field))
				start = next
			}
			if !slices.Equal(fromString, tt.want) || !slices.Equal(fromBytes, tt.want) {
				t.Errorf("NextXMLField(%q) fields = %q from a string, %q from bytes, want %q", tt.in, fromString, fromBytes, tt.want)
			}
		})
	}
}

func TestXMLWhitespaceNormalization(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		in       string
		replace  string
		collapse string
	}{
		{name: "plain", in: "abc", replace: "abc", collapse: "abc"},
		{name: "replace", in: "a\tb\nc\rd", replace: "a b c d", collapse: "a b c d"},
		{name: "collapse", in: " \ta  b\n ", replace: "  a  b  ", collapse: "a b"},
		{name: "unicode space", in: "a\u00a0 b", replace: "a\u00a0 b", collapse: "a\u00a0 b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := ReplaceXMLWhitespace(tt.in); got != tt.replace {
				t.Fatalf("ReplaceXMLWhitespace() = %q, want %q", got, tt.replace)
			}
			if got := CollapseXMLWhitespace(tt.in); got != tt.collapse {
				t.Fatalf("CollapseXMLWhitespace() = %q, want %q", got, tt.collapse)
			}
		})
	}
}

func TestSplitQName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		in     string
		prefix string
		local  string
		ok     bool
	}{
		{name: "local", in: "row", local: "row", ok: true},
		{name: "prefixed", in: "xs:int", prefix: "xs", local: "int", ok: true},
		{name: "unicode", in: "\u00e9:name", prefix: "\u00e9", local: "name", ok: true},
		{name: "empty"},
		{name: "leading_colon", in: ":bad"},
		{name: "trailing_colon", in: "bad:"},
		{name: "duplicate_colon", in: "a:b:c"},
		{name: "invalid_char", in: "bad@name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			name, ok := SplitQName(tt.in)
			if ok != tt.ok {
				t.Fatalf("SplitQName(%q) ok = %v, want %v", tt.in, ok, tt.ok)
			}
			if name.Prefix != tt.prefix || name.Local != tt.local {
				t.Fatalf("SplitQName(%q) = (%q, %q), want (%q, %q)", tt.in, name.Prefix, name.Local, tt.prefix, tt.local)
			}
		})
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

func TestIsLanguage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want bool
	}{
		{in: "en", want: true},
		{in: "en-US", want: true},
		{in: "x-private", want: true},
		{in: "", want: false},
		{in: " ", want: false},
		{in: "en-", want: false},
		{in: "1-en", want: false},
		{in: "abcdefghi", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()

			if got := IsLanguage(tt.in); got != tt.want {
				t.Fatalf("IsLanguage(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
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

var collapsedSink string

func TestCollapseXMLWhitespaceDoesNotCopyCollapsedInput(t *testing.T) {
	for _, in := range []string{"a b", "a b c", "a\u00a0 b"} {
		allocs := testing.AllocsPerRun(10, func() {
			collapsedSink = CollapseXMLWhitespace(in)
		})
		if allocs != 0 || collapsedSink != in {
			t.Fatalf("CollapseXMLWhitespace(%q) = %q with %v allocations, want the input with 0", in, collapsedSink, allocs)
		}
	}
}
