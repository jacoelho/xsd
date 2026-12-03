package xsdregex

import (
	"fmt"
	"slices"
	"testing"
)

var generalCategoryClasses = map[string][]string{
	"L": {"Lu", "Ll", "Lt", "Lm", "Lo"},
	"M": {"Mn", "Mc", "Me"},
	"N": {"Nd", "Nl", "No"},
	"P": {"Pc", "Pd", "Ps", "Pe", "Pi", "Pf", "Po"},
	"Z": {"Zs", "Zl", "Zp"},
	"S": {"Sm", "Sc", "Sk", "So"},
	"C": {"Cc", "Cf", "Co", "Cn"},
}

func TestGeneralCategoriesPartitionTheXMLCharacters(t *testing.T) {
	t.Parallel()
	var all []rangeSet
	budget := unboundedSets()
	for class, members := range generalCategoryClasses {
		sets := make([]rangeSet, len(members))
		for i, member := range members {
			sets[i] = mustSet(intersectSets(mustCategory(member), xmlCharacters, budget))
			for j := range i {
				if shared := mustSet(intersectSets(sets[i], sets[j], budget)); len(shared.ranges) != 0 {
					t.Errorf("\\p{%s} and \\p{%s} share %d ranges, the first at U+%04X", members[j], member, len(shared.ranges), shared.ranges[0].lo)
				}
			}
		}
		all = append(all, sets...)
		union := mustSet(unionMany(sets, budget))
		if got := mustSet(intersectSets(mustCategory(class), xmlCharacters, budget)); !slices.Equal(got.ranges, union.ranges) {
			outside := mustSet(subtractSets(got, union, budget))
			missing := mustSet(subtractSets(union, got, budget))
			t.Errorf("\\p{%s} is not the union of its categories: %d ranges only in the class (first %s), %d only in the categories (first %s)",
				class, len(outside.ranges), first(outside), len(missing.ranges), first(missing))
		}
	}
	if got := mustSet(unionMany(all, budget)); !slices.Equal(got.ranges, xmlCharacters.ranges) {
		t.Errorf("the categories cover %d ranges, want every XML character", len(got.ranges))
	}
}

func mustCategory(name string) rangeSet {
	set, ok := generalCategories[name]
	if !ok {
		panic("missing XSD category " + name)
	}
	return set
}

func first(set rangeSet) string {
	if len(set.ranges) == 0 {
		return "none"
	}
	return fmt.Sprintf("U+%04X-U+%04X", set.ranges[0].lo, set.ranges[0].hi)
}

func TestDigitAndWordEscapesKeepTheCharactersTheW3CCorpusPins(t *testing.T) {
	t.Parallel()
	const ethiopicOne, tamilZero, nkoZero, smallSWithSwashTail = 0x1369, 0x0BE6, 0x07C0, 0x023F
	tests := []struct {
		pattern string
		char    rune
		want    bool
	}{
		{`\d`, ethiopicOne, true}, {`\p{Nd}`, ethiopicOne, false}, {`\p{No}`, ethiopicOne, true}, {`\w`, ethiopicOne, true},
		{`\d`, tamilZero, false}, {`\p{Nd}`, tamilZero, true}, {`\p{No}`, tamilZero, false}, {`\w`, tamilZero, true},
		{`\d`, nkoZero, false}, {`\p{Nd}`, nkoZero, true}, {`\w`, nkoZero, true},
		{`\w`, smallSWithSwashTail, false}, {`\W`, smallSWithSwashTail, true}, {`\p{Ll}`, smallSWithSwashTail, true}, {`\p{C}`, smallSWithSwashTail, false},
	}
	for _, test := range tests {
		pattern, err := Compile(test.pattern)
		if err != nil {
			t.Fatalf("Compile(%s): %v", test.pattern, err)
		}
		got, _, err := pattern.MatchStringWithScratch(string(test.char), unlimitedWork, new(Scratch))
		if err != nil || got != test.want {
			t.Errorf("%s matches U+%04X = %v, %v; want %v", test.pattern, test.char, got, err, test.want)
		}
	}
}
