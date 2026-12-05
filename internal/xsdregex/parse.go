package xsdregex

import (
	"math"

	"github.com/jacoelho/xsd/internal/lex"
)

type nodeKind uint8

const (
	nodeEmpty nodeKind = iota
	nodeSet
	nodeConcat
	nodeAlt
	nodeRepeat
)

type node struct {
	set rangeSet
	// children holds exactly one node for a repeat, which only repeat builds.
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
	return p.setNode(dotCharacters)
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

const simpleSetCacheCapacity = 10 // d, D, s, S, w, W, i, I, c, and C.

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

// categorySetCacheCapacity is the number of keys the category cache can hold:
// namedCategorySet accepts only the closed category and block catalogs, each
// cached under both the p and the P polarity.
func categorySetCacheCapacity() int {
	return 2 * (len(generalCategories) + len(xsdBlocks))
}

// escapeSetCapacity is the most distinct sets the multi-character escapes of
// one parse name: every key of its two caches.
func escapeSetCapacity() int {
	return simpleSetCacheCapacity + categorySetCacheCapacity()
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
	return &patternError{kind: errorSyntax, offset: p.pos, what: message}
}

func (p *parser) limit(message reason) error {
	return &patternError{kind: errorLimit, offset: p.pos, what: message}
}
