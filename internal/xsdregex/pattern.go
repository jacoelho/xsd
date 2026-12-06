// Package xsdregex implements the regular-expression language defined by
// XML Schema 1.0 Part 2, Appendix F.
//
// It deliberately does not translate XSD syntax into a host regexp dialect.
// XSD character sets (including subtraction) are normalized to immutable rune
// ranges. Each pattern compiles to the one matcher its text selects, as the
// Pattern doc describes, and matching evaluates it with caller-owned scratch
// storage and explicit work limits.
//
// It does not admit XML input: callers match text that internal/xmlstream has
// validated. Per-value pattern budgets and the grouping of a type's patterns
// belong to internal/value, and the aggregate admission of a schema's patterns
// to internal/schema.
package xsdregex

import "unicode/utf8"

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
// literal; DFA keeps only dfa; run-length keeps only runLength; bitset keeps states, start, closureBits,
// startBits and acceptBits; general keeps states, start and, when some repeat
// compiled to a counter, counted.
type Pattern struct {
	runLength   *runLengthPattern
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

// Compile parses and compiles one XSD 1.0 regular expression under the fixed
// per-pattern bounds. XSD patterns match the complete input; callers do not
// add host-language anchors.
func Compile(source string) (*Pattern, error) {
	return compileWithLimits(source, fixedCompileLimits)
}

func compileWithLimits(source string, options compileLimits) (*Pattern, error) {
	if uint64(len(source)) > options.sourceBytes {
		return nil, &patternError{kind: errorLimit, offset: -1, what: "pattern exceeds byte limit"}
	}
	if !utf8.ValidString(source) {
		return nil, &patternError{kind: errorSyntax, offset: -1, what: "pattern is not valid UTF-8"}
	}
	p := newParser([]rune(source), options)
	root, err := p.parse()
	if err != nil {
		return nil, err
	}
	setSteps := options.setSteps - p.sets.remaining
	atoms, isRunLength := runLengthAtoms(root)
	if literal, ok := runLengthLiteral(atoms); isRunLength && ok {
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
	if isRunLength {
		return &Pattern{source: source, runLength: newRunLengthPattern(atoms), mode: modeRunLength, retainedRanges: p.retainedRanges, analysisSteps: steps}, nil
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
	sourceBytes    uint64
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
	sourceBytes:    1 << 20,
	nodes:          100_000,
	states:         100_000,
	retainedRanges: 1_000_000,
	depth:          1_024,
	setSteps:       1 << 22,
	dfaStates:      8_192,
	dfaEntries:     8_192,
	dfaSteps:       1 << 17,
}

// runnerMode selects the matcher a Pattern runs: literal for a pattern that
// names one text, which a comparison matches; DFA for
// any other pattern whose deterministic automaton fits the DFA bounds of
// compileLimits; run-length for a remaining pattern runLengthAtoms accepts; bitset
// for a remaining NFA of at most 64 states; general for the rest, which
// computes closures on demand. A machine with a counter is always general,
// because the bitset runner holds no counts. The zero value is general.
type runnerMode uint8

const (
	modeGeneral runnerMode = iota
	modeRunLength
	modeBitset
	modeDFA
	modeLiteral
)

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

// MatchOptions bounds one match. MaxWork counts:
//   - one unit per input byte, charged first;
//   - nothing further for literal patterns;
//   - for DFA patterns, one unit per rune stepped over: every rune, or those
//     up to the first after which no continuation matches;
//   - for run-length patterns, 4*(runes+1)+1 per atom, every atom including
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

// MatchString matches complete valid UTF-8 XML text using
// caller-owned bounded scratch, which must not be nil. Scratch is not safe for
// concurrent use by multiple goroutines.
//
// work is the number of units consumed, at most options.MaxWork, and is
// meaningful only when err is nil, which is a limit error otherwise. Equal inputs report equal work. Every
// matcher pays one unit per input byte before it decodes or grows scratch.
func (p *Pattern) MatchString(input string, options MatchOptions, scratch *Scratch) (matched bool, work uint64, err error) {
	budget := matchBudget{limit: options.MaxWork}
	if !budget.admit(uint64(len(input))) {
		return false, 0, errMatchWorkLimit()
	}
	switch p.mode {
	case modeLiteral:
		matched = input == p.literal
	case modeDFA:
		matched, err = p.dfa.matchString(input, &budget)
	case modeRunLength:
		matched, err = p.runLength.matchString(input, &budget, scratch)
	case modeBitset, modeGeneral:
		matched, err = matchNFAString(p, input, &budget, scratch)
	}
	return matched, budget.work, err
}

// MatchBytes matches validated XML bytes using caller-owned bounded
// scratch, which must not be nil. Callers must validate the byte stream before
// matching. work has the meaning documented on MatchString.
func (p *Pattern) MatchBytes(input []byte, options MatchOptions, scratch *Scratch) (matched bool, work uint64, err error) {
	budget := matchBudget{limit: options.MaxWork}
	if !budget.admit(uint64(len(input))) {
		return false, 0, errMatchWorkLimit()
	}
	switch p.mode {
	case modeLiteral:
		matched = string(input) == p.literal
	case modeDFA:
		matched, err = p.dfa.matchBytes(input, &budget)
	case modeRunLength:
		matched, err = p.runLength.matchBytes(input, &budget, scratch)
	case modeBitset, modeGeneral:
		matched, err = matchNFABytes(p, input, &budget, scratch)
	}
	return matched, budget.work, err
}

// admit charges the input bytes of one match before any matcher decodes or
// grows scratch, and reports whether the match is admitted. Zero work admits
// nothing. A refusal is errMatchWorkLimit, which callers build in their
// refusal branch so the admitted path holds no allocation site.
func (b *matchBudget) admit(inputBytes uint64) bool {
	return b.limit != 0 && b.charge(inputBytes)
}

type matchBudget struct {
	limit uint64
	work  uint64
}

func (b *matchBudget) step(units uint64) error {
	if !b.charge(units) {
		return errMatchWorkLimit()
	}
	return nil
}

func errMatchWorkLimit() error {
	return &patternError{kind: errorLimit, offset: -1, what: matchWorkLimitError}
}

// charge adds units to the work and reports whether the work stays within
// the limit; a refused charge leaves the work unchanged.
func (b *matchBudget) charge(units uint64) bool {
	if units > b.limit || b.work > b.limit-units {
		return false
	}
	b.work += units
	return true
}
