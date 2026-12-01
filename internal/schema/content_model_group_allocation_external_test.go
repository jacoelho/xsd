package schema_test

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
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

// sharedNestedGroupsSchema declares s0 as a sequence of leaf and every si as
// a compositor of two references to s(i-1), so sk reaches s0 by 2^k paths,
// and places a reference to sk between an element x that repeats and an
// element y.
func sharedNestedGroupsSchema(compositor string, k int, leaf string) string {
	var b strings.Builder
	b.WriteString(groupAllocationSchemaOpen + `<xs:group name="s0"><xs:sequence>` + leaf + `</xs:sequence></xs:group>`)
	for i := 1; i <= k; i++ {
		fmt.Fprintf(&b, `<xs:group name="s%d"><xs:%s><xs:group ref="s%d"/><xs:group ref="s%d"/></xs:%s></xs:group>`, i, compositor, i-1, i-1, compositor)
	}
	fmt.Fprintf(&b, `<xs:complexType name="T"><xs:sequence><xs:element name="x" maxOccurs="unbounded"/><xs:group ref="s%d"/><xs:element name="y"/></xs:sequence></xs:complexType><xs:element name="root" type="T"/></xs:schema>`, k)
	return b.String()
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
func compileAllocated(t *testing.T, xsdText string) (uint64, error) {
	t.Helper()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("admission.xsd", []byte(xsdText))})
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc, err
}

func expectSchemaCompileCode(t *testing.T, err error, code xsderrors.Code) {
	t.Helper()
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || diagnostic.Category() != xsderrors.CategorySchema || diagnostic.Code() != code {
		t.Fatalf("Compile() error = %v, want %s/%s", err, xsderrors.CategorySchema, code)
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
			if x, ok := errors.AsType[*xsderrors.Error](err); !ok || x.Category() != xsderrors.CategorySchema {
				t.Fatalf("unexpected error %v", err)
			}
		}
		expectAllocUnder(t, alloc, 256)
	})
}

func TestSharedNestedGroupsWithoutElementsCostWorkPolynomialInDepth(t *testing.T) {
	const depth = 40
	for _, compositor := range []string{"sequence", "choice"} {
		t.Run(compositor, func(t *testing.T) {
			xsdText := sharedNestedGroupsSchema(compositor, depth, "")
			rt := mustCompile(t, xsdText)
			for doc, valid := range map[string]bool{
				"<root><x/><y/></root>":     true,
				"<root><x/><x/><y/></root>": true,
				"<root><y/></root>":         false,
				"<root><x/></root>":         false,
			} {
				if err := validateWithRuntime(rt, doc); (err == nil) != valid {
					t.Errorf("%s: validation error %v, want valid %t", doc, err, valid)
				}
			}
			opts := schema.Options{MaxContentModelAnalysisSteps: 16 * depth * depth}
			if _, err := schema.Compile(opts, []source.Source{source.Bytes("shared.xsd", []byte(xsdText))}); err != nil {
				t.Fatalf("depth %d within %d analysis steps: %v", depth, opts.MaxContentModelAnalysisSteps, err)
			}
		})
	}
}

func TestSharedNestedGroupsReportAnOverlapInsideThem(t *testing.T) {
	for _, compositor := range []string{"sequence", "choice"} {
		t.Run(compositor, func(t *testing.T) {
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("shared.xsd", []byte(sharedNestedGroupsSchema(compositor, 8, `<xs:element name="x" minOccurs="0"/>`)))})
			expectSchemaCompileCode(t, err, xsderrors.CodeSchemaContentModel)
		})
	}
}
