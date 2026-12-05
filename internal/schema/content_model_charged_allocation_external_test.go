//go:build !(386 || arm || mips || mipsle || wasm)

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

// repeatedGroupReferenceSchema declares a group G of the given number of
// elements, type A, which references G once, and type B, which references G
// the given number of times inside three nested sequences. Element
// Declarations Consistent collects G for A, so B merges a list already
// collected once per reference.
func repeatedGroupReferenceSchema(references, declarations int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:group name="G"><xs:sequence>`)
	for i := range declarations {
		fmt.Fprintf(&b, `<xs:element name="e%d"/>`, i)
	}
	b.WriteString(`</xs:sequence></xs:group><xs:complexType name="A"><xs:group ref="G"/></xs:complexType><xs:complexType name="B"><xs:sequence><xs:sequence><xs:sequence>`)
	b.WriteString(strings.Repeat(`<xs:group ref="G"/>`, references))
	b.WriteString(`</xs:sequence></xs:sequence></xs:sequence></xs:complexType></xs:schema>`)
	return b.String()
}

// alternatingGroupReferenceSchema declares a group G of the given number of
// elements, a group H of one element, type A, which references each once, and
// type B, which references G then H the given number of times. Element
// Declarations Consistent collects both groups for A, so B merges two lists
// already collected, in turn, once per reference.
func alternatingGroupReferenceSchema(references, declarations int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:group name="G"><xs:sequence>`)
	for i := range declarations {
		fmt.Fprintf(&b, `<xs:element name="e%d"/>`, i)
	}
	b.WriteString(`</xs:sequence></xs:group><xs:group name="H"><xs:sequence><xs:element name="h"/></xs:sequence></xs:group><xs:complexType name="A"><xs:sequence><xs:group ref="G"/><xs:group ref="H"/></xs:sequence></xs:complexType><xs:complexType name="B"><xs:sequence><xs:sequence><xs:sequence>`)
	b.WriteString(strings.Repeat(`<xs:group ref="G"/><xs:group ref="H"/>`, references))
	b.WriteString(`</xs:sequence></xs:sequence></xs:sequence></xs:complexType></xs:schema>`)
	return b.String()
}

// allocatedBytesPerSourceByte is a measured margin: the extension family, the
// costliest content-model work family that spends few steps, allocates about
// 130 bytes per source byte.
const allocatedBytesPerSourceByte = 192

// compileAllocation returns the bytes one compilation allocates. It fails the
// test on an internal invariant error and returns any other outcome.
func compileAllocation(t *testing.T, opts schema.Options, text string) uint64 {
	t.Helper()
	src := []source.Source{source.Bytes("charged.xsd", []byte(text))}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := schema.Compile(opts, src)
	runtime.ReadMemStats(&after)
	if x, ok := errors.AsType[*xsderrors.Error](err); ok && x.Code() == xsderrors.CodeInternalInvariant {
		t.Fatalf("Compile() error = %v", err)
	}
	return after.TotalAlloc - before.TotalAlloc
}

type chargedAllocationCase struct {
	name   string
	schema string
}

func chargedAllocationCases() []chargedAllocationCase {
	cases := []chargedAllocationCase{
		{name: "references to one collected group", schema: repeatedGroupReferenceSchema(4200, 4200)},
		{name: "counted required sequence", schema: countedRequiredSequenceSchema(40_000)},
	}
	for _, family := range contentModelWorkFamilies {
		components := 3
		if family.rejection != compiled {
			components = 1
		}
		cases = append(cases, chargedAllocationCase{name: family.name, schema: family.schema(components, family.large)})
	}
	return cases
}

// TestCompileAllocationFollowsAnalysisStepsAndSourceBytes bounds the bytes a
// compilation allocates by the analysis steps it may spend and the bytes of
// its source, whether it compiles, is rejected or stops at the limit. An
// allocation sized before the step that pays for it, and one a library call
// makes that no step pays for, grow with neither. bytesPerStep rounds up the
// 31 bytes per step docs/RESOURCE_LIMITS.md gives for automaton construction.
func TestCompileAllocationFollowsAnalysisStepsAndSourceBytes(t *testing.T) {
	const bytesPerStep = 32
	defaults, err := schema.NormalizeOptionsForTest(schema.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range chargedAllocationCases() {
		for _, limit := range []int{100_000, defaults.MaxContentModelAnalysisSteps} {
			t.Run(fmt.Sprintf("%s/%d", tt.name, limit), func(t *testing.T) {
				got := compileAllocation(t, schema.Options{MaxContentModelAnalysisSteps: limit}, tt.schema)
				bound := uint64(bytesPerStep*limit + allocatedBytesPerSourceByte*len(tt.schema)) // #nosec G115 -- the terms are positive and small.
				if got > bound {
					t.Fatalf("allocated %d KiB for %d source bytes under %d steps, want at most %d KiB", got>>10, len(tt.schema), limit, bound>>10)
				}
			})
		}
	}
}

// TestCompileHoldsACollectedDeclarationListOncePerReferencingModel bounds, by
// source bytes alone, the bytes allocated for a model that references two
// collected groups in turn 2,000 times. The 4,002,000 merge steps of that
// model are within the default limit, so the step bound of the test above
// would admit room for every merge.
func TestCompileHoldsACollectedDeclarationListOncePerReferencingModel(t *testing.T) {
	text := alternatingGroupReferenceSchema(2000, 2000)
	got := compileAllocation(t, schema.Options{}, text)
	bound := uint64(allocatedBytesPerSourceByte * len(text)) // #nosec G115 -- the terms are positive and small.
	if got > bound {
		t.Fatalf("allocated %d KiB for %d source bytes, want at most %d KiB", got>>10, len(text), bound>>10)
	}
}
