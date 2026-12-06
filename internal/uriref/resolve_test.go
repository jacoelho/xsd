package uriref

import (
	"errors"
	"runtime"
	"strings"
	"testing"
)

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

func TestResolveEndsThePathAtAFinalParentSegmentThatStays(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ base, ref, want string }{
		{base: "http://a/b", ref: "..", want: "http://a/.."},
		{base: "http://a/b/c/d;p?q", ref: "../../..", want: "http://a/.."},
		{base: "http://a/b/c/d;p?q", ref: "../../../..", want: "http://a/../.."},
		{base: "http://a/b/c/d;p?q", ref: "../../../..?y", want: "http://a/../..?y"},
		{base: "x/y", ref: "../..", want: ".."},
		{base: "../y", ref: "..", want: "../.."},
		{base: "http://a/b", ref: "../.", want: "http://a/../"},
		{base: "http://a/b", ref: "..//..", want: "http://a/../"},
		{base: "http://a/b", ref: "../g/..", want: "http://a/../"},
	} {
		got, err := Resolve(mustParse(t, tc.base), mustParse(t, tc.ref))
		if err != nil || got.Raw() != tc.want {
			t.Errorf("Resolve(%q, %q) = %q, %v; want %q", tc.base, tc.ref, got.Raw(), err, tc.want)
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
	lastRemoved := false
	for _, segment := range segments {
		lastRemoved = true
		switch {
		case segment == ".":
		case segment == ".." && len(kept) > 0 && kept[len(kept)-1] != "..":
			kept = kept[:len(kept)-1]
		default:
			kept = append(kept, segment)
			lastRemoved = false
		}
	}
	result := strings.Join(kept, "/")
	if (last == "." || last == "..") && lastRemoved && len(kept) > 0 {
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
