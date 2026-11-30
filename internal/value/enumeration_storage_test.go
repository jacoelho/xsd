package value_test

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func sealedEnumeration(maxStorage uint64, base value.TypeID, literals []value.LiteralText) (*value.Program, error) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: maxStorage})
	id, err := builder.Reserve()
	if err != nil {
		return nil, err
	}
	spec := value.TypeText{Base: base, ListItem: value.NoType, Facets: value.FacetText{Enumeration: literals}}
	if err := value.CompleteText(builder, id, spec); err != nil {
		return nil, err
	}
	return value.SealAll(builder)
}

func heapInUse() uint64 {
	runtime.GC()
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

// The test is not parallel: it measures the heap one program adds, and the
// parallel tests of the package wait until it returns.
func TestBuilderChargesRetainedEnumerationLiterals(t *testing.T) {
	const literals = 10_000
	tests := []struct {
		lexical func(i int) string
		name    string
		base    value.TypeID
	}{
		{name: "string", base: value.BuiltinType(value.PrimitiveString), lexical: func(i int) string { return fmt.Sprintf("v%06d", i) }},
		{name: "decimal", base: value.BuiltinType(value.PrimitiveDecimal), lexical: func(i int) string { return strconv.Itoa(1_000_000 + i) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			texts := func() []value.LiteralText {
				out := make([]value.LiteralText, literals)
				for i := range out {
					out[i] = value.LiteralText{Lexical: test.lexical(i)}
				}
				return out
			}
			before := heapInUse()
			program, err := sealedEnumeration(1<<40, test.base, texts())
			if err != nil {
				t.Fatal(err)
			}
			after := heapInUse()
			if after <= before {
				t.Fatalf("heap in use fell from %d to %d bytes while the program was built", before, after)
			}
			retained := after - before
			_, err = sealedEnumeration(retained-1, test.base, texts())
			if !errors.Is(err, value.ErrStorageLimit) {
				t.Fatalf("a builder limited to %d bytes completed a %d-literal enumeration that retains %d bytes: error = %v, want ErrStorageLimit", retained-1, literals, retained, err)
			}
			runtime.KeepAlive(program)
		})
	}
}

func TestBuilderChargesAnEnumerationLiteralItsDocumentedWeight(t *testing.T) {
	t.Parallel()
	// docs/RESOURCE_LIMITS.md: a type slot is 512 bytes, and an enumeration
	// literal whose equality key is its text is 96 bytes plus twice the text.
	const (
		literals = 1_000
		slot     = 512
	)
	texts := make([]value.LiteralText, literals)
	for i := range texts {
		texts[i] = value.LiteralText{Lexical: "a"}
	}
	text := value.BuiltinType(value.PrimitiveString)
	if _, err := sealedEnumeration(slot+literals*96-1, text, texts); !errors.Is(err, value.ErrStorageLimit) {
		t.Fatalf("%d one-byte literals under %d bytes each: error = %v, want ErrStorageLimit", literals, 96, err)
	}
	if _, err := sealedEnumeration(slot+literals*98, text, texts); err != nil {
		t.Fatalf("%d one-byte literals at %d bytes each: error = %v, want nil", literals, 98, err)
	}
}
