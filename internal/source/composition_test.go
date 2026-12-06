package source

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/xsderrors"
)

// allocatedBytes returns the bytes f allocates. Its caller must not run in
// parallel with other tests, whose allocations it would count.
func allocatedBytes(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// allocatedBytesWithin returns the bytes f allocates, measured up to three
// times while over limit: the runtime allocates on its own account at times,
// and a run it charges with more than f allocated is not the measure of f.
func allocatedBytesWithin(limit uint64, f func()) uint64 {
	allocated := allocatedBytes(f)
	for range 2 {
		if allocated <= limit {
			break
		}
		allocated = min(allocated, allocatedBytes(f))
	}
	return allocated
}

// repeatedText returns the text template spells: its head, its unit as often
// as fits textBytes and at least once, and its tail, which "|" separates. A
// template without a "|" is its own text.
func repeatedText(template string, textBytes int) string {
	head, rest, repeats := strings.Cut(template, "|")
	if !repeats {
		return template
	}
	unit, tail, _ := strings.Cut(rest, "|")
	if unit == "" {
		return head + tail
	}
	return head + strings.Repeat(unit, max(textBytes/len(unit), 1)) + tail
}

const (
	compositionKindFile = 1 << iota
	compositionKindResolver
)

const (
	compositionLongName = 1 << iota
	compositionLongFirst
	compositionLongSecond
)

// The parts the compositions under test are built from. A value is a head, a
// repeated unit and a tail; a way of resolving a composition is reached by a
// part in these lists and not by a row for one shape.
var (
	compositionNames = []string{
		"/d/r.xsd", "s/r.xsd", "r.xsd", "./r.xsd", "/./d/r.xsd", "../r.xsd", "s/", "./a:b/r.xsd", "/d/x/y/r.xsd",
		"/|d/|r.xsd", "|d/|r.xsd", "/|d/./|r.xsd", "./a:b/|d/|r.xsd", "/|é|/r.xsd",
		"http://h/a/r.xsd", "http://h/|a/../|r.xsd", "http://|é|/r.xsd", "http://|^|/r.xsd", "http://|u^|@h/r.xsd", "http://h/r.xsd?|^",
		"file:///d/r.xsd", "file:///|%41/./|r.xsd", "file:///d/r.xsd?q", "file://localhost/|é/|r.xsd?q",
		"urn:x:r", "x:%zz|^", "",
	}
	compositionHeads   = []string{"", "./", "../", "/", "//localhost/", "//h/", "//^/", "http://h/", "HTTP://H/", "file:///", "a//", "%41/", "./a:b/", "?"}
	compositionUnits   = []string{"/", "a/", "ab/", "./", "../", "a/../", "x//../", "^/", "%5e/../", "%7e/", "é", "%2e%2e/", "x%2Fy/", "%41/./", "%41/%2e/", "%00/", "q"}
	compositionTails   = []string{"", "a.xsd", "../a.xsd", "..", "?q", "x%2Fy/", "sub/?q", "#f"}
	compositionSeconds = []string{"b.xsd", "../a.xsd", "sub/", "./sub/?q", "?q", "../../", "x%2Fy/", "/abs/a.xsd", "|../|?q", "|d/|", "a//|%2e%2e/|../b.xsd"}
	compositionSizes   = slices.Concat(
		slices.Repeat([]uint32{1100}, 12), slices.Repeat([]uint32{4 << 10}, 18), slices.Repeat([]uint32{32 << 10}, 30),
		slices.Repeat([]uint32{64 << 10}, 3), []uint32{256 << 10},
	)
	compositionKinds = []uint8{0, compositionKindFile, compositionKindResolver, compositionKindFile | compositionKindResolver}
)

// A compositionCase is one composition the allocation bound is held for: the
// kind of its source, the templates of its source name and of the two values
// composed under it (repeatedText), the size a long text is filled to, and
// which of the three texts are long.
type compositionCase struct {
	kind                uint8
	name, first, second string
	textBytes           uint32
	long                uint8
}

// enumeratedCompositions calls add with every composition the allocation
// bound is held for. Every value built from a head, a repeated unit and a
// tail is composed under one source name, before one second value, as one
// source kind and at one size, and once for every set of those three texts
// that can be long. The text of a value chooses its name, second value, kind
// and size, so a part added to a list changes those of no other value. The
// compositions that exceeded the bound at an earlier revision follow.
func enumeratedCompositions(add func(compositionCase)) {
	enumeratedValues(func(first string) { addLongTextSets(add, valueComposition(first)) })
	addExceededCompositions(add)
}

func enumeratedValues(yield func(first string)) {
	for _, head := range compositionHeads {
		for _, unit := range compositionUnits {
			for _, tail := range compositionTails {
				yield(head + "|" + unit + "|" + tail)
			}
		}
	}
}

// sampledCompositions calls add with the compositions the fuzz target
// mutates from: of enumeratedCompositions, the value each head, unit and tail
// ranks highest, the compositions that exceeded the bound, and the first
// value that chooses each source name, second value, kind and size none of
// those has. Every part is in one, and beside the compositions that exceeded
// the bound there is at most one value for each part
// (TestEveryCompositionPartIsInASampledComposition), not one for each
// product of parts: the fuzzer runs every seed before it mutates one, within
// the time make fuzz-smoke gives the target.
func sampledCompositions(add func(compositionCase)) {
	names, seconds := make(map[string]bool), make(map[string]bool)
	sizes, kinds := make(map[uint32]bool), make(map[uint8]bool)
	sample := func(c compositionCase) {
		names[c.name], seconds[c.second], sizes[c.textBytes], kinds[c.kind] = true, true, true, true
		add(c)
	}
	for _, head := range compositionHeads {
		addLongTextSets(sample, valueComposition(head+"|"+preferredText(head, compositionUnits)+"|"+preferredText(head, compositionTails)))
	}
	for _, unit := range compositionUnits {
		addLongTextSets(sample, valueComposition(preferredText(unit, compositionHeads)+"|"+unit+"|"+preferredText(unit, compositionTails)))
	}
	for _, tail := range compositionTails {
		addLongTextSets(sample, valueComposition(preferredText(tail, compositionHeads)+"|"+preferredText(tail, compositionUnits)+"|"+tail))
	}
	addExceededCompositions(sample)
	enumeratedValues(func(first string) {
		if c := valueComposition(first); !names[c.name] || !seconds[c.second] || !sizes[c.textBytes] || !kinds[c.kind] {
			addLongTextSets(sample, c)
		}
	})
}

// valueComposition returns the composition of the value first without a long
// text: under the source name, before the second value, as the source kind
// and at the size that its text chooses.
func valueComposition(first string) compositionCase {
	return compositionCase{
		kind:      compositionKinds[textRank(first, "kind")%uint64(len(compositionKinds))],
		name:      preferredText(first, compositionNames),
		first:     first,
		second:    preferredText(first, compositionSeconds),
		textBytes: compositionSizes[textRank(first, "size")%uint64(len(compositionSizes))],
	}
}

func addExceededCompositions(add func(compositionCase)) {
	for _, exceeded := range []struct{ name, first, second string }{
		{name: "r.xsd", first: "./a:b/|x//../|", second: "b.xsd"},
		{name: "./a:b/r.xsd", first: "./a:b/a/?q", second: "|d/|"},
	} {
		for _, textBytes := range slices.Compact(slices.Clone(compositionSizes)) {
			addLongTextSets(add, compositionCase{name: exceeded.name, first: exceeded.first, second: exceeded.second, textBytes: textBytes})
		}
	}
}

// addLongTextSets calls add with c once for every set of its three texts that
// can be long, the empty set included.
func addLongTextSets(add func(compositionCase), c compositionCase) {
	for long := range uint8(compositionLongSecond << 1) {
		if long&compositionLongName != 0 && !strings.Contains(c.name, "|") ||
			long&compositionLongFirst != 0 && !strings.Contains(c.first, "|") ||
			long&compositionLongSecond != 0 && !strings.Contains(c.second, "|") {
			continue
		}
		c.long = long
		add(c)
	}
}

// textRank returns the rank that text gives choice: a number that depends on
// nothing but the two.
func textRank(text, choice string) uint64 {
	sum := sha256.Sum256([]byte(text + "\x00" + choice))
	return binary.BigEndian.Uint64(sum[:])
}

// preferredText returns the item of list that text ranks highest, so an item
// added to list changes the choice of the texts that rank it highest and of
// no other.
func preferredText(text string, list []string) string {
	return slices.MaxFunc(list, func(a, b string) int {
		return cmp.Compare(textRank(text, a), textRank(text, b))
	})
}

// resolverSpellingBytes returns the part of the charge of composing value
// with base that is the spelling a custom resolver receives.
func resolverSpellingBytes(base ReferenceBase, value uriref.Reference) uint64 {
	return uint64(len(base.resolver.value)) + uint64(len(value.Raw()))
}

func TestACompositionWritesEachSpellingAsOftenAsPublished(t *testing.T) {
	const textBytes = 1 << 20
	for _, tt := range []struct {
		composition                   string
		name, xmlBase, value          string
		resolves                      bool
		resolverWrites, builtinWrites uint64
	}{
		{composition: "location in normal form beside a name without a directory", name: "r.xsd", value: "|d/|b.xsd", resolves: true, builtinWrites: 1},
		{composition: "location beside a local name", name: "/d/r.xsd", value: "|d/|b.xsd", resolves: true, builtinWrites: 2},
		{composition: "location under a composed directory that reads as a URI", name: "r.xsd", xmlBase: "./a:b/|x//../|", value: "b.xsd", resolves: true, builtinWrites: 1},
		{composition: "location beside a local name the path cleaner rewrites", name: "/d//|d/|r.xsd", value: "b.xsd", resolves: true, builtinWrites: 3},
		{composition: "location with a query beside a local name", name: "/|d/|r.xsd", value: "b.xsd?q", resolves: true},
		{composition: "location under a URI", name: "http://H/|a/|r.xsd", value: "../b.xsd", resolves: true, builtinWrites: 4},
		{composition: "location with a scheme", name: "r.xsd", value: "HTTP://H/|a/|b.xsd", resolves: true, builtinWrites: 2},
		{composition: "no location beside a local name the path cleaner rewrites", name: "./a:b//|d/|r.xsd", resolves: true, builtinWrites: 3},
		{composition: "no location under a composed directory that reads as a URI", name: "r.xsd", xmlBase: "./a:b/|x//../|", resolves: true},
		{composition: "no location beside a URI", name: "HTTP://H/|a/|r.xsd", resolves: true, builtinWrites: 2},
		{composition: "location under a local base that is long for the resolver alone", name: "/d/r.xsd", xmlBase: "|a/%2e%2e/|", value: "b.xsd", resolves: true, builtinWrites: 1},
		{composition: "location under a URI that is long for the resolver alone", name: "http://h/r.xsd", xmlBase: "|a/%2e%2e/|", value: "../b.xsd", resolves: true, builtinWrites: 4},
		{composition: "location with a scheme beside a long local name", name: "/|d/|r.xsd", value: "HTTP://H/a/b.xsd", resolves: true, builtinWrites: 2},
		{composition: "no location under a local base that is long for the resolver alone", name: "/d/r.xsd", xmlBase: "|a/%2e%2e/|", resolves: true},
		{composition: "xml:base in normal form", name: "/d/r.xsd", value: "|d/|", resolverWrites: 1, builtinWrites: 2},
		{composition: "xml:base with a dot segment", name: "/d/r.xsd", value: "x/../|d/|", resolverWrites: 4, builtinWrites: 2},
		{composition: "xml:base under a composed directory that reads as a URI", name: "r.xsd", xmlBase: "./a:b/", value: "|d/|", resolverWrites: 1, builtinWrites: 2},
		{composition: "xml:base beside a local name the path cleaner rewrites", name: "/d//|d/|r.xsd", value: "sub/", resolverWrites: 4, builtinWrites: 3},
		{composition: "xml:base with a query that climbs a local name", name: "/d/|d/|r.xsd", value: "../?q", resolverWrites: 2, builtinWrites: 1},
		{composition: "xml:base with a query that climbs a local name the path cleaner rewrites", name: "/d//|d/|r.xsd", value: "../?q", resolverWrites: 4, builtinWrites: 3},
		{composition: "xml:base with a query that climbs above a relative name the path cleaner rewrites", name: "..//|../|r.xsd", value: "../?q", resolverWrites: 4, builtinWrites: 4},
		{composition: "xml:base under the rest of a base", name: "./a:b/r.xsd", xmlBase: "./a:b/a/?q", value: "|d/|", resolverWrites: 1, builtinWrites: 2},
		{composition: "xml:base with a query under the rest of a base", name: "/d/r.xsd", xmlBase: "|d/|?q", value: "x.xsd?r", resolverWrites: 2, builtinWrites: 2},
		{composition: "xml:base that is only a query", name: "/|d/|r.xsd", value: "?q", resolverWrites: 1, builtinWrites: 1},
		{composition: "xml:base on another host", name: "/d/r.xsd", value: "//h/|a/|", builtinWrites: 1},
		{composition: "xml:base with a scheme", name: "r.xsd", value: "HTTP://H/|a/|", builtinWrites: 2},
		{composition: "xml:base under a URI", name: "http://H/|a/|r.xsd", value: "../b/", resolverWrites: 2, builtinWrites: 4},
		{composition: "xml:base with a dot segment under a local base that is long for the resolver alone", name: "/d/r.xsd", xmlBase: "|a/%2e%2e/|", value: "x/../d/", resolverWrites: 4, builtinWrites: 1},
		{composition: "xml:base with a dot segment under a local base that is long for the built-in backends alone", name: "/d/r.xsd", xmlBase: "|x//../|", value: "x/../d/", resolverWrites: 4, builtinWrites: 1},
		{composition: "xml:base under the rest of a base that is long for the built-in backends alone", name: "/d/r.xsd", xmlBase: "|x//../|?q", value: "d/", resolverWrites: 1, builtinWrites: 2},
		{composition: "xml:base under a URI that is long for the resolver alone", name: "http://h/r.xsd", xmlBase: "|a/%2e%2e/|", value: "../b/", resolverWrites: 2, builtinWrites: 4},
		{composition: "xml:base with a scheme beside a long local name", name: "/|d/|r.xsd", value: "HTTP://H/a/", builtinWrites: 2},
	} {
		source := Bytes(repeatedText(tt.name, textBytes), nil)
		base := source.ReferenceBase()
		if tt.xmlBase != "" {
			var err error
			if base, err = base.WithXMLBase(mustURIReference(t, repeatedText(tt.xmlBase, textBytes))); err != nil {
				t.Fatalf("%s: WithXMLBase(%q) error = %v", tt.composition, tt.xmlBase, err)
			}
		}
		value := mustURIReference(t, repeatedText(tt.value, textBytes))
		resolverBytes := resolverSpellingBytes(base, value)
		builtinBytes := base.CompositionBytes(value) - resolverBytes
		want := tt.resolverWrites*resolverBytes + tt.builtinWrites*builtinBytes
		slack := want/16 + 256
		allocated := allocatedBytesWithin(want+slack, func() {
			var err error
			if tt.resolves {
				_, err = source.ResolveFrom(base, value)
			} else {
				_, err = base.WithXMLBase(value)
			}
			if err != nil {
				t.Fatalf("%s: error = %v", tt.composition, err)
			}
		})
		if allocated > want+slack || allocated+slack < want {
			t.Errorf("%s allocated %d bytes, want %d: %d writes of the %d bytes of the resolver spelling and %d of the %d bytes of the built-in spelling",
				tt.composition, allocated, want, tt.resolverWrites, resolverBytes, tt.builtinWrites, builtinBytes)
		}
	}
}

func TestAnEnumeratedCompositionAllocatesInProportionToItsCharge(t *testing.T) {
	enumeratedCompositions(func(c compositionCase) {
		t.Run(fmt.Sprintf("%d,%q,%q,%q,%d,%d", c.kind, c.name, c.first, c.second, c.textBytes, c.long), c.checkAllocation)
	})
}

func FuzzACompositionAllocatesInProportionToItsCharge(f *testing.F) {
	sampledCompositions(func(c compositionCase) {
		f.Add(c.kind, c.name, c.first, c.second, c.textBytes, c.long)
	})
	f.Fuzz(func(t *testing.T, kind uint8, name, first, second string, textBytes uint32, long uint8) {
		compositionCase{kind: kind, name: name, first: first, second: second, textBytes: textBytes, long: long}.checkAllocation(t)
	})
}

func TestEveryCompositionPartIsInASampledComposition(t *testing.T) {
	type part struct{ list, text string }
	sampled := make(map[part]bool)
	values := make(map[string]bool)
	sampledCompositions(func(c compositionCase) {
		values[c.first] = true
		if head, rest, enumerated := strings.Cut(c.first, "|"); enumerated {
			unit, tail, _ := strings.Cut(rest, "|")
			sampled[part{"head", head}], sampled[part{"unit", unit}], sampled[part{"tail", tail}] = true, true, true
		}
		sampled[part{"source name", c.name}], sampled[part{"second value", c.second}] = true, true
		sampled[part{"size", fmt.Sprint(c.textBytes)}] = true
		sampled[part{"kind", fmt.Sprint(c.kind)}] = true
	})
	var sizes, kinds []string
	for _, size := range compositionSizes {
		sizes = append(sizes, fmt.Sprint(size))
	}
	for _, kind := range compositionKinds {
		kinds = append(kinds, fmt.Sprint(kind))
	}
	parts := make(map[part]bool)
	for _, list := range []struct {
		name  string
		texts []string
	}{
		{"head", compositionHeads}, {"unit", compositionUnits}, {"tail", compositionTails},
		{"source name", compositionNames}, {"second value", compositionSeconds}, {"size", sizes}, {"kind", kinds},
	} {
		for _, text := range list.texts {
			parts[part{list.name, text}] = true
			if !sampled[part{list.name, text}] {
				t.Errorf("no sampled composition has the %s %q", list.name, text)
			}
		}
	}
	if exceeded := 2; len(values) > len(parts)+exceeded {
		t.Errorf("the sample has %d values for %d parts, want at most one for each part and the %d that exceeded the bound", len(values), len(parts), exceeded)
	}
}

// checkAllocation fails t when a composition of c allocates more than
// docs/RESOURCE_LIMITS.md publishes for its charge. It composes the first
// value under the source name and the second under the base that leaves, then
// the empty location and both values under those bases.
func (c compositionCase) checkAllocation(t *testing.T) {
	t.Helper()
	const (
		bytesPerChargedByte = 5
		fixedBytes          = 256
		maxTextBytes        = 256 << 10
	)
	notFound := func(string, string) (Source, error) { return Source{}, xsderrors.ErrSchemaNotFound }
	textBytesOf := func(text uint8) int {
		if c.long&text == 0 {
			return 1
		}
		return int(c.textBytes % (maxTextBytes + 1))
	}
	name := repeatedText(c.name, textBytesOf(compositionLongName))
	values := make([]uriref.Reference, 0, 2)
	for i, template := range []string{c.first, c.second} {
		value, err := uriref.Parse(repeatedText(template, textBytesOf(compositionLongFirst<<i)))
		if err != nil {
			return
		}
		values = append(values, value)
	}
	source := Bytes(name, nil)
	if c.kind&compositionKindFile != 0 {
		source = File(name)
	}
	if c.kind&compositionKindResolver != 0 {
		source = source.WithResolver(notFound)
	}
	compose := func(base ReferenceBase, value uriref.Reference) ReferenceBase {
		var composed ReferenceBase
		charge := base.CompositionBytes(value)
		for _, composition := range []struct {
			name    string
			spelled string
			charge  uint64
			compose func() error
		}{
			{
				name: "WithXMLBase", spelled: "both spellings", charge: charge,
				compose: func() (err error) { composed, err = base.WithXMLBase(value); return err },
			},
			{
				name: "ResolveFrom", spelled: "the built-in spelling", charge: charge - resolverSpellingBytes(base, value),
				compose: func() error { _, err := source.ResolveFrom(base, value); return err },
			},
		} {
			limit := bytesPerChargedByte*composition.charge + fixedBytes
			allocated := allocatedBytesWithin(limit, func() {
				if err := composition.compose(); err != nil {
					t.Fatalf("%s() error = %v", composition.name, err)
				}
			})
			if allocated > limit {
				t.Errorf("%s(%.40q, %d bytes) under %.40q allocated %d bytes for a charge of %d for %s, want at most %d, %d for each byte charged and %d",
					composition.name, value.Raw(), len(value.Raw()), resolverBaseOf(t, base), allocated, composition.charge, composition.spelled, limit, bytesPerChargedByte, fixedBytes)
			}
		}
		return composed
	}
	base := compose(source.ReferenceBase(), values[0])
	compose(base, uriref.Reference{})
	nested := compose(base, values[1])
	compose(nested, uriref.Reference{})
	compose(nested, values[0])
	compose(nested, values[1])
}

func TestCompositionBytesCountBothSpellingsOfTheBaseAndTheReference(t *testing.T) {
	t.Parallel()

	const name = "schemas/root.xsd"
	base := Bytes(name, nil).ReferenceBase()
	composed, err := base.WithXMLBase(mustURIReference(t, "//cdn.example/schemas/"))
	if err != nil {
		t.Fatalf("WithXMLBase() error = %v", err)
	}
	uncomposable, err := Bytes("urn:root", nil).ReferenceBase().WithXMLBase(mustURIReference(t, "sub/"))
	if err != nil {
		t.Fatalf("WithXMLBase() error = %v", err)
	}
	queried, err := base.WithXMLBase(mustURIReference(t, "?q"))
	if err != nil {
		t.Fatalf("WithXMLBase() error = %v", err)
	}
	for _, tt := range []struct {
		name      string
		base      ReferenceBase
		reference string
		spellings []string
	}{
		{name: "source name", base: base, reference: "a.xsd", spellings: []string{name, "a.xsd", name, "a.xsd"}},
		{name: "reference XLink escaping lengthens", base: base, reference: "é^.xsd", spellings: []string{name, "é^.xsd", name, "%C3%A9%5E.xsd"}},
		{
			name: "source name XLink escaping lengthens", base: Bytes("http://h/é/root.xsd", nil).ReferenceBase(), reference: "a.xsd",
			spellings: []string{"http://h/é/root.xsd", "a.xsd", "http://h/%C3%A9/root.xsd", "a.xsd"},
		},
		{name: "source name that is no URI reference", base: Bytes("x:%zz", nil).ReferenceBase(), reference: "a.xsd", spellings: []string{"x:%zz", "a.xsd", "x:%zz", "a.xsd"}},
		{name: "base only a resolver can use", base: composed, reference: "", spellings: []string{"//cdn.example/schemas/"}},
		{name: "uncomposable base", base: uncomposable, reference: "a.xsd", spellings: []string{"a.xsd", "a.xsd"}},
		{name: "source name under a reference with a scheme", base: base, reference: "urn:a", spellings: []string{name, "urn:a", "urn:a"}},
		{name: "local base with a query", base: queried, reference: "a.xsd", spellings: []string{name + "?q", "a.xsd", name + "?", "a.xsd"}},
		{name: "local base with a query under a reference without a path", base: queried, reference: "?r", spellings: []string{name + "?q", "?r", name + "?", "?r"}},
		{name: "local base with a query itself", base: queried, reference: "", spellings: []string{name + "?q", name + "?"}},
	} {
		var want uint64
		for _, spelling := range tt.spellings {
			want += uint64(len(spelling))
		}
		if got := tt.base.CompositionBytes(mustURIReference(t, tt.reference)); got != want {
			t.Errorf("CompositionBytes(%q) of a %s = %d, want %d, the bytes of %q", tt.reference, tt.name, got, want, tt.spellings)
		}
	}
}
