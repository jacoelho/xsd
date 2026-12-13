package schema

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestTargetContextViewsShareSemanticSourceArena(t *testing.T) {
	t.Parallel()
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	common := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="shared" type="xs:string"/></xs:schema>`)
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if location == "common.xsd" {
			return source.Bytes("common.xsd", common), nil
		}
		return source.Source{}, xsderrors.ErrSchemaNotFound
	})
	root := func(name, target string) source.Source {
		data := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="` + target + `"><xs:include schemaLocation="common.xsd"/></xs:schema>`)
		return source.Bytes(name, data).WithResolver(resolver)
	}
	work := newWorkBudget(dependencyWorkBudget, limits.MaxSchemaDependencySteps)
	graph, err := loadSchemaGraphOwned([]source.Source{root("a.xsd", "urn:a"), root("b.xsd", "urn:b")}, limits, &work, testSchemaPatterns(limits))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := graph.plan()
	if err != nil {
		t.Fatal(err)
	}
	var commonViews []*schemaSetDocument
	for i := range plan.documents {
		if plan.documents[i].doc.name == "common.xsd" {
			commonViews = append(commonViews, &plan.documents[i])
		}
	}
	if len(commonViews) != 2 {
		t.Fatalf("common views = %d, want 2", len(commonViews))
	}
	if commonViews[0].doc != commonViews[1].doc {
		t.Fatal("chameleon views copied the semantic source document")
	}
	if commonViews[0].doc.root != commonViews[1].doc.root {
		t.Fatal("chameleon views do not share one source tree")
	}
	if nodeKey(commonViews[0], commonViews[0].doc.root) == nodeKey(commonViews[1], commonViews[1].doc.root) {
		t.Fatal("chameleon views lost effective-context identity")
	}
}

func TestSchemaSetAggregateLimits(t *testing.T) {
	t.Parallel()

	rootData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/></xs:schema>`)
	childData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if location == "child.xsd" {
			return source.Bytes("child.xsd", childData), nil
		}
		return source.Source{}, xsderrors.ErrSchemaNotFound
	})
	root := source.Bytes("root.xsd", rootData).WithResolver(resolver)
	totalBytes := int64(len(rootData) + len(childData))

	tests := []struct {
		name    string
		opts    Options
		wantErr bool
	}{
		{name: "exact source count", opts: Options{MaxSchemaSources: 2}},
		{name: "source count exceeded", opts: Options{MaxSchemaSources: 1}, wantErr: true},
		{name: "exact total bytes", opts: Options{MaxSchemaTotalBytes: totalBytes}},
		{name: "total bytes exceeded", opts: Options{MaxSchemaTotalBytes: totalBytes - 1}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := Compile(tt.opts, []source.Source{root})
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("Compile() error = %v", err)
				}
				return
			}
			if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaLimit {
				t.Fatalf("Compile() error = %v, want schema limit", err)
			}
		})
	}
}

func TestSchemaTotalByteLimitPreservesAcquisitionErrors(t *testing.T) {
	t.Parallel()

	closeErr := errors.New("close failed at total limit")
	assertLimitAndClose := func(t *testing.T, err error) {
		t.Helper()
		xerr, ok := errors.AsType[*xsderrors.Error](err)
		if !ok || xerr.Code() != xsderrors.CodeSchemaLimit || !errors.Is(err, closeErr) {
			t.Fatalf("Compile() error = %v, want total-byte limit preserving close error", err)
		}
	}

	t.Run("first load", func(t *testing.T) {
		t.Parallel()
		_, err := Compile(Options{MaxSchemaSourceBytes: 100, MaxSchemaTotalBytes: 1},
			[]source.Source{source.Opener("schema.xsd", func() (io.ReadCloser, error) {
				return closeErrorReadCloser{Reader: strings.NewReader("ab"), err: closeErr}, nil
			})})

		assertLimitAndClose(t, err)
	})

	t.Run("cached load", func(t *testing.T) {
		t.Parallel()
		data := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
		_, err := Compile(Options{MaxSchemaSourceBytes: int64(len(data) + 1), MaxSchemaTotalBytes: int64(len(data) + 1)},
			[]source.Source{
				source.Bytes("a/../same.xsd", []byte(data)),
				source.Opener("same.xsd", func() (io.ReadCloser, error) {
					return closeErrorReadCloser{Reader: strings.NewReader(data), err: closeErr}, nil
				}),
			})

		assertLimitAndClose(t, err)
	})
}

func TestExplicitSchemaSourceLimitPrecedesNameCheckAndOpening(t *testing.T) {
	t.Parallel()

	unopened := func(name string) source.Source {
		return source.Opener(name, func() (io.ReadCloser, error) {
			return nil, errors.New("over-limit explicit source was opened")
		})
	}
	_, err := Compile(Options{MaxSchemaSources: 1}, []source.Source{unopened(""), unopened("same.xsd")})

	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("Compile() error = %v, want schema limit", err)
	}
}

func TestMaxSchemaNamesBelowTheBuiltinNamesIsRejectedBeforeSourceOpening(t *testing.T) {
	t.Parallel()

	least, err := BuiltinNameCountForTest()
	if err != nil {
		t.Fatal(err)
	}
	_, err = Compile(Options{MaxSchemaNames: least - 1}, []source.Source{source.Opener("schema.xsd", func() (io.ReadCloser, error) {
		return nil, errors.New("source was opened after MaxSchemaNames was rejected")
	})})
	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaOption {
		t.Fatalf("Compile() error = %v, want schema option", err)
	}
}

func TestExplicitSchemaSourceLimitCountsSameIdentityDescriptors(t *testing.T) {
	t.Parallel()

	data := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
	openCalls := 0
	sourceFor := func() source.Source {
		return source.Opener("same.xsd", func() (io.ReadCloser, error) {
			openCalls++
			return io.NopCloser(strings.NewReader(data)), nil
		})
	}
	_, err := Compile(Options{MaxSchemaSources: 1}, []source.Source{sourceFor(), sourceFor()})
	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("Compile() error = %v, want schema limit", err)
	}
	if openCalls != 0 {
		t.Fatalf("source open calls = %d, want 0", openCalls)
	}
	if _, err := Compile(Options{MaxSchemaSources: 2}, []source.Source{sourceFor(), sourceFor()}); err != nil {
		t.Fatalf("Compile(exact limit) error = %v", err)
	}
}

func TestSchemaSourceLimitCountsDistinctLoadedDocuments(t *testing.T) {
	t.Parallel()

	include := func(locations ...string) []byte {
		doc := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`
		for _, location := range locations {
			doc += `<xs:include schemaLocation="` + location + `"/>`
		}
		return []byte(doc + `</xs:schema>`)
	}
	childData := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		return source.Opener(location, func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(childData)), nil
		}), nil
	})
	compile := func(limit int, rootData []byte) error {
		root := func() source.Source {
			return source.Bytes("root.xsd", rootData).WithResolver(resolver)
		}
		// Two same-identity descriptors count as one document.
		_, err := Compile(Options{MaxSchemaSources: limit}, []source.Source{root(), root()})
		return err
	}

	oneChild := include("child.xsd")
	if err := compile(2, oneChild); err != nil {
		t.Fatalf("Compile(root + one child, limit 2) error = %v", err)
	}
	twoChildren := include("a.xsd", "b.xsd")
	err := compile(2, twoChildren)
	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("Compile(two distinct children, limit 2) error = %v, want schema limit", err)
	}
	if err := compile(3, twoChildren); err != nil {
		t.Fatalf("Compile(two distinct children, limit 3) error = %v", err)
	}
}

func TestSchemaSetRetriesSameKeyAfterOptionalCandidateIsMissing(t *testing.T) {
	t.Parallel()

	rootSchema := func(target string) []byte {
		return []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="` + target + `"><xs:include schemaLocation="child.xsd"/></xs:schema>`)
	}
	missing := source.Resolver(func(_, _ string) (source.Source, error) {
		return source.Opener("child.xsd", func() (io.ReadCloser, error) {
			return nil, os.ErrNotExist
		}), nil
	})
	child := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	found := source.Resolver(func(_, _ string) (source.Source, error) {
		return source.Bytes("child.xsd", child), nil
	})
	roots := []source.Source{
		source.Bytes("a.xsd", rootSchema("urn:a")).WithResolver(missing),
		source.Bytes("b.xsd", rootSchema("urn:b")).WithResolver(found),
	}
	if _, err := Compile(Options{}, roots); err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
}

func TestSchemaSetAggregateByteLimitBoundsCurrentRead(t *testing.T) {
	t.Parallel()

	rootData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/></xs:schema>`)
	childData := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
	readBytes := 0
	resolver := source.Resolver(func(_, _ string) (source.Source, error) {
		return source.Opener("child.xsd", func() (io.ReadCloser, error) {
			return &countingReadCloser{Reader: strings.NewReader(childData), bytes: &readBytes}, nil
		}), nil
	})
	_, err := Compile(Options{MaxSchemaTotalBytes: int64(len(rootData) + 1)},
		[]source.Source{source.Bytes("root.xsd", rootData).WithResolver(resolver)})

	if err == nil || !strings.Contains(err.Error(), "MaxSchemaTotalBytes") {
		t.Fatalf("Compile() error = %v, want aggregate byte limit", err)
	}
	if readBytes > 2 {
		t.Fatalf("child bytes read = %d, want at most remaining budget plus probe", readBytes)
	}
}

func TestSchemaSetAggregateByteLimitChargesOneInMemoryValueOnceAcrossResolvers(t *testing.T) {
	t.Parallel()

	rootData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="shared.xsd"/></xs:schema>`)
	childData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	shared := source.Bytes("shared.xsd", childData)
	resolverFor := func() source.Resolver {
		return func(_, _ string) (source.Source, error) {
			return shared, nil
		}
	}
	sources := []source.Source{
		source.Bytes("a.xsd", rootData).WithResolver(resolverFor()),
		source.Bytes("b.xsd", rootData).WithResolver(resolverFor()),
	}
	distinct := int64(2*len(rootData) + len(childData))
	if _, err := Compile(Options{MaxSchemaTotalBytes: distinct}, sources); err != nil {
		t.Fatalf("Compile(distinct total) error = %v", err)
	}
	_, err := Compile(Options{MaxSchemaTotalBytes: distinct - 1}, sources)
	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("Compile(distinct total - 1) error = %v, want schema limit", err)
	}
}

func TestSchemaSetAggregateByteLimitSameIdentityDescriptors(t *testing.T) {
	t.Parallel()

	data := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	opener := func(name string) source.Source {
		return source.Opener(name, func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil })
	}
	for _, tt := range []struct {
		name    string
		sources []source.Source
		want    int64
	}{
		{"bytes", []source.Source{source.Bytes("dir/../schema.xsd", data), source.Bytes("schema.xsd", data)}, int64(2 * len(data))},
		{"opener", []source.Source{opener("dir/../schema.xsd"), opener("schema.xsd")}, int64(2 * len(data))},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := Compile(Options{MaxSchemaTotalBytes: tt.want}, tt.sources); err != nil {
				t.Fatalf("Compile(exact budget) error = %v", err)
			}
			_, err := Compile(Options{MaxSchemaTotalBytes: tt.want - 1}, tt.sources)
			if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaLimit {
				t.Fatalf("Compile(budget - 1) error = %v, want schema limit", err)
			}
		})
	}
}

func TestSchemaSetReportsPostOpenErrorsWithoutResolvingNextReference(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		open func() io.ReadCloser
	}{
		{name: "read error", open: func() io.ReadCloser {
			return &dataErrorReadCloser{data: []byte("x"), err: os.ErrNotExist}
		}},
		{name: "close error", open: func() io.ReadCloser {
			return closeErrorReadCloser{Reader: strings.NewReader("x"), err: os.ErrNotExist}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rootData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="a.xsd"/><xs:include schemaLocation="b.xsd"/></xs:schema>`)
			calls := 0
			resolver := source.Resolver(func(_, location string) (source.Source, error) {
				calls++
				return source.Opener(location, func() (io.ReadCloser, error) { return tt.open(), nil }), nil
			})
			_, err := Compile(Options{MaxSchemaTotalBytes: int64(len(rootData) + 1)},
				[]source.Source{source.Bytes("root.xsd", rootData).WithResolver(resolver)})

			if err == nil || !strings.Contains(err.Error(), `read schema "a.xsd"`) {
				t.Fatalf("Compile() error = %v, want first post-open error", err)
			}
			if calls != 1 {
				t.Fatalf("resolver calls = %d, want 1", calls)
			}
		})
	}
}

func TestSchemaReferencesResolveAndVerifyReturnedIdentityOneAtATime(t *testing.T) {
	t.Parallel()

	rootData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="a.xsd"/><xs:include schemaLocation="b.xsd"/></xs:schema>`)
	childData := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
	resolverCalls := 0
	readCalls := 0
	resolvedAfterRead := true
	resolver := source.Resolver(func(_, _ string) (source.Source, error) {
		resolverCalls++
		if resolverCalls > 1 && readCalls == 0 {
			resolvedAfterRead = false
		}
		return source.Opener("child.xsd", func() (io.ReadCloser, error) {
			readCalls++
			return io.NopCloser(strings.NewReader(childData)), nil
		}), nil
	})
	_, err := Compile(Options{}, []source.Source{source.Bytes("root.xsd", rootData).WithResolver(resolver)})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if resolverCalls != 2 || readCalls != 2 || !resolvedAfterRead {
		t.Fatalf("resolver calls = %d, reads = %d, interleaved = %v; want 2, 2, true", resolverCalls, readCalls, resolvedAfterRead)
	}
}

func TestSchemaReferenceLimitPrecedesResolverCalls(t *testing.T) {
	t.Parallel()

	rootData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="a.xsd"/><xs:include schemaLocation="b.xsd"/></xs:schema>`)
	calls := 0
	resolver := source.Resolver(func(_, _ string) (source.Source, error) {
		calls++
		return source.Source{}, xsderrors.ErrSchemaNotFound
	})
	_, err := Compile(Options{MaxSchemaReferences: 1},
		[]source.Source{source.Bytes("root.xsd", rootData).WithResolver(resolver)})

	if err == nil || !strings.Contains(err.Error(), "MaxSchemaReferences") {
		t.Fatalf("Compile() error = %v, want reference limit", err)
	}
	if calls != 0 {
		t.Fatalf("resolver calls = %d, want 0", calls)
	}
}

func TestSchemaDependencyStepLimitStopsResolutionIncrementally(t *testing.T) {
	t.Parallel()

	rootData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="a.xsd"/><xs:include schemaLocation="b.xsd"/></xs:schema>`)
	calls := 0
	resolver := source.Resolver(func(_, _ string) (source.Source, error) {
		calls++
		return source.Source{}, xsderrors.ErrSchemaNotFound
	})
	_, err := Compile(Options{MaxSchemaDependencySteps: 1}, []source.Source{
		source.Bytes("root.xsd", rootData).WithResolver(resolver),
	})

	if err == nil || !strings.Contains(err.Error(), "MaxSchemaDependencySteps") {
		t.Fatalf("Compile() error = %v, want dependency-step limit", err)
	}
	if calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", calls)
	}
}

func TestSchemaReferenceLimitCountsImportsWithoutSchemaLocation(t *testing.T) {
	t.Parallel()

	rootData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:root"><xs:import namespace="urn:a"/><xs:import namespace="urn:b"/></xs:schema>`)
	root := source.Bytes("root.xsd", rootData)
	if _, err := Compile(Options{MaxSchemaReferences: 2}, []source.Source{root}); err != nil {
		t.Fatalf("Compile(exact) error = %v", err)
	}
	_, err := Compile(Options{MaxSchemaReferences: 1}, []source.Source{root})
	if err == nil || !strings.Contains(err.Error(), "MaxSchemaReferences") {
		t.Fatalf("Compile(over) error = %v, want reference limit", err)
	}
}

func TestSchemaReferenceLimitCountsXMLNamespaceImport(t *testing.T) {
	t.Parallel()

	schema := func(imports string) source.Source {
		data := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:root"><xs:import namespace="http://www.w3.org/XML/1998/namespace" schemaLocation="xml.xsd"/>` + imports + `</xs:schema>`)
		return source.Bytes("root.xsd", data)
	}
	if _, err := Compile(Options{MaxSchemaReferences: 2}, []source.Source{schema(`<xs:import namespace="urn:a"/>`)}); err != nil {
		t.Fatalf("Compile(exact) error = %v", err)
	}
	_, err := Compile(Options{MaxSchemaReferences: 1}, []source.Source{schema(`<xs:import namespace="urn:a"/>`)})
	if err == nil || !strings.Contains(err.Error(), "MaxSchemaReferences") {
		t.Fatalf("Compile(over) error = %v, want reference limit", err)
	}
}

func TestSchemaSourceLimitStopsResolutionIncrementally(t *testing.T) {
	t.Parallel()

	rootData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="a.xsd"/><xs:include schemaLocation="b.xsd"/></xs:schema>`)
	calls := 0
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		calls++
		return source.Bytes(location, []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)), nil
	})
	_, err := Compile(Options{MaxSchemaSources: 1},
		[]source.Source{source.Bytes("root.xsd", rootData).WithResolver(resolver)})

	if err == nil || !strings.Contains(err.Error(), "MaxSchemaSources") {
		t.Fatalf("Compile() error = %v, want source limit", err)
	}
	if calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", calls)
	}
}

func TestSchemaTargetContextLimit(t *testing.T) {
	t.Parallel()

	schemas := map[string][]byte{
		"common.xsd": []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf.xsd"/></xs:schema>`),
		"leaf.xsd":   []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`),
	}
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		data, ok := schemas[location]
		if !ok {
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}
		return source.Bytes(location, data), nil
	})
	root := func(name, target string) source.Source {
		data := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="` + target + `"><xs:include schemaLocation="common.xsd"/></xs:schema>`)
		return source.Bytes(name, data).WithResolver(resolver)
	}
	sources := []source.Source{root("a.xsd", "urn:a"), root("b.xsd", "urn:b")}
	for _, tt := range []struct {
		name    string
		limit   int
		wantErr bool
	}{
		{name: "exact", limit: 6},
		{name: "over", limit: 5, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := Compile(Options{MaxSchemaTargetContexts: tt.limit}, sources)
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "MaxSchemaTargetContexts") {
					t.Fatalf("Compile() error = %v, want target context limit", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
		})
	}
}

func TestSchemaInstantiatedNodeLimit(t *testing.T) {
	t.Parallel()

	t.Run("primary contexts", func(t *testing.T) {
		t.Parallel()

		data := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
		sources := []source.Source{source.Bytes("a.xsd", data), source.Bytes("b.xsd", data)}
		if _, err := Compile(Options{MaxSchemaInstantiatedNodes: 2}, sources); err != nil {
			t.Fatalf("Compile(exact) error = %v", err)
		}
		_, err := Compile(Options{MaxSchemaInstantiatedNodes: 1}, sources)
		if err == nil || !strings.Contains(err.Error(), "MaxSchemaInstantiatedNodes") {
			t.Fatalf("Compile(over) error = %v, want instantiated node limit", err)
		}
	})

	// Enumeration membership scans are uncharged at validation time; their
	// bound is that each literal is one source element under this limit. The
	// difference between two minimal limits pins one node per literal without
	// restating how the enclosing elements are counted.
	t.Run("enumeration literals", func(t *testing.T) {
		t.Parallel()

		schemaWith := func(literals int) []source.Source {
			var doc strings.Builder
			doc.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:simpleType name="T"><xs:restriction base="xs:string">`)
			for i := range literals {
				doc.WriteString(`<xs:enumeration value="v` + strconv.Itoa(i) + `"/>`)
			}
			doc.WriteString(`</xs:restriction></xs:simpleType></xs:schema>`)
			return []source.Source{source.Bytes("enum.xsd", []byte(doc.String()))}
		}
		minimumLimit := func(sources []source.Source) int {
			t.Helper()
			for limit := 1; limit <= 64; limit++ {
				if _, err := Compile(Options{MaxSchemaInstantiatedNodes: limit}, sources); err == nil {
					return limit
				}
			}
			t.Fatal("no node limit up to 64 compiled the schema")
			return 0
		}
		one := minimumLimit(schemaWith(1))
		nine := schemaWith(9)
		limit := minimumLimit(nine)
		if limit-one != 8 {
			t.Fatalf("eight extra literals raised the minimum node limit by %d, want 8", limit-one)
		}
		_, err := Compile(Options{MaxSchemaInstantiatedNodes: limit - 1}, nine)
		diagnostic, ok := errors.AsType[*xsderrors.Error](err)
		if !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit || !strings.Contains(err.Error(), "MaxSchemaInstantiatedNodes") {
			t.Fatalf("Compile(over) error = %v, want instantiated node limit", err)
		}
	})

	schemas := map[string][]byte{
		"common.xsd": []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf.xsd"/></xs:schema>`),
		"leaf.xsd":   []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`),
	}
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		return source.Bytes(location, schemas[location]), nil
	})
	root := func(name, target string) source.Source {
		data := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="` + target + `"><xs:include schemaLocation="common.xsd"/></xs:schema>`)
		return source.Bytes(name, data).WithResolver(resolver)
	}
	sources := []source.Source{root("a.xsd", "urn:a"), root("b.xsd", "urn:b")}
	for _, tt := range []struct {
		name    string
		limit   int
		wantErr bool
	}{
		{name: "exact", limit: 10},
		{name: "over", limit: 9, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := Compile(Options{MaxSchemaInstantiatedNodes: tt.limit}, sources)
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "MaxSchemaInstantiatedNodes") {
					t.Fatalf("Compile() error = %v, want instantiated node limit", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
		})
	}
}

type countingReadCloser struct {
	io.Reader

	bytes *int
}

func (r *countingReadCloser) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	*r.bytes += n
	return n, err
}

func (*countingReadCloser) Close() error { return nil }

type dataErrorReadCloser struct {
	data []byte
	err  error
	done bool
}

func (r *dataErrorReadCloser) Read(p []byte) (int, error) {
	if r.done {
		return 0, r.err
	}
	r.done = true
	return copy(p, r.data), r.err
}

func (*dataErrorReadCloser) Close() error { return nil }

type closeErrorReadCloser struct {
	io.Reader

	err error
}

func (r closeErrorReadCloser) Close() error { return r.err }

func TestLoadedGraphReferenceTargets(t *testing.T) {
	t.Parallel()
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	const root = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:root">
		<xs:import namespace="urn:other" schemaLocation="missing.xsd"/>
		<xs:import namespace="urn:other" schemaLocation="plain.xsd"/>
		<xs:import namespace="urn:other" schemaLocation="other.xsd"/>
	</xs:schema>`
	work := newWorkBudget(dependencyWorkBudget, limits.MaxSchemaDependencySteps)
	graph, err := loadSchemaGraphOwned([]source.Source{
		source.Bytes("a.xsd", []byte(root)),
		source.Bytes("plain.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)),
		source.Bytes("other.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:other"/>`)),
	}, limits, &work, testSchemaPatterns(limits))
	if err != nil {
		t.Fatal(err)
	}
	document := graph.documents[0]
	for i, wantMismatch := range []bool{false, true, false} {
		ref := &document.doc.references[i]
		err := validateViewReference(document.declared, ref)
		if wantMismatch {
			if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaReference {
				t.Errorf("import %d: got %v, want a namespace mismatch", i, err)
			}
		} else if err != nil {
			t.Errorf("import %d: %v", i, err)
		}
	}
}

func TestTargetReferencePlanningChargesOnlyResolvedEdges(t *testing.T) {
	t.Parallel()
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	const root = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:root">
<xs:import namespace="urn:unused:0"/>
<xs:import namespace="urn:imported" schemaLocation="urn:source:imported"/>
<xs:import namespace="urn:unused:1" schemaLocation="urn:source:missing"/>
<xs:include schemaLocation="urn:source:included"/>
<xs:import namespace="urn:unused:2"/>
</xs:schema>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		switch location {
		case "urn:source:imported":
			return source.Bytes("a-imported", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:imported"/>`)), nil
		case "urn:source:included":
			return source.Bytes("b-included", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:root"/>`)), nil
		case "urn:source:missing":
			return source.Source{}, xsderrors.ErrSchemaNotFound
		default:
			return source.Source{}, errors.New("unexpected reference: " + location)
		}
	})
	for _, steps := range []int{2, 1} {
		t.Run(strconv.Itoa(steps), func(t *testing.T) {
			t.Parallel()
			loading := newWorkBudget(dependencyWorkBudget, limits.MaxSchemaDependencySteps)
			graph, err := loadSchemaGraphOwned([]source.Source{
				source.Bytes("z-root", []byte(root)).WithResolver(resolver),
			}, limits, &loading, testSchemaPatterns(limits))
			if err != nil {
				t.Fatal(err)
			}
			planning := newWorkBudget(dependencyWorkBudget, steps)
			graph.dependencyWork = &planning
			plan, err := graph.plan()
			if steps == 1 {
				xerr, ok := errors.AsType[*xsderrors.Error](err)
				if !ok || xerr.Category() != xsderrors.CategorySchema || xerr.Code() != xsderrors.CodeSchemaLimit {
					t.Fatalf("plan() error = %v, want schema dependency limit 1", err)
				}
				if len(plan.documents) != 0 {
					t.Fatal("failed planning returned a partial plan")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var names, targets []string
			for _, document := range plan.documents {
				names = append(names, document.doc.name)
				targets = append(targets, document.effectiveTargetNS)
			}
			if !slices.Equal(names, []string{"a-imported", "b-included", "z-root"}) || !slices.Equal(targets, []string{"urn:imported", "urn:root", "urn:root"}) {
				t.Fatalf("plan documents = %v in %v, want ordered imported/include/root contexts", names, targets)
			}
		})
	}
}

// TestSchemaReaderFailuresKeepTheirPlane pins the reader-error classification
// for schemas: an exceeded XML reader limit is schema.limit and a failing
// source is schema.read, never a syntax error, whatever xmlstream wraps.
func TestSchemaReaderFailuresKeepTheirPlane(t *testing.T) {
	t.Parallel()

	data := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="` + strings.Repeat("e", 64) + `" type="xs:string"/></xs:schema>`
	_, err := Compile(Options{MaxSchemaTokenBytes: 16}, []source.Source{source.Bytes("limit.xsd", []byte(data))})
	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("Compile(token limit) error = %v, want schema.limit", err)
	}

	readErr := errors.New("disk failed")
	failing := source.Opener("read.xsd", func() (io.ReadCloser, error) {
		return &dataErrorReadCloser{data: []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`), err: readErr}, nil
	})
	_, err = Compile(Options{}, []source.Source{failing})
	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaRead || !errors.Is(err, readErr) {
		t.Fatalf("Compile(failing reader) error = %v, want schema.read with cause", err)
	}
}

func TestSourceNamespacesAreEqualExactlyForEqualNamesOnBothSidesOfTheLinearLimit(t *testing.T) {
	t.Parallel()

	for _, distinct := range []int{1, declaredTargetLinearLimit, declaredTargetLinearLimit + 1, 3 * declaredTargetLinearLimit} {
		var documents []schemaSetDocument
		document := func(target string, imports ...string) {
			doc := &schemaDocument{defaults: schemaDefaults{TargetNamespace: target}}
			for _, namespace := range imports {
				doc.references = append(doc.references, schemaReference{node: &schemaNode{local: "import"}, admitted: &schemaReferenceSource{Namespace: namespace}})
			}
			documents = append(documents, schemaSetDocument{doc: doc})
		}
		document("", "", "urn:undeclared", "urn:0")
		for round := range 2 {
			for i := range distinct {
				document(fmt.Sprintf("urn:%d", i), fmt.Sprintf("urn:%d", (i+round)%distinct))
			}
		}
		numberSourceNamespaces(documents)

		if got := documents[0].declared; got != 0 {
			t.Fatalf("%d namespaces: a document without targetNamespace has %d, want 0", distinct, got)
		}
		references := documents[0].doc.references
		if references[0].namespaceNumber != 0 || references[1].namespaceNumber != undeclaredSourceNamespace || references[2].namespaceNumber != documents[1].declared {
			t.Fatalf("%d namespaces: imports of no namespace, an undeclared one and urn:0 have %d, %d and %d, want 0, %d and %d",
				distinct, references[0].namespaceNumber, references[1].namespaceNumber, references[2].namespaceNumber, undeclaredSourceNamespace, documents[1].declared)
		}
		for i := range documents {
			a := documents[i]
			if got := sourceNamespaceName(documents, a.declared); got != a.doc.defaults.TargetNamespace {
				t.Fatalf("%d namespaces: the name of the namespace of document %d = %q, want %q", distinct, i, got, a.doc.defaults.TargetNamespace)
			}
			for j := range documents {
				b := documents[j]
				if same := a.doc.defaults.TargetNamespace == b.doc.defaults.TargetNamespace; (a.declared == b.declared) != same {
					t.Fatalf("%d namespaces: documents %d and %d declare %q and %q and have %d and %d", distinct, i, j, a.doc.defaults.TargetNamespace, b.doc.defaults.TargetNamespace, a.declared, b.declared)
				}
				for _, reference := range b.doc.references {
					if same := a.doc.defaults.TargetNamespace == reference.admitted.Namespace; (a.declared == reference.namespaceNumber) != same {
						t.Fatalf("%d namespaces: document %d declares %q (%d) and an import of document %d names %q (%d)", distinct, i, a.doc.defaults.TargetNamespace, a.declared, j, reference.admitted.Namespace, reference.namespaceNumber)
					}
				}
			}
		}
	}
}
