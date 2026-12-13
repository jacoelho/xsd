package lex

import (
	"strings"
	"testing"
)

func TestXMLWhitespaceHelpers(t *testing.T) {
	t.Parallel()

	if got := TrimXMLWhitespace("\t\r a \n"); got != "a" {
		t.Fatalf("TrimXMLWhitespace(string) = %q, want %q", got, "a")
	}
	if got := TrimXMLWhitespace("\u00a0a\u00a0"); got != "\u00a0a\u00a0" {
		t.Fatalf("TrimXMLWhitespace(string) = %q, want NBSPs preserved", got)
	}
	if got := string(TrimXMLWhitespace([]byte("\t\r a \n"))); got != "a" {
		t.Fatalf("TrimXMLWhitespace([]byte) = %q, want %q", got, "a")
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

func TestCollapseXMLWhitespaceAcrossLengths(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, 1, 60, 61, 62, 63, 64, 65, 4096} {
		prefix := strings.Repeat("x", n)
		for _, gap := range []string{" ", "\n", " \t\r ", strings.Repeat(" ", 64<<10)} {
			in := " \t" + prefix + "a" + gap + "β\n  c\r"
			if got := CollapseXMLWhitespace(in); got != prefix+"a β c" {
				t.Fatalf("prefix %d, gap %d: got %q", n, len(gap), got)
			}
		}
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

func BenchmarkXMLWhitespaceNormalizeReplaceASCII(b *testing.B) {
	in := "alpha\tbeta\ngamma\rdelta alpha\tbeta\ngamma\rdelta"
	for b.Loop() {
		xmlWhitespaceSink = ReplaceXMLWhitespace(in)
	}
}

func BenchmarkXMLWhitespaceNormalizeCollapseASCII(b *testing.B) {
	in := " \talpha  beta\ngamma\r delta \t alpha  beta\ngamma\r delta "
	for b.Loop() {
		xmlWhitespaceSink = CollapseXMLWhitespace(in)
	}
}

func BenchmarkXMLWhitespaceNormalizeCollapsePadded(b *testing.B) {
	in := "a" + strings.Repeat(" ", 64<<10) + "b"
	for b.Loop() {
		xmlWhitespaceSink = CollapseXMLWhitespace(in)
	}
}

func BenchmarkXMLWhitespaceNormalizeReplaceNoop(b *testing.B) {
	in := "alpha beta gamma delta"
	for b.Loop() {
		xmlWhitespaceSink = ReplaceXMLWhitespace(in)
	}
}

func BenchmarkXMLWhitespaceNormalizeCollapseNoop(b *testing.B) {
	in := "alpha beta gamma delta"
	for b.Loop() {
		xmlWhitespaceSink = CollapseXMLWhitespace(in)
	}
}

func BenchmarkXMLWhitespaceNormalizeReplaceUnicode(b *testing.B) {
	in := "alpha\tβeta\ngamma\rδelta alpha\tβeta\ngamma\rδelta"
	for b.Loop() {
		xmlWhitespaceSink = ReplaceXMLWhitespace(in)
	}
}

var xmlWhitespaceSink string
