package xsdregex

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func mustCompile(tb testing.TB, source string) *Pattern {
	tb.Helper()
	pattern, err := Compile(source)
	if err != nil {
		tb.Fatalf("Compile(%q) error = %v", source, err)
	}
	return pattern
}

func withoutDFA() compileLimits {
	limits := fixedCompileLimits
	limits.dfaStates = 0
	return limits
}

// mustCompileWithoutDFA compiles source without the DFA attempt, so a test
// reaches the matcher a DFA would stand in for.
func mustCompileWithoutDFA(tb testing.TB, source string) *Pattern {
	tb.Helper()
	pattern, err := compileWithLimits(source, withoutDFA())
	if err != nil {
		tb.Fatalf("compileWithLimits(%q) without DFA error = %v", source, err)
	}
	if pattern.mode == modeDFA {
		tb.Fatalf("%q compiled to a DFA with the attempt disabled", source)
	}
	return pattern
}

// compilations returns source compiled as Compile does and, when that is a
// DFA, also compiled without one.
func compilations(tb testing.TB, source string) map[string]*Pattern {
	tb.Helper()
	patterns := map[string]*Pattern{"default": mustCompile(tb, source)}
	if patterns["default"].mode == modeDFA {
		patterns["without DFA"] = mustCompileWithoutDFA(tb, source)
	}
	return patterns
}

// matchAgreed matches input against each of patterns, which are compilations
// of source, through both entry points, with a fresh scratch and with one it
// reuses. It fails the test unless all agree, and returns their answer.
func matchAgreed(tb testing.TB, source, input string, patterns map[string]*Pattern) bool {
	tb.Helper()
	answers := map[bool][]string{}
	reused := new(Scratch)
	scratches := map[string]func() *Scratch{
		"fresh scratch":  func() *Scratch { return new(Scratch) },
		"reused scratch": func() *Scratch { return reused },
	}
	for label, pattern := range patterns {
		for name, match := range matchers() {
			for scratchName, scratch := range scratches {
				matched, _, err := match(pattern, input, unlimitedWork, scratch())
				if err != nil {
					tb.Fatalf("%q on %+q (%s, %s, %s, runner %s): %v", source, input, label, name, scratchName, modeName(pattern), err)
				}
				answers[matched] = append(answers[matched], label+" "+name+" "+scratchName)
			}
		}
	}
	if len(answers) != 1 {
		tb.Fatalf("%q on %+q: matched by %v, not matched by %v", source, input, answers[true], answers[false])
	}
	return len(answers[true]) != 0
}

// matchEvery matches input through every compilation of source, fails the
// test unless all agree, and returns their answer.
func matchEvery(tb testing.TB, source, input string) bool {
	tb.Helper()
	return matchAgreed(tb, source, input, compilations(tb, source))
}

func TestWholeStringAndLiteralAnchors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pattern string
		input   string
		want    bool
	}{
		{"abc", "abc", true},
		{"abc", "xabc", false},
		{"abc", "abcx", false},
		{"^abc$", "^abc$", true},
		{"^abc$", "abc", false},
		{`a.b`, "a\nb", false},
		{`a.b`, "a\rb", false},
		{`a.b`, "axb", true},
		{`a\.b`, "a.b", true},
		{`a\.b`, "axb", false},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.input, func(t *testing.T) {
			t.Parallel()
			got := matchEvery(t, test.pattern, test.input)
			if got != test.want {
				t.Fatalf("MatchString(%q) = %v, want %v", test.input, got, test.want)
			}
		})
	}
}

func TestEscapesAndShorthands(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pattern string
		input   string
		want    bool
	}{
		{`\d+`, "१२३", true},
		{`\d+`, "12a", false},
		{`\s+`, " \t\n\r", true},
		{`\s+`, "\u00a0", false},
		{`\i\c*`, "Name_2", true},
		{`\i\c*`, "2Name", false},
		{`\i\c*`, "éclair", true},
		{`\i\c*`, "", false},
		{`\c+`, "a-b.c", true},
		{`\c+`, "a b", false},
		{`\w+`, "abc123", true},
		{`\w+`, "a-b", false},
		{`\W+`, "!", true},
		{`\p{Lu}+`, "ABC", true},
		{`\p{Lu}+`, "Abc", false},
		{`\P{Lu}+`, "abc!", true},
		{`\P{Lu}+`, "ABC", false},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.input, func(t *testing.T) {
			t.Parallel()
			got := matchEvery(t, test.pattern, test.input)
			if got != test.want {
				t.Fatalf("MatchString(%q) = %v, want %v", test.input, got, test.want)
			}
		})
	}
}

func TestUnicodeVersionForDecimalDigitEscapes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pattern string
		input   string
		want    bool
	}{
		{`\d`, "፱", true},     // U+1371 was Nd in the XSD Unicode data.
		{`\d`, "௦", false},    // U+0BE6 was not assigned in that data.
		{`\p{Nd}`, "𝟿", true}, // U+1D7FF is part of the same Nd table.
		{`\D`, "௦", true},
		{`\D`, "፱", false},
	}
	for _, test := range tests {
		got := matchEvery(t, test.pattern, test.input)
		if got != test.want {
			t.Errorf("%s.MatchString(%q) = %v, want %v", test.pattern, test.input, got, test.want)
		}
	}
}

func TestXMLCharactersExtendThroughUnicodeMaxRune(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{`[\I]+`, `[\C]+`} {
		if !matchEvery(t, pattern, "\U000F0000\U0010FFFE") {
			t.Errorf("%s does not match high XML characters", pattern)
		}
	}
}

func TestBlocksAndSubtraction(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pattern string
		input   string
		want    bool
	}{
		{`\p{IsGreek}+`, "Ωλ", true},
		{`[\d-[357]]+`, "124689", true},
		{`[\d-[357]]+`, "123", false},
		{`[^a-z-[aeiou]]+`, "123!", true},
		{`[^a-z-[aeiou]]+`, "rhythm", false},
		{`[a-z-[a-z-[aeiou]]]+`, "aeiou", true},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.input, func(t *testing.T) {
			t.Parallel()
			got := matchEvery(t, test.pattern, test.input)
			if got != test.want {
				t.Fatalf("MatchString(%q) = %v, want %v", test.input, got, test.want)
			}
		})
	}
}

func TestUnicodeBlocksAndXMLNameBoundaries(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pattern string
		input   string
		want    bool
	}{
		{`\p{IsDeseret}+`, "𐐀𐐁", true},
		{`\p{IsDeseret}+`, "abc", false},
		{`\p{IsCJKUnifiedIdeographsExtensionB}`, "𠀀", true},
		{`\p{IsCJKUnifiedIdeographsExtensionB}`, "一", false},
		{`\i\c*`, ":prefix-·name", true},
		{`\i\c*`, "prefix͆", true},
		{`\i\c*`, "prefix‿", true},
		{`\i\c*`, ".prefix", false},
		{`\i\c*`, "prefix space", false},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.input, func(t *testing.T) {
			t.Parallel()
			got := matchEvery(t, test.pattern, test.input)
			if got != test.want {
				t.Fatalf("MatchString(%q) = %v, want %v", test.input, got, test.want)
			}
		})
	}
}

// The selector and field XPath patterns are those of the schema for schemas
// (XSD 1.0 Part 1, section 3.11.6).
func TestIdentityConstraintXPathPatternsCompileWithinFixedLimits(t *testing.T) {
	t.Parallel()
	const (
		step         = `(((child::)?((\i\c*:)?(\i\c*|\*)))|\.)`
		attribute    = `((attribute::|@)((\i\c*:)?(\i\c*|\*)))`
		selectorPath = `(\.//)?` + step + `(/` + step + `)*`
		fieldPath    = `(\.//)?(` + step + `/)*(` + step + `|` + attribute + `)`
		selector     = selectorPath + `(\|` + selectorPath + `)*`
		field        = fieldPath + `(\|` + fieldPath + `)*`
	)
	tests := []struct {
		name    string
		pattern string
		input   string
		want    bool
	}{
		{"selector", selector, ".//child::a:b/*|c", true},
		{"selector", selector, ".", true},
		{"selector", selector, "a//b", false},
		{"selector", selector, "a/@b", false},
		{"selector", selector, "", false},
		{"field", field, ".//a/@b:c|attribute::d", true},
		{"field", field, "@a/b", false},
		{"field", field, "a/", false},
	}
	for _, test := range tests {
		t.Run(test.name+"/"+test.input, func(t *testing.T) {
			t.Parallel()
			if got := matchEvery(t, test.pattern, test.input); got != test.want {
				t.Fatalf("%s matches %q = %v, want %v", test.name, test.input, got, test.want)
			}
		})
	}
}

func TestCountedRepeatsBeyondGoLimit(t *testing.T) {
	t.Parallel()
	if !matchEvery(t, `0{1001}`, strings.Repeat("0", 1001)) {
		t.Fatal("exact repeat did not match its count")
	}
	if matchEvery(t, `0{1001}`, strings.Repeat("0", 1000)) {
		t.Fatal("exact repeat matched one fewer")
	}
	if !matchEvery(t, `a{1001,}`, strings.Repeat("a", 2_000)) {
		t.Fatal("open repeat did not match above its minimum")
	}
}

func TestCharacterSetRepeatAboveTheStateBoundCompiles(t *testing.T) {
	t.Parallel()
	for _, source := range []string{`[a-z]{100001}`, `[a-z]{50001}[a-z]{50000}`} {
		for length, want := range map[int]bool{100_000: false, 100_001: true, 100_002: false} {
			if got := matchEvery(t, source, strings.Repeat("q", length)); got != want {
				t.Errorf("%s matched %d letters = %t, want %t", source, length, got, want)
			}
		}
	}
	if !matchEvery(t, `.{0,100001}`, "abc") {
		t.Error("bounded wildcard repeat above the state bound did not match")
	}
}

func TestCountedRepeatIsNotExpanded(t *testing.T) {
	t.Parallel()
	pattern, err := Compile(`a{18446744073709551615}`)
	if err != nil {
		t.Fatalf("huge exact repeat error = %v, want a compiled pattern", err)
	}
	if got := pattern.RetainedBytes(); got > 1024 {
		t.Fatalf("huge exact repeat retains %d bytes, want at most 1024", got)
	}
	if matched, _, err := pattern.MatchStringWithScratch("aaa", MatchOptions{MaxWork: 1 << 20}, new(Scratch)); err != nil || matched {
		t.Fatalf("huge exact repeat matched three characters = %t, %v", matched, err)
	}
	if _, err := Compile(`a{18446744073709551616}`); !IsLimit(err) {
		t.Fatalf("overflowing repeat error = %v, want limit", err)
	}
}

func TestParsedConcatenationsAndAlternationsHoldTwoOrMoreNodes(t *testing.T) {
	t.Parallel()
	for _, source := range []string{
		"", "()", "(())", "(|)", "a|", "|a", "a()b", "(a)", "((a)b)c", "a(b(c|d))", "(a|(b|c))|d",
		"a{0}b", "a{0}|b", "(a{0})*", "(()|())+", "(a|)?", "((ab))*", "((a|b)c){2,3}",
	} {
		p := newParser([]rune(source), fixedCompileLimits)
		root, err := p.parse()
		if err != nil {
			t.Fatalf("%q: %v", source, err)
		}
		pending := []*node{root}
		for len(pending) != 0 {
			current := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			switch current.kind {
			case nodeConcat, nodeAlt:
				if len(current.children) < 2 || current.body != nil {
					t.Fatalf("%q: kind %d node holds %d children and body %v, want two or more children and no body", source, current.kind, len(current.children), current.body)
				}
				pending = append(pending, current.children...)
			case nodeRepeat:
				if current.body == nil || current.children != nil {
					t.Fatalf("%q: repeat holds body %v and %d children, want a body and no children", source, current.body, len(current.children))
				}
				pending = append(pending, current.body)
			case nodeEmpty, nodeSet:
				if current.body != nil || current.children != nil {
					t.Fatalf("%q: leaf of kind %d holds descendants", source, current.kind)
				}
			}
		}
	}
}

func TestExactMaxUint64RepeatIsNotTheUnboundedForm(t *testing.T) {
	t.Parallel()
	parseRepeat := func(t *testing.T, source string) *node {
		t.Helper()
		p := newParser([]rune(source), fixedCompileLimits)
		root, err := p.parse()
		if err != nil {
			t.Fatal(err)
		}
		if root.kind != nodeRepeat {
			t.Fatalf("%q root kind = %d, want repeat", source, root.kind)
		}
		return root
	}
	exact := parseRepeat(t, `a{18446744073709551615}`)
	open := parseRepeat(t, `a{18446744073709551615,}`)
	if exact.max != maxRepeat || exact.unbounded {
		t.Fatalf("exact max repeat = (%d, unbounded=%v), want max uint64 and bounded", exact.max, exact.unbounded)
	}
	if open.max != maxRepeat || !open.unbounded {
		t.Fatalf("open max repeat = (%d, unbounded=%v), want max uint64 and unbounded", open.max, open.unbounded)
	}
	child := &node{kind: nodeSet, set: singletonSet('a')}
	exactNode := &node{kind: nodeRepeat, body: child, min: 1, max: maxRepeat}
	if _, err := compileNFA(exactNode, newRepeatPlan(exactNode, 0), compileLimits{states: 3}); !IsLimit(err) {
		t.Fatalf("exact max repeat compilation error = %v, want limit", err)
	}
	openNode := &node{kind: nodeRepeat, body: child, min: 1, max: maxRepeat, unbounded: true}
	if _, err := compileNFA(openNode, newRepeatPlan(openNode, 0), compileLimits{states: 4}); err != nil {
		t.Fatalf("unbounded repeat compilation error = %v", err)
	}
}

func TestSyntaxErrors(t *testing.T) {
	t.Parallel()
	for _, source := range []string{
		`a{,2}`, `a{2,1}`, `a{2`, `a{2,x}`, `a\`, `(`, `a)`, `a]`, `[`, `[]`, `[^]`, `[a-z`, `[a-z-[ae]`, `[a-\d]`, `[\d-z]`, `\p{Nope}`, `\p{IsNope}`, `*a`, `a**`,
		// I-011: an unescaped dash is a literal only first, last, or last before `-[`.
		`[--a]`, `[^--a]`, `[--a-[b]]`, `[--\-]`, `[--\]]`, `[--a-]`, `[a--]`, `[a-\-]`, `[a-b-c]`, `[---]`,
		`[a--b]`, `[!--]`, `[\d-a]`, `[-[a]]`, `[^-[a]]`,
	} {
		_, err := Compile(source)
		diagnostic, ok := errors.AsType[*patternError](err)
		if !ok || diagnostic.kind != errorSyntax {
			t.Errorf("Compile(%q) error = %v, want syntax", source, err)
		}
	}
}

func TestCharacterClassLiteralCaretAndDashSubtraction(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pattern string
		input   string
		want    bool
	}{
		{`[a^]`, "a", true},
		{`[a^]`, "^", true},
		{`[a^]`, "b", false},
		{`[^a-z^]`, "^", false},
		{`[^a-z^]`, "!", true},
		{`[a-z--[b-z]]`, "a", true},
		{`[a-z--[b-z]]`, "b", false},
		{`[a-z--[b-z]]`, "-", true},
		{`[a--[b]]`, "a", true},
		{`[a--[b]]`, "-", true},
		{`[a--[b]]`, "b", false},
		{`[a--[b]]`, "c", false},
		{`[^a--[b]]`, "z", true},
		{`[^a--[b]]`, "a", false},
		{`[^a--[b]]`, "-", false},
		{`[^a--[b]]`, "b", false},
		{`[\n--[b]]`, "\n", true},
		{`[\n--[b]]`, "-", true},
		{`[\n--[b]]`, "b", false},
		{`[\---[b]]`, "-", true},
		{`[\---[b]]`, "b", false},
		{`[a-z-[b]]`, "a", true},
		{`[a-z-[b]]`, "b", false},
		{`[a-z-[b]]`, "-", false},
		{`[a-z-]`, "-", true},
		{`[a-z-]`, "m", true},
		{`[a\--[b]]`, "a", true},
		{`[a\--[b]]`, "-", true},
		{`[a\--[b]]`, "b", false},
		{`[ab-[b]]`, "a", true},
		{`[ab-[b]]`, "b", false},
		{`[--]`, "-", true},
		{`[--]`, "a", false},
		{`[-]`, "-", true},
		{`[-a]`, "a", true},
		{`[a-]`, "-", true},
		{`[-a-]`, "-", true},
		{`[-a-]`, "b", false},
		{`[-a-z]`, "-", true},
		{`[-a-z]`, "m", true},
		{`[-a-z]`, "0", false},
		{`[^-a]`, "b", true},
		{`[^-a]`, "-", false},
		{`[--[a]]`, "-", true},
		{`[--[a]]`, "a", false},
		{`[\--\-]`, "-", true},
		{`[\--\-]`, ".", false},
		{`[a-d\--[bc]]`, "a", true},
		{`[a-d\--[bc]]`, "-", true},
		{`[a-d\--[bc]]`, "b", false},
		// An escaped dash still starts a range: `-` (U+002D) to `a`.
		{`[\--a]`, "0", true},
		{`[\--a]`, "b", false},
	}
	for _, test := range tests {
		got := matchEvery(t, test.pattern, test.input)
		if got != test.want {
			t.Errorf("%s.MatchString(%q) = %v, want %v", test.pattern, test.input, got, test.want)
		}
	}
}

func TestCharacterClassCaretRangeEndpoints(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pattern string
		input   string
		want    bool
	}{
		{`[A-^]`, "A", true},
		{`[A-^]`, "^", true},
		{`[A-^]`, "@", false},
		{`[A-^]`, "_", false},
		{`[A-\^]`, "A", true},
		{`[A-\^]`, "^", true},
		{`[A-\^]`, "@", false},
		{`[A-\^]`, "_", false},
		{`[^A-^]`, "@", true},
		{`[^A-^]`, "A", false},
		{`[^A-^]`, "^", false},
		{`[A-^-[M]]`, "A", true},
		{`[A-^-[M]]`, "M", false},
		{`[A-^-[M]]`, "^", true},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.input, func(t *testing.T) {
			t.Parallel()
			got := matchEvery(t, test.pattern, test.input)
			if got != test.want {
				t.Fatalf("MatchString(%q) = %v, want %v", test.input, got, test.want)
			}
		})
	}
}

func TestSurrogateBlockEscapesAreExcluded(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"HighSurrogates", "LowSurrogates", "HighPrivateUseSurrogates"} {
		for _, polarity := range []string{"p", "P"} {
			for _, pattern := range []string{
				"\\" + polarity + "{Is" + name + "}",
				"[\\" + polarity + "{Is" + name + "}]",
			} {
				t.Run(pattern, func(t *testing.T) {
					t.Parallel()
					_, err := Compile(pattern)
					diagnostic, ok := errors.AsType[*patternError](err)
					if !ok || diagnostic.kind != errorSyntax {
						t.Fatalf("Compile(%q) error = %v, want syntax error", pattern, err)
					}
				})
			}
		}
	}
}

func TestMatchLimits(t *testing.T) {
	t.Parallel()
	if _, _, err := mustCompile(t, `abc`).MatchStringWithScratch("abc", MatchOptions{MaxWork: 2}, new(Scratch)); !IsLimit(err) {
		t.Fatalf("literal work limit error = %v, want limit", err)
	}
	for label, p := range compilations(t, `(a|aa)*b`) {
		if _, _, err := p.MatchStringWithScratch(strings.Repeat("a", 2_000)+"b", MatchOptions{MaxWork: 10}, new(Scratch)); !IsLimit(err) {
			t.Fatalf("%s: bounded match error = %v, want limit", label, err)
		}
	}
}

func TestCompileRetainedRangeLimit(t *testing.T) {
	t.Parallel()
	limits := fixedCompileLimits
	limits.retainedRanges = 1
	for _, source := range []string{"a", "[a-z]"} {
		if _, err := compileWithLimits(source, limits); err != nil {
			t.Fatalf("compileWithLimits(%q) rejected at limit: %v", source, err)
		}
	}
	for _, source := range []string{"\\d", `\p{L}`, ".", "[a-zA-Z]"} {
		_, err := compileWithLimits(source, limits)
		var regexErr *patternError
		if !IsLimit(err) || !errors.As(err, &regexErr) || regexErr.what != "pattern retained character-range count exceeds limit" {
			t.Fatalf("compileWithLimits(%q) error = %v, want retained range limit", source, err)
		}
	}
}

func TestParserCachesRepeatedSetEscapes(t *testing.T) {
	t.Parallel()
	p := newParser([]rune(`\p{L}\p{L}\w\w`), fixedCompileLimits)
	root, err := p.parse()
	if err != nil {
		t.Fatal(err)
	}
	if root.kind != nodeConcat || len(root.children) != 4 {
		t.Fatalf("parsed root = kind %d with %d children, want four concatenated sets", root.kind, len(root.children))
	}
	if !sharesRangeStorage(root.children[0].set, root.children[1].set) {
		t.Fatal("repeated category escapes did not share immutable ranges")
	}
	if !sharesRangeStorage(root.children[2].set, root.children[3].set) {
		t.Fatal("repeated shorthand escapes did not share immutable ranges")
	}
	if len(p.categorySets.values) != 1 || len(p.simpleSets) != 1 {
		t.Fatalf("cache entries = categories %d, shorthands %d; want one each", len(p.categorySets.values), len(p.simpleSets))
	}
}

func TestParserCategoryCacheCoversClosedVocabulary(t *testing.T) {
	t.Parallel()
	names := make([]string, 0, len(generalCategories)+len(xsdBlocks))
	for name := range generalCategories {
		names = append(names, name)
	}
	for name := range xsdBlocks {
		names = append(names, "Is"+name)
	}
	slices.Sort(names)
	var source strings.Builder
	source.WriteString(`\P{L}`)
	firstPositiveL := -1
	for i, name := range names {
		if name == "L" {
			firstPositiveL = i + 1
		}
		source.WriteString(`\p{`)
		source.WriteString(name)
		source.WriteByte('}')
	}
	source.WriteString(`\P{L}\p{L}`)
	p := newParser([]rune(source.String()), fixedCompileLimits)
	root, err := p.parse()
	if err != nil {
		t.Fatal(err)
	}
	if root.kind != nodeConcat || len(root.children) != len(names)+3 {
		t.Fatalf("parsed root = kind %d with %d children, want %d concatenated sets", root.kind, len(root.children), len(names)+3)
	}
	if firstPositiveL < 0 {
		t.Fatal("category catalog does not contain L")
	}
	if !sharesRangeStorage(root.children[0].set, root.children[len(names)+1].set) {
		t.Fatal("negative category cache evicted a valid key")
	}
	if !sharesRangeStorage(root.children[firstPositiveL].set, root.children[len(names)+2].set) {
		t.Fatal("positive category cache evicted a valid key")
	}
	if len(p.categorySets.values) != len(names)+1 {
		t.Fatalf("category cache entries = %d, want %d", len(p.categorySets.values), len(names)+1)
	}
}

func sharesRangeStorage(a, b rangeSet) bool {
	return len(a.ranges) != 0 && len(a.ranges) == len(b.ranges) && &a.ranges[0] == &b.ranges[0]
}

func TestMatchLimitsBoundScratchAndAdversarialClosure(t *testing.T) {
	t.Parallel()
	p := mustCompileWithoutDFA(t, `(a|aa)*b`)
	var scratch Scratch
	if _, _, err := p.MatchStringWithScratch("", MatchOptions{MaxWork: 1}, &scratch); !IsLimit(err) {
		t.Fatalf("initial closure with tiny work budget = %v, want limit", err)
	}
}

func TestCountedMatchAfterScratchResetIgnoresEarlierMatches(t *testing.T) {
	p := mustCompileWithoutDFA(t, `\d{1,5}\s([A-Z][a-z]{1,20}\s){4}Street\n([A-Z][a-z]{1,20}\s){2},\s[A-Z]{2}\s12848`)
	if p.counted == nil {
		t.Fatal("precondition: a counted machine")
	}
	inputs := []string{
		"27951 Frameworks Library Them Objects Street\nRegard As , DC 12848",
		"7 Of Typical To Original Street\nIn Prominent , AK 12848",
		"5367 Bandwidth To Oasis Based Street\nCommunication Popular , NM 12848",
		"4 Many Different Means Of Street\nFiles In , OR 12848",
		"64 Those Soc Full Software Street\nChain Is , MT 12848",
	}
	var scratch Scratch
	for i, input := range inputs {
		if i != 0 {
			scratch.Reset(4096)
		}
		matched, _, err := p.MatchStringWithScratch(input, unlimitedWork, &scratch)
		if err != nil || !matched {
			t.Fatalf("input %d match = %t, %v; want true, nil", i+1, matched, err)
		}
	}
}

func TestMatchBytes(t *testing.T) {
	t.Parallel()
	if !matchEvery(t, `\p{L}+`, "héllo") {
		t.Fatal("letters do not match a letter class")
	}
}

func TestShortLinearMatchesDoNotAllocate(t *testing.T) {
	pattern := mustCompileWithoutDFA(t, `[A-Z]{2}\d{4}`)
	if pattern.mode != modeLinear {
		t.Fatalf("precondition: runner %s, want linear", modeName(pattern))
	}
	for _, input := range []string{"AB1234", "AB12345"} {
		t.Run(input, func(t *testing.T) {
			raw := []byte(input)
			want := input == "AB1234"
			var matched bool
			var err error
			allocations := testing.AllocsPerRun(100, func() {
				var scratch Scratch
				matched, _, err = pattern.MatchStringWithScratch(input, unlimitedWork, &scratch)
			})
			if err != nil || matched != want {
				t.Fatalf("string match = %t, %v; want %t, nil", matched, err, want)
			}
			if allocations != 0 {
				t.Fatalf("short string match allocated %v times, want 0", allocations)
			}
			allocations = testing.AllocsPerRun(100, func() {
				var scratch Scratch
				matched, _, err = pattern.MatchBytesWithScratch(raw, unlimitedWork, &scratch)
			})
			if err != nil || matched != want {
				t.Fatalf("byte match = %t, %v; want %t, nil", matched, err, want)
			}
			if allocations != 0 {
				t.Fatalf("short byte match allocated %v times, want 0", allocations)
			}
		})
	}
}
