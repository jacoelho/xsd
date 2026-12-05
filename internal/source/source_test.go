package source

import (
	"crypto/sha256"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/xsderrors"
)

func mustURIReference(tb testing.TB, raw string) uriref.Reference {
	tb.Helper()
	reference, err := uriref.Parse(raw)
	if err != nil {
		tb.Fatalf("Parse(%q) error = %v", raw, err)
	}
	return reference
}

func TestBytesNilIsEmptySource(t *testing.T) {
	t.Parallel()
	input, opened := Bytes("empty.xsd", nil).OpenInput(1)
	if input == nil {
		t.Fatalf("Bytes(nil).OpenInput() = nil, %+v", opened)
	}
	result := input.Finish()
	if result.Err != nil {
		t.Fatalf("Bytes(nil).Finish() error = %v", result.Err)
	}
	if result.Bytes != 0 || result.Digest != sha256.Sum256(nil) {
		t.Fatalf("Bytes(nil).Finish() = %+v, want empty digest", result)
	}
}

func TestBytesCopiesInput(t *testing.T) {
	t.Parallel()
	input := []byte("schema")
	s := Bytes("schema.xsd", input)
	input[0] = 'X'
	result := finishSource(t, s, 100)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if result.Bytes != 6 || result.Digest != sha256.Sum256([]byte("schema")) {
		t.Fatalf("source result = %+v, want immutable six-byte digest", result)
	}
}

func TestSharesContentHoldsOnlyForCopiesOfOneInMemorySource(t *testing.T) {
	t.Parallel()

	data := []byte("<schema/>")
	built := Bytes("schema.xsd", data)
	miss := Resolver(func(_, _ string) (Source, error) { return Source{}, xsderrors.ErrSchemaNotFound })
	opener := Opener("schema.xsd", func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(string(data))), nil })
	for _, test := range []struct {
		name  string
		other Source
		want  bool
	}{
		{"the same value", built, true},
		{"a copy with a resolver", built.WithResolver(miss), true},
		{"a separate Bytes call over equal data", Bytes("schema.xsd", data), false},
		{"an opener over equal data", opener, false},
		{"a file", File("schema.xsd"), false},
		{"the zero source", Source{}, false},
	} {
		if got := built.SharesContent(test.other); got != test.want {
			t.Errorf("%s: SharesContent = %v, want %v", test.name, got, test.want)
		}
		if got := test.other.SharesContent(built); got != test.want {
			t.Errorf("%s, reversed: SharesContent = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestFileNilResolverPreservesBuiltInResolutionContext(t *testing.T) {
	t.Parallel()

	file := File("schema.xsd")
	if got := file.WithResolver(nil); !file.SameResolutionContext(got) {
		t.Fatal("File.WithResolver(nil) split the built-in file resolution context")
	}
}

func TestFileSourceIsNamedByItsKey(t *testing.T) {
	t.Parallel()

	absolute := filepath.Join(t.TempDir(), "schema.xsd")
	for _, name := range []string{
		"schema.xsd",
		filepath.Join("schemas", "..", "types", "schema.xsd"),
		"schemas" + string(filepath.Separator) + string(filepath.Separator) + "schema.xsd",
		absolute,
		filepath.Join(filepath.Dir(absolute), "nested", "..", "schema.xsd"),
		"x:y.xsd",
		"Schema.XSD",
	} {
		file := File(name)
		if !file.ContentFixedByName() {
			t.Fatalf("File(%q).ContentFixedByName() = false, want true", name)
		}
		if key := Key(file.Name()); key != file.Name() {
			t.Fatalf("Key(File(%q).Name()) = %q, want the name %q", name, key, file.Name())
		}
	}
}

func TestSameResolutionContextRequiresSameResolverAndBackends(t *testing.T) {
	t.Parallel()
	resolver := Resolver(func(_, location string) (Source, error) {
		return Bytes(location, nil), nil
	})
	custom := Bytes("root.xsd", nil).WithResolver(resolver)
	resolution, err := custom.ResolveFrom(Bytes("root.xsd", nil).ReferenceBase(), mustURIReference(t, "child.xsd"))
	if err != nil {
		t.Fatal(err)
	}
	child, ok := resolution.Source()
	if !ok {
		t.Fatal("ResolveFrom() found no source")
	}
	tests := []struct {
		name        string
		left, right Source
		want        bool
	}{
		{name: "files", left: File("a.xsd"), right: File("b.xsd"), want: true},
		{name: "bytes and opener", left: Bytes("a.xsd", nil), right: Opener("b.xsd", nil), want: true},
		{name: "resolved child", left: custom, right: child, want: true},
		{name: "file and bytes", left: File("a.xsd"), right: Bytes("a.xsd", nil), want: false},
		{name: "file and custom resolver", left: File("a.xsd"), right: File("a.xsd").WithResolver(resolver), want: false},
		{name: "bytes and custom resolver", left: Bytes("a.xsd", nil), right: custom, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.left.SameResolutionContext(tt.right); got != tt.want {
				t.Fatalf("SameResolutionContext() = %v, want %v", got, tt.want)
			}
		})
	}
}
