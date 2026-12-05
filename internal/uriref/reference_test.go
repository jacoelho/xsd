package uriref

import (
	"errors"
	"fmt"
	"runtime"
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

func TestResolveSameDocumentAgainstEmptyAuthorityBase(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ base, want string }{
		{base: "//#f", want: "//"},
		{base: "foo://#f", want: "foo://"},
	} {
		got, err := Resolve(mustParse(t, tc.base), Reference{})
		if want := mustParse(t, tc.want); err != nil || got != want {
			t.Errorf("Resolve(%q, \"\") = %q, %v; want %q", tc.base, got.Raw(), err, tc.want)
		}
	}
}

func TestResolveMergesARelativePathAtTheBasesLastSlash(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ base, want string }{
		{base: "/main.xsd", want: "/b.xsd"},
		{base: "file:/main.xsd", want: "file:/b.xsd"},
		{base: "main.xsd", want: "b.xsd"},
	} {
		got, err := Resolve(mustParse(t, tc.base), mustParse(t, "b.xsd"))
		if err != nil || got.Raw() != tc.want {
			t.Errorf("Resolve(%q, \"b.xsd\") = %q, %v; want %q", tc.base, got.Raw(), err, tc.want)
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

func TestResolveKeepsAnEmptySegmentBeforeAFinalDotSegment(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ ref, want string }{
		{ref: "g//.", want: "http://a/b/c/g//"},
		{ref: "g///.", want: "http://a/b/c/g///"},
		{ref: ".//.", want: "http://a/b/c//"},
		{ref: "g//./", want: "http://a/b/c/g//"},
		{ref: "g//..", want: "http://a/b/c/g/"},
		{ref: "g/.", want: "http://a/b/c/g/"},
	} {
		got, err := Resolve(mustParse(t, "http://a/b/c/d;p?q"), mustParse(t, tc.ref))
		if err != nil || got.Raw() != tc.want {
			t.Errorf("Resolve(\"http://a/b/c/d;p?q\", %q) = %q, %v; want %q", tc.ref, got.Raw(), err, tc.want)
		}
	}
}

func TestResolveKeepsEmptyLeadingSegmentsOutOfTheAuthority(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ base, ref, want string }{
		{base: ".///", ref: "0", want: ".///0"},
		{base: "./a:/", ref: "0", want: "./a:/0"},
		{base: "x/../a:/", ref: "0", want: "./a:/0"},
		{base: ".//x", ref: "y", want: ".//y"},
		{base: "/.//x", ref: "y", want: "/.//y"},
		{base: "file:/.//x", ref: "y", want: "file:/.//y"},
		{base: "http://a/.//x", ref: "y", want: "http://a//y"},
	} {
		got, err := Resolve(mustParse(t, tc.base), mustParse(t, tc.ref))
		if err != nil || got.Raw() != tc.want {
			t.Errorf("Resolve(%q, %q) = %q, %v; want %q", tc.base, tc.ref, got.Raw(), err, tc.want)
		}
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

func FuzzResolveKeepsInheritedComponents(f *testing.F) {
	f.Add("http://a/b/c/d;p?q", "../g#s")
	f.Add("http://a", "g")
	f.Add("urn:root?old", "?new")
	f.Add("http://a/b", "//c/d")
	f.Fuzz(func(t *testing.T, rawBase, rawRef string) {
		base, err := Parse(rawBase)
		if err != nil {
			return
		}
		ref, err := Parse(rawRef)
		if err != nil {
			return
		}
		got, err := Resolve(base, ref)
		if err != nil {
			return
		}
		b, r, g := base.Parts(), ref.Parts(), got.Parts()
		if g.HasAuthority && g.Path != "" && g.Path[0] != '/' {
			t.Fatalf("Resolve(%q, %q) = %q: authority followed by a relative path", rawBase, rawRef, got.Raw())
		}
		if g.HasFragment != r.HasFragment || g.Fragment != r.Fragment {
			t.Fatalf("Resolve(%q, %q) = %q: fragment differs from the reference's", rawBase, rawRef, got.Raw())
		}
		if !r.HasScheme && (g.HasScheme != b.HasScheme || g.Scheme != b.Scheme) {
			t.Fatalf("Resolve(%q, %q) = %q: scheme differs from the base's", rawBase, rawRef, got.Raw())
		}
		if !r.HasScheme && !r.HasAuthority && (g.HasAuthority != b.HasAuthority || g.Authority != b.Authority) {
			t.Fatalf("Resolve(%q, %q) = %q: authority differs from the base's", rawBase, rawRef, got.Raw())
		}
		relative := func(p Parts) bool { return !p.HasScheme && !p.HasAuthority && !strings.HasPrefix(p.Path, "/") }
		if relative(b) && relative(r) && strings.HasPrefix(g.Path, "/") {
			t.Fatalf("Resolve(%q, %q) = %q: relative base and reference resolve to an absolute path", rawBase, rawRef, got.Raw())
		}
	})
}

const (
	appendixCBase = "http://a/b/c/d;p?q"
	// The appendix writes "(current document)"; Resolve spells that document
	// as its base.
	appendixCCurrentDocument = appendixCBase
)

// rfc2396AppendixC holds every example of RFC 2396 Appendix C.1 and C.2 with
// the result the appendix gives a validating parser.
var rfc2396AppendixC = []struct{ ref, want string }{
	{"g:h", "g:h"},
	{"g", "http://a/b/c/g"},
	{"./g", "http://a/b/c/g"},
	{"g/", "http://a/b/c/g/"},
	{"/g", "http://a/g"},
	{"//g", "http://g"},
	{"?y", "http://a/b/c/?y"},
	{"g?y", "http://a/b/c/g?y"},
	{"#s", appendixCCurrentDocument + "#s"},
	{"g#s", "http://a/b/c/g#s"},
	{"g?y#s", "http://a/b/c/g?y#s"},
	{";x", "http://a/b/c/;x"},
	{"g;x", "http://a/b/c/g;x"},
	{"g;x?y#s", "http://a/b/c/g;x?y#s"},
	{".", "http://a/b/c/"},
	{"./", "http://a/b/c/"},
	{"..", "http://a/b/"},
	{"../", "http://a/b/"},
	{"../g", "http://a/b/g"},
	{"../..", "http://a/"},
	{"../../", "http://a/"},
	{"../../g", "http://a/g"},
	{"", appendixCCurrentDocument},
	{"../../../g", "http://a/../g"},
	{"../../../../g", "http://a/../../g"},
	{"/./g", "http://a/./g"},
	{"/../g", "http://a/../g"},
	{"g.", "http://a/b/c/g."},
	{".g", "http://a/b/c/.g"},
	{"g..", "http://a/b/c/g.."},
	{"..g", "http://a/b/c/..g"},
	{"./../g", "http://a/b/g"},
	{"./g/.", "http://a/b/c/g/"},
	{"g/./h", "http://a/b/c/g/h"},
	{"g/../h", "http://a/b/c/h"},
	{"g;x=1/./y", "http://a/b/c/g;x=1/y"},
	{"g;x=1/../y", "http://a/b/c/y"},
	{"g?y/./x", "http://a/b/c/g?y/./x"},
	{"g?y/../x", "http://a/b/c/g?y/../x"},
	{"g#s/./x", "http://a/b/c/g#s/./x"},
	{"g#s/../x", "http://a/b/c/g#s/../x"},
	{"http:g", "http:g"},
}

const (
	repairEmptyPathKeepsBasePath   = "RFC 3986 section 5.2.2: a reference with an empty path keeps the base path"
	repairSlashAfterAuthority      = "RFC 3986 section 5.2.3: a slash joins a relative path to an authority whose path is empty"
	repairPathIsNotAnAuthority     = "RFC 3986 section 3.3: a path without an authority does not begin with two slashes"
	repairRelativePathKeepsItsRole = "RFC 3986 section 4.2: a relative path does not read as a scheme or an authority"
)

// appendixCRepairs names the Appendix C examples that a repair recorded in
// I-058 of docs/spec/INTERPRETATIONS.md answers differently.
var appendixCRepairs = map[string]struct{ repair, want string }{
	"?y": {repair: repairEmptyPathKeepsBasePath, want: "http://a/b/c/d;p?y"},
}

func TestResolveGivesRFC2396AppendixCExceptWhereARecordedRepairApplies(t *testing.T) {
	t.Parallel()
	base := mustParse(t, appendixCBase)
	repaired := 0
	for _, row := range rfc2396AppendixC {
		got, err := Resolve(base, mustParse(t, row.ref))
		if err != nil {
			t.Errorf("Resolve(%q) error = %v", row.ref, err)
			continue
		}
		repair, ok := appendixCRepairs[row.ref]
		if !ok {
			if got.Raw() != row.want {
				t.Errorf("Resolve(%q) = %q, want the appendix result %q", row.ref, got.Raw(), row.want)
			}
			continue
		}
		repaired++
		switch got.Raw() {
		case row.want:
			t.Errorf("Resolve(%q) = %q, the appendix result: the repair entry for it no longer deviates", row.ref, got.Raw())
		case repair.want:
		default:
			t.Errorf("Resolve(%q) = %q, want %q (%s)", row.ref, got.Raw(), repair.want, repair.repair)
		}
	}
	if repaired != len(appendixCRepairs) {
		t.Errorf("%d of %d repair entries name an Appendix C example", repaired, len(appendixCRepairs))
	}
}

func TestResolveAppliesEachRecordedRepairOutsideAppendixC(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ repair, base, ref, want string }{
		{repairEmptyPathKeepsBasePath, appendixCBase, "?y#s", "http://a/b/c/d;p?y#s"},
		{repairEmptyPathKeepsBasePath, "http://a", "?y", "http://a?y"},
		{repairEmptyPathKeepsBasePath, "dir/main.xsd?q", "?y", "dir/main.xsd?y"},
		{repairEmptyPathKeepsBasePath, "urn:root?old", "?new", "urn:root?new"},
		{repairSlashAfterAuthority, "http://a", "g", "http://a/g"},
		{repairSlashAfterAuthority, "http://a?q", "g/", "http://a/g/"},
		{repairPathIsNotAnAuthority, "file:/.//x", "y", "file:/.//y"},
		{repairPathIsNotAnAuthority, "/.//x", "y", "/.//y"},
		{repairRelativePathKeepsItsRole, "x/../a:/", "0", "./a:/0"},
		{repairRelativePathKeepsItsRole, ".///", "0", ".///0"},
	} {
		got, err := Resolve(mustParse(t, tc.base), mustParse(t, tc.ref))
		if err != nil || got.Raw() != tc.want {
			t.Errorf("Resolve(%q, %q) = %q, %v; want %q (%s)", tc.base, tc.ref, got.Raw(), err, tc.want, tc.repair)
		}
	}
}

func TestResolveAgainstAnOpaqueBaseFailsOnlyForANonEmptyRelativePath(t *testing.T) {
	t.Parallel()
	base := mustParse(t, "urn:root?old")
	for _, ref := range []string{"child", "child?new", "./", ".."} {
		if got, err := Resolve(base, mustParse(t, ref)); !errors.Is(err, ErrOpaqueBase) {
			t.Errorf("Resolve(%q) = %q, %v; want ErrOpaqueBase", ref, got.Raw(), err)
		}
	}
	for _, tc := range []struct{ ref, want string }{
		{"", "urn:root?old"},
		{"#s", "urn:root?old#s"},
		{"?new", "urn:root?new"},
		{"?new#s", "urn:root?new#s"},
		{"/a", "urn:/a"},
		{"//example.test/a", "urn://example.test/a"},
		{"g:h", "g:h"},
	} {
		got, err := Resolve(base, mustParse(t, tc.ref))
		if err != nil || got.Raw() != tc.want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", tc.ref, got.Raw(), err, tc.want)
		}
	}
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

// segmentListDotSegmentRemoval is the rule appendMergedPath implements for
// the path its directory and reference spell together, stated over the list
// of segments.
func segmentListDotSegmentRemoval(path string) string {
	absolute := strings.HasPrefix(path, "/")
	segments := strings.Split(path, "/")
	last := segments[len(segments)-1]
	if absolute {
		segments = segments[1:]
	}
	var kept []string
	for _, segment := range segments {
		switch {
		case segment == ".":
		case segment == ".." && len(kept) > 0 && kept[len(kept)-1] != "..":
			kept = kept[:len(kept)-1]
		default:
			kept = append(kept, segment)
		}
	}
	result := strings.Join(kept, "/")
	if (last == "." || last == "..") && len(kept) > 0 {
		result += "/"
	}
	if absolute {
		result = "/" + result
	} else if first, _, _ := strings.Cut(result, "/"); strings.HasPrefix(result, "/") || strings.Contains(first, ":") {
		result = "./" + result
	}
	return result
}

// absoluteSegmentPaths returns every absolute path of one to maxSegments
// segments drawn from alphabet.
func absoluteSegmentPaths(alphabet []string, maxSegments int) []string {
	var paths []string
	longest := []string{""}
	for range maxSegments {
		var extended []string
		for _, path := range longest {
			for _, segment := range alphabet {
				extended = append(extended, path+"/"+segment)
			}
		}
		paths = append(paths, extended...)
		longest = extended
	}
	return paths
}

// mergeSplits returns each directory and reference that spell path together:
// the directory ends at a "/" of path, or is empty when path is relative.
func mergeSplits(path string) [][2]string {
	var splits [][2]string
	if !strings.HasPrefix(path, "/") {
		splits = append(splits, [2]string{"", path})
	}
	for i := range len(path) {
		if path[i] == '/' {
			splits = append(splits, [2]string{path[:i+1], path[i+1:]})
		}
	}
	return splits
}

func TestAppendMergedPathAgreesWithTheSegmentListRule(t *testing.T) {
	t.Parallel()
	for _, absolute := range absoluteSegmentPaths([]string{"", ".", "..", "a", "...", "b:"}, 6) {
		for _, path := range []string{absolute, absolute[1:]} {
			for _, hasAuthority := range []bool{true, false} {
				want := segmentListDotSegmentRemoval(path)
				if !hasAuthority && strings.HasPrefix(want, "//") {
					want = "/." + want
				}
				for _, split := range mergeSplits(path) {
					dir, ref := split[0], split[1]
					if got := string(appendMergedPath(nil, dir, ref, hasAuthority)); got != want {
						t.Fatalf("appendMergedPath(%q, %q, authority %t) = %q, want %q", dir, ref, hasAuthority, got, want)
					}
					if mergesAsSpelled(dir, ref, hasAuthority) && path != want {
						t.Fatalf("mergesAsSpelled(%q, %q, authority %t) = true, want false: the merged path is %q", dir, ref, hasAuthority, want)
					}
				}
			}
		}
	}
}

// allocatedBytes returns the bytes f allocates. Its caller must not run in
// parallel with other tests, whose allocations it would count.
func allocatedBytes(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestResolveAllocatesInProportionToItsText(t *testing.T) {
	const (
		textBytes = 256 << 10
		// Resolve writes the reference it returns into one buffer when it
		// removes dot segments, and copies that buffer to return it.
		bytesPerTextByte = 2
		// The Go allocator rounds each of the two up to a page of 8 KiB.
		roundingBytes = 2 * 8 << 10
	)
	for _, segment := range []string{"/", "a/", "./", "../", "a/../", "..a/", "^/"} {
		text := strings.Repeat(segment, textBytes/len(segment))
		for _, tt := range []struct{ name, base, ref string }{
			{name: "base", base: "http://h/" + text + "r", ref: "a"},
			{name: "reference", base: "http://h/a", ref: text + "a"},
		} {
			base, ref := mustParse(t, tt.base), mustParse(t, tt.ref)
			allocated := allocatedBytes(func() {
				if _, err := Resolve(base, ref); err != nil {
					t.Fatalf("Resolve() error = %v", err)
				}
			})
			if limit := bytesPerTextByte*uint64(len(tt.base)+len(tt.ref)) + roundingBytes; allocated > limit {
				t.Errorf("Resolve with a %s of %q segments allocated %d bytes, want at most %d, %d for each byte of text and %d of rounding", tt.name, segment, allocated, limit, bytesPerTextByte, roundingBytes)
			}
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
