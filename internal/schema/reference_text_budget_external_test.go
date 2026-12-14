package schema_test

import (
	"errors"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

const referenceTextBytesPerReference = 4096

// includeSchema puts include i on line i+2.
func includeSchema(rootAttributes string, locations ...string) []byte {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"`)
	b.WriteString(rootAttributes)
	b.WriteString(">\n")
	for _, location := range locations {
		b.WriteString(`<xs:include schemaLocation="`)
		b.WriteString(location)
		b.WriteString("\"/>\n")
	}
	b.WriteString("</xs:schema>")
	return []byte(b.String())
}

func numberedLocations(count int) []string {
	locations := make([]string, count)
	for i := range locations {
		locations[i] = "m" + strconv.Itoa(i) + ".xsd"
	}
	return locations
}

func TestRootXMLBaseIsComposedOncePerDocument(t *testing.T) {
	const (
		baseBytes = 64 << 10
		includes  = 500
		// One copy of the base for each include is 32 MiB; the document and
		// the two spellings of its one composed base are under 1 MiB.
		bound = 8 << 20
	)
	doc := includeSchema(` xml:base="`+strings.Repeat("a", baseBytes)+`/"`, numberedLocations(includes)...)
	var before, atFirstResolve runtime.MemStats
	resolverCalls := 0
	resolver := source.Resolver(func(_, _ string) (source.Source, error) {
		if resolverCalls == 0 {
			runtime.GC()
			runtime.ReadMemStats(&atFirstResolve)
		}
		resolverCalls++
		return source.Source{}, xsderrors.ErrSchemaNotFound
	})
	root := source.Bytes("root.xsd", doc).WithResolver(resolver)
	runtime.GC()
	runtime.ReadMemStats(&before)
	if _, err := schema.Compile(schema.Options{}, []source.Source{root}); err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if resolverCalls != includes {
		t.Fatalf("resolver calls = %d, want %d", resolverCalls, includes)
	}
	if atFirstResolve.HeapAlloc > before.HeapAlloc+bound {
		t.Fatalf("live heap at the first resolution grew by %d bytes with %d includes queued, want at most %d", atFirstResolve.HeapAlloc-before.HeapAlloc, includes, bound)
	}
}

func TestComposedReferenceTextIsCharged(t *testing.T) {
	t.Parallel()

	const (
		baseBytes  = 64 << 10
		totalBytes = 1 << 20
		references = 512
		rootName   = "root.xsd"
	)
	xmlBase := strings.Repeat("a", baseBytes) + "/"
	locations := numberedLocations(500)
	doc := includeSchema(` xml:base="`+xmlBase+`"`, locations...)

	// The root base charges both spellings of the source name and of the
	// xml:base value; each include charges both spellings of the composed
	// base, which is the xml:base value under a name without a directory, and
	// of its location.
	remaining := totalBytes + references*referenceTextBytesPerReference - (2*len(rootName) + 2*len(xmlBase))
	admitted := 0
	for _, location := range locations {
		charge := 2*len(xmlBase) + 2*len(location)
		if charge > remaining {
			break
		}
		remaining -= charge
		admitted++
	}
	if admitted == 0 || admitted == len(locations) {
		t.Fatalf("fixture admits %d of %d includes, want the budget to end between them", admitted, len(locations))
	}

	resolverCalls := 0
	resolver := source.Resolver(func(_, _ string) (source.Source, error) {
		resolverCalls++
		return source.Source{}, xsderrors.ErrSchemaNotFound
	})
	_, err := schema.Compile(
		schema.Options{MaxSchemaTotalBytes: totalBytes, MaxSchemaReferences: references},
		[]source.Source{source.Bytes(rootName, doc).WithResolver(resolver)},
	)
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("Compile() error = %v, want %s", err, xsderrors.CodeSchemaLimit)
	}
	for _, option := range []string{"MaxSchemaTotalBytes=1048576", "MaxSchemaReferences=512"} {
		if !strings.Contains(diagnostic.Error(), option) {
			t.Errorf("Compile() error = %v, want it to name %s", err, option)
		}
	}
	if diagnostic.Path() != rootName || diagnostic.Line() != int64(admitted+2) {
		t.Errorf("limit located at %s:%d, want %s:%d, the first include over the budget", diagnostic.Path(), diagnostic.Line(), rootName, admitted+2)
	}
	if resolverCalls != admitted {
		t.Errorf("resolver calls = %d, want %d, the includes the budget admits", resolverCalls, admitted)
	}
}

func TestReferenceTextBudgetAdmitsExactlyItsBytes(t *testing.T) {
	t.Parallel()

	const location = "a.xsd"
	doc := includeSchema("", location)
	if len(doc)%2 == 1 {
		doc = append(doc, '\n')
	}
	opts := schema.Options{MaxSchemaTotalBytes: int64(len(doc)), MaxSchemaReferences: 1}
	budget := len(doc) + referenceTextBytesPerReference
	nameBytes := budget/2 - len(location)
	compile := func(nameBytes int) error {
		name := strings.Repeat("n", nameBytes)
		_, err := schema.Compile(opts, []source.Source{source.Bytes(name, doc)})
		return err
	}

	if err := compile(nameBytes); err != nil {
		t.Fatalf("Compile(reference text of %d bytes, budget %d) error = %v", 2*nameBytes+2*len(location), budget, err)
	}
	err := compile(nameBytes + 1)
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit || !strings.Contains(diagnostic.Error(), "MaxSchemaReferences=1") {
		t.Fatalf("Compile(reference text of %d bytes, budget %d) error = %v, want %s naming MaxSchemaReferences", 2*nameBytes+2+2*len(location), budget, err, xsderrors.CodeSchemaLimit)
	}
}

func TestReferenceWithoutLocationChargesNoReferenceText(t *testing.T) {
	t.Parallel()

	doc := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:root" xml:base="sub/"><xs:import namespace="urn:a"/></xs:schema>`)
	name := strings.Repeat("n", len(doc)+2*referenceTextBytesPerReference)
	opts := schema.Options{MaxSchemaTotalBytes: int64(len(doc)), MaxSchemaReferences: 1}
	if _, err := schema.Compile(opts, []source.Source{source.Bytes(name, doc)}); err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
}
