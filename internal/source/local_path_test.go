package source

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestALocalReferenceNamesItsNormalFormUnderTheDirectoryOfItsBase(t *testing.T) {
	t.Parallel()
	segments := []string{"a", "b", ".", "..", ""}
	paths := slices.Clone(segments)
	for longest := segments; len(paths) < 5+25+125; {
		var longer []string
		for _, path := range longest {
			for _, segment := range segments {
				longer = append(longer, path+"/"+segment)
			}
		}
		paths = append(paths, longer...)
		longest = longer
	}
	for _, base := range paths {
		if base == "" {
			continue
		}
		source := Bytes(base, nil)
		for _, reference := range paths {
			if reference == "" || strings.HasPrefix(reference, "//") {
				continue
			}
			normal, above := segmentListURLDotSegmentRemoval("/" + strings.TrimPrefix(reference, "/"))
			want := filepath.Clean(normal)
			if !filepath.IsAbs(reference) {
				want = filepath.Join(filepath.Dir(base), strings.Repeat("../", above)+normal)
			}
			resolution, err := source.ResolveFrom(source.ReferenceBase(), mustURIReference(t, reference))
			if err != nil || resolution.Target() != want {
				t.Fatalf("ResolveFrom(%q) under %q = target %q, %v; want %q", reference, base, resolution.Target(), err, want)
			}
		}
	}
}

func TestDirectoryAboveIsTheCleanPathOfADirectoryUnderItsParentSegments(t *testing.T) {
	t.Parallel()
	separator := string(filepath.Separator)
	for _, path := range absoluteSegmentPaths([]string{"a", "b", ".", "..", ""}, 4) {
		for _, dir := range []string{filepath.FromSlash(path + "/"), filepath.FromSlash(path[len("/"):] + "/")} {
			for above := range 6 {
				want := filepath.Clean(dir + strings.Repeat(".."+separator, above))
				kept, parents := directoryAbove(dir, above)
				got := kept + separatorAfter(kept) + strings.Repeat(".."+separator, parents)
				if got == "" {
					got = "."
				}
				if got != want && got != want+separator {
					t.Fatalf("directoryAbove(%q, %d) = %q and %d parent segments, want the text of %q", dir, above, kept, parents, want)
				}
			}
		}
	}
}
