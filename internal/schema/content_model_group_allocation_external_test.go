package schema_test

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	xsdSchema "github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

const groupAllocationSchemaOpen = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`

// doublingGroups returns group declarations g0..gN where g0 holds one element
// with minOccurs leafMin and every gi is a sequence of two references to
// g(i-1) with minOccurs refMin, so gN holds 2^N element particles once its
// references are expanded.
func doublingGroups(n, leafMin, refMin int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<xs:group name="g0"><xs:sequence><xs:element name="e" type="xs:string" minOccurs="%d"/></xs:sequence></xs:group>`, leafMin)
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, `<xs:group name="g%d"><xs:sequence><xs:group ref="g%d" minOccurs="%d"/><xs:group ref="g%d" minOccurs="%d"/></xs:sequence></xs:group>`, i, i-1, refMin, i-1, refMin)
	}
	return b.String()
}

func doublingSchema(n, leafMin, refMin int) string {
	return groupAllocationSchemaOpen + doublingGroups(n, leafMin, refMin) +
		fmt.Sprintf(`<xs:complexType name="T"><xs:group ref="g%d"/></xs:complexType><xs:element name="root" type="T"/></xs:schema>`, n)
}

// groupReferencesSchema references group gN of doublingGroups(n, 1, 1) refs
// times from one compositor.
func groupReferencesSchema(n, refs int, compositor string) string {
	var b strings.Builder
	b.WriteString(groupAllocationSchemaOpen + doublingGroups(n, 1, 1) + `<xs:complexType name="T"><xs:` + compositor + `>`)
	for range refs {
		fmt.Fprintf(&b, `<xs:group ref="g%d"/>`, n)
	}
	b.WriteString(`</xs:` + compositor + `></xs:complexType><xs:element name="root" type="T"/></xs:schema>`)
	return b.String()
}

// choiceGroupReferencesSchema references a choice group of k elements refs
// times from one sequence, each reference carrying the occurs attributes.
func choiceGroupReferencesSchema(k, refs int, occurs string) string {
	var b strings.Builder
	b.WriteString(groupAllocationSchemaOpen + `<xs:group name="g"><xs:choice>`)
	for i := range k {
		fmt.Fprintf(&b, `<xs:element name="e%d" type="xs:string"/>`, i)
	}
	b.WriteString(`</xs:choice></xs:group><xs:complexType name="T"><xs:sequence>`)
	for range refs {
		fmt.Fprintf(&b, `<xs:group ref="g"%s/>`, occurs)
	}
	b.WriteString(`</xs:sequence></xs:complexType><xs:element name="root" type="T"/></xs:schema>`)
	return b.String()
}

// compileAllocated compiles one schema under default options and returns the
// bytes allocated process wide while doing so. Callers must not run in
// parallel.
func compileAllocated(t *testing.T, schema string) (uint64, error) {
	t.Helper()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := compileSources(xsdSchema.Options{}, []source.Source{source.Bytes("admission.xsd", []byte(schema))})
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc, err
}

func expectSchemaCompileCode(t *testing.T, err error, code xsderrors.Code) {
	t.Helper()
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || diagnostic.Category() != xsderrors.CategorySchemaCompile || diagnostic.Code() != code {
		t.Fatalf("Compile() error = %v, want %s/%s", err, xsderrors.CategorySchemaCompile, code)
	}
}

func expectAllocUnder(t *testing.T, got, limitMiB uint64) {
	t.Helper()
	if got > limitMiB<<20 {
		t.Fatalf("allocated %d MiB, want under %d MiB", got>>20, limitMiB)
	}
}

func TestExpandedGroupReferencesAreRejectedWithinBoundedAllocation(t *testing.T) {
	for _, test := range []struct {
		name   string
		schema string
		code   xsderrors.Code
	}{
		{"doubling groups", doublingSchema(20, 1, 1), xsderrors.CodeSchemaLimit},
		{"doubling groups with optional element", doublingSchema(20, 0, 1), xsderrors.CodeSchemaContentModel},
		{"doubling groups with optional references", doublingSchema(20, 1, 0), xsderrors.CodeSchemaContentModel},
		{"fan-out of a large group", groupReferencesSchema(18, 64, "sequence"), xsderrors.CodeSchemaLimit},
	} {
		t.Run(test.name, func(t *testing.T) {
			alloc, err := compileAllocated(t, test.schema)
			expectSchemaCompileCode(t, err, test.code)
			expectAllocUnder(t, alloc, 128)
		})
	}
}

func TestContentModelReadsShareStoredParticles(t *testing.T) {
	for _, test := range []struct {
		name    string
		k, refs int
		occurs  string
		code    xsderrors.Code
		maxMiB  uint64
	}{
		{"4000x4000", 4000, 4000, "", xsderrors.CodeSchemaLimit, 128},
		// An optional reference lets e0 match it or the reference after it.
		{"1000x1000 optional", 1000, 1000, ` minOccurs="0"`, xsderrors.CodeSchemaContentModel, 256},
	} {
		t.Run(test.name, func(t *testing.T) {
			alloc, err := compileAllocated(t, choiceGroupReferencesSchema(test.k, test.refs, test.occurs))
			expectSchemaCompileCode(t, err, test.code)
			expectAllocUnder(t, alloc, test.maxMiB)
		})
	}
	t.Run("control", func(t *testing.T) {
		mustCompile(t, choiceGroupReferencesSchema(100, 100, ""))
	})
	t.Run("choice of large sequences", func(t *testing.T) {
		alloc, err := compileAllocated(t, groupReferencesSchema(17, 1000, "choice"))
		if err != nil {
			// Identical alternatives violate UPA before any limit is reached.
			if x, ok := errors.AsType[*xsderrors.Error](err); !ok || x.Category() != xsderrors.CategorySchemaCompile {
				t.Fatalf("unexpected error %v", err)
			}
		}
		expectAllocUnder(t, alloc, 256)
	})
}
