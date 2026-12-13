package schema_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestCompileSourceLimitKeepsSourcePathForJoinedAcquisitionErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name     string
		readErr  error
		closeErr error
	}{
		{name: "read", readErr: errors.New("read failed at limit")},
		{name: "close", closeErr: errors.New("close failed at limit")},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := schema.Compile(schema.Options{MaxSchemaSourceBytes: 1}, []source.Source{source.Opener("schema.xsd", func() (io.ReadCloser, error) {
				return &sourceRegressionReadCloser{
					Reader:   strings.NewReader("ab"),
					readErr:  test.readErr,
					closeErr: test.closeErr,
				}, nil
			})})
			if err == nil {
				t.Fatal("Compile() succeeded beyond source limit")
			}
			wantCause := test.readErr
			if wantCause == nil {
				wantCause = test.closeErr
			}
			if !errors.Is(err, wantCause) {
				t.Fatalf("Compile() error = %v, want cause %v", err, wantCause)
			}
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit || diagnostic.Path() != "schema.xsd" {
				t.Fatalf("Compile() diagnostic = %v, want schema limit at schema.xsd", err)
			}
			flat := xsderrors.Flatten(err)
			if len(flat) < 2 {
				t.Fatalf("Flatten(Compile()) = %v, want limit plus acquisition cause", flat)
			}
			limit, ok := flat[0].(*xsderrors.Error) //nolint:errorlint // Flatten must expose the direct located diagnostic.
			if !ok || limit.Path() != "schema.xsd" {
				t.Fatalf("Flatten()[0] = %T %v, want located schema limit", flat[0], flat[0])
			}
		})
	}
}

func TestTotalByteLimitDoesNotNameTheSourceByteLimit(t *testing.T) {
	t.Parallel()

	closeErr := errors.New("close failed at total limit")
	_, err := schema.Compile(schema.Options{MaxSchemaSourceBytes: 100, MaxSchemaTotalBytes: 1}, []source.Source{source.Opener("schema.xsd", func() (io.ReadCloser, error) {
		return &sourceRegressionReadCloser{Reader: strings.NewReader("ab"), closeErr: closeErr}, nil
	})})
	expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
	if !errors.Is(err, closeErr) {
		t.Fatalf("Compile() error = %v, want the close failure kept", err)
	}
	for _, entry := range xsderrors.Flatten(err) {
		if strings.Contains(entry.Error(), "MaxSchemaSourceBytes") {
			t.Fatalf("Flatten() entry %q names MaxSchemaSourceBytes, which is 100 for a 2-byte source", entry)
		}
	}
}

func TestTotalByteLimitKeepsACallerReadErrorThatIsASchemaLimit(t *testing.T) {
	t.Parallel()

	_, inner := schema.Compile(schema.Options{MaxSchemaSourceBytes: 1}, []source.Source{source.Bytes("inner.xsd", []byte("ab"))})
	expectSourceCode(t, inner, xsderrors.CodeSchemaLimit)
	_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: 1}, []source.Source{source.Opener("o.xsd", func() (io.ReadCloser, error) {
		return &sourceRegressionReadCloser{Reader: strings.NewReader("ab"), readErr: inner}, nil
	})})
	if !errors.Is(err, inner) {
		t.Fatalf("Compile() error = %v, want the reader's own failure kept", err)
	}
}

// A schema.limit diagnostic returned by a caller's reader is the caller's
// read failure, not this compilation's own limit.
func TestCallerReaderSchemaLimitErrorIsSchemaRead(t *testing.T) {
	t.Parallel()

	_, inner := schema.Compile(schema.Options{MaxSchemaSourceBytes: 1}, []source.Source{source.Bytes("inner.xsd", []byte("ab"))})
	expectSourceCode(t, inner, xsderrors.CodeSchemaLimit)
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Opener("o.xsd", func() (io.ReadCloser, error) {
		return &sourceRegressionReadCloser{
			Reader:  strings.NewReader(`<xs:schema ` + sourceLedgerNS + `>`),
			readErr: inner,
		}, nil
	})})
	diagnostic := sourceDiagnostic(t, err, xsderrors.CodeSchemaRead)
	if diagnostic.Path() != "o.xsd" {
		t.Fatalf("Path() = %q, want o.xsd: %v", diagnostic.Path(), err)
	}
	if !errors.Is(err, inner) {
		t.Fatalf("error = %v, want cause %v", err, inner)
	}
}

type sourceRegressionReadCloser struct {
	*strings.Reader

	readErr  error
	closeErr error
}

func (r *sourceRegressionReadCloser) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n > 0 && r.readErr != nil {
		return n, r.readErr
	}
	return n, err
}

func (r *sourceRegressionReadCloser) Close() error { return r.closeErr }

const sourceLedgerNS = `xmlns:xs="http://www.w3.org/2001/XMLSchema"`

func ledgerSchema(targetNamespace string, imports ...string) string {
	var b strings.Builder
	b.WriteString(`<xs:schema ` + sourceLedgerNS + ` targetNamespace="` + targetNamespace + `">`)
	for _, location := range imports {
		b.WriteString(`<xs:import namespace="urn:` + location + `" schemaLocation="` + location + `.xsd"/>`)
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

func sourceDiagnostic(t *testing.T, err error, code xsderrors.Code) *xsderrors.Error {
	t.Helper()
	x, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || x.Code() != code {
		t.Fatalf("error = %v, want %s", err, code)
	}
	return x
}

func expectSourceCode(t *testing.T, err error, code xsderrors.Code) {
	t.Helper()
	if sourceDiagnostic(t, err, code) == nil {
		t.Fatal("no diagnostic")
	}
}

func TestSchemaSourceLimitCountsLoadedDocuments(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	a := write("a.xsd", `<xs:schema `+sourceLedgerNS+` targetNamespace="urn:a"><xs:import namespace="urn:b" schemaLocation="b.xsd"/></xs:schema>`)
	b := write("b.xsd", `<xs:schema `+sourceLedgerNS+` targetNamespace="urn:b"/>`)
	missing := write("missing.xsd", `<xs:schema `+sourceLedgerNS+` targetNamespace="urn:m"><xs:import namespace="urn:x" schemaLocation="x1.xsd"/><xs:import namespace="urn:y" schemaLocation="x2.xsd"/><xs:import namespace="urn:z" schemaLocation="x3.xsd"/></xs:schema>`)

	if _, err := schema.Compile(schema.Options{MaxSchemaSources: 2}, []source.Source{source.File(a), source.File(b)}); err != nil {
		t.Fatalf("explicit file also imported, limit 2: %v", err)
	}
	if _, err := schema.Compile(schema.Options{MaxSchemaSources: 2}, []source.Source{source.File(a)}); err != nil {
		t.Fatalf("file and import, limit 2: %v", err)
	}
	_, err := schema.Compile(schema.Options{MaxSchemaSources: 1}, []source.Source{source.File(a)})
	expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
	if _, err := schema.Compile(schema.Options{MaxSchemaSources: 1}, []source.Source{source.File(missing)}); err != nil {
		t.Fatalf("unavailable targets must not count: %v", err)
	}
}

// commonGraph is a root importing 20 schemas that each import one common
// schema, served from memory or through openers.
type commonGraph struct {
	files              map[string]string
	root               string
	distinct, allReach int64
}

func newCommonGraph() commonGraph {
	g := commonGraph{files: map[string]string{}, root: "root.xsd"}
	var locations []string
	for i := range 20 {
		name := "c" + strconv.Itoa(i)
		locations = append(locations, name)
		g.files[name+".xsd"] = ledgerSchema("urn:"+name, "common")
	}
	g.files["common.xsd"] = ledgerSchema("urn:common")
	g.files["root.xsd"] = ledgerSchema("urn:root", locations...)
	for name, content := range g.files {
		g.distinct += int64(len(content))
		g.allReach += int64(len(content))
		if name == "common.xsd" {
			g.allReach += 19 * int64(len(content))
		}
	}
	return g
}

func (g commonGraph) bytesRoot() source.Source {
	sources := make(map[string]source.Source, len(g.files))
	for name, content := range g.files {
		sources[name] = source.Bytes(name, []byte(content))
	}
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		src, ok := sources[location]
		if !ok {
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}
		return src, nil
	})
	return sources[g.root].WithResolver(resolver)
}

func (g commonGraph) openerRoot() source.Source {
	opener := func(name string) source.Source {
		return source.Opener(name, func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(g.files[name])), nil })
	}
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if _, ok := g.files[location]; !ok {
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}
		return opener(location), nil
	})
	return opener(g.root).WithResolver(resolver)
}

func TestSchemaSourceBytesLedgerChargesPrebuiltInMemoryRepeatsOnce(t *testing.T) {
	t.Parallel()
	g := newCommonGraph()
	for _, total := range []int64{g.distinct, g.distinct - 1} {
		_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: total}, []source.Source{g.bytesRoot()})
		if total == g.distinct && err != nil {
			t.Fatalf("distinct total %d: %v", total, err)
		}
		if total != g.distinct {
			expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
		}
	}
	if _, err := schema.Compile(schema.Options{MaxSchemaSources: 22}, []source.Source{g.bytesRoot()}); err != nil {
		t.Fatalf("limit 22: %v", err)
	}
	_, err := schema.Compile(schema.Options{MaxSchemaSources: 21}, []source.Source{g.bytesRoot()})
	expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestInMemorySourcePresentedAgainIsChargedUnlessItIsTheSameValue(t *testing.T) {
	t.Parallel()
	const includes = 16
	types := []byte(`<xs:schema ` + sourceLedgerNS + `><xs:complexType name="T"><xs:sequence/></xs:complexType></xs:schema>`)
	rootData := []byte(`<xs:schema ` + sourceLedgerNS + `>` + strings.Repeat(`<xs:include schemaLocation="types.xsd"/>`, includes) + `</xs:schema>`)
	prebuilt := source.Bytes("types.xsd", types)
	for _, test := range []struct {
		name    string
		resolve source.Resolver
		charged int
	}{
		{
			name:    "one value returned for every reference",
			resolve: func(_, _ string) (source.Source, error) { return prebuilt, nil },
			charged: len(rootData) + len(types),
		},
		{
			name:    "a value built for every reference",
			resolve: func(_, _ string) (source.Source, error) { return source.Bytes("types.xsd", types), nil },
			charged: len(rootData) + includes*len(types),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			compile := func(total int) error {
				_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: int64(total)},
					[]source.Source{source.Bytes("root.xsd", rootData).WithResolver(test.resolve)})
				return err
			}
			if err := compile(test.charged); err != nil {
				t.Fatalf("MaxSchemaTotalBytes=%d: %v, want the set to compile", test.charged, err)
			}
			err := compile(test.charged - 1)
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit || !strings.Contains(diagnostic.Message(), "MaxSchemaTotalBytes") {
				t.Fatalf("MaxSchemaTotalBytes=%d: %v, want schema.limit naming MaxSchemaTotalBytes", test.charged-1, err)
			}
		})
	}
}

func TestChargedContentsAreIndependentOfResolutionOrder(t *testing.T) {
	t.Parallel()
	leaf := []byte(`<xs:schema ` + sourceLedgerNS + `/>`)
	child := []byte(`<xs:schema ` + sourceLedgerNS + `><xs:include schemaLocation="leaf.xsd"/></xs:schema>`)
	root := []byte(`<xs:schema ` + sourceLedgerNS + `>` + strings.Repeat(`<xs:include schemaLocation="child.xsd"/>`, 3) + `</xs:schema>`)
	contents := map[byte]source.Source{'A': source.Bytes("child.xsd", child), 'B': source.Bytes("child.xsd", child)}
	total := int64(len(root) + 2*len(child) + len(leaf))
	for _, order := range []string{"ABB", "BAB", "BBA"} {
		for _, limit := range []int64{total, total - 1} {
			children, leaves := 0, 0
			resolve := func(_, location string) (source.Source, error) {
				switch location {
				case "child.xsd":
					children++
					return contents[order[children-1]], nil
				case "leaf.xsd":
					leaves++
					return source.Bytes(location, leaf), nil
				}
				return source.Source{}, xsderrors.ErrSchemaNotFound
			}
			_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: limit},
				[]source.Source{source.Bytes("root.xsd", root).WithResolver(resolve)})
			if limit == total {
				if err != nil {
					t.Fatalf("%s at exact limit: %v", order, err)
				}
			} else {
				expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
			}
			if children != 3 || leaves != 1 {
				t.Errorf("%s at %d bytes: %d child and %d leaf resolutions, want 3 and 1", order, limit, children, leaves)
			}
		}
	}
}

func TestInMemorySourcePassedTwiceIsChargedOnce(t *testing.T) {
	t.Parallel()
	data := []byte(`<xs:schema ` + sourceLedgerNS + `/>`)
	value := source.Bytes("schema.xsd", data)
	miss := source.Resolver(func(_, _ string) (source.Source, error) { return source.Source{}, xsderrors.ErrSchemaNotFound })
	for _, test := range []struct {
		name    string
		sources []source.Source
	}{
		{"the same value", []source.Source{value, value}},
		{"a copy with a resolver", []source.Source{value, value.WithResolver(miss)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if _, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: int64(len(data))}, slices.Clone(test.sources)); err != nil {
				t.Fatalf("MaxSchemaTotalBytes=%d: %v, want the set to compile", len(data), err)
			}
			_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: int64(len(data) - 1)}, slices.Clone(test.sources))
			expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
		})
	}
}

// fileRoot writes the graph to disk and returns its root as a built-in file
// source.
func (g commonGraph) fileRoot(t *testing.T) source.Source {
	t.Helper()
	return source.File(filepath.Join(writeSchemaFiles(t, g.files), g.root))
}

func writeSchemaFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestSchemaSourceBytesLedgerChargesFileRepeatsOnce(t *testing.T) {
	t.Parallel()
	g := newCommonGraph()
	if _, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: g.distinct}, []source.Source{g.fileRoot(t)}); err != nil {
		t.Fatalf("distinct total %d: %v", g.distinct, err)
	}
	_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: g.distinct - 1}, []source.Source{g.fileRoot(t)})
	expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestSchemaSourceFileExplicitAndReferencedIsChargedOnce(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"a.xsd": ledgerSchema("urn:a", "b"),
		"b.xsd": `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:b"/>`,
	}
	dir := writeSchemaFiles(t, files)
	total := int64(len(files["a.xsd"]) + len(files["b.xsd"]))
	sources := func() []source.Source {
		return []source.Source{source.File(filepath.Join(dir, "a.xsd")), source.File(filepath.Join(dir, "b.xsd"))}
	}
	if _, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: total}, sources()); err != nil {
		t.Fatalf("budget %d: %v", total, err)
	}
	_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: total - 1}, sources())
	expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestSchemaSourceFileResolutionContextDoesNotRepeatCharge(t *testing.T) {
	t.Parallel()
	content := `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:a"/>`
	path := filepath.Join(writeSchemaFiles(t, map[string]string{"a.xsd": content}), "a.xsd")
	custom := source.Resolver(func(_, _ string) (source.Source, error) { return source.Source{}, xsderrors.ErrSchemaNotFound })
	sources := func() []source.Source {
		return []source.Source{source.File(path), source.File(path).WithResolver(custom)}
	}
	size := int64(len(content))
	if _, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: size}, sources()); err != nil {
		t.Fatalf("budget %d: %v", size, err)
	}
	_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: size - 1}, sources())
	expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestSchemaSourceFileSecondContextStillResolvesDescendants(t *testing.T) {
	t.Parallel()
	const rootText = `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:root"><xs:import namespace="urn:x" schemaLocation="x.xsd"/></xs:schema>`
	dir := writeSchemaFiles(t, map[string]string{"root.xsd": rootText})
	path := filepath.Join(dir, "root.xsd")
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if location != "x.xsd" {
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}
		return source.Bytes(filepath.Join(dir, "x.xsd"), []byte(`<xs:schema `+sourceLedgerNS+` targetNamespace="urn:x"><xs:element name="e" type="xs:string"/></xs:schema>`)), nil
	})
	rt, err := schema.Compile(schema.Options{}, []source.Source{source.File(path), source.File(path).WithResolver(resolver)})
	if err != nil {
		t.Fatal(err)
	}
	if err := validateWithRuntime(rt, `<e xmlns="urn:x">v</e>`); err != nil {
		t.Fatalf("Validate() = %v, want element e resolved through the second context", err)
	}
}

func TestSchemaSourceFileAfterOpenerIsReadOnce(t *testing.T) {
	t.Parallel()
	dContent := `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:d"/>`
	rootText := `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:root"><xs:import namespace="urn:d" schemaLocation="d.xsd"/><xs:import namespace="urn:d" schemaLocation="d.xsd"/></xs:schema>`
	path := filepath.Join(writeSchemaFiles(t, map[string]string{"d.xsd": dContent}), "d.xsd")
	sources := func() []source.Source {
		resolver := source.Resolver(func(_, _ string) (source.Source, error) { return source.File(path), nil })
		return []source.Source{
			source.Opener(path, func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(dContent)), nil }),
			source.Bytes("root.xsd", []byte(rootText)).WithResolver(resolver),
		}
	}
	// The explicit opener source is charged once, the first file edge is
	// read and compared once, and the second file edge is not reread.
	budget := 2*int64(len(dContent)) + int64(len(rootText))
	if _, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: budget}, sources()); err != nil {
		t.Fatalf("budget %d: %v", budget, err)
	}
	_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: budget - 1}, sources())
	expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestSchemaSourceFileContentMismatchAcrossKindsIsReferenceError(t *testing.T) {
	t.Parallel()
	onDisk := `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:d"/>`
	other := []byte(`<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:y"/>`)
	path := filepath.Join(writeSchemaFiles(t, map[string]string{"d.xsd": onDisk}), "d.xsd")
	otherOpener := source.Opener(path, func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(string(other))), nil })
	for name, sources := range map[string][]source.Source{
		"different opener then file": {otherOpener, source.File(path)},
		"file then different opener": {source.File(path), otherOpener},
		"different bytes then file":  {source.Bytes(path, other), source.File(path)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := schema.Compile(schema.Options{}, sources)
			expectSourceCode(t, err, xsderrors.CodeSchemaReference)
		})
	}
}

// A repeated file edge is not reread, but the reference it carries is still
// checked against the loaded document.
func TestSchemaSourceFileSkippedEdgeStillValidatesReference(t *testing.T) {
	t.Parallel()
	common := `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:common"/>`
	good := `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:a"><xs:import namespace="urn:common" schemaLocation="common.xsd"/></xs:schema>`
	bad := `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:b"><xs:import namespace="urn:wrong" schemaLocation="common.xsd"/></xs:schema>`
	dir := writeSchemaFiles(t, map[string]string{"a.xsd": good, "b.xsd": bad, "common.xsd": common})
	a, b := filepath.Join(dir, "a.xsd"), filepath.Join(dir, "b.xsd")
	_, alone := schema.Compile(schema.Options{}, []source.Source{source.File(b)})
	want := sourceDiagnostic(t, alone, xsderrors.CodeSchemaReference).Code()
	distinct := int64(len(common) + len(good) + len(bad))
	_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: distinct}, []source.Source{source.File(a), source.File(b)})
	expectSourceCode(t, err, want)
}

func TestSchemaSourceBytesLedgerChargesOpenerRepeatsAgain(t *testing.T) {
	t.Parallel()
	g := newCommonGraph()
	_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: g.distinct}, []source.Source{g.openerRoot()})
	expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
	if _, compileErr := schema.Compile(schema.Options{MaxSchemaTotalBytes: g.allReach}, []source.Source{g.openerRoot()}); compileErr != nil {
		t.Fatalf("sum over every reach: %v", compileErr)
	}
	_, err = schema.Compile(schema.Options{MaxSchemaTotalBytes: g.allReach - 1}, []source.Source{g.openerRoot()})
	expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestRootReferenceFailurePrecedesDescendantResolution(t *testing.T) {
	t.Parallel()
	const root = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="dir/">
  <xs:import namespace="urn:first"/>
  <xs:include schemaLocation="a.xsd" xml:base="sub/"/>
  <xs:import namespace="urn:second"/>
  <xs:include schemaLocation="b.xsd"/>
</xs:schema>`
	const child = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="nested.xsd"/></xs:schema>`
	failure := errors.New("b.xsd unavailable")
	type call struct{ base, location string }
	var calls []call
	resolve := func(base, location string) (source.Source, error) {
		calls = append(calls, call{base, location})
		switch location {
		case "a.xsd":
			return source.Bytes("a.xsd", []byte(child)), nil
		case "b.xsd":
			return source.Source{}, failure
		default:
			return source.Source{}, errors.New("unexpected reference " + location)
		}
	}
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(root)).WithResolver(resolve)})
	if want := []call{{"dir/sub/", "a.xsd"}, {"dir/", "b.xsd"}}; !slices.Equal(calls, want) {
		t.Fatalf("resolver calls = %q, want %q", calls, want)
	}
	diagnostic := sourceDiagnostic(t, err, xsderrors.CodeSchemaRead)
	if !errors.Is(err, failure) || diagnostic.Path() != "root.xsd" || diagnostic.Line() != 5 {
		t.Fatalf("Compile() = %v, want b.xsd failure at root.xsd:5", err)
	}
}

func TestSchemaSourceLimitFailuresAreLocated(t *testing.T) {
	t.Parallel()
	const rootText = "<xs:schema " + sourceLedgerNS + " targetNamespace=\"urn:root\">\n" +
		"  <xs:import namespace=\"urn:a\" schemaLocation=\"a.xsd\"/>\n" +
		"  <xs:import namespace=\"urn:b\" schemaLocation=\"b.xsd\"/>\n" +
		"</xs:schema>"
	files := map[string]string{
		"a.xsd": `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:a"/>`,
		"b.xsd": `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:b"/>`,
	}
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		content, ok := files[location]
		if !ok {
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}
		return source.Bytes(location, []byte(content)), nil
	})
	root := source.Bytes("root.xsd", []byte(rootText)).WithResolver(resolver)

	t.Run("total bytes through import", func(t *testing.T) {
		t.Parallel()
		limit := int64(len(rootText) + len(files["a.xsd"]) + len(files["b.xsd"]) - 1)
		_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: limit}, []source.Source{root})
		x := sourceDiagnostic(t, err, xsderrors.CodeSchemaLimit)
		if !strings.Contains(err.Error(), "MaxSchemaTotalBytes") || x.Path() != "root.xsd" || x.Line() != 3 || x.Column() != 3 {
			t.Fatalf("location = %s:%d:%d (%v), want root.xsd:3:3 naming MaxSchemaTotalBytes", x.Path(), x.Line(), x.Column(), err)
		}
	})
	t.Run("total bytes on explicit source", func(t *testing.T) {
		t.Parallel()
		_, err := schema.Compile(schema.Options{MaxSchemaTotalBytes: int64(len(rootText) - 1)}, []source.Source{root})
		x := sourceDiagnostic(t, err, xsderrors.CodeSchemaLimit)
		if x.Path() != "root.xsd" {
			t.Fatalf("Path() = %q, want root.xsd (%v)", x.Path(), err)
		}
	})
	t.Run("source count through import of an opener source", func(t *testing.T) {
		t.Parallel()
		openerResolver := source.Resolver(func(_, location string) (source.Source, error) {
			return source.Opener(location, func() (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader(files[location])), nil
			}), nil
		})
		_, err := schema.Compile(schema.Options{MaxSchemaSources: 2}, []source.Source{source.Bytes("root.xsd", []byte(rootText)).WithResolver(openerResolver)})
		x := sourceDiagnostic(t, err, xsderrors.CodeSchemaLimit)
		if x.Path() != "root.xsd" || x.Line() != 3 || x.Column() != 3 {
			t.Fatalf("location = %s:%d:%d (%v), want root.xsd:3:3", x.Path(), x.Line(), x.Column(), err)
		}
	})
	t.Run("source count through import", func(t *testing.T) {
		t.Parallel()
		_, err := schema.Compile(schema.Options{MaxSchemaSources: 2}, []source.Source{root})
		x := sourceDiagnostic(t, err, xsderrors.CodeSchemaLimit)
		if !strings.Contains(err.Error(), "MaxSchemaSources") || x.Path() != "root.xsd" || x.Line() != 3 || x.Column() != 3 {
			t.Fatalf("location = %s:%d:%d (%v), want root.xsd:3:3 naming MaxSchemaSources", x.Path(), x.Line(), x.Column(), err)
		}
	})
}

func TestSchemaSourceIdentityContentMismatchIsReferenceError(t *testing.T) {
	t.Parallel()
	const rootText = `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:root"><xs:import namespace="urn:x" schemaLocation="x.xsd"/><xs:import namespace="urn:x" schemaLocation="x.xsd"/></xs:schema>`
	for name, second := range map[string]string{
		"same length":      `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:y"/>`,
		"different length": `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:xx"/>`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			resolver := source.Resolver(func(_, _ string) (source.Source, error) {
				calls++
				if calls == 1 {
					return source.Bytes("x.xsd", []byte(`<xs:schema `+sourceLedgerNS+` targetNamespace="urn:x"/>`)), nil
				}
				return source.Bytes("x.xsd", []byte(second)), nil
			})
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(rootText)).WithResolver(resolver)})
			expectSourceCode(t, err, xsderrors.CodeSchemaReference)
		})
	}
}

func TestSchemaSourceIdentityOpenerContentMismatchIsReferenceError(t *testing.T) {
	t.Parallel()
	const rootText = `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:root"><xs:import namespace="urn:x" schemaLocation="x.xsd"/><xs:import namespace="urn:x" schemaLocation="x.xsd"/></xs:schema>`
	calls := 0
	resolver := source.Resolver(func(_, _ string) (source.Source, error) {
		calls++
		content := `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:x"/>`
		if calls > 1 {
			content = `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:y"/>`
		}
		return source.Opener("x.xsd", func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(content)), nil }), nil
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(rootText)).WithResolver(resolver)})
	expectSourceCode(t, err, xsderrors.CodeSchemaReference)
}

// readCountingCloser counts the bytes read from its body and the closes.
type readCountingCloser struct {
	io.Reader

	read     *int
	closes   *int
	closeErr error
}

func (c readCountingCloser) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	*c.read += n
	return n, err
}

func (c readCountingCloser) Close() error { *c.closes++; return c.closeErr }

func TestOverLimitSchemaSourceIsOpenedOnceAndClosed(t *testing.T) {
	t.Parallel()
	const rootText = `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:root"><xs:import namespace="urn:a" schemaLocation="a.xsd"/><xs:import namespace="urn:b" schemaLocation="b.xsd"/></xs:schema>`
	body := `<xs:schema ` + sourceLedgerNS + ` targetNamespace="urn:a">` + strings.Repeat(" ", 1<<20) + `</xs:schema>`
	run := func(t *testing.T, closeErr error) (opens, closes, read, calls int, err error) {
		t.Helper()
		resolver := source.Resolver(func(_, location string) (source.Source, error) {
			calls++
			return source.Opener(location, func() (io.ReadCloser, error) {
				opens++
				return readCountingCloser{Reader: strings.NewReader(body), read: &read, closes: &closes, closeErr: closeErr}, nil
			}), nil
		})
		_, err = schema.Compile(schema.Options{MaxSchemaSources: 1}, []source.Source{source.Bytes("root.xsd", []byte(rootText)).WithResolver(resolver)})
		return opens, closes, read, calls, err
	}
	t.Run("closed unread", func(t *testing.T) {
		t.Parallel()
		opens, closes, read, calls, err := run(t, nil)
		expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
		if opens != 1 || closes != 1 || read != 0 || calls != 1 {
			t.Fatalf("opens=%d closes=%d bytes read=%d resolver calls=%d, want 1, 1, 0, 1", opens, closes, read, calls)
		}
	})
	t.Run("close error is joined", func(t *testing.T) {
		t.Parallel()
		closeErr := errors.New("close failed")
		_, _, _, _, err := run(t, closeErr)
		expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
		if !errors.Is(err, closeErr) {
			t.Fatalf("err = %v, want it to wrap the close error", err)
		}
	})
}

// TestSchemaSourceLimitDoesNotRejectReloadedOpenerDocument pins that reaching
// an already loaded opener document at the limit is not a new document.
func TestSchemaSourceLimitDoesNotRejectReloadedOpenerDocument(t *testing.T) {
	t.Parallel()
	g := newCommonGraph()
	if _, err := schema.Compile(schema.Options{MaxSchemaSources: 22}, []source.Source{g.openerRoot()}); err != nil {
		t.Fatalf("limit 22: %v", err)
	}
	_, err := schema.Compile(schema.Options{MaxSchemaSources: 21}, []source.Source{g.openerRoot()})
	expectSourceCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestBareEmptyAuthoritySchemaLocationIsAnUnavailableReference(t *testing.T) {
	t.Parallel()

	for _, reference := range []string{
		`<xs:include schemaLocation="//"/>`,
		`<xs:import namespace="urn:other" schemaLocation="//"/>`,
	} {
		xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">` + reference +
			`<xs:element name="root" type="xs:string"/></xs:schema>`
		rootPath := filepath.Join(t.TempDir(), "root.xsd")
		if err := os.WriteFile(rootPath, []byte(xsdText), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)}); err != nil {
			t.Errorf("Compile(%s) error = %v, want the reference skipped", reference, err)
		}
		var locations []string
		resolver := source.Resolver(func(_, location string) (source.Source, error) {
			locations = append(locations, location)
			return source.Source{}, xsderrors.ErrSchemaNotFound
		})
		if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(xsdText)).WithResolver(resolver)}); err != nil {
			t.Errorf("Compile(%s) with a resolver error = %v", reference, err)
		}
		if len(locations) != 1 || locations[0] != "//" {
			t.Errorf("Compile(%s) asked the resolver for %q, want [\"//\"]", reference, locations)
		}
	}
}

func TestResolverIsConsultedWhenXMLBaseCannotBeComposed(t *testing.T) {
	t.Parallel()

	const child = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="child"/></xs:schema>`
	type call struct{ base, location string }
	for _, test := range []struct {
		name     string
		source   string
		location string
	}{
		{name: "opaque name and relative location", source: "urn:root", location: "child.xsd"},
		{name: "opaque name and absolute location", source: "urn:root", location: "https://example.test/child.xsd"},
		{name: "opaque name with a path", source: "classpath:schemas/root.xsd", location: "child.xsd"},
		{name: "scheme-shaped name that is not a URI", source: "x:%zz", location: "child.xsd"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="sub/">` +
				`<xs:include schemaLocation="` + test.location + `"/></xs:schema>`
			var calls []call
			resolver := source.Resolver(func(base, location string) (source.Source, error) {
				calls = append(calls, call{base: base, location: location})
				return source.Bytes("child.xsd", []byte(child)), nil
			})
			rt, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes(test.source, []byte(root)).WithResolver(resolver)})
			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			if want := []call{{base: "", location: test.location}}; !slices.Equal(calls, want) {
				t.Errorf("resolver calls = %+v, want %+v", calls, want)
			}
			if err := validateWithRuntime(rt, `<child/>`); err != nil {
				t.Errorf("Validate(<child/>) error = %v, want the resolver's document included", err)
			}
		})
	}
}
