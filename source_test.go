package xsd_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestOpenDefersAndBoundsSchemaReadUntilCompile(t *testing.T) {
	t.Parallel()

	reads := 0
	src := xsd.Open("schema.xsd", func() (io.ReadCloser, error) {
		return io.NopCloser(countingReader{
			read: func(p []byte) (int, error) {
				reads += len(p)
				for i := range p {
					p[i] = 'x'
				}
				return len(p), nil
			},
		}), nil
	})
	if reads != 0 {
		t.Fatalf("Open() consumed %d bytes before compilation", reads)
	}
	_, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaSourceBytes: 8}, src)
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	if reads != 9 {
		t.Fatalf("CompileWithOptions() consumed %d bytes, want limit plus one", reads)
	}
}

func TestOpenRejectsRepeatedEmptyReadsAndCloses(t *testing.T) {
	t.Parallel()

	reader := &emptySchemaReadCloser{terminal: errors.New("unbounded empty reads")}
	_, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaSourceBytes: 1},
		xsd.Open("schema.xsd", func() (io.ReadCloser, error) { return reader, nil }))

	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaRead)
	if reader.reads > 100 || !reader.closed {
		t.Fatalf("reader = %d empty reads, closed %v; want bounded and closed", reader.reads, reader.closed)
	}
}

func TestOpenOwnsReadersReturnedWithoutError(t *testing.T) {
	t.Parallel()

	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		reader := &trackingSchemaReadCloser{Reader: strings.NewReader(schema)}
		if _, err := xsd.Compile(xsd.Open("schema.xsd", func() (io.ReadCloser, error) { return reader, nil })); err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		if !reader.closed {
			t.Fatal("Compile() did not close successful reader")
		}
	})

	t.Run("reader with open error", func(t *testing.T) {
		t.Parallel()
		openErr := errors.New("open failed")
		closeErr := errors.New("close failed")
		reader := &trackingSchemaReadCloser{Reader: strings.NewReader(schema), closeErr: closeErr}
		_, err := xsd.Compile(xsd.Open("schema.xsd", func() (io.ReadCloser, error) {
			return reader, openErr //nolint:nilnil // A reader returned with an open error must be ignored.
		}))
		expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaRead)
		if !errors.Is(err, openErr) || errors.Is(err, closeErr) || reader.closed {
			t.Fatalf("Compile() = %v, closed %v; want open cause only and reader ignored", err, reader.closed)
		}
	})

	t.Run("close error", func(t *testing.T) {
		t.Parallel()
		closeErr := errors.New("close failed")
		reader := &trackingSchemaReadCloser{Reader: strings.NewReader(schema), closeErr: closeErr}
		_, err := xsd.Compile(xsd.Open("schema.xsd", func() (io.ReadCloser, error) { return reader, nil }))
		if !errors.Is(err, closeErr) || !reader.closed {
			t.Fatalf("Compile() = %v, closed %v; want close cause and closed reader", err, reader.closed)
		}
	})
}

func TestOpenClosesAReaderThatPanics(t *testing.T) {
	t.Parallel()

	const raised = "reader panic"
	reads := 0
	reader := &trackingSchemaReadCloser{Reader: countingReader{read: func(p []byte) (int, error) {
		reads++
		if reads > 1 {
			panic(raised)
		}
		return copy(p, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`), nil
	}}}
	func() {
		defer func() {
			if got := recover(); got != raised {
				t.Errorf("recovered %v, want the reader's panic %q", got, raised)
			}
		}()
		_, err := xsd.Compile(xsd.Open("schema.xsd", func() (io.ReadCloser, error) { return reader, nil }))
		t.Errorf("Compile() returned %v, want the reader's panic", err)
	}()
	if reader.closes != 1 {
		t.Fatalf("closes = %d, want 1", reader.closes)
	}
}

// Each WithResolver call is its own resolution context: a shared descendant
// compiles once but is resolved again by every context that reaches it, while
// reusing one WithResolver result keeps one context.
func TestWithResolverContextPerCall(t *testing.T) {
	t.Parallel()

	const rootSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/></xs:schema>`
	documents := map[string]string{
		"child.xsd": `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf.xsd"/><xs:element name="child"/></xs:schema>`,
		"leaf.xsd":  `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="leaf"/></xs:schema>`,
	}
	countingResolver := func(calls map[string]int) xsd.ResolverFunc {
		var mu sync.Mutex
		return func(_, location string) (xsd.SchemaSource, error) {
			mu.Lock()
			calls[location]++
			mu.Unlock()
			data, ok := documents[location]
			if !ok {
				return xsd.SchemaSource{}, xsderrors.ErrSchemaNotFound
			}
			return xsd.Bytes(location, []byte(data)), nil
		}
	}
	root := func(name string) xsd.SchemaSource { return xsd.Bytes(name, []byte(rootSchema)) }

	tests := []struct {
		name    string
		sources func(xsd.ResolverFunc) []xsd.SchemaSource
		want    map[string]int
	}{
		{
			name: "two calls with one resolver",
			sources: func(r xsd.ResolverFunc) []xsd.SchemaSource {
				return []xsd.SchemaSource{root("a.xsd").WithResolver(r), root("b.xsd").WithResolver(r)}
			},
			want: map[string]int{"child.xsd": 2, "leaf.xsd": 2},
		},
		{
			name: "one result reused",
			sources: func(r xsd.ResolverFunc) []xsd.SchemaSource {
				shared := root("a.xsd").WithResolver(r)
				return []xsd.SchemaSource{shared, shared}
			},
			want: map[string]int{"child.xsd": 1, "leaf.xsd": 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			calls := map[string]int{}
			engine, err := xsd.Compile(tt.sources(countingResolver(calls))...)
			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			if !reflect.DeepEqual(calls, tt.want) {
				t.Fatalf("resolver calls = %v, want %v", calls, tt.want)
			}
			for _, document := range []string{`<child/>`, `<leaf/>`} {
				if err := engine.Validate(strings.NewReader(document)); err != nil {
					t.Fatalf("Validate(%s) error = %v", document, err)
				}
			}
		})
	}
}

func TestResolverBoundaryProtocol(t *testing.T) {
	t.Parallel()

	const rootSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/></xs:schema>`
	rootWith := func(resolver xsd.ResolverFunc) xsd.SchemaSource {
		return xsd.Bytes("root.xsd", []byte(rootSchema)).WithResolver(resolver)
	}

	t.Run("exclusive miss", func(t *testing.T) {
		t.Parallel()
		engine, err := xsd.Compile(rootWith(func(_, _ string) (xsd.SchemaSource, error) {
			return xsd.SchemaSource{}, xsderrors.ErrSchemaNotFound
		}))
		if err != nil || engine == nil {
			t.Fatalf("Compile() = %v, engine nil %v; want unavailable optional reference", err, engine == nil)
		}
	})

	for _, test := range []struct {
		name string
		miss error
	}{
		{name: "direct", miss: xsderrors.ErrSchemaNotFound},
		{name: "wrapped", miss: fmt.Errorf("unavailable: %w", xsderrors.ErrSchemaNotFound)},
		{name: "joined", miss: errors.Join(xsderrors.ErrSchemaNotFound, xsderrors.ErrSchemaNotFound)},
		{name: "nested", miss: fmt.Errorf("resolution: %w", errors.Join(
			fmt.Errorf("first: %w", xsderrors.ErrSchemaNotFound),
			xsderrors.ErrSchemaNotFound,
		))},
	} {
		t.Run(test.name+" miss uses file fallback", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			rootPath := filepath.Join(dir, "root.xsd")
			writeTestFile(t, rootPath, rootSchema)
			writeTestFile(t, filepath.Join(dir, "child.xsd"),
				`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="child" type="xs:int"/></xs:schema>`)
			engine, err := xsd.Compile(xsd.File(rootPath).WithResolver(xsd.ResolverFunc(func(_, _ string) (xsd.SchemaSource, error) {
				return xsd.SchemaSource{}, test.miss
			})))
			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			if err := engine.Validate(strings.NewReader(`<child>42</child>`)); err != nil {
				t.Fatalf("Validate() with included declaration: %v", err)
			}
		})
	}

	t.Run("fatal error", func(t *testing.T) {
		t.Parallel()
		fatal := errors.New("resolver failed")
		_, err := xsd.Compile(rootWith(func(_, _ string) (xsd.SchemaSource, error) {
			return xsd.SchemaSource{}, fatal
		}))
		if !errors.Is(err, fatal) {
			t.Fatalf("Compile() error = %v, want resolver cause", err)
		}
	})

	t.Run("miss joined with fatal error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		rootPath := filepath.Join(dir, "root.xsd")
		writeTestFile(t, rootPath, rootSchema)
		writeTestFile(t, filepath.Join(dir, "child.xsd"),
			`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="child"/></xs:schema>`)
		fatal := errors.New("resolver failed")
		_, err := xsd.Compile(xsd.File(rootPath).WithResolver(xsd.ResolverFunc(func(_, _ string) (xsd.SchemaSource, error) {
			return xsd.SchemaSource{}, errors.Join(xsderrors.ErrSchemaNotFound, fatal)
		})))
		if !errors.Is(err, fatal) {
			t.Fatalf("Compile() error = %v, want joined resolver cause", err)
		}
	})

	t.Run("successful source requires name", func(t *testing.T) {
		t.Parallel()
		_, err := xsd.Compile(rootWith(func(_, _ string) (xsd.SchemaSource, error) {
			return xsd.Bytes("", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)), nil
		}))
		if err == nil || !strings.Contains(err.Error(), "without a name") {
			t.Fatalf("Compile() error = %v, want unnamed-source failure", err)
		}
	})

	t.Run("resolver owns descendants", func(t *testing.T) {
		t.Parallel()
		calls := make(map[string]int)
		resolver := xsd.ResolverFunc(func(_, location string) (xsd.SchemaSource, error) {
			calls[location]++
			switch location {
			case "child.xsd":
				return xsd.Bytes("child.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="grandchild.xsd"/></xs:schema>`)), nil
			case "grandchild.xsd":
				return xsd.Bytes("grandchild.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)), nil
			default:
				return xsd.SchemaSource{}, xsderrors.ErrSchemaNotFound
			}
		})
		engine, err := xsd.Compile(rootWith(resolver))
		if err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		if calls["child.xsd"] != 1 || calls["grandchild.xsd"] != 1 {
			t.Fatalf("resolver calls = %v, want each descendant once", calls)
		}
		if err := engine.Validate(strings.NewReader(`<root/>`)); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
	})
}

func TestResolverReceivesInheritedXMLBase(t *testing.T) {
	t.Parallel()

	var gotBase, gotLocation string
	resolver := xsd.ResolverFunc(func(base, location string) (xsd.SchemaSource, error) {
		gotBase, gotLocation = base, location
		return xsd.Bytes("ignored.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="child"/></xs:schema>`)), nil
	})
	root := xsd.Bytes("schemas/root.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="sub/"><xs:include xml:base="nested/" schemaLocation="child.xsd"/></xs:schema>`)).WithResolver(resolver)
	engine, err := xsd.Compile(root)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	wantBase := filepath.Join("schemas", "sub", "nested") + string(filepath.Separator)
	if gotBase != wantBase || gotLocation != "child.xsd" {
		t.Fatalf("resolver arguments = (%q, %q), want (%q, child.xsd)", gotBase, gotLocation, wantBase)
	}
	if err := engine.Validate(strings.NewReader(`<child/>`)); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

type countingReader struct {
	read func([]byte) (int, error)
}

func (r countingReader) Read(p []byte) (int, error) { return r.read(p) }

type emptySchemaReadCloser struct {
	terminal error
	reads    int
	closed   bool
}

type trackingSchemaReadCloser struct {
	io.Reader

	closeErr error
	closes   int
	closed   bool
}

func (r *trackingSchemaReadCloser) Close() error {
	r.closes++
	r.closed = true
	return r.closeErr
}

func (r *emptySchemaReadCloser) Read([]byte) (int, error) {
	if r.reads > 100 {
		return 0, r.terminal
	}
	r.reads++
	return 0, nil
}

func (r *emptySchemaReadCloser) Close() error {
	r.closed = true
	return nil
}

func TestBytesSourceCopiesInput(t *testing.T) {
	data := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)
	source := xsd.Bytes("schema.xsd", data)
	for i := range data {
		data[i] = 0
	}
	if _, err := xsd.Compile(source); err != nil {
		t.Fatalf("Compile(Bytes(...)) error after caller mutation = %v", err)
	}
}

func TestNilResolverFuncReturnsSchemaMiss(t *testing.T) {
	t.Parallel()

	var resolver xsd.ResolverFunc
	_, err := resolver.ResolveSchema("root.xsd", "child.xsd")
	if !errors.Is(err, xsderrors.ErrSchemaNotFound) {
		t.Fatalf("ResolveSchema() error = %v, want schema miss", err)
	}
}

func TestNilResolversDoNotSplitPublicSourceGraph(t *testing.T) {
	t.Parallel()

	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:import namespace="urn:child"/></xs:schema>`
	dir := t.TempDir()
	rootPath := filepath.Join(dir, "root.xsd")
	if err := os.WriteFile(rootPath, []byte(schema), 0o600); err != nil {
		t.Fatal(err)
	}

	var nilResolver xsd.ResolverFunc
	var nilResolverPointer *xsd.ResolverFunc
	memory := xsd.Bytes("memory-root.xsd", []byte(schema))
	tests := []struct {
		name    string
		sources []xsd.SchemaSource
	}{
		{
			name:    "file explicit nil resolver",
			sources: []xsd.SchemaSource{xsd.File(rootPath), xsd.File(rootPath).WithResolver(nil)},
		},
		{
			name:    "typed nil resolver function",
			sources: []xsd.SchemaSource{memory, memory.WithResolver(nilResolver)},
		},
		{
			name:    "typed nil resolver function pointer",
			sources: []xsd.SchemaSource{memory, memory.WithResolver(nilResolverPointer)},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if _, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaReferences: 1}, test.sources...); err != nil {
				t.Fatalf("CompileWithOptions() = %v, want equivalent nil resolver contexts to deduplicate", err)
			}
		})
	}
}
