package value

import (
	"errors"
	"fmt"
	"strconv"
	"testing"
	"unsafe"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

func decimalRestriction(base TypeID, facets FacetText) TypeText {
	return TypeText{
		Base:     base,
		ListItem: NoType,
		Facets:   facets,
	}
}

func decimalBound(lexical string) BoundText {
	return BoundText{Present: true, Lexical: lexical}
}

func completeNext(t *testing.T, b *Builder, spec TypeText) (TypeID, error) {
	t.Helper()
	id, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	return id, CompleteText(b, id, spec)
}

func unionOf(members int) TypeText {
	union := make([]TypeID, members)
	for i := range union {
		union[i] = BuiltinType([]PrimitiveKind{PrimitiveDecimal, PrimitiveString}[i%2])
	}
	return TypeText{Base: NoType, ListItem: NoType, Union: union}
}

func retainedCapacity(b *Builder) (total uint64, shape error) {
	seen := map[unsafe.Pointer]bool{}
	for i := range b.program.types {
		if members := b.program.types[i].union; len(members) != 0 {
			key := unsafe.Pointer(unsafe.SliceData(members)) //nolint:gosec // the test compares backing-array identity to count shared members once
			if !seen[key] {
				seen[key] = true
				total += uint64(cap(members)) * uint64(unsafe.Sizeof(members[0]))
			}
		}
		f := &b.program.types[i].facets
		for _, side := range []sideBounds{f.lower, f.upper} {
			for _, bound := range side.declared() {
				key := unsafe.Pointer(bound) //nolint:gosec // the test compares record identity to count a shared bound once
				if bound != nil && !seen[key] {
					seen[key] = true
					total += uint64(unsafe.Sizeof(*bound))
				}
			}
		}
		for group := f.patterns; group != nil; group = group.inherited {
			key := unsafe.Pointer(group) //nolint:gosec // the test compares record identity to count a shared group once
			if seen[key] {
				break
			}
			seen[key] = true
			if len(group.alternatives) != cap(group.alternatives) {
				shape = errors.New("a retained pattern group has capacity beyond its length")
			}
			total += uint64(unsafe.Sizeof(*group)) + uint64(cap(group.alternatives))*uint64(unsafe.Sizeof(group.alternatives[0]))
		}
		if f.enumeration != nil {
			total += retainedEnumerationLiterals(f.enumeration, seen)
		}
	}
	return total, shape
}

// retainedEnumerationLiterals counts group, its literal records, the bytes of
// their distinct strings and one key slot for each index entry.
func retainedEnumerationLiterals(group *enumerationGroup, seen map[unsafe.Pointer]bool) uint64 {
	first := unsafe.Pointer(unsafe.SliceData(group.literals)) //nolint:gosec // the test compares backing-array identity to count shared storage once
	if seen[first] {
		return 0
	}
	seen[first] = true
	total := uint64(unsafe.Sizeof(*group)) + uint64(cap(group.literals))*uint64(unsafe.Sizeof(enumerationLiteral{})) + uint64(len(group.index))*uint64(unsafe.Sizeof(""))
	for _, literal := range group.literals {
		for _, text := range []string{literal.key, literal.canonical} {
			data := unsafe.Pointer(unsafe.StringData(text)) //nolint:gosec // the test compares string-data identity to count shared text once
			if text != "" && !seen[data] {
				seen[data] = true
				total += uint64(len(text))
			}
		}
	}
	return total
}

func TestBuilderChargesRetainedFacetEntries(t *testing.T) {
	t.Parallel()

	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 1 << 30})
	check := func(id TypeID, err error) TypeID {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		retained, shape := retainedCapacity(b)
		if shape != nil {
			t.Fatal(shape)
		}
		if b.storageUsed < retained {
			t.Fatalf("storageUsed %d is below retained facet capacity %d", b.storageUsed, retained)
		}
		return id
	}
	base := check(completeNext(t, b, decimalRestriction(BuiltinType(PrimitiveDecimal), FacetText{})))
	for i := range 200 {
		base = check(completeNext(t, b, decimalRestriction(base, FacetText{MinInclusive: decimalBound(strconv.Itoa(i))})))
	}
	end := base
	tips := make([]TypeID, 50)
	for i := range tips {
		tips[i] = check(completeNext(t, b, decimalRestriction(end, FacetText{MaxInclusive: decimalBound("1000")})))
	}
	endLower := b.program.types[end-BuiltinTypeCount].facets.lower
	for _, tip := range tips {
		if lower := b.program.types[tip-BuiltinTypeCount].facets.lower; lower != endLower {
			t.Fatalf("tip %d does not share its base's lower bounds", tip)
		}
	}
	pattern, err := xsdregex.Compile("[0-9]+")
	if err != nil {
		t.Fatal(err)
	}
	for range 200 {
		base = check(completeNext(t, b, decimalRestriction(base, FacetText{Patterns: [][]*Pattern{{pattern}, {pattern, pattern}}})))
	}
	end = base
	for range tips {
		tip := check(completeNext(t, b, decimalRestriction(end, FacetText{Patterns: [][]*Pattern{{pattern}}})))
		if b.program.types[tip-BuiltinTypeCount].facets.patterns.inherited != b.program.types[end-BuiltinTypeCount].facets.patterns {
			t.Fatalf("tip %d does not share its base's pattern groups", tip)
		}
	}
	base = check(completeNext(t, b, unionOf(1000)))
	for range 200 {
		base = check(completeNext(t, b, decimalRestriction(base, FacetText{Patterns: [][]*Pattern{{pattern}}})))
	}
}

func TestBuilderChargesRetainedBoundsAndEnumerationLiterals(t *testing.T) {
	t.Parallel()

	literals := func(count int, lexical func(i int) string) []LiteralText {
		out := make([]LiteralText, count)
		for i := range out {
			out[i] = LiteralText{Lexical: lexical(i)}
		}
		return out
	}
	decimal, text := BuiltinType(PrimitiveDecimal), BuiltinType(PrimitiveString)
	tests := []struct {
		name string
		spec TypeText
	}{
		{name: "both bounds", spec: decimalRestriction(decimal, FacetText{MinInclusive: decimalBound("1"), MaxInclusive: decimalBound("2")})},
		{name: "scanned decimal literals", spec: decimalRestriction(decimal, FacetText{Enumeration: literals(7, strconv.Itoa)})},
		{name: "indexed decimal literals", spec: decimalRestriction(decimal, FacetText{Enumeration: literals(500, strconv.Itoa)})},
		{name: "scanned string literals", spec: decimalRestriction(text, FacetText{Enumeration: literals(7, strconv.Itoa)})},
		{name: "indexed string literals", spec: decimalRestriction(text, FacetText{Enumeration: literals(500, strconv.Itoa)})},
		{name: "string and decimal literals of a union", spec: TypeText{
			Base: NoType, ListItem: NoType, Union: []TypeID{decimal, text},
			Facets: FacetText{Enumeration: literals(500, func(i int) string {
				if i%2 == 0 {
					return strconv.Itoa(i)
				}
				return "text" + strconv.Itoa(i)
			})},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 1 << 30})
			if _, err := completeNext(t, b, test.spec); err != nil {
				t.Fatal(err)
			}
			retained, shape := retainedCapacity(b)
			if shape != nil {
				t.Fatal(shape)
			}
			if b.storageUsed < retained {
				t.Fatalf("storageUsed %d is below retained facet capacity %d", b.storageUsed, retained)
			}
		})
	}
}

func TestBuilderLeavesASlotOverStorageBudgetUnchargedAndReusable(t *testing.T) {
	t.Parallel()

	pattern, err := xsdregex.Compile("[0-9]+")
	if err != nil {
		t.Fatal(err)
	}
	group := FacetText{Patterns: [][]*Pattern{{pattern}}}
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 1 << 30})
	base := BuiltinType(PrimitiveDecimal)
	for range 40 {
		if base, err = completeNext(t, b, decimalRestriction(base, group)); err != nil {
			t.Fatal(err)
		}
	}
	next := decimalRestriction(base, group)
	id, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := AdmitText(b, next)
	if err != nil {
		t.Fatal(err)
	}
	own, _ := typeSpecStorage(admitted)
	b.maxStorage = b.storageUsed + (own - typeStorageBase) - 1
	before := b.storageUsed
	err = b.Complete(id, admitted)
	if !errors.Is(err, ErrStorageLimit) || !errors.Is(err, ErrLimit) {
		t.Fatalf("Complete over budget = %v, want ErrStorageLimit wrapping ErrLimit", err)
	}
	if b.storageUsed != before {
		t.Fatalf("storageUsed = %d after failed Complete, want %d", b.storageUsed, before)
	}
	small := decimalRestriction(BuiltinType(PrimitiveDecimal), FacetText{})
	if err := CompleteText(b, id, small); err != nil {
		t.Fatalf("small type after rejection = %v", err)
	}
}

func TestRestrictionChainStorageIsLinearInDepth(t *testing.T) {
	t.Parallel()

	const depth, bytesPerStep = 200, 1500
	pattern, err := xsdregex.Compile("[a-z]*")
	if err != nil {
		t.Fatal(err)
	}
	builtin := func(primitive PrimitiveKind) func(*testing.T, *Builder) TypeID {
		return func(*testing.T, *Builder) TypeID { return BuiltinType(primitive) }
	}
	wideUnion := func(t *testing.T, b *Builder) TypeID {
		t.Helper()
		id, err := completeNext(t, b, unionOf(1000))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	for _, test := range []struct {
		name   string
		base   func(*testing.T, *Builder) TypeID
		facets func(step int) FacetText
	}{
		{"decimal minInclusive", builtin(PrimitiveDecimal), func(step int) FacetText {
			return FacetText{MinInclusive: decimalBound(strconv.Itoa(step))}
		}},
		{"time minInclusive", builtin(primitiveTime), func(step int) FacetText {
			return FacetText{MinInclusive: decimalBound(fmt.Sprintf("00:%02d:%02dZ", step/60, step%60))}
		}},
		{"string pattern", builtin(PrimitiveString), func(int) FacetText {
			return FacetText{Patterns: [][]*Pattern{{pattern}}}
		}},
		{"pattern over a union of 1000 members", wideUnion, func(int) FacetText {
			return FacetText{Patterns: [][]*Pattern{{pattern}}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: depth * bytesPerStep})
			base := test.base(t, b)
			for step := range depth {
				var err error
				if base, err = completeNext(t, b, decimalRestriction(base, test.facets(step))); err != nil {
					t.Fatalf("step %d of %d under %d bytes a step: %v", step, depth, bytesPerStep, err)
				}
			}
		})
	}
}
