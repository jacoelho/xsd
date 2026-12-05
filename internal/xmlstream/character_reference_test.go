package xmlstream

import (
	"strings"
	"testing"
)

func TestCharacterReferencesDecodeToTheCharProduction(t *testing.T) {
	t.Parallel()
	zeros := strings.Repeat("0", 40)
	tests := []struct {
		name string
		body string
		want rune
		ok   bool
	}{
		{name: "decimal", body: "#65", want: 'A', ok: true},
		{name: "hexadecimal upper digits", body: "#x1F642", want: 0x1F642, ok: true},
		{name: "hexadecimal lower digits", body: "#x1f642", want: 0x1F642, ok: true},
		{name: "tab", body: "#9", want: '\t', ok: true},
		{name: "line feed", body: "#xA", want: '\n', ok: true},
		{name: "carriage return", body: "#xD", want: '\r', ok: true},
		{name: "first character after the controls", body: "#x20", want: ' ', ok: true},
		{name: "last character before the surrogates", body: "#xD7FF", want: 0xD7FF, ok: true},
		{name: "first character after the surrogates", body: "#xE000", want: 0xE000, ok: true},
		{name: "last character of the basic plane", body: "#xFFFD", want: 0xFFFD, ok: true},
		{name: "first supplementary character", body: "#x10000", want: 0x10000, ok: true},
		{name: "last character", body: "#x10FFFF", want: 0x10FFFF, ok: true},
		{name: "last character in decimal", body: "#1114111", want: 0x10FFFF, ok: true},
		{name: "decimal with leading zeros", body: "#" + zeros + "65", want: 'A', ok: true},
		{name: "hexadecimal with leading zeros", body: "#x" + zeros + "41", want: 'A', ok: true},
		{name: "null", body: "#0"},
		{name: "control below tab", body: "#x8"},
		{name: "control between line feed and carriage return", body: "#xB"},
		{name: "control below space", body: "#x1F"},
		{name: "first surrogate", body: "#xD800"},
		{name: "last surrogate", body: "#xDFFF"},
		{name: "FFFE", body: "#xFFFE"},
		{name: "FFFF", body: "#xFFFF"},
		{name: "past the last character", body: "#x110000"},
		{name: "past the last character in decimal", body: "#1114112"},
		{name: "more digits than any integer holds", body: "#" + strings.Repeat("9", 40)},
		{name: "no digits", body: "#"},
		{name: "no hexadecimal digits", body: "#x"},
		{name: "upper case x", body: "#X41"},
		{name: "hexadecimal digit in a decimal reference", body: "#4a"},
		{name: "letter past f", body: "#x4G"},
		{name: "sign", body: "#+65"},
		{name: "space", body: "# 65"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			want := ""
			if tt.ok {
				want = string(tt.want)
			}
			decoded, err := DecodeReference(tt.body)
			if (err == nil) != tt.ok || decoded != tt.want {
				t.Errorf("DecodeReference(%q) = %q, %v; want %q, valid %v", tt.body, decoded, err, tt.want, tt.ok)
			}
			if _, unsupported := UnsupportedFeatureOf(err); unsupported {
				t.Errorf("DecodeReference(%q) error = %v, want a malformed reference", tt.body, err)
			}
			text, err := referenceInText(tt.body)
			if (err == nil) != tt.ok || text != want {
				t.Errorf("reference in text = %q, %v; want %q, valid %v", text, err, want, tt.ok)
			}
			value, err := referenceInAttribute(tt.body, Config{})
			if (err == nil) != tt.ok || value != want {
				t.Errorf("reference in attribute = %q, %v; want %q, valid %v", value, err, want, tt.ok)
			}
			if _, err := referenceInAttribute(tt.body, Config{SkipOrdinaryAttrValues: true}); (err == nil) != tt.ok {
				t.Errorf("reference in a skipped attribute value: error %v, want valid %v", err, tt.ok)
			}
		})
	}
}

func referenceInText(body string) (string, error) {
	var reader Reader
	defer reader.Detach()
	if err := reader.Reset(strings.NewReader("<r>&"+body+";</r>"), Config{}); err != nil {
		return "", err
	}
	if _, err := reader.Next(); err != nil {
		return "", err
	}
	if _, _, err := reader.Start(); err != nil {
		return "", err
	}
	tok, err := reader.Next()
	if err != nil {
		return "", err
	}
	return string(tok.Data), nil
}

// referenceInAttribute returns the attribute value the reader decodes, or ""
// when config skips ordinary attribute values.
func referenceInAttribute(body string, config Config) (string, error) {
	var reader Reader
	defer reader.Detach()
	if err := reader.Reset(strings.NewReader(`<r a="&`+body+`;"/>`), config); err != nil {
		return "", err
	}
	tok, err := reader.Next()
	if err != nil || config.SkipOrdinaryAttrValues {
		return "", err
	}
	return reader.AttrValue(&tok.Start.Attr[0])
}

func TestDecodeReferenceDoesNotAllocate(t *testing.T) {
	for _, body := range []string{"amp", "#10", "#x" + strings.Repeat("0", 40) + "41"} {
		if allocs := testing.AllocsPerRun(100, func() {
			if _, err := DecodeReference(body); err != nil {
				t.Fatal(err)
			}
		}); allocs != 0 {
			t.Errorf("DecodeReference(%q) allocations = %g, want 0", body, allocs)
		}
	}
}

func TestParserRejectsEmptyEntityReference(t *testing.T) {
	var parser parserTestHarness
	if err := parser.reset(strings.NewReader(`<r>&;</r>`), Config{}); err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	defer parser.detach()

	if _, err := parser.next(); err != nil {
		t.Fatalf("parser.next() start error = %v", err)
	}
	if _, err := parser.next(); err == nil {
		t.Fatal("parser.next() accepted empty entity reference")
	}
}
