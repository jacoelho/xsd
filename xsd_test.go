package xsd_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestCompileRequiresExplicitSchemaSource(t *testing.T) {
	tests := []struct {
		name    string
		compile func() (*xsd.Engine, error)
	}{
		{name: "Compile", compile: func() (*xsd.Engine, error) { return xsd.Compile() }},
		{name: "CompileWithOptions", compile: func() (*xsd.Engine, error) { return xsd.CompileWithOptions(xsd.CompileOptions{}) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			engine, err := test.compile()
			if engine != nil {
				t.Fatal("compile returned an engine without a schema source")
			}
			expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaNoSources)
		})
	}
}

func TestCompileMatchesZeroOptionCompileWithOptions(t *testing.T) {
	t.Parallel()

	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:int"/></xs:schema>`
	plain, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(schema)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	explicit, err := xsd.CompileWithOptions(xsd.CompileOptions{}, xsd.Bytes("schema.xsd", []byte(schema)))
	if err != nil {
		t.Fatalf("CompileWithOptions() error = %v", err)
	}
	for _, document := range []string{`<root>7</root>`, `<root>bad</root>`} {
		plainErr := plain.Validate(strings.NewReader(document))
		explicitErr := explicit.Validate(strings.NewReader(document))
		if fmt.Sprint(plainErr) != fmt.Sprint(explicitErr) {
			t.Fatalf("validation errors for %q = %v / %v", document, plainErr, explicitErr)
		}
	}
}

func TestLibraryDoesNotLoadSchemasOverNetwork(t *testing.T) {
	t.Run("schema include", func(t *testing.T) {
		var requests atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()

		root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="` + server.URL + `/child.xsd"/></xs:schema>`
		engine, err := xsd.Compile(xsd.Bytes("root.xsd", []byte(root)))
		if got := requests.Load(); got != 0 {
			t.Fatalf("Compile() made %d network requests", got)
		}
		if err != nil || engine == nil {
			t.Fatalf("Compile() with an unavailable optional include = %v, engine nil = %t", err, engine == nil)
		}
	})

	t.Run("file schema include", func(t *testing.T) {
		var requests atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()

		rootPath := filepath.Join(t.TempDir(), "root.xsd")
		root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="` + server.URL + `/schemas/"><xs:include schemaLocation="child.xsd"/></xs:schema>`
		writeTestFile(t, rootPath, root)
		engine, err := xsd.Compile(xsd.File(rootPath))
		if got := requests.Load(); got != 0 {
			t.Fatalf("Compile(File) made %d network requests", got)
		}
		if err != nil || engine == nil {
			t.Fatalf("Compile(File) with an unavailable optional include = %v, engine nil = %t", err, engine == nil)
		}
	})

	t.Run("validation hint", func(t *testing.T) {
		var requests atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			requests.Add(1)
		}))
		defer server.Close()

		engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:known"><xs:element name="known"/></xs:schema>`)))
		if err != nil {
			t.Fatal(err)
		}
		doc := `<missing xmlns="urn:missing" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:schemaLocation="urn:missing ` + server.URL + `/missing.xsd"/>`
		err = engine.Validate(strings.NewReader(doc))
		if got := requests.Load(); got != 0 {
			t.Fatalf("Validate() made %d network requests", got)
		}
		expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationRoot)
	})
}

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
	closed   bool
}

func (r *trackingSchemaReadCloser) Close() error {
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

func writeTestFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestNilReadersReturnStructuredErrors(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}

	err = engine.Validate(nil)
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationRead)

	err = engine.ValidateWithOptions(nil, xsd.ValidateOptions{})
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationRead)

	session, err := engine.NewSession(xsd.ValidateOptions{})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	err = session.Validate(nil)
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationRead)
	err = session.Validate(strings.NewReader(`<root/>`))
	if err != nil {
		t.Fatalf("Session.Validate() after nil reader error = %v", err)
	}

	_, err = xsd.Compile(xsd.Open("schema.xsd", func() (io.ReadCloser, error) {
		return nil, errors.New("schema open failed")
	}))
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaRead)
	if !strings.Contains(err.Error(), "schema open failed") {
		t.Fatalf("Compile() error = %v, want open error", err)
	}

	_, err = xsd.Compile(xsd.Open("schema.xsd", func() (io.ReadCloser, error) {
		return nil, nil //nolint:nilnil // The opener contract rejects a nil reader without an error.
	}))
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaRead)
	if !strings.Contains(err.Error(), "schema opener returned a nil reader") {
		t.Fatalf("Compile() error = %v, want nil reader rejection", err)
	}
}

func TestNewSessionRejectsInvalidOptions(t *testing.T) {
	t.Parallel()

	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}

	session, err := engine.NewSession(xsd.ValidateOptions{MaxErrors: -1})
	if session != nil {
		t.Fatal("NewSession() session is non-nil for invalid options")
	}
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationOption)
}

func TestNewSessionRejectsMissingEngineState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		engine *xsd.Engine
	}{
		{name: "nil engine"},
		{name: "zero engine", engine: new(xsd.Engine)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			session, err := test.engine.NewSession(xsd.ValidateOptions{})
			if session != nil {
				t.Fatal("NewSession() returned a session without compiled engine state")
			}
			expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationSession)
		})
	}
}

type blockingReader struct {
	data    *strings.Reader
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (r *blockingReader) Read(p []byte) (int, error) {
	r.once.Do(func() {
		close(r.started)
		<-r.release
	})
	return r.data.Read(p)
}

func TestCopiedSessionRejectsOverlappingValidationBeforeReading(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)))
	if err != nil {
		t.Fatal(err)
	}
	session, err := engine.NewSession(xsd.ValidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	copySession := *session
	activeReader := &blockingReader{
		data:    strings.NewReader(`<root/>`),
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	activeErr := make(chan error, 1)
	go func() { activeErr <- session.Validate(activeReader) }()
	<-activeReader.started

	losingReads := 0
	err = copySession.Validate(countingReader{read: func([]byte) (int, error) {
		losingReads++
		return 0, io.EOF
	}})

	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationSession)
	if losingReads != 0 {
		t.Fatalf("overlapping Validate() consumed losing reader %d times", losingReads)
	}

	close(activeReader.release)
	if err := <-activeErr; err != nil {
		t.Fatalf("active Validate() error = %v", err)
	}
	if err := copySession.Validate(strings.NewReader(`<root/>`)); err != nil {
		t.Fatalf("Validate() after overlap error = %v", err)
	}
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

func TestCopiedEngineSharesPublishedSchema(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:int"/></xs:schema>`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	engineCopy := *engine

	var wg sync.WaitGroup
	for _, e := range []*xsd.Engine{engine, &engineCopy} {
		wg.Add(1)
		go func(e *xsd.Engine) {
			defer wg.Done()
			if err := e.Validate(strings.NewReader(`<root>7</root>`)); err != nil {
				t.Errorf("Validate() error = %v", err)
			}
		}(e)
	}
	wg.Wait()
}

// TestEngineConcurrentValidation is the executable form of the runtime schema
// sharing contract: sessions only read the schema published to an Engine. The
// schema routes workers through identity key/keyref tables, attribute default
// and fixed values, a variable-length pattern facet, a wide DFA row index, a
// substitution group, and xs:ID/xs:IDREF tracking.
func TestEngineConcurrentValidation(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="head" type="xs:string" abstract="true"/>
  <xs:element name="sub" type="xs:string" substitutionGroup="head"/>
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="item" maxOccurs="unbounded">
          <xs:complexType>
            <xs:choice>
              <xs:element name="c1" type="xs:string"/>
              <xs:element name="c2" type="xs:string"/>
              <xs:element name="c3" type="xs:string"/>
              <xs:element name="c4" type="xs:string"/>
              <xs:element name="c5" type="xs:string"/>
              <xs:element name="c6" type="xs:string"/>
              <xs:element name="c7" type="xs:string"/>
              <xs:element name="c8" type="xs:string"/>
              <xs:element ref="head"/>
            </xs:choice>
            <xs:attribute name="id" type="xs:ID" use="required"/>
            <xs:attribute name="mode" type="xs:string" default="std"/>
            <xs:attribute name="kind" type="xs:string" fixed="leaf"/>
            <xs:attribute name="code">
              <xs:simpleType>
                <xs:restriction base="xs:string">
                  <xs:pattern value="[a-z]+[0-9]*"/>
                </xs:restriction>
              </xs:simpleType>
            </xs:attribute>
          </xs:complexType>
        </xs:element>
        <xs:element name="link" minOccurs="0" maxOccurs="unbounded">
          <xs:complexType>
            <xs:attribute name="ref" type="xs:IDREF" use="required"/>
          </xs:complexType>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
    <xs:key name="itemKey">
      <xs:selector xpath="item"/>
      <xs:field xpath="@id"/>
    </xs:key>
    <xs:keyref name="linkRef" refer="itemKey">
      <xs:selector xpath="link"/>
      <xs:field xpath="@ref"/>
    </xs:keyref>
  </xs:element>
</xs:schema>`)))

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	docs := []struct {
		xml   string
		valid bool
	}{
		{`<root><item id="a1" code="abc12"><c5>x</c5></item><item id="a2" kind="leaf"><sub>y</sub></item><link ref="a1"/></root>`, true},
		{`<root><item id="b1"><c1>x</c1></item><link ref="missing"/></root>`, false},
		{`<root><item id="b2" code="123"><c8>x</c8></item></root>`, false},
		{`<root><item id="b3" kind="other"><c2>x</c2></item></root>`, false},
	}
	check := func(name string, validate func(io.Reader) error) {
		for i, doc := range docs {
			err := validate(strings.NewReader(doc.xml))
			if doc.valid && err != nil {
				t.Errorf("%s doc %d: Validate() error = %v", name, i, err)
				return
			}
			if !doc.valid && err == nil {
				t.Errorf("%s doc %d: Validate() succeeded, want error", name, i)
				return
			}
		}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 25 {
				check("engine", func(r io.Reader) error { return engine.Validate(r) })
			}
		})
		wg.Go(func() {
			session, err := engine.NewSession(xsd.ValidateOptions{})
			if err != nil {
				t.Errorf("NewSession() error = %v", err)
				return
			}
			for range 25 {
				check("session", func(r io.Reader) error { return session.Validate(r) })
			}
		})
	}
	wg.Wait()
}

func TestCopiedSessionResolvesQNameValuesWithCopyState(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:QName"/>
</xs:schema>`)))

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	session, err := engine.NewSession(xsd.ValidateOptions{})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	copySession := *session
	if err := copySession.Validate(strings.NewReader(`<root xmlns:p="urn:test">p:item</root>`)); err != nil {
		t.Fatalf("copied Session.Validate() error = %v", err)
	}
}

func expectCategoryCode(t *testing.T, err error, category xsderrors.Category, code xsderrors.Code) {
	t.Helper()
	x, ok := errors.AsType[*xsderrors.Error](err)
	if !ok {
		t.Fatalf("error %v is not *xsderrors.Error", err)
	}
	if x.Category() != category || x.Code() != code {
		t.Fatalf("error = %s/%s, want %s/%s; err=%v", x.Category(), x.Code(), category, code, err)
	}
}
