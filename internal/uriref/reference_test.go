package uriref

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParseAndEscape(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		raw     string
		escaped string
		valid   bool
		length  int
	}{
		{name: "empty", valid: true},
		{name: "absolute", raw: "https://example.test/a%20b", escaped: "https://example.test/a%20b", valid: true, length: 26},
		{name: "space", raw: "a b", escaped: "a%20b", valid: true, length: 3},
		{name: "caret", raw: "a^b", escaped: "a%5Eb", valid: true, length: 3},
		{name: "backslash", raw: `a\b`, escaped: "a%5Cb", valid: true, length: 3},
		{name: "del", raw: "a\x7fb", escaped: "a%7Fb", valid: true, length: 3},
		{name: "unicode", raw: "a/\u2603", escaped: "a/%E2%98%83", valid: true, length: 3},
		{name: "relative colon after slash", raw: "./a:", escaped: "./a:", valid: true, length: 4},
		{name: "numeric IPv6 port", raw: "http://[::1]:80/", escaped: "http://[::1]:80/", valid: true, length: 16},
		{name: "nondigit IPv6 port", raw: "http://[::1]:x/"},
		{name: "valid IPv6", raw: "http://[::1]/", escaped: "http://[::1]/", valid: true, length: 13},
		{name: "valid IPv6 eight explicit groups", raw: "http://[1:2:3:4:5:6:7:8]/", escaped: "http://[1:2:3:4:5:6:7:8]/", valid: true, length: 25},
		{name: "leading compressed IPv6 cannot omit zero groups", raw: "http://[::1:2:3:4:5:6:7:8]/"},
		{name: "inner compressed IPv6 cannot omit zero groups", raw: "http://[1:2:3:4::5:6:7:8]/"},
		{name: "valid IPv6 with embedded IPv4", raw: "http://[1:2:3:4:5:6:1.2.3.4]/", escaped: "http://[1:2:3:4:5:6:1.2.3.4]/", valid: true, length: 29},
		{name: "IPv6 with embedded IPv4 cannot exceed eight groups", raw: "http://[1:2:3:4:5:6:7:1.2.3.4]/"},
		{name: "compressed IPv6 cannot omit zero groups", raw: "http://[1:2:3:4:5:6:7:8::]/"},
		{name: "empty authority with path", raw: "///", escaped: "///", valid: true, length: 3},
		{name: "empty authority with query", raw: "//?q", escaped: "//?q", valid: true, length: 4},
		{name: "bare empty authority", raw: "//", escaped: "//", valid: true, length: 2},
		{name: "bare absolute empty authority", raw: "foo://", escaped: "foo://", valid: true, length: 6},
		{name: "leading colon", raw: ":a"},
		{name: "empty opaque part", raw: "a:"},
		{name: "scheme with plus, minus and dot", raw: "a+b-c.d:x", escaped: "a+b-c.d:x", valid: true, length: 9},
		{name: "scheme starting with a digit", raw: "1a:b"},
		{name: "query-only opaque part", raw: "a:?q", escaped: "a:?q", valid: true, length: 4},
		{name: "empty opaque part before a fragment", raw: "a:#f"},
		{name: "bracket inside an opaque part", raw: "urn:a[b", escaped: "urn:a[b", valid: true, length: 7},
		{name: "opaque part starting with a left bracket", raw: "urn:[a"},
		{name: "opaque part starting with a right bracket", raw: "urn:]a"},
		{name: "bracket in a query", raw: "a?b[c", escaped: "a?b[c", valid: true, length: 5},
		{name: "bad escape in a query", raw: "a?%zz"},
		{name: "truncated escape in a fragment", raw: "a#%4"},
		{name: "bracket in a relative first segment", raw: "a[b"},
		{name: "right bracket in a relative first segment", raw: "a]b/c"},
		{name: "bracket in a later relative segment", raw: "a/b[c"},
		{name: "bracket in an absolute path", raw: "/a[b"},
		{name: "bracket in a scheme absolute path", raw: "file:/a]b"},
		{name: "bracket in a path after an authority", raw: "http://h/a[b"},
		{name: "IP literal without a right bracket", raw: "http://[::1/"},
		{name: "IP literal with reversed brackets", raw: "http://]::1[/"},
		{name: "IP literal with two left brackets", raw: "http://[[::1]/"},
		{name: "IP literal with two right brackets", raw: "http://[::1]]/"},
		{name: "authority with only a right bracket", raw: "http://a]/"},
		{name: "userinfo before an IP literal", raw: "http://user;x@[::1]/", escaped: "http://user;x@[::1]/", valid: true, length: 20},
		{name: "host before an IP literal", raw: "http://x[::1]/"},
		{name: "host between userinfo and an IP literal", raw: "http://user@x[::1]/"},
		{name: "at sign inside userinfo before an IP literal", raw: "http://u@v@[::1]/"},
		{name: "nondigit after an IP literal", raw: "http://[::1]x/"},
		{name: "IPv6 group of five digits", raw: "http://[12345::1]/"},
		{name: "IPv6 group with a nonhex digit", raw: "http://[g::1]/"},
		{name: "IPv6 empty group after compression", raw: "http://[1:::2]/"},
		{name: "IPv6 empty final group", raw: "http://[1:2:3:4:5:6:7:]/"},
		{name: "IPv6 colon after eight groups", raw: "http://[1:2:3:4:5:6:7:8:]/"},
		{name: "IPv6 colon after the groups that follow compression", raw: "http://[1::2:]/"},
		{name: "IPv6 colon before the groups that precede compression", raw: "http://[:1::2]/"},
		{name: "IPv6 colon after embedded IPv4", raw: "http://[::1.2.3.4:]/"},
		{name: "IPv6 seven groups before compression", raw: "http://[1:2:3:4:5:6:7::]/", escaped: "http://[1:2:3:4:5:6:7::]/", valid: true, length: 25},
		{name: "embedded IPv4 maximum octets", raw: "http://[::255.255.255.255]/", escaped: "http://[::255.255.255.255]/", valid: true, length: 27},
		{name: "embedded IPv4 with three parts", raw: "http://[::1.2.3]/"},
		{name: "embedded IPv4 with five parts", raw: "http://[::1.2.3.4.5]/"},
		{name: "embedded IPv4 octet above 255", raw: "http://[::256.1.1.1]/"},
		{name: "embedded IPv4 octets with leading zeros", raw: "http://[::001.01.1.1]/", escaped: "http://[::001.01.1.1]/", valid: true, length: 22},
		{name: "unbracketed host with an octet above 255 is a reg_name", raw: "http://256.1.1.1/", escaped: "http://256.1.1.1/", valid: true, length: 17},
		{name: "embedded IPv4 octet of four digits", raw: "http://[::1234.1.1.1]/"},
		{name: "embedded IPv4 octet of four digits with leading zeros", raw: "http://[::0001.1.1.1]/"},
		{name: "embedded IPv4 trailing dot", raw: "http://[::1.2.3.]/"},
		{name: "embedded IPv4 empty part", raw: "http://[::1..2.3]/"},
		{name: "embedded IPv4 leading dot", raw: "http://[::.1.2.3]/"},
		{name: "embedded IPv4 nondigit", raw: "http://[::1.2.3.a]/"},
		{name: "embedded IPv4 before compression", raw: "http://[1.2.3.4::]/"},
		{name: "embedded IPv4 before a final group", raw: "http://[::1.2.3.4:1]/"},
		{name: "bad escape", raw: "%xz"},
		{name: "duplicate fragment", raw: "a#b#c"},
		{name: "invalid IPv6", raw: "http://[bad]/"},
		{name: "bracketed IPv4", raw: "http://[127.0.0.1]/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			characters, err := Check(tt.raw)
			byteCharacters, byteErr := Check([]byte(tt.raw))
			if (err == nil) != tt.valid || (byteErr == nil) != tt.valid {
				t.Fatalf("Check(%q) = %d, %v; bytes = %d, %v; valid %v", tt.raw, characters, err, byteCharacters, byteErr, tt.valid)
			}
			if !tt.valid {
				_, parseErr := Parse(tt.raw)
				if !errors.Is(err, errInvalid) || !errors.Is(byteErr, errInvalid) || !errors.Is(parseErr, errInvalid) {
					t.Fatalf("invalid URI %q: Check=%v, bytes=%v, Parse=%v; want ErrInvalid", tt.raw, err, byteErr, parseErr)
				}
				return
			}
			if characters != tt.length || byteCharacters != tt.length {
				t.Fatalf("Check(%q) characters = %d/%d, want %d", tt.raw, characters, byteCharacters, tt.length)
			}
			ref, err := Parse(tt.raw)
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", tt.raw, err)
			}
			escaped := string(AppendEscaped(nil, ref.Raw()))
			if ref.Raw() != tt.raw || escaped != tt.escaped || ref.EscapedLen() != len(tt.escaped) {
				t.Fatalf("Parse(%q) = raw %q escaped %q of %d bytes, want %q/%q", tt.raw, ref.Raw(), escaped, ref.EscapedLen(), tt.raw, tt.escaped)
			}
		})
	}
	for _, invalidUTF8 := range [][]byte{
		{'a', 0xff},
		{'a', 0xe2, 0x98, 'A'},
		{'a', 0xf0, 0x9f, 0x98, 'A'},
		{'a', 0xe2, 0x98},
	} {
		if _, err := Check(invalidUTF8); !errors.Is(err, errInvalid) {
			t.Errorf("Check(% x) error = %v, want ErrInvalid", invalidUTF8, err)
		}
		if _, err := Parse(string(invalidUTF8)); !errors.Is(err, errInvalid) {
			t.Errorf("Parse(% x) error = %v, want ErrInvalid", invalidUTF8, err)
		}
	}
}

func TestCheckAndParseAdmitExactlyWellFormedUTF8(t *testing.T) {
	t.Parallel()
	admits := func(sequence ...byte) {
		for _, text := range []string{"a" + string(sequence), string(sequence) + "a"} {
			want := utf8.ValidString(text)
			characters, err := Check(text)
			if (err == nil) != want || want && characters != utf8.RuneCountInString(text) {
				t.Fatalf("Check(%q) = %d, %v; well-formed UTF-8 = %v of %d characters", text, characters, err, want, utf8.RuneCountInString(text))
			}
			if _, err := Check([]byte(text)); (err == nil) != want {
				t.Fatalf("Check(bytes of %q) error = %v; well-formed UTF-8 = %v", text, err, want)
			}
			if _, err := Parse(text); (err == nil) != want {
				t.Fatalf("Parse(%q) error = %v; well-formed UTF-8 = %v", text, err, want)
			}
		}
	}
	continuationEdges := []byte{0x7f, 0x80, 0xbf, 0xc0}
	for lead := 0x80; lead <= 0xff; lead++ {
		admits(byte(lead))
		for second := 0x00; second <= 0xff; second++ {
			admits(byte(lead), byte(second))
			for _, third := range continuationEdges {
				admits(byte(lead), byte(second), third)
				for _, fourth := range continuationEdges {
					admits(byte(lead), byte(second), third, fourth)
				}
			}
		}
	}
}

func TestEscapedEncodesTheCharactersXLinkExcludes(t *testing.T) {
	t.Parallel()
	const excluded = "<>\"{}|\\^`"
	for b := range byte(0x80) {
		raw := "a" + string(rune(b))
		ref, err := Parse(raw)
		if err != nil {
			continue
		}
		want := raw
		if b <= 0x20 || b == 0x7f || strings.IndexByte(excluded, b) >= 0 {
			want = fmt.Sprintf("a%%%02X", b)
		}
		if got := string(AppendEscaped(nil, ref.Raw())); got != want {
			t.Errorf("AppendEscaped(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestWithoutFragmentReturnsTheReferenceParseGivesItsPrefix(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ raw, want string }{
		{raw: "foo://#fragment", want: "foo://"},
		{raw: "//#fragment", want: "//"},
		{raw: "a?q#", want: "a?q"},
		{raw: "http://[::1]:80/p#f", want: "http://[::1]:80/p"},
		{raw: "#f", want: ""},
	} {
		got := mustParse(t, tc.raw).WithoutFragment()
		if want := mustParse(t, tc.want); got != want {
			t.Errorf("Parse(%q).WithoutFragment() = %#v, want Parse(%q) = %#v", tc.raw, got, tc.want, want)
		}
	}
}

func TestReferenceFragments(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"a#fragment", "a#"} {
		ref, err := Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !ref.HasFragment() || ref.WithoutFragment().Raw() != "a" {
			t.Fatalf("fragment operations on %q failed", raw)
		}
	}
	ref, err := Parse("a%23b")
	if err != nil {
		t.Fatal(err)
	}
	if ref.HasFragment() || ref.WithoutFragment() != ref {
		t.Fatal("encoded hash was treated as a fragment")
	}
}

func FuzzReferencePartsRoundTrip(f *testing.F) {
	for _, raw := range []string{"", "http://a", "//?q", "a?", "a#", "a/\u2603", "urn:opaque?query#fragment", "http://[::1]:80/"} {
		f.Add(raw)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		ref, err := Parse(raw)
		if err != nil {
			return
		}
		roundTrip, err := compose(ref.Parts())
		if err != nil || roundTrip.Raw() != raw || roundTrip.Parts() != ref.Parts() {
			t.Fatalf("compose(Parse(%q).Parts()) = %q, %v; want %q", raw, roundTrip.Raw(), err, raw)
		}
	})
}

func FuzzCheckAgreesWithParse(f *testing.F) {
	for _, raw := range []string{"", "http://a", "a b", "http://[::1]/", "http://[bad]/", "%zz", "a#b#c"} {
		f.Add(raw)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		_, checkErr := Check(raw)
		_, parseErr := Parse(raw)
		if (checkErr == nil) != (parseErr == nil) {
			t.Fatalf("Check(%q) error = %v, Parse error = %v", raw, checkErr, parseErr)
		}
	})
}

func FuzzReferenceOperationsReturnParsedReferences(f *testing.F) {
	f.Add("http://a/b/c/d;p?q", "../g#s")
	f.Add("//#f", "")
	f.Add("foo://#f", "#g")
	f.Add("/main.xsd", "b.xsd")
	f.Fuzz(func(t *testing.T, rawBase, rawRef string) {
		base, err := Parse(rawBase)
		if err != nil {
			return
		}
		without := base.WithoutFragment()
		if reparsed, reparseErr := Parse(without.Raw()); reparseErr != nil || reparsed != without || without.HasFragment() {
			t.Fatalf("Parse(%q).WithoutFragment() = %#v; Parse of its Raw = %#v, %v", rawBase, without, reparsed, reparseErr)
		}
		ref, err := Parse(rawRef)
		if err != nil {
			return
		}
		got, err := Resolve(base, ref)
		if errors.Is(err, ErrOpaqueBase) {
			return
		}
		if err != nil {
			t.Fatalf("Resolve(%q, %q) error = %v", rawBase, rawRef, err)
		}
		if reparsed, reparseErr := Parse(got.Raw()); reparseErr != nil || reparsed != got {
			t.Fatalf("Resolve(%q, %q) = %#v; Parse of its Raw = %#v, %v", rawBase, rawRef, got, reparsed, reparseErr)
		}
	})
}

func TestHasSchemeReadsTheRFC2396SchemeGrammar(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		text string
		want bool
	}{
		{text: "http://a/b", want: true},
		{text: "urn:x", want: true},
		{text: "a:", want: true},
		{text: "A1+-.:rest", want: true},
		{text: `C:\dir\file.xsd`, want: true},
		{text: "x:%zz", want: true},
		{text: "", want: false},
		{text: "a", want: false},
		{text: ":a", want: false},
		{text: "1a:b", want: false},
		{text: "+a:b", want: false},
		{text: "a_b:c", want: false},
		{text: "a/b:c", want: false},
		{text: "./a:b", want: false},
		{text: "a?b:c", want: false},
		{text: "a#b:c", want: false},
		{text: "é:a", want: false},
	} {
		if got := HasScheme(tc.text); got != tc.want {
			t.Errorf("HasScheme(%q) = %v, want %v", tc.text, got, tc.want)
		}
		if got := HasScheme([]byte(tc.text)); got != tc.want {
			t.Errorf("HasScheme([]byte(%q)) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestHasSchemeAgreesWithTheSchemeOfEveryAdmittedReference(t *testing.T) {
	t.Parallel()
	const alphabet = "a1+.:/?#%@"
	const maxLength = 5
	admitted := 0
	var visit func(prefix []byte)
	visit = func(prefix []byte) {
		text := string(prefix)
		if ref, err := Parse(text); err == nil {
			admitted++
			if got, want := HasScheme(text), ref.Parts().HasScheme; got != want {
				t.Errorf("HasScheme(%q) = %v, Parse(%q).Parts().HasScheme = %v", text, got, text, want)
			}
		}
		if len(prefix) == maxLength {
			return
		}
		for i := range len(alphabet) {
			visit(append(prefix, alphabet[i]))
		}
	}
	visit(make([]byte, 0, maxLength))
	if admitted == 0 {
		t.Fatal("Parse admitted no generated reference")
	}
}

func TestCheckDoesNotAllocate(t *testing.T) {
	const text = "http://ex\xc3\xa9mple.org/p\xc3\xa4th?q\xf0\x9f\x98\x80#fr\xc3\xa4g"
	raw := []byte(text)
	if allocs := testing.AllocsPerRun(100, func() {
		if _, err := Check(text); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Errorf("Check(string) allocations = %v, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if _, err := Check(raw); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Errorf("Check([]byte) allocations = %v, want 0", allocs)
	}
}

func TestHasSchemeDoesNotAllocate(t *testing.T) {
	for _, text := range []string{"https://example.com/schema.xsd", "schemas/root.xsd", "urn:x"} {
		if allocs := testing.AllocsPerRun(100, func() { _ = HasScheme(text) }); allocs != 0 {
			t.Errorf("HasScheme(%q) allocates %v times, want 0", text, allocs)
		}
	}
}

func mustParse(tb testing.TB, raw string) Reference {
	tb.Helper()
	ref, err := Parse(raw)
	if err != nil {
		tb.Fatalf("Parse(%q) error = %v", raw, err)
	}
	return ref
}

var (
	benchmarkReference  Reference
	benchmarkCharacters int
	errBenchmark        error
)

func BenchmarkReference(b *testing.B) {
	for _, value := range []string{
		"schema.xsd",
		"https://example.com/schema.xsd",
		"path/schema%20name.xsd",
		"a^b",
		"a/\u2603",
	} {
		b.Run("Check/"+value, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				benchmarkCharacters, errBenchmark = Check(value)
			}
		})
		b.Run("Parse/"+value, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				benchmarkReference, errBenchmark = Parse(value)
			}
		})
	}
	for _, value := range []string{"schema.xsd", "a^b"} {
		b.Run("AppendEscaped/"+value, func(b *testing.B) {
			var escaped []byte
			b.ReportAllocs()
			for b.Loop() {
				escaped = AppendEscaped(escaped[:0], value)
			}
		})
	}
}
