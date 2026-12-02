// Package xsdregex implements the regular-expression language defined by
// XML Schema 1.0 Part 2, Appendix F.
//
// It deliberately does not translate XSD syntax into a host regexp dialect.
// XSD character sets (including subtraction) are normalized to immutable rune
// ranges. Each pattern compiles to the one matcher its text selects, as the
// Pattern doc describes, and matching evaluates it with caller-owned scratch
// storage and explicit work limits.
package xsdregex

import (
	"errors"
	"fmt"
	"math"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
)

// errorKind identifies a pattern compilation or matching failure.
type errorKind uint8

const (
	// errorSyntax indicates that a pattern is not valid XSD 1.0 syntax.
	errorSyntax errorKind = iota + 1
	// errorLimit indicates that an explicit resource limit was exceeded.
	errorLimit
	// errorInternal indicates a state Compile never builds: a defect of this
	// package, never of the pattern or the input.
	errorInternal
)

// patternError is returned for invalid patterns and bounded resource failures.
type patternError struct {
	What   reason
	Offset int
	Kind   errorKind
}

// reason is the text of a failure. Every reason is a constant, so an error
// never carries text taken from the pattern: Offset locates the failure.
type reason string

const matchWorkLimitError = "match work limit exceeded"

func (e *patternError) Error() string {
	if e.Offset >= 0 {
		return fmt.Sprintf("xsdregex: %s at rune %d", string(e.What), e.Offset)
	}
	return "xsdregex: " + string(e.What)
}

// IsLimit reports whether err is a compile or match resource-limit error.
func IsLimit(err error) bool {
	var e *patternError
	return errors.As(err, &e) && e.Kind == errorLimit
}

// IsInternal reports whether err is a defect of this package and not a
// property of the pattern text or the input. A match fails only with a limit
// or an internal error.
func IsInternal(err error) bool {
	var e *patternError
	return errors.As(err, &e) && e.Kind == errorInternal
}

// compileLimits are the fixed structural bounds of one compiled pattern. They
// are not per-value budgets: the NFA expands or counts repeats and
// precomputes closures, so its size is capped when the schema is compiled.
// states bounds the machine's size with every counted repeat unrolled; that
// bounds len(states), and three times it bounds the tracked states, so it
// bounds every reachable match-time state set; it never limits input length.
// Repetitions are never expanded into one AST node per occurrence. The
// aggregate over patterns is admitted by the caller from
// Pattern.RetainedBytes.
//
// setSteps bounds the set algebra of parsing: the steps the functions of
// ranges.go spend, one per character-class term, and, for each escape among
// the terms, one per escape set the class already holds.
//
// dfaStates, dfaEntries and dfaSteps bound the DFA attempt: the unrolled
// machine it starts from, the table it retains and the construction work it
// spends. A pattern over one of them is not rejected; it compiles to another
// matcher.
type compileLimits struct {
	patternBytes   uint64
	nodes          uint64
	states         uint64
	retainedRanges uint64
	depth          uint64
	setSteps       uint64
	dfaStates      uint64
	dfaEntries     uint64
	dfaSteps       uint64
}

// fixedCompileLimits are the bounds Compile applies; docs/RESOURCE_LIMITS.md
// publishes them.
var fixedCompileLimits = compileLimits{
	patternBytes:   1 << 20,
	nodes:          100_000,
	states:         100_000,
	retainedRanges: 1_000_000,
	depth:          1_024,
	setSteps:       1 << 22,
	dfaStates:      8_192,
	dfaEntries:     8_192,
	dfaSteps:       1 << 17,
}

// MatchOptions bounds one match. MaxWork counts:
//   - one unit per input byte, charged first;
//   - nothing further for literal patterns;
//   - for DFA patterns, one unit per rune stepped over: every rune, or those
//     up to the first after which no continuation matches;
//   - for linear patterns, 4*(runes+1)+1 per atom, every atom including
//     literal atoms of a non-literal pattern and exact-count atoms;
//   - for NFA patterns, one unit per set-state test and per split, jump or
//     counter step followed during epsilon closure, two per closure step in
//     a machine with counters (bitset runner: the popcount of active states
//     per rune), so NFA work is at most
//     72*(runes+1)*tracked states, where a state inside a counted repeat is
//     tracked once per iteration count it can hold.
//
// Zero admits no work: every match fails with a limit error. Work depends
// only on the pattern and the input.
type MatchOptions struct {
	MaxWork uint64
}

// Pattern is an immutable compiled XSD regular expression. A literal matches
// by byte comparison. Any other pattern whose deterministic automaton fits the
// fixed DFA bounds matches by table lookup; other concatenations of character
// sets use the bounded run-length matcher, and the rest use the Thompson
// machine. Pattern is immutable after Compile;
// all match state lives in the caller's Scratch, so one Pattern may be shared.
//
// The fields stay flat. Rejected: embedding compiler return records
// (compiledNFA, bitsetNFA), because the aggregate copies introduce bulk write
// barriers and enlarge frames active during graph and bitset allocations.
//
// Each runnerMode retains only the tables its runner reads: literal keeps only
// literal; DFA keeps only dfa; linear keeps only linear; bitset keeps states, start, closureBits,
// startBits and acceptBits; general keeps states, start and, when some repeat
// compiled to a counter, counted.
type Pattern struct {
	linear      *linearPattern
	dfa         *dfa
	source      string
	literal     string
	states      []instruction
	counted     *countedRepeats
	closureBits []uint64
	start       int
	startBits   uint64
	acceptBits  uint64
	mode        runnerMode

	// retainedRanges counts runeRange elements in distinct backing arrays.
	retainedRanges uint64
	analysisSteps  uint64
}

// runnerMode selects the matcher a Pattern runs: literal for a pattern that
// names one text, which a comparison matches; DFA for
// any other pattern whose deterministic automaton fits the DFA bounds of
// compileLimits; linear for a remaining pattern linearAtoms accepts; bitset
// for a remaining NFA of at most 64 states whose closures precompute; general
// for the rest. A machine with a counter is always general, because the bitset
// runner holds no counts. General is also the mode of an NFA of at most 64
// states whose closure precomputation fails; it computes closures on demand.
// The zero value is general, which rejects a Pattern with no states.
type runnerMode uint8

const (
	modeGeneral runnerMode = iota
	modeLinear
	modeBitset
	modeDFA
	modeLiteral
)

// Compile parses and compiles one XSD 1.0 regular expression under the fixed
// per-pattern bounds. XSD patterns match the complete input; callers do not
// add host-language anchors.
func Compile(source string) (*Pattern, error) {
	return compileWithLimits(source, fixedCompileLimits)
}

func compileWithLimits(source string, options compileLimits) (*Pattern, error) {
	if uint64(len(source)) > options.patternBytes {
		return nil, &patternError{Kind: errorLimit, Offset: -1, What: "pattern exceeds byte limit"}
	}
	if !utf8.ValidString(source) {
		return nil, &patternError{Kind: errorSyntax, Offset: -1, What: "pattern is not valid UTF-8"}
	}
	p := newParser([]rune(source), options)
	root, err := p.parse()
	if err != nil {
		return nil, err
	}
	setSteps := options.setSteps - p.sets.remaining
	atoms, isLinear := linearAtoms(root)
	if literal, ok := linearLiteral(atoms); isLinear && ok {
		return &Pattern{source: source, literal: literal, mode: modeLiteral, analysisSteps: setSteps}, nil
	}
	plan := newRepeatPlan(root, p.nodes)
	table, steps, err := compileDFA(root, plan.unrolled, options)
	if err != nil {
		return nil, err
	}
	steps += setSteps
	if table != nil {
		return &Pattern{source: source, dfa: table, mode: modeDFA, analysisSteps: steps}, nil
	}
	if isLinear {
		return &Pattern{source: source, linear: newRunLengthPattern(atoms), mode: modeLinear, retainedRanges: p.retainedRanges, analysisSteps: steps}, nil
	}
	nfa, err := compileNFA(root, plan, options)
	if err != nil {
		return nil, err
	}
	pattern := &Pattern{
		source:         source,
		start:          nfa.start,
		states:         nfa.states,
		counted:        nfa.counted,
		retainedRanges: p.retainedRanges,
		analysisSteps:  steps,
	}
	if bitset := buildBitsetNFA(nfa.states, nfa.closures, nfa.startTargets); bitset.enabled {
		pattern.mode = modeBitset
		pattern.closureBits = bitset.closureBits
		pattern.startBits = bitset.startBits
		pattern.acceptBits = bitset.acceptBits
	}
	return pattern, nil
}

// AnalysisSteps returns the steps Compile spent building the pattern's
// character sets and determinising it, whether or not the pattern kept the
// table. A pattern with no multi-character escape and no character class
// builds no set, and a literal or a pattern over the DFA state bound attempts
// no table. No pattern spends more than the two fixed step bounds together.
// The count depends only on the pattern text.
func (p *Pattern) AnalysisSteps() uint64 {
	return p.analysisSteps
}

// Source returns the original pattern text.
func (p *Pattern) Source() string {
	return p.source
}

// MatchStringWithScratch matches complete valid UTF-8 XML text using
// caller-owned bounded scratch, which must not be nil. Scratch is not safe for
// concurrent use by multiple goroutines.
//
// work is the number of units consumed, at most options.MaxWork, and is
// meaningful only when err is nil. Equal inputs report equal work. Every
// matcher pays one unit per input byte before it decodes or grows scratch.
func (p *Pattern) MatchStringWithScratch(input string, options MatchOptions, scratch *Scratch) (matched bool, work uint64, err error) {
	if options.MaxWork == 0 {
		return false, 0, &patternError{Kind: errorLimit, Offset: -1, What: matchWorkLimitError}
	}
	budget := matchBudget{limit: options.MaxWork}
	if chargeErr := budget.step(uint64(len(input))); chargeErr != nil {
		return false, 0, chargeErr
	}
	switch p.mode {
	case modeLiteral:
		matched = input == p.literal
	case modeDFA:
		matched, err = p.dfa.matchString(input, &budget)
	case modeLinear:
		matched, err = p.linear.matchString(input, &budget, scratch)
	case modeBitset, modeGeneral:
		matched, err = matchNFAString(p, input, &budget, scratch)
	}
	return matched, budget.work, err
}

// MatchBytesWithScratch matches validated XML bytes using caller-owned bounded
// scratch, which must not be nil. Callers must validate the byte stream before
// matching. work has the meaning documented on MatchStringWithScratch.
func (p *Pattern) MatchBytesWithScratch(input []byte, options MatchOptions, scratch *Scratch) (matched bool, work uint64, err error) {
	if options.MaxWork == 0 {
		return false, 0, &patternError{Kind: errorLimit, Offset: -1, What: matchWorkLimitError}
	}
	budget := matchBudget{limit: options.MaxWork}
	if chargeErr := budget.step(uint64(len(input))); chargeErr != nil {
		return false, 0, chargeErr
	}
	switch p.mode {
	case modeLiteral:
		matched = string(input) == p.literal
	case modeDFA:
		matched, err = p.dfa.matchBytes(input, &budget)
	case modeLinear:
		matched, err = p.linear.matchBytes(input, &budget, scratch)
	case modeBitset, modeGeneral:
		matched, err = matchNFABytes(p, input, &budget, scratch)
	}
	return matched, budget.work, err
}

type nodeKind uint8

const (
	nodeEmpty nodeKind = iota
	nodeSet
	nodeConcat
	nodeAlt
	nodeRepeat
)

type node struct {
	set       rangeSet
	children  []*node
	min       uint64
	max       uint64
	kind      nodeKind
	unbounded bool
}

const maxRepeat = math.MaxUint64

// parser is local to one Compile call, and its set caches die with it. Only
// the fixed category, block and name catalogs are package-level; no
// process-wide cache retains compiled patterns or per-compile sets.
type parser struct {
	simpleSets   map[rune]rangeSet
	seenRanges   map[*runeRange]struct{}
	categorySets categorySetCache
	source       []rune
	limits       compileLimits
	// sets holds what is left of limits.setSteps.
	sets  buildBudget
	pos   int
	depth uint64
	nodes uint64
	// retainedRanges counts runeRange elements (by cap) of distinct backing arrays.
	retainedRanges uint64
	// nested reports that some concatenation or alternation holds one of its
	// own kind, which splice has yet to dissolve.
	nested bool
}

func newParser(source []rune, limits compileLimits) parser {
	return parser{source: source, limits: limits, sets: buildBudget{remaining: limits.setSteps}}
}

const simpleSetCacheCapacity = 10 // d, D, s, S, w, W, i, I, c, and C.

// escapeSetCapacity is the most distinct sets the multi-character escapes of
// one parse name: every key of its two caches.
func escapeSetCapacity() int {
	return simpleSetCacheCapacity + categorySetCacheCapacity()
}

// namedCategorySet accepts the closed category and block catalogs. Both p/P
// polarities are cached, so this is the exact maximum number of valid keys.
func categorySetCacheCapacity() int {
	return 2 * (len(generalCategories) + len(xsdBlocks))
}

type categoryCacheKey struct {
	name string
	kind rune
}

type categorySetCache struct {
	values map[categoryCacheKey]rangeSet
}

func (c *categorySetCache) lookup(kind rune, name string) (rangeSet, bool) {
	if c.values == nil {
		return rangeSet{}, false
	}
	set, ok := c.values[categoryCacheKey{kind: kind, name: name}]
	return set, ok
}

func (c *categorySetCache) store(kind rune, name string, set rangeSet) {
	if c.values == nil {
		c.values = make(map[categoryCacheKey]rangeSet, categorySetCacheCapacity())
	}
	c.values[categoryCacheKey{kind: kind, name: name}] = set
}

func (p *parser) parse() (*node, error) {
	root, err := p.parseRegexp(0)
	if err != nil {
		return nil, err
	}
	if p.pos != len(p.source) {
		return nil, p.syntax("unexpected character")
	}
	if p.nested {
		splice(root)
	}
	return root, nil
}

// splice replaces, throughout the tree under current, each concatenation held
// by a concatenation and each alternation held by an alternation with its
// children. The parser leaves a group nested in its parent, so each child
// list is built here once, whatever the depth of the groups around it.
//
// Rejected: splicing as each group closes, which copies a list once per
// enclosing group. Rejected: compiling the tree as nested, because the NFA
// compiler emits the splits of an alternation in child order, so the states
// and the match work of a pattern would depend on its redundant groups.
func splice(current *node) {
	if current.kind == nodeConcat || current.kind == nodeAlt {
		if width := splicedWidth(current); width != len(current.children) {
			current.children = appendSpliced(make([]*node, 0, width), current)
		}
	}
	for _, child := range current.children {
		splice(child)
	}
}

func splicedWidth(current *node) int {
	width := 0
	for _, child := range current.children {
		if child.kind == current.kind {
			width += splicedWidth(child)
		} else {
			width++
		}
	}
	return width
}

func appendSpliced(dst []*node, current *node) []*node {
	for _, child := range current.children {
		if child.kind == current.kind {
			dst = appendSpliced(dst, child)
		} else {
			dst = append(dst, child)
		}
	}
	return dst
}

func (p *parser) parseRegexp(end rune) (*node, error) {
	branches := make([]*node, 0, 1)
	for {
		branch, err := p.parseBranch(end)
		if err != nil {
			return nil, err
		}
		branches = append(branches, branch)
		if !p.take('|') {
			break
		}
	}
	return p.alt(branches)
}

func (p *parser) parseBranch(end rune) (*node, error) {
	pieces := make([]*node, 0, 4)
	for p.pos < len(p.source) {
		r := p.source[p.pos]
		if r == '|' || (end != 0 && r == end) {
			break
		}
		piece, err := p.parsePiece()
		if err != nil {
			return nil, err
		}
		pieces = append(pieces, piece)
	}
	return p.concat(pieces)
}

func (p *parser) parsePiece() (*node, error) {
	atom, err := p.parseAtom()
	if err != nil {
		return nil, err
	}
	if p.pos == len(p.source) {
		return atom, nil
	}
	switch p.source[p.pos] {
	case '?':
		p.pos++
		return p.repeat(atom, 0, 1, false)
	case '*':
		p.pos++
		return p.repeat(atom, 0, maxRepeat, true)
	case '+':
		p.pos++
		return p.repeat(atom, 1, maxRepeat, true)
	case '{':
		quantifier, err := p.parseCountedQuantifier()
		if err != nil {
			return nil, err
		}
		return p.repeat(atom, quantifier.min, quantifier.max, quantifier.unbounded)
	default:
		return atom, nil
	}
}

type countedQuantifier struct {
	min       uint64
	max       uint64
	unbounded bool
}

func (p *parser) parseCountedQuantifier() (countedQuantifier, error) {
	p.pos++ // {
	minCount, ok, err := p.parseDigits()
	if err != nil {
		return countedQuantifier{}, err
	}
	if !ok {
		return countedQuantifier{}, p.syntax("counted quantifier requires a lower bound")
	}
	if p.take('}') {
		return countedQuantifier{min: minCount, max: minCount}, nil
	}
	if !p.take(',') {
		return countedQuantifier{}, p.syntax("invalid counted quantifier")
	}
	if p.take('}') {
		return countedQuantifier{min: minCount, max: maxRepeat, unbounded: true}, nil
	}
	maxCount, ok, err := p.parseDigits()
	if err != nil {
		return countedQuantifier{}, err
	}
	if !ok || !p.take('}') {
		return countedQuantifier{}, p.syntax("invalid counted quantifier")
	}
	if maxCount < minCount {
		return countedQuantifier{}, p.syntax("counted quantifier upper bound is less than lower bound")
	}
	return countedQuantifier{min: minCount, max: maxCount}, nil
}

func (p *parser) parseDigits() (uint64, bool, error) {
	start := p.pos
	var value uint64
	for p.pos < len(p.source) {
		r := p.source[p.pos]
		if r < '0' || r > '9' {
			break
		}
		digit := uint64(r - '0')
		if value > (math.MaxUint64-digit)/10 {
			return 0, false, p.limit("counted quantifier overflows uint64")
		}
		value = value*10 + digit
		p.pos++
	}
	if p.pos == start {
		return 0, false, nil
	}
	return value, true, nil
}

func (p *parser) parseAtom() (*node, error) {
	if p.pos >= len(p.source) {
		return nil, p.syntax("missing atom")
	}
	r := p.source[p.pos]
	switch r {
	case '(':
		return p.parseGroupAtom()
	case '[':
		return p.parseClassAtom()
	case '.':
		return p.parseDotAtom()
	case '\\':
		return p.parseEscapeAtom()
	case '|', ')', '?', '*', '+', '{', '}', ']':
		return nil, p.syntax("unexpected metacharacter")
	default:
		return p.parseLiteralAtom()
	}
}

func (p *parser) parseGroupAtom() (*node, error) {
	p.pos++
	p.depth++
	if p.depth > p.limits.depth {
		return nil, p.limit("group nesting exceeds limit")
	}
	group, err := p.parseRegexp(')')
	if err != nil {
		return nil, err
	}
	if !p.take(')') {
		return nil, p.syntax("unclosed group")
	}
	p.depth--
	return group, nil
}

func (p *parser) parseClassAtom() (*node, error) {
	set, err := p.parseClass()
	if err != nil {
		return nil, err
	}
	return p.setNode(set)
}

func (p *parser) parseDotAtom() (*node, error) {
	p.pos++
	set, err := p.charged(subtractSets(xmlCharacters, setFromRanges([]runeRange{{lo: '\n', hi: '\n'}, {lo: '\r', hi: '\r'}}), &p.sets))
	if err != nil {
		return nil, err
	}
	return p.setNode(set)
}

func (p *parser) parseEscapeAtom() (*node, error) {
	set, literal, err := p.parseEscape()
	if err != nil {
		return nil, err
	}
	if literal {
		return p.setNode(singletonSet(set.ranges[0].lo))
	}
	return p.setNode(set)
}

func (p *parser) parseLiteralAtom() (*node, error) {
	r := p.source[p.pos]
	p.pos++
	if !lex.IsXMLChar(r) {
		return nil, p.syntax("pattern contains a non-XML character")
	}
	return p.setNode(singletonSet(r))
}

func (p *parser) parseEscape() (rangeSet, bool, error) {
	p.pos++ // backslash
	if p.pos >= len(p.source) {
		return rangeSet{}, false, p.syntax("trailing escape")
	}
	r := p.source[p.pos]
	p.pos++
	if r == 'p' || r == 'P' {
		return p.parseCategoryEscape(r)
	}
	if set, ok := p.simpleSets[r]; ok {
		return set, false, nil
	}
	if literal, ok := singleCharEscape(r); ok {
		return singletonSet(literal), true, nil
	}
	set, err := p.multiCharEscape(r)
	if err != nil {
		return rangeSet{}, false, err
	}
	if p.simpleSets == nil {
		p.simpleSets = make(map[rune]rangeSet, simpleSetCacheCapacity)
	}
	p.simpleSets[r] = set
	return set, false, nil
}

func singleCharEscape(r rune) (rune, bool) {
	switch r {
	case 'n':
		return '\n', true
	case 'r':
		return '\r', true
	case 't':
		return '\t', true
	case '\\', '|', '.', '?', '*', '+', '{', '}', '(', ')', '[', ']', '^', '-':
		return r, true
	default:
		return 0, false
	}
}

func (p *parser) multiCharEscape(r rune) (rangeSet, error) {
	switch r {
	case 'd':
		return p.charged(intersectSets(decimalDigits, xmlCharacters, &p.sets))
	case 'D':
		return p.charged(complementXML(decimalDigits, &p.sets))
	case 's':
		return xsdSpaces, nil
	case 'S':
		return p.charged(complementXML(xsdSpaces, &p.sets))
	case 'w':
		return wordEscape, nil
	case 'W':
		return p.charged(complementXML(wordEscape, &p.sets))
	case 'i':
		return xmlNameStartChars, nil
	case 'I':
		return p.charged(complementXML(xmlNameStartChars, &p.sets))
	case 'c':
		return p.charged(intersectSets(xmlNameChars, xmlCharacters, &p.sets))
	case 'C':
		return p.charged(complementXML(xmlNameChars, &p.sets))
	default:
		return rangeSet{}, p.syntax("invalid escape")
	}
}

const setStepLimitError = "character-set construction exceeds step limit"

// charged returns a set the set algebra built, or the limit failure of the
// budget that refused it.
func (p *parser) charged(set rangeSet, ok bool) (rangeSet, error) { //nolint:revive // ok is the second result of a set operation, not a mode of this function.
	if !ok {
		return rangeSet{}, p.limit(setStepLimitError)
	}
	return set, nil
}

func (p *parser) parseCategoryEscape(kind rune) (rangeSet, bool, error) {
	if !p.take('{') {
		return rangeSet{}, false, p.syntax("category escape requires braces")
	}
	start := p.pos
	for p.pos < len(p.source) && p.source[p.pos] != '}' {
		p.pos++
	}
	if p.pos >= len(p.source) {
		return rangeSet{}, false, p.syntax("unclosed category escape")
	}
	name := string(p.source[start:p.pos])
	p.pos++
	if set, ok := p.categorySets.lookup(kind, name); ok {
		return set, false, nil
	}
	set, ok := namedCategorySet(name)
	if !ok {
		return rangeSet{}, false, p.syntax("unknown category or block")
	}
	var err error
	if kind == 'P' {
		if set, err = p.charged(complementXML(set, &p.sets)); err != nil {
			return rangeSet{}, false, err
		}
	}
	if set, err = p.charged(intersectSets(set, xmlCharacters, &p.sets)); err != nil {
		return rangeSet{}, false, err
	}
	p.categorySets.store(kind, name, set)
	return set, false, nil
}

func namedCategorySet(name string) (rangeSet, bool) {
	if len(name) >= 2 && name[:2] == "Is" {
		set, ok := xsdBlocks[name[2:]]
		return set, ok
	}
	set, ok := generalCategories[name]
	return set, ok
}

func (p *parser) parseClass() (rangeSet, error) {
	p.pos++ // [
	p.depth++
	if p.depth > p.limits.depth {
		return rangeSet{}, p.limit("character-class nesting exceeds limit")
	}
	polarity := classPositive
	if p.take('^') {
		polarity = classNegated
	}
	return p.parseClassBody(polarity, make([]classTerm, 0, 4))
}

func (p *parser) parseClassBody(polarity classPolarity, terms []classTerm) (rangeSet, error) {
	for {
		step, err := p.parseClassBodyStep(polarity, terms)
		if err != nil {
			return rangeSet{}, err
		}
		if step.done {
			return step.result, nil
		}
		terms = step.terms
	}
}

type classBodyStep struct {
	terms  []classTerm
	result rangeSet
	done   bool
}

func (p *parser) parseClassBodyStep(polarity classPolarity, terms []classTerm) (classBodyStep, error) {
	if p.pos >= len(p.source) {
		return classBodyStep{}, p.syntax("unclosed character class")
	}
	if p.source[p.pos] == ']' {
		result, err := p.finishClass(polarity, terms)
		return classBodyStep{result: result, done: true}, err
	}
	if p.source[p.pos] == '-' {
		return p.parseClassDash(polarity, terms)
	}
	position := classTermSubsequent
	if len(terms) == 0 {
		position = classTermFirst
	}
	term, err := p.parseClassTermAndRange(position)
	if err != nil {
		return classBodyStep{}, err
	}
	return p.addClassTerm(terms, term)
}

func (p *parser) addClassTerm(terms []classTerm, term classTerm) (classBodyStep, error) {
	if !p.sets.spend(1) {
		return classBodyStep{}, p.limit(setStepLimitError)
	}
	return classBodyStep{terms: append(terms, term)}, nil
}

func (p *parser) parseClassDash(polarity classPolarity, terms []classTerm) (classBodyStep, error) {
	if len(terms) != 0 && p.peek(1) == '[' {
		result, err := p.parseClassSubtraction(polarity, terms)
		return classBodyStep{result: result, done: true}, err
	}
	// I-011: an unescaped dash is a literal only as the first term of the
	// positive group, its last term, or its last term before `-[`. It never
	// starts a range, so `[--a]` is rejected rather than read as `-` to `a`.
	if len(terms) != 0 && p.peek(1) != ']' && !p.dashBeforeSubtraction(1) {
		return classBodyStep{}, p.syntax("unescaped dash must begin or end a character group")
	}
	p.pos++
	return p.addClassTerm(terms, classTerm{set: singletonSet('-'), kind: termChar})
}

func (p *parser) finishClass(polarity classPolarity, terms []classTerm) (rangeSet, error) {
	if len(terms) == 0 {
		return rangeSet{}, p.syntax("empty character class")
	}
	p.pos++
	p.depth--
	return p.classSet(polarity, terms)
}

func (p *parser) classSet(polarity classPolarity, terms []classTerm) (rangeSet, error) {
	base, err := p.classTermsSet(terms)
	if err != nil || polarity == classPositive {
		return base, err
	}
	return p.charged(complementXML(base, &p.sets))
}

func (p *parser) parseClassSubtraction(polarity classPolarity, terms []classTerm) (rangeSet, error) {
	p.pos++
	subtracted, err := p.parseClass()
	if err != nil {
		return rangeSet{}, err
	}
	if p.pos >= len(p.source) || p.source[p.pos] != ']' {
		return rangeSet{}, p.syntax("character-class subtraction is not closed")
	}
	p.pos++
	p.depth--
	base, err := p.classSet(polarity, terms)
	if err != nil {
		return rangeSet{}, err
	}
	return p.charged(subtractSets(base, subtracted, &p.sets))
}

// peek returns the rune offset positions past the cursor, or 0 past the end.
// A pattern rune is never 0 because 0 is not an XML character.
func (p *parser) peek(offset int) rune {
	if p.pos+offset >= len(p.source) {
		return 0
	}
	return p.source[p.pos+offset]
}

// dashBeforeSubtraction reports whether the runes at offset spell `-[`.
func (p *parser) dashBeforeSubtraction(offset int) bool {
	return p.peek(offset) == '-' && p.peek(offset+1) == '['
}

func (p *parser) parseClassTermAndRange(position classTermPosition) (classTerm, error) {
	term, err := p.parseClassTerm(position)
	if err != nil {
		return classTerm{}, err
	}
	// A dash followed by `]`, `[` or `-[` belongs to the group, not a range.
	if term.kind != termChar || p.peek(0) != '-' {
		return term, nil
	}
	if next := p.peek(1); next == 0 || next == ']' || next == '[' || p.dashBeforeSubtraction(1) {
		return term, nil
	}
	p.pos++
	end, err := p.parseClassRangeEnd()
	if err != nil {
		return classTerm{}, err
	}
	if end.set.ranges[0].lo < term.set.ranges[0].lo {
		return classTerm{}, p.syntax("descending character range")
	}
	return classTerm{set: rangeSet{ranges: []runeRange{{lo: term.set.ranges[0].lo, hi: end.set.ranges[0].lo}}}, kind: termRange}, nil
}

type classTerm struct {
	set  rangeSet
	kind classTermKind
}

// classTermKind says what a class term is: one character, which may begin a
// range; a range; or a multi-character escape, whose set is one the parser
// caches or the package holds, so two terms naming one escape share an array.
type classTermKind uint8

const (
	termChar classTermKind = iota
	termRange
	termEscape
)

type classTermPosition uint8

const (
	classTermFirst classTermPosition = iota
	classTermSubsequent
)

type classPolarity uint8

const (
	classPositive classPolarity = iota
	classNegated
)

func (p *parser) parseClassTerm(position classTermPosition) (classTerm, error) {
	if p.pos >= len(p.source) {
		return classTerm{}, p.syntax("unclosed character class")
	}
	r := p.source[p.pos]
	switch r {
	case '^':
		if position == classTermFirst {
			return classTerm{}, p.syntax("invalid character-class negation")
		}
		p.pos++
		return classTerm{set: singletonSet('^'), kind: termChar}, nil
	case '[':
		return classTerm{}, p.syntax("nested character class requires subtraction")
	case '\\':
		return p.parseEscapedClassTerm()
	case ']':
		return classTerm{}, p.syntax("empty character class")
	}
	return p.parseLiteralClassTerm(r)
}

func (p *parser) parseEscapedClassTerm() (classTerm, error) {
	set, literal, err := p.parseEscape()
	if err != nil {
		return classTerm{}, err
	}
	if literal {
		return classTerm{set: set, kind: termChar}, nil
	}
	return classTerm{set: set, kind: termEscape}, nil
}

func (p *parser) parseLiteralClassTerm(r rune) (classTerm, error) {
	p.pos++
	if !lex.IsXMLChar(r) {
		return classTerm{}, p.syntax("character class contains a non-XML character")
	}
	return classTerm{set: singletonSet(r), kind: termChar}, nil
}

func (p *parser) parseClassRangeEnd() (classTerm, error) {
	if p.pos >= len(p.source) {
		return classTerm{}, p.syntax("unclosed character range")
	}
	if p.source[p.pos] == '\\' {
		term, err := p.parseClassTerm(classTermSubsequent)
		if err != nil {
			return classTerm{}, err
		}
		if term.kind != termChar {
			return classTerm{}, p.syntax("character-class range endpoint is not a single character")
		}
		return term, nil
	}
	r := p.source[p.pos]
	if r == '[' || r == ']' || r == '-' {
		return classTerm{}, p.syntax("invalid character-class range endpoint")
	}
	p.pos++
	if !lex.IsXMLChar(r) {
		return classTerm{}, p.syntax("character-class range contains a non-XML character")
	}
	return classTerm{set: singletonSet(r), kind: termChar}, nil
}

// classTermsSet unites the terms of one class and keeps the XML characters.
func (p *parser) classTermsSet(terms []classTerm) (rangeSet, error) {
	sets, err := p.classOperands(terms)
	if err != nil {
		return rangeSet{}, err
	}
	union, err := p.charged(unionMany(sets, &p.sets))
	if err != nil {
		return rangeSet{}, err
	}
	return p.charged(intersectSets(union, xmlCharacters, &p.sets))
}

// classOperands lists the sets a class unites: the set of each escape once,
// then the set of every other term. An escape named again is looked for among
// the escape sets already listed, at most escapeSetCapacity of them and one
// step each.
func (p *parser) classOperands(terms []classTerm) ([]rangeSet, error) {
	sets := make([]rangeSet, 0, operandCapacity(terms))
	for _, term := range terms {
		if term.kind != termEscape {
			continue
		}
		if !p.sets.spend(len(sets)) {
			return nil, p.limit(setStepLimitError)
		}
		if !holdsArray(sets, term.set) {
			sets = append(sets, term.set)
		}
	}
	for _, term := range terms {
		if term.kind != termEscape {
			sets = append(sets, term.set)
		}
	}
	return sets, nil
}

// operandCapacity returns the most sets classOperands lists for terms.
func operandCapacity(terms []classTerm) int {
	escapes := 0
	for _, term := range terms {
		if term.kind == termEscape {
			escapes++
		}
	}
	return len(terms) - escapes + min(escapes, escapeSetCapacity())
}

// setNode is the only entry of sets into the AST. Each backing array is
// charged once, by cap, because the compiled machine retains whole arrays:
// counted repeats and cached categories share one array, and NFA instructions
// copy the slice header. Subslices of one array at different offsets, and
// package-level sets such as the general categories, may be charged more than once;
// that over-count is deliberate and safe. Do not change it into an under-count.
func (p *parser) setNode(set rangeSet) (*node, error) {
	if cap(set.ranges) > 0 {
		key := &set.ranges[:1][0]
		if _, seen := p.seenRanges[key]; !seen {
			if p.seenRanges == nil {
				p.seenRanges = make(map[*runeRange]struct{})
			}
			p.seenRanges[key] = struct{}{}
			p.retainedRanges += uint64(cap(set.ranges))
			if p.retainedRanges > p.limits.retainedRanges {
				return nil, p.limit("pattern retained character-range count exceeds limit")
			}
		}
	}
	return p.newNode(nodeSet, set, nil, 0, 0)
}

// concat concatenates the pieces of one branch, leaving out the empty ones.
// It copies the pieces it keeps and alt its branches, so that a caller's list
// of a few nodes stays on its stack.
func (p *parser) concat(pieces []*node) (*node, error) {
	count := 0
	var only *node
	for _, piece := range pieces {
		if piece.kind != nodeEmpty {
			count++
			only = piece
		}
	}
	switch count {
	case 0:
		return p.newNode(nodeEmpty, rangeSet{}, nil, 0, 0)
	case 1:
		return only, nil
	}
	kept := make([]*node, 0, count)
	for _, piece := range pieces {
		if piece.kind != nodeEmpty {
			kept = append(kept, piece)
		}
	}
	return p.join(nodeConcat, kept)
}

// alt alternates the branches of one regular expression, of which there is at
// least one.
func (p *parser) alt(branches []*node) (*node, error) {
	if len(branches) == 1 {
		return branches[0], nil
	}
	kept := make([]*node, len(branches))
	copy(kept, branches)
	return p.join(nodeAlt, kept)
}

// join builds the concatenation or alternation of children, which it keeps.
// A child of the same kind stays nested until splice, so a group costs its
// own length here and not the length of what it holds.
func (p *parser) join(kind nodeKind, children []*node) (*node, error) {
	for _, child := range children {
		if child.kind == kind {
			p.nested = true
			break
		}
	}
	return p.newNode(kind, rangeSet{}, children, 0, 0)
}

func (p *parser) repeat(child *node, minRepeat, maxRepeat uint64, unbounded bool) (*node, error) {
	if maxRepeat == 0 || child.kind == nodeEmpty {
		return p.newNode(nodeEmpty, rangeSet{}, nil, 0, 0)
	}
	if minRepeat == 1 && maxRepeat == 1 {
		return child, nil
	}
	repeat, err := p.newNode(nodeRepeat, rangeSet{}, nil, minRepeat, maxRepeat)
	if err != nil {
		return nil, err
	}
	repeat.children = []*node{child}
	repeat.unbounded = unbounded
	return repeat, nil
}

// newNode admits every AST node before allocating it, including nodes that
// splice later dissolves, so the node limit bounds the nodes the parser
// allocates; setSteps bounds what its classes allocate. A failed admission
// stops parsing at the current rune offset.
func (p *parser) newNode(kind nodeKind, set rangeSet, children []*node, minRepeat, maxRepeat uint64) (*node, error) {
	if p.nodes >= p.limits.nodes {
		return nil, p.limit("compiled node count exceeds limit")
	}
	p.nodes++
	return &node{kind: kind, set: set, children: children, min: minRepeat, max: maxRepeat}, nil
}

func (p *parser) take(want rune) bool {
	if p.pos < len(p.source) && p.source[p.pos] == want {
		p.pos++
		return true
	}
	return false
}

func (p *parser) syntax(message reason) error {
	return &patternError{Kind: errorSyntax, Offset: p.pos, What: message}
}

func (p *parser) limit(message reason) error {
	return &patternError{Kind: errorLimit, Offset: p.pos, What: message}
}

// trackedSlots is the number of distinct threads the general runner can
// hold: one per state, or with counters one per state and count.
func (p *Pattern) trackedSlots() int {
	if p.counted != nil {
		return p.counted.trackedSlots
	}
	return len(p.states)
}
