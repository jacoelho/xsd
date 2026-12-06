package valuebench

import (
	"fmt"
	"slices"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

// enumerationKind is one restriction shape carrying an enumeration of the
// "short" audit literals. Whether validation takes the raw or the typed path
// follows from the shape (see rawTextFacets); it is not observable
// here, so each kind records its expected path only as a comment.
type enumerationKind struct {
	name string
	spec func(literals []literalText) typeText
	// collapse reports whether a value padded with spaces still matches.
	collapse bool
	// audited reports that BenchmarkAuditStringEnumerationValidation measures
	// this shape at each of auditStringEnumerationSizes.
	audited bool
}

func enumerationKinds(tb testing.TB) []enumerationKind {
	tb.Helper()
	builtin := func(local string) value.TypeID {
		id, ok := builtinTypeID(local)
		if !ok {
			tb.Fatalf("builtinTypeID(%q) missing", local)
		}
		return id
	}
	token, anyURI := builtin("token"), builtin("anyURI")
	return []enumerationKind{
		{
			// Raw path: preserved string with only the enumeration facet.
			name: "string_preserve",
			spec: func(literals []literalText) typeText {
				return typeText{
					Base: value.BuiltinString, ListItem: value.NoType,
					Facets: facetText{Enumeration: literals},
				}
			},
			audited: true,
		},
		{
			// Typed path: collapse whitespace.
			name: "token",
			spec: func(literals []literalText) typeText {
				return typeText{
					Base: token, ListItem: value.NoType,
					Facets: facetText{Enumeration: literals},
				}
			},
			collapse: true,
		},
		{
			// Raw path: preserved string with a second facet beside the enumeration.
			name: "string_maxlen",
			spec: func(literals []literalText) typeText {
				return typeText{
					Base: value.BuiltinString, ListItem: value.NoType,
					Facets: facetText{
						Enumeration: literals,
						MaxLength:   value.CardinalityFacet{Value: 64, Present: true},
					},
				}
			},
		},
		{
			// Typed path: a non-string primitive.
			name: "anyuri",
			spec: func(literals []literalText) typeText {
				return typeText{
					Base: anyURI, ListItem: value.NoType,
					Facets: facetText{Enumeration: literals},
				}
			},
			collapse: true,
		},
	}
}

// enumerationKindSizes straddles the eight-literal index threshold.
var enumerationKindSizes = []int{1, 4, 8, 9, 16, 32, 1024}

func BenchmarkEnumerationKindValidation(b *testing.B) {
	for _, kind := range enumerationKinds(b) {
		for _, size := range enumerationKindSizes {
			program, id, values := enumerationKindProgram(b, kind, size)
			requireEnumerationKind(b, kind, program, id, values)
			if kind.audited && slices.Contains(auditStringEnumerationSizes, size) {
				continue
			}
			for _, position := range []string{"first", "last", "miss"} {
				raw := []byte(auditEnumerationInput(values, position, "short"))
				wantFacet := position == "miss"
				b.Run(fmt.Sprintf("%s/n_%d/%s", kind.name, size, position), func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(len(raw)))
					for b.Loop() {
						_, err := program.ValidateBytes(id, raw, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, benchScratch)
						if (err != nil) != wantFacet || (wantFacet && !rejectedBy(err, enumerationRejection)) {
							b.Fatalf("ValidateBytes(%q) error = %v, want facet=%t", raw, err, wantFacet)
						}
					}
				})
			}
		}
	}
}

// BenchmarkEnumerationKindCompile includes SealKeeping, where typed literals are
// parsed and indexed.
func BenchmarkEnumerationKindCompile(b *testing.B) {
	for _, kind := range enumerationKinds(b) {
		for _, size := range enumerationKindSizes {
			spec := kind.spec(auditStringLiteralTexts(auditStringEnumerationLiterals(size, "short")))
			b.Run(fmt.Sprintf("%s/n_%d", kind.name, size), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
					id, err := builder.Reserve()
					if err != nil {
						b.Fatalf("Reserve() error = %v", err)
					}
					if err := completeText(builder, id, spec); err != nil {
						b.Fatal(err)
					}
					if _, err := sealAll(builder); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func enumerationKindProgram(tb testing.TB, kind enumerationKind, size int) (*value.Program, value.TypeID, []string) {
	tb.Helper()
	values := auditStringEnumerationLiterals(size, "short")
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := builder.Reserve()
	if err != nil {
		tb.Fatalf("Reserve() error = %v", err)
	}
	if err = completeText(builder, id, kind.spec(auditStringLiteralTexts(values))); err != nil {
		tb.Fatalf("%s n=%d: %v", kind.name, size, err)
	}
	program, err := sealAll(builder)
	if err != nil {
		tb.Fatalf("%s n=%d: %v", kind.name, size, err)
	}
	return program, id, values
}

// requireEnumerationKind checks the enumeration semantics every kind shares:
// each literal matches, a non-literal fails the facet, and a space-padded
// literal matches exactly when the kind collapses whitespace.
func requireEnumerationKind(tb testing.TB, kind enumerationKind, program *value.Program, id value.TypeID, values []string) {
	tb.Helper()
	validate := func(input string) error {
		_, err := program.ValidateBytes(id, []byte(input), value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, benchScratch)
		return err
	}
	for _, lexical := range values {
		if err := validate(lexical); err != nil {
			tb.Fatalf("%s n=%d: literal %q error = %v", kind.name, len(values), lexical, err)
		}
	}
	if err := validate(auditEnumerationInput(values, "miss", "short")); !rejectedBy(err, enumerationRejection) {
		tb.Fatalf("%s n=%d: miss error = %v, want an enumeration rejection", kind.name, len(values), err)
	}
	padded := " " + values[0] + " "
	if err := validate(padded); kind.collapse && err != nil {
		tb.Fatalf("%s n=%d: padded %q error = %v, want match", kind.name, len(values), padded, err)
	} else if !kind.collapse && !rejectedBy(err, enumerationRejection) {
		tb.Fatalf("%s n=%d: padded %q error = %v, want an enumeration rejection", kind.name, len(values), padded, err)
	}
}
