package diagnostictext_test

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/diagnostictext"
)

func TestQuote(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"", `""`},
		{"\"\\\n\t\x00", `"\"\\\n\t\x00"`},
		{strings.Repeat("a", 128), `"` + strings.Repeat("a", 128) + `"`},
		{strings.Repeat("a", 127) + "éx", `"` + strings.Repeat("a", 127) + `"...`},
		{"\xff", `"\xff"`},
		{strings.Repeat("a", 128) + "\x80", `"` + strings.Repeat("a", 128) + `"...`},
		{"a" + strings.Repeat("\x80", 200), `"a` + strings.Repeat(`\x80`, 127) + `"...`},
	} {
		if got := diagnostictext.Quote(test.input); got != test.want {
			t.Errorf("Quote(%q) = %q, want %q", test.input, got, test.want)
		}
		raw := []byte(test.input)
		got := diagnostictext.Quote(raw)
		clear(raw)
		if got != test.want {
			t.Errorf("Quote(bytes of %q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestExpandedName(t *testing.T) {
	for _, test := range []struct{ namespace, local, want string }{
		{"", "child", `"child"`},
		{"urn:one", "child", `"{urn:one}child"`},
		{strings.Repeat("a", 127) + "é", "child", `"{` + strings.Repeat("a", 127) + `...}child"`},
		{"urn:one", strings.Repeat("b", 127) + "é", `"{urn:one}` + strings.Repeat("b", 127) + `"...`},
	} {
		if got := diagnostictext.ExpandedName(test.namespace, test.local); got != test.want {
			t.Errorf("ExpandedName() = %q, want %q", got, test.want)
		}
	}
}

func TestQuoteParts(t *testing.T) {
	for _, test := range []struct {
		name  string
		parts []string
		want  string
	}{
		{"no parts", nil, `""`},
		{"escaped across parts", []string{"p", ":", "a\"b\n"}, `"p:a\"b\n"`},
		{
			"exactly the bound",
			[]string{strings.Repeat("a", 100), ":", strings.Repeat("b", 27)},
			`"` + strings.Repeat("a", 100) + ":" + strings.Repeat("b", 27) + `"`,
		},
		{
			"one byte over the bound",
			[]string{strings.Repeat("a", 100), ":", strings.Repeat("b", 28)},
			`"` + strings.Repeat("a", 100) + ":" + strings.Repeat("b", 27) + `"...`,
		},
		{
			"one part over the bound",
			[]string{strings.Repeat("a", 129)},
			`"` + strings.Repeat("a", 128) + `"...`,
		},
		{
			"bound reached before the last part",
			[]string{strings.Repeat("a", 128), "b", "c"},
			`"` + strings.Repeat("a", 128) + `"...`,
		},
		{
			"multi-byte character ends at the bound",
			[]string{strings.Repeat("a", 126), "é"},
			`"` + strings.Repeat("a", 126) + `é"`,
		},
		{
			"multi-byte character straddles the cut",
			[]string{strings.Repeat("a", 127), "éx"},
			`"` + strings.Repeat("a", 127) + `"...`,
		},
		{
			"three-byte character straddles the cut",
			[]string{strings.Repeat("a", 127), "€x"},
			`"` + strings.Repeat("a", 127) + `"...`,
		},
		{
			"four-byte character straddles the cut",
			[]string{strings.Repeat("a", 126), "\U0001F600"},
			`"` + strings.Repeat("a", 126) + `"...`,
		},
		{
			"multi-byte character straddles two parts at the cut",
			[]string{strings.Repeat("a", 127) + "\xc3", "\xa9"},
			`"` + strings.Repeat("a", 127) + `"...`,
		},
	} {
		if got := diagnostictext.QuoteParts(test.parts...); got != test.want {
			t.Errorf("%s: QuoteParts() = %s, want %s", test.name, got, test.want)
		}
	}
}

func TestQuotePartsMatchesQuoteOfTheConcatenation(t *testing.T) {
	alphabet := []string{"a", "é", "€", "\U0001F600", "\xff", "\n", ":"}
	rng := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // Deterministic test input, not security-sensitive.
	for range 2000 {
		parts := make([]string, rng.IntN(4))
		for i := range parts {
			var part strings.Builder
			for range rng.IntN(80) {
				part.WriteString(alphabet[rng.IntN(len(alphabet))])
			}
			parts[i] = part.String()
		}
		joined := strings.Join(parts, "")
		if got, want := diagnostictext.QuoteParts(parts...), diagnostictext.Quote(joined); got != want {
			t.Fatalf("QuoteParts(%q) = %s, want %s", parts, got, want)
		}
	}
}

func TestAppendEscaped(t *testing.T) {
	for _, test := range []struct{ name, input, want string }{
		{"empty", "", ""},
		{"exactly the bound", strings.Repeat("a", 128), strings.Repeat("a", 128)},
		{"multi-byte rune straddles the cut", strings.Repeat("a", 127) + "éx", strings.Repeat("a", 127) + "..."},
		{"backslash", `a\b`, `a\\b`},
		{"line feed", "a\nb", `a\nb`},
		{"line separator", "a\u2028b", `a\u2028b`},
		{"non-printable above U+FFFF", "a\U000E0001b", `a\U000e0001b`},
		{"invalid byte", "a\xffb", `a\xffb`},
		{"double quote", `a"b`, `a"b`},
		{"maximal expansion", strings.Repeat("\x01", 128), strings.Repeat(`\x01`, 128)},
		{"over the bound", strings.Repeat("a", 129), strings.Repeat("a", 128) + "..."},
		{"invalid bytes across the cut", "a" + strings.Repeat("\x80", 200), "a" + strings.Repeat(`\x80`, 127) + "..."},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := diagnostictext.AppendEscaped([]byte("prefix:"), test.input)
			if string(got) != "prefix:"+test.want {
				t.Fatalf("AppendEscaped() = %q, want %q", got, "prefix:"+test.want)
			}
			if !utf8.Valid(got) {
				t.Fatalf("AppendEscaped() = %q, not valid UTF-8", got)
			}
		})
	}
}

func TestAppendEscapedMatchesQuote(t *testing.T) {
	alphabet := []string{"a", "\\", "\n", "\t", "\x00", "\x01", "\u00e9", "\u2028", "\U000E0001", "\xff", " ", "\x7f"}
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // Deterministic test input, not security-sensitive.
	for range 2000 {
		var input strings.Builder
		for range rng.IntN(200) {
			input.WriteString(alphabet[rng.IntN(len(alphabet))])
		}
		text := input.String()
		got := string(diagnostictext.AppendEscaped(nil, text))
		quoted := diagnostictext.Quote(text)
		want, omitted := quoted, ""
		if i := strings.LastIndexByte(quoted, '"'); i >= 0 {
			want, omitted = quoted[:i+1], quoted[i+1:]
		}
		want = want[1:len(want)-1] + omitted
		if got != want {
			t.Fatalf("AppendEscaped(%q) = %q, want %q", text, got, want)
		}
		if len(got) > 4*128+3 || !utf8.ValidString(got) {
			t.Fatalf("AppendEscaped(%q) = %q, over the bound or invalid UTF-8", text, got)
		}
	}
}

func TestExpandedNameAllocatesOnlyTheQuotedTextAndItsResult(t *testing.T) {
	namespace, local := "urn:example:orders:2026:purchase", "shippingAddressLine"
	allocations := testing.AllocsPerRun(100, func() {
		_ = diagnostictext.ExpandedName(namespace, local)
	})
	if allocations > 2 {
		t.Fatalf("ExpandedName allocations = %v, want at most 2", allocations)
	}
}
