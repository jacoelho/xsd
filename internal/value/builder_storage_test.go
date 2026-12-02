package value

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

func minimalBuilderTypeSpec() TypeText {
	return TypeText{
		Base:     BuiltinType(PrimitiveString),
		ListItem: NoType,
	}
}

func metadataBuilderTypeSpec() TypeText {
	return TypeText{
		Base:     BuiltinType(PrimitiveString),
		ListItem: NoType,
		Facets: FacetText{Enumeration: []LiteralText{{
			Lexical: "value",
		}}},
	}
}

// metadataTypeStorage is the storage Complete charges for
// metadataBuilderTypeSpec, its slot included.
func metadataTypeStorage(t *testing.T) uint64 {
	t.Helper()
	admitted, err := AdmitText(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}), metadataBuilderTypeSpec())
	if err != nil {
		t.Fatal(err)
	}
	storage, ok := typeSpecStorage(admitted, len(admitted.Union))
	if !ok {
		t.Fatal("metadata type storage overflowed")
	}
	return storage
}

func TestBuilderReserveCapacityChargesSlotAdmission(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		maxStorage uint64
		userTypes  int
		wantErr    bool
	}{
		{name: "below", maxStorage: typeStorageBase - 1, userTypes: 1, wantErr: true},
		{name: "at", maxStorage: typeStorageBase, userTypes: 1},
		{name: "above", maxStorage: typeStorageBase, userTypes: 2, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: test.maxStorage})
			err := builder.ReserveCapacity(test.userTypes)
			if test.wantErr {
				if !errors.Is(err, ErrLimit) {
					t.Fatalf("ReserveCapacity() error = %v, want ErrLimit", err)
				}
				if test.name == "above" {
					id, reserveErr := builder.Reserve()
					if reserveErr != nil {
						t.Fatalf("Reserve() after rejected larger target = %v", reserveErr)
					}
					if completeErr := CompleteText(builder, id, minimalBuilderTypeSpec()); completeErr != nil {
						t.Fatalf("Complete() after rejected larger target = %v", completeErr)
					}
					if _, sealErr := SealAll(builder); sealErr != nil {
						t.Fatalf("SealKeeping() after rejected larger target = %v", sealErr)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cap(builder.program.types) < test.userTypes || cap(builder.program.complete) < test.userTypes {
				t.Fatalf("ReserveCapacity did not grow both slices: types cap=%d complete cap=%d", cap(builder.program.types), cap(builder.program.complete))
			}
			if test.name == "at" {
				id, reserveErr := builder.Reserve()
				if reserveErr != nil {
					t.Fatalf("Reserve() at storage boundary = %v", reserveErr)
				}
				if completeErr := CompleteText(builder, id, minimalBuilderTypeSpec()); completeErr != nil {
					t.Fatalf("Complete() at storage boundary = %v", completeErr)
				}
				if _, reserveErr := builder.Reserve(); !errors.Is(reserveErr, ErrLimit) {
					t.Fatalf("second Reserve() at storage boundary = %v, want ErrLimit", reserveErr)
				}
				if _, sealErr := SealAll(builder); sealErr != nil {
					t.Fatalf("SealKeeping() at storage boundary = %v", sealErr)
				}
			}
		})
	}
}

func TestBuilderReserveCapacityFailureCanBeRetried(t *testing.T) {
	t.Parallel()

	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: typeStorageBase})
	if err := builder.ReserveCapacity(2); !errors.Is(err, ErrLimit) {
		t.Fatalf("initial ReserveCapacity() error = %v, want ErrLimit", err)
	}
	if err := builder.ReserveCapacity(1); err != nil {
		t.Fatalf("retry ReserveCapacity() error = %v", err)
	}
	id, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() after retry = %v", err)
	}
	if err := CompleteText(builder, id, minimalBuilderTypeSpec()); err != nil {
		t.Fatalf("Complete() after retry = %v", err)
	}
	if _, err := SealAll(builder); err != nil {
		t.Fatalf("SealKeeping() after retry = %v", err)
	}
}

func TestBuilderReserveCapacityKeepsCompletionStateAfterReserve(t *testing.T) {
	t.Parallel()

	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 2 * typeStorageBase})
	first, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = builder.ReserveCapacity(2); err != nil {
		t.Fatal(err)
	}
	second, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	spec := minimalBuilderTypeSpec()
	if err := CompleteText(builder, first, spec); err != nil {
		t.Fatalf("Complete(first) error = %v", err)
	}
	if err := CompleteText(builder, second, spec); err != nil {
		t.Fatalf("Complete(second) error = %v", err)
	}
	if _, err := SealAll(builder); err != nil {
		t.Fatalf("SealKeeping() error = %v", err)
	}
}

func TestBuilderReserveCompleteConsumesReservedSlotWithoutDoubleCharge(t *testing.T) {
	t.Parallel()

	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: typeStorageBase})
	if err := builder.ReserveCapacity(1); err != nil {
		t.Fatal(err)
	}
	reservedID, reserveErr := builder.Reserve()
	if reserveErr != nil {
		t.Fatalf("Reserve() error = %v", reserveErr)
	}
	if err := CompleteText(builder, reservedID, minimalBuilderTypeSpec()); err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if _, err := SealAll(builder); err != nil {
		t.Fatalf("SealKeeping() error = %v", err)
	}
}

func TestBuilderReserveCompleteChargesMetadataOnce(t *testing.T) {
	t.Parallel()

	spec := metadataBuilderTypeSpec()
	storage := metadataTypeStorage(t)
	if storage <= typeStorageBase {
		t.Fatalf("metadata type storage = %d; want more than slot base", storage)
	}
	maxStorage := 2 * storage

	t.Run("reserve and complete", func(t *testing.T) {
		t.Parallel()

		builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: maxStorage})
		for i := range 2 {
			id, err := builder.Reserve()
			if err != nil {
				t.Fatalf("Reserve(%d) = %v", i, err)
			}
			if err := CompleteText(builder, id, spec); err != nil {
				t.Fatalf("Complete(%d) = %v", i, err)
			}
		}
		if _, err := builder.Reserve(); !errors.Is(err, ErrLimit) {
			t.Fatalf("Reserve() after exact admission = %v, want ErrLimit", err)
		}
		if _, err := SealAll(builder); err != nil {
			t.Fatalf("SealKeeping() = %v", err)
		}
	})
}

func TestBuilderCompletedTypesWithPreallocationChargeMetadataOnce(t *testing.T) {
	t.Parallel()

	spec := metadataBuilderTypeSpec()
	storage := metadataTypeStorage(t)
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 2 * storage})
	if err := builder.ReserveCapacity(2); err != nil {
		t.Fatalf("ReserveCapacity() = %v", err)
	}
	for i := range 2 {
		reservedID, reserveErr := builder.Reserve()
		if reserveErr != nil {
			t.Fatalf("Reserve() error = %v", reserveErr)
		}
		if err := CompleteText(builder, reservedID, spec); err != nil {
			t.Fatalf("Complete(%d) = %v", i, err)
		}
	}
	if _, err := SealAll(builder); err != nil {
		t.Fatalf("SealKeeping() = %v", err)
	}
}

func TestBuilderCompleteFailureCanRetryWithoutExtraCharge(t *testing.T) {
	t.Parallel()

	valid := metadataBuilderTypeSpec()
	invalid := valid
	invalid.Facets = FacetText{Fixed: FacetEnumeration}
	storage := metadataTypeStorage(t)
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: storage})
	id, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() = %v", err)
	}
	if err := CompleteText(builder, id, invalid); err == nil {
		t.Fatal("Complete(invalid) succeeded")
	}
	if err := CompleteText(builder, id, valid); err != nil {
		t.Fatalf("Complete(valid) after failure = %v", err)
	}
	if _, err := builder.Reserve(); !errors.Is(err, ErrLimit) {
		t.Fatalf("Reserve() after retry at exact budget = %v, want ErrLimit", err)
	}
	if _, err := SealAll(builder); err != nil {
		t.Fatalf("SealKeeping() after retry = %v", err)
	}
}

func TestBuilderReserveCapacityRepeatedAdmissionIsIncremental(t *testing.T) {
	t.Parallel()

	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 2 * typeStorageBase})
	if err := builder.ReserveCapacity(1); err != nil {
		t.Fatal(err)
	}
	if err := builder.ReserveCapacity(1); err != nil {
		t.Fatalf("same target ReserveCapacity() error = %v", err)
	}
	if err := builder.ReserveCapacity(2); err != nil {
		t.Fatalf("larger target ReserveCapacity() error = %v", err)
	}
	if cap(builder.program.types) < 2 || cap(builder.program.complete) < 2 {
		t.Fatalf("larger target capacities=%d/%d, want at least 2", cap(builder.program.types), cap(builder.program.complete))
	}
	if err := builder.ReserveCapacity(3); !errors.Is(err, ErrLimit) {
		t.Fatalf("over-budget ReserveCapacity() error = %v, want ErrLimit", err)
	}
	first, err := builder.Reserve()
	if err != nil {
		t.Fatalf("first Reserve() after rejected larger target = %v", err)
	}
	second, err := builder.Reserve()
	if err != nil {
		t.Fatalf("second Reserve() after rejected larger target = %v", err)
	}
	spec := minimalBuilderTypeSpec()
	if err := CompleteText(builder, first, spec); err != nil {
		t.Fatalf("Complete(first) after rejected larger target = %v", err)
	}
	if err := CompleteText(builder, second, spec); err != nil {
		t.Fatalf("Complete(second) after rejected larger target = %v", err)
	}
	if _, err := SealAll(builder); err != nil {
		t.Fatalf("SealKeeping() after rejected larger target = %v", err)
	}
}

func TestBuilderReserveCapacityGrowsToRequestedTargetAfterSlack(t *testing.T) {
	t.Parallel()

	const firstTarget = 100
	const secondTarget = 200
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: secondTarget * typeStorageBase})
	if err := builder.ReserveCapacity(firstTarget); err != nil {
		t.Fatal(err)
	}
	if err := builder.ReserveCapacity(secondTarget); err != nil {
		t.Fatal(err)
	}
	if cap(builder.program.types) < secondTarget || cap(builder.program.complete) < secondTarget {
		t.Fatalf("capacity after repeated growth=%d/%d, want at least %d", cap(builder.program.types), cap(builder.program.complete), secondTarget)
	}
}

func TestBuilderCompletionRequiresCompletedDependencies(t *testing.T) {
	t.Parallel()
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	derived, reserveErr := builder.Reserve()
	if reserveErr != nil {
		t.Fatal(reserveErr)
	}
	base, reserveErr := builder.Reserve()
	if reserveErr != nil {
		t.Fatal(reserveErr)
	}
	neighbor, reserveErr := builder.Reserve()
	if reserveErr != nil {
		t.Fatal(reserveErr)
	}
	if err := CompleteText(builder, neighbor, minimalBuilderTypeSpec()); err != nil {
		t.Fatal(err)
	}
	derivedSpec := TypeText{Facets: FacetText{Whitespace: WhitespaceFacet{Mode: WhitespaceCollapse, Present: true}}, Base: base, ListItem: NoType}
	if err := CompleteText(builder, derived, derivedSpec); !errors.Is(err, ErrMetadata) {
		t.Fatalf("Complete before base = %v, want ErrMetadata", err)
	}
	if _, available := builder.TypeView(derived); available {
		t.Fatal("failed completion made type metadata available")
	}
	if _, available := builder.InputRequirements(derived); available {
		t.Fatal("failed completion made input requirements available")
	}
	if _, err := builder.Validate(derived, "10", Resolver{}, 0); !errors.Is(err, ErrMetadata) {
		t.Fatalf("Validate incomplete type = %v, want ErrMetadata", err)
	}
	if _, err := SealAll(builder); !errors.Is(err, ErrMetadata) {
		t.Fatalf("SealKeeping incomplete builder = %v, want ErrMetadata", err)
	}
	if got, err := builder.Validate(neighbor, "unchanged", Resolver{}, NeedCanonical); err != nil || got.CanonicalText() != "unchanged" {
		t.Fatalf("completed neighbor after failed SealKeeping = %q, %v", got.CanonicalText(), err)
	}
	baseSpec := TypeText{Base: BuiltinType(PrimitiveDecimal), ListItem: NoType, Facets: FacetText{MinInclusive: BoundText{Lexical: "10", Present: true}}}
	if err := CompleteText(builder, base, baseSpec); err != nil {
		t.Fatal(err)
	}
	if err := CompleteText(builder, derived, derivedSpec); err != nil {
		t.Fatal(err)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := program.Validate(derived, "9", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch)); !errors.Is(err, ErrFacet) {
		t.Fatalf("derived value below inherited bound = %v, want ErrFacet", err)
	}
	if _, err := program.Validate(derived, "10", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch)); err != nil {
		t.Fatalf("derived value at inherited bound = %v", err)
	}
	if got, err := program.Validate(neighbor, "unchanged", Resolver{}, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch)); err != nil || got.CanonicalText() != "unchanged" {
		t.Fatalf("published neighbor = %q, %v", got.CanonicalText(), err)
	}
}

func TestBuilderCompleteOwnsSourceMetadata(t *testing.T) {
	t.Parallel()
	pattern, patternErr := xsdregex.Compile("true")
	if patternErr != nil {
		t.Fatal(patternErr)
	}
	replacement, replacementErr := xsdregex.Compile("false")
	if replacementErr != nil {
		t.Fatal(replacementErr)
	}
	spec := TypeText{Base: NoType, ListItem: NoType, Union: []TypeID{builtinBoolean, builtinDecimal}, Facets: FacetText{Patterns: [][]*Pattern{{pattern}}, Enumeration: []LiteralText{{Lexical: "true"}}}}
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, reserveErr := builder.Reserve()
	if reserveErr != nil {
		t.Fatal(reserveErr)
	}
	if err := CompleteText(builder, id, spec); err != nil {
		t.Fatal(err)
	}
	spec.Union[0] = builtinDecimal
	spec.Facets.Patterns[0][0] = replacement
	spec.Facets.Enumeration[0].Lexical = "false"
	if got, err := builder.Validate(id, "true", Resolver{}, NeedCanonical); err != nil || got.CanonicalText() != "true" {
		t.Fatalf("builder original value = canonical %q error %v, want true", got.CanonicalText(), err)
	}
	if _, err := builder.Validate(id, "false", Resolver{}, 0); !errors.Is(err, ErrFacet) {
		t.Fatalf("builder replacement value = %v, want ErrFacet", err)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := program.Validate(id, "true", Resolver{}, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch)); err != nil || got.CanonicalText() != "true" {
		t.Fatalf("published original value = canonical %q error %v, want true", got.CanonicalText(), err)
	}
	if _, err := program.Validate(id, "false", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch)); !errors.Is(err, ErrFacet) {
		t.Fatalf("published replacement value = %v, want ErrFacet", err)
	}
}
