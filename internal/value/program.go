package value

import (
	"errors"
	"fmt"
	"slices"
	"unsafe"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

// Pattern is the compiled XSD regular-expression implementation. Syntax and
// matching resource policy belong to internal/xsdregex; value owns only facet
// grouping and inheritance.
type Pattern = xsdregex.Pattern

// CardinalityFacet is the source and effective form of an optional
// non-negative facet value.
type CardinalityFacet = facetCardinalityValue

// LiteralSpec is a source lexical value used by a bound or enumeration facet.
// Type selects the value space that owns the literal. NoType means the
// containing type. Resolver is used once while completing the type and is not
// retained in the sealed program.
type LiteralSpec struct {
	Resolver Resolver
	Lexical  string
	Type     TypeID
}

// BoundFacet is an optional ordered facet literal.
type BoundFacet struct {
	LiteralSpec

	Present bool
}

// FacetSpec is the temporary source form of a type's facets. Patterns in one
// group are ORed; groups inherited from a base type are ANDed.
type FacetSpec struct {
	Patterns       [][]*Pattern
	Enumeration    []LiteralSpec
	MinInclusive   BoundFacet
	MaxExclusive   BoundFacet
	MinExclusive   BoundFacet
	MaxInclusive   BoundFacet
	MinLength      CardinalityFacet
	FractionDigits CardinalityFacet
	TotalDigits    CardinalityFacet
	MaxLength      CardinalityFacet
	Length         CardinalityFacet
	Present        FacetMask
	Fixed          FacetMask
}

// TypeSpec is temporary source metadata consumed by Builder.Complete.
type TypeSpec struct {
	Union             []TypeID
	Facets            FacetSpec
	Base              TypeID
	ListItem          TypeID
	Variety           Variety
	Primitive         PrimitiveKind
	Whitespace        WhitespaceMode
	WhitespacePresent bool
	Builtin           BuiltinKind
}

// BuilderOptions bounds construction. Zero fields use package defaults.
// MaxTypes includes the fixed builtin records.
type BuilderOptions struct {
	MaxDepth            uint16
	MaxTypes            uint32
	MaxStorageBytes     uint64
	MaxConstructionWork uint64
	// MaxPatternWork bounds regular-expression matching while evaluating one
	// compiler literal. There is no default: zero makes literal evaluation
	// return ErrMetadata.
	MaxPatternWork uint64
	// MaxTotalPatternWork bounds regular-expression matching across every
	// literal this Builder evaluates. There is no default: zero makes literal
	// evaluation return ErrMetadata.
	MaxTotalPatternWork uint64
}

const (
	defaultValueDepth       = 1024
	defaultValueTypes       = 65536
	defaultValueStorage     = 64 << 20
	defaultConstructionWork = 16 << 20
	// typeStorageBase includes one completed type record and its scalar raw
	// evaluation plan; no per-plan heap allocation is admitted at runtime.
	typeStorageBase = uint64(512)
)

// Builder completes dependency-ordered type definitions. It is single-owner and is discarded
// after SealKeeping; no source specs or resolver closures enter Program.
//
// The base, list item and union members of a committed type are committed
// types, and those references form no cycle: Complete commits a type only
// after the types it names, nothing changes the builder while a Complete
// runs, and Truncate removes no type a remaining type names.
type Builder struct {
	program *Program
	// forwardReferrer[i] is the lowest ID among the committed types below
	// user type i that name it as base, list item or union member, or NoType,
	// which is above every ID. A type above i that names it is removed with
	// it, so only these can outlive a Truncate of i.
	forwardReferrer     []TypeID
	maxStorage          uint64
	storageUsed         uint64
	maxConstructionWork uint64
	maxPatternWork      uint64
	// patternTotal is the only compile-time pattern account; Validate and Complete charge every evaluation to it.
	patternTotal PatternAccount
	prepaidSlots int
	// issued counts every user-type ID Reserve has issued, including IDs
	// Truncate removed, so removal never raises the MaxTypes headroom.
	issued   uint64
	maxTypes uint32
	// completing is set while Complete runs its resolver callbacks.
	completing bool
}

// mutable reports whether b accepts changes: it is unsealed and no Complete
// is running.
func (b *Builder) mutable() bool {
	return b != nil && b.program != nil && !b.program.sealed && !b.completing
}

// NewBuilder creates a value-program builder. All XSD simple builtins occupy
// fixed IDs below BuiltinTypeCount; user types are allocated afterwards.
func NewBuilder(options BuilderOptions) *Builder {
	depth := options.MaxDepth
	if depth == 0 {
		depth = defaultValueDepth
	}
	types := options.MaxTypes
	if types == 0 {
		types = defaultValueTypes
	}
	storage := options.MaxStorageBytes
	if storage == 0 {
		storage = defaultValueStorage
	}
	work := options.MaxConstructionWork
	if work == 0 {
		work = defaultConstructionWork
	}
	b := &Builder{
		program:             &Program{maxDepth: depth},
		maxTypes:            types,
		maxStorage:          storage,
		maxConstructionWork: work,
		maxPatternWork:      options.MaxPatternWork,
	}
	b.patternTotal.Reset(options.MaxTotalPatternWork)
	return b
}

// Reserve allocates one user-type ID, stable until a Truncate at or below it.
// The slot remains incomplete until Complete succeeds; builtins occupy the
// fixed prefix below this ID. Reserve fails with ErrMetadata on a sealed
// builder and while a Complete runs.
func (b *Builder) Reserve() (TypeID, error) {
	if !b.mutable() {
		return NoType, ErrMetadata
	}
	if uint64(BuiltinTypeCount)+b.issued+1 > uint64(b.maxTypes) {
		return NoType, ErrLimit
	}
	if b.prepaidSlots == 0 {
		if b.maxStorage < typeStorageBase || b.storageUsed > b.maxStorage-typeStorageBase {
			return NoType, ErrStorageLimit
		}
		b.storageUsed += typeStorageBase
	} else {
		b.prepaidSlots--
	}
	id := userTypeID(len(b.program.types))
	b.program.types = append(b.program.types, typeDef{})
	b.program.complete = append(b.program.complete, completionReserved)
	b.forwardReferrer = append(b.forwardReferrer, NoType)
	b.issued++
	return id, nil
}

// Truncate removes every user type whose ID is next or above, except keep,
// which moves to ID next; NoType keeps none. Reserve then issues the ID after
// the last remaining type. Truncate refunds no charge: the slot, storage,
// construction and pattern charges of the removed types stay spent, and they
// still count against MaxTypes. Truncate fails with ErrMetadata on a sealed
// builder, while a Complete runs, when next is a builtin ID or past the user
// types the builder holds, when a removed slot or keep is not committed, since
// a reserved slot has a caller still completing it, when keep is below next
// or past the user types, when keep's base, list item or a union member is
// next or above, since that type would be removed, and when a remaining type
// names a removed type or keep, since that ID would name another type.
func (b *Builder) Truncate(next, keep TypeID) error {
	if !b.mutable() {
		return ErrMetadata
	}
	first, ok := userTypeIndex(next, len(b.program.types)+1)
	if !ok {
		return ErrMetadata
	}
	if !b.removable(first, next) {
		return ErrMetadata
	}
	last := first
	if keep != NoType {
		kept, ok := userTypeIndex(keep, len(b.program.types))
		if !ok || kept < first || !b.program.types[kept].referencesOnlyBelow(next) {
			return ErrMetadata
		}
		b.program.types[first] = b.program.types[kept]
		b.forwardReferrer[first] = NoType
		last++
	}
	clear(b.program.types[last:])
	b.program.types = b.program.types[:last]
	b.program.complete = b.program.complete[:last]
	b.forwardReferrer = b.forwardReferrer[:last]
	return nil
}

// removable reports whether every slot from first on is committed and named
// by no committed type below next.
func (b *Builder) removable(first int, next TypeID) bool {
	for i, state := range b.program.complete[first:] {
		if state != completionCommitted || b.forwardReferrer[first+i] < next {
			return false
		}
	}
	return true
}

// referencesOnlyBelow reports whether t's base, list item and union members
// are all builtins, NoType or user types below next.
func (t *typeDef) referencesOnlyBelow(next TypeID) bool {
	below := func(id TypeID) bool { return id == NoType || id < next }
	if !below(t.base) || !below(t.listItem) {
		return false
	}
	for _, member := range t.union {
		if !below(member) {
			return false
		}
	}
	return true
}

// ReserveCapacity admits storage for user-type slots and grows the construction
// slices before records are reserved. The charge is a bounded accounting unit
// for each slot, not an exact Go allocator byte measurement; slices.Grow may
// retain implementation-defined capacity slack. It fails with ErrMetadata
// after a Truncate that removed a type, since the slots it counts would no
// longer match the IDs issued.
func (b *Builder) ReserveCapacity(userTypes int) error {
	if !b.mutable() || userTypes < 0 || b.issued != uint64(len(b.program.types)) {
		return ErrMetadata
	}
	if b.maxTypes < uint32(BuiltinTypeCount) || uint64(userTypes) > uint64(b.maxTypes)-uint64(BuiltinTypeCount) {
		return ErrLimit
	}
	if userTypes <= len(b.program.types) {
		return nil
	}
	remaining := userTypes - len(b.program.types)
	if remaining <= b.prepaidSlots {
		return nil
	}
	additional := remaining - b.prepaidSlots
	charge, ok := typeSlotStorage(additional)
	if !ok || charge > b.maxStorage || b.storageUsed > b.maxStorage-charge {
		return ErrStorageLimit
	}
	b.program.types = slices.Grow(b.program.types, remaining)
	b.program.complete = slices.Grow(b.program.complete, remaining)
	b.forwardReferrer = slices.Grow(b.forwardReferrer, remaining)
	b.storageUsed += charge
	b.prepaidSlots += additional
	return nil
}

// Complete validates and installs one reserved type. Its base, list item and
// union members must already be committed, allowing literals to be validated
// before sealing.
//
// The storage charge is taken before facet literals run resolver callbacks.
// Those callbacks may inspect this provisional record but not change the
// builder: Reserve, ReserveCapacity, Complete, Truncate and SealKeeping fail
// with ErrMetadata until Complete returns. If Complete fails or panics, it
// refunds its charge and returns the slot to reserved, where it is
// unavailable to lookups and may be completed again.
func (b *Builder) Complete(id TypeID, spec TypeSpec) error {
	i, err := b.prepareType(id, spec)
	if err != nil {
		return err
	}
	charge, err := b.completeStorage(spec)
	if err != nil {
		return err
	}
	d := b.program.normalize(spec)
	if d.variety == Atomic && d.carriers == carriesID|carriesIDREF {
		return ErrMetadata
	}
	d.dependencyDepth = b.program.types[i].dependencyDepth
	b.program.types[i] = d
	// Make the current record visible while compiling self-typed facet
	// literals. Facets are not installed until compileFacets returns.
	b.program.complete[i] = completionInProgress
	b.completing = true
	b.storageUsed += charge
	defer func() {
		b.completing = false
		if b.program.complete[i] != completionCommitted {
			b.program.types[i] = typeDef{}
			b.program.complete[i] = completionReserved
			b.storageUsed -= charge
		}
	}()
	inherited, err := b.program.compileFacets(id, spec.Facets, b.constructionLimits())
	if err != nil {
		return err
	}
	if inherited > b.maxStorage-b.storageUsed {
		return ErrStorageLimit
	}
	b.storageUsed += inherited
	charge += inherited
	committed := &b.program.types[i]
	committed.needsQName = b.program.typeNeedsQName(committed)
	committed.needsQNameKnown = true
	committed.inputs = inputRequirements(committed)
	b.program.complete[i] = completionCommitted
	b.recordForwardReferences(id, committed)
	return nil
}

func (b *Builder) recordForwardReferences(id TypeID, t *typeDef) {
	record := func(ref TypeID) {
		i, user := userTypeIndex(ref, len(b.forwardReferrer))
		if user && id < ref && id < b.forwardReferrer[i] {
			b.forwardReferrer[i] = id
		}
	}
	record(t.base)
	record(t.listItem)
	for _, member := range t.union {
		record(member)
	}
}

func (b *Builder) prepareType(id TypeID, spec TypeSpec) (int, error) {
	i, err := b.reservedTypeIndex(id)
	if err != nil {
		return 0, err
	}
	if shapeErr := validateTypeSpecShape(spec); shapeErr != nil {
		return 0, shapeErr
	}
	if !validVarietyRefs(spec) {
		return 0, ErrMetadata
	}
	coreDepth, err := b.admitCoreDependencies(spec)
	if err != nil {
		return 0, err
	}
	var checkedDepth uint16
	if err := b.recordFacetDependencyDepth(id, spec, &checkedDepth); err != nil {
		return 0, err
	}
	b.program.types[i].dependencyDepth = coreDepth
	return i, nil
}

// constructionLimits returns the limits of every builder evaluation, all
// charged to the builder's aggregate pattern account.
func (b *Builder) constructionLimits() EvaluationLimits {
	return EvaluationLimits{Work: b.maxConstructionWork, PatternWork: b.maxPatternWork, PatternTotal: &b.patternTotal}
}

// literalBudget returns the budget of one literal evaluation on an unsealed
// builder.
func (b *Builder) literalBudget() (evaluationBudget, error) {
	if b == nil || b.program == nil || b.program.sealed {
		return evaluationBudget{}, ErrMetadata
	}
	return newEvaluationBudget(b.constructionLimits())
}

func (b *Builder) reservedTypeIndex(id TypeID) (int, error) {
	if !b.mutable() {
		return 0, ErrMetadata
	}
	i, ok := userTypeIndex(id, len(b.program.types))
	if !ok || b.program.complete[i] != completionReserved {
		return 0, ErrMetadata
	}
	return i, nil
}

// Admit all core references before checking depth: a later malformed member
// takes metadata-error priority over an earlier deep member. A self reference
// fails as metadata because the slot is still reserved. Facet-literal
// references are depth-checked separately and do not raise the stored core
// depth.
func (b *Builder) admitCoreDependencies(spec TypeSpec) (uint16, error) {
	depth, err := b.coreReferenceDepth(spec.Base)
	if err != nil {
		return 0, err
	}
	itemDepth, err := b.coreReferenceDepth(spec.ListItem)
	if err != nil {
		return 0, err
	}
	depth = max(depth, itemDepth)
	for _, member := range spec.Union {
		if member == NoType {
			return 0, ErrMetadata
		}
		memberDepth, err := b.coreReferenceDepth(member)
		if err != nil {
			return 0, err
		}
		depth = max(depth, memberDepth)
	}
	if depth >= b.program.maxDepth {
		return 0, ErrLimit
	}
	return depth, nil
}

func (b *Builder) coreReferenceDepth(ref TypeID) (uint16, error) {
	if ref == NoType || ref < BuiltinTypeCount {
		return 0, nil
	}
	t, ok := b.program.typeDef(ref)
	if !ok {
		return 0, ErrMetadata
	}
	// Visible depths are below maxDepth, so adding one fits uint16.
	return t.dependencyDepth + 1, nil
}

func (b *Builder) completeStorage(spec TypeSpec) (uint64, error) {
	storage, ok := typeSpecStorage(spec)
	if !ok || storage > b.maxStorage {
		return 0, ErrStorageLimit
	}
	if storage < typeStorageBase {
		return 0, ErrMetadata
	}
	storage -= typeStorageBase
	if b.storageUsed > b.maxStorage-storage {
		return 0, ErrStorageLimit
	}
	return storage, nil
}

// SealKeeping closes the incremental builder and returns its immutable value
// program, keeping the definitions of the user types keep marks. keep has one
// entry per user type the builder holds, the IDs Reserve issued that Truncate
// has not removed, and keep[i] marks the type with ID BuiltinTypeCount+i.
// A type that is not kept keeps its ID but no definition, and validating it
// returns ErrMetadata. Builtins are always kept, and keep is not retained.
// SealKeeping fails without consuming the builder while a Complete runs,
// while any slot is reserved (naming the slot), when keep does
// not have one entry per user type, and when a kept type's base, list item or
// union member is not kept, since evaluation and diagnostics read them.
func (b *Builder) SealKeeping(keep []bool) (*Program, error) {
	if !b.mutable() {
		return nil, ErrMetadata
	}
	if b.maxTypes < uint32(BuiltinTypeCount) {
		return nil, ErrLimit
	}
	if err := b.verifyComplete(); err != nil {
		return nil, err
	}
	if err := b.program.verifyKeptDependencies(keep); err != nil {
		return nil, err
	}
	b.program.discardUnkept(keep)
	b.program.complete = nil
	b.program.sealed = true
	return b.program, nil
}

func (p *Program) verifyKeptDependencies(keep []bool) error {
	if len(keep) != len(p.types) {
		return ErrMetadata
	}
	for i := range p.types {
		if keep[i] && !keepsDependencies(&p.types[i], keep) {
			return fmt.Errorf(msgTypeMetadata, userTypeID(i), ErrMetadata)
		}
	}
	return nil
}

// keepsDependencies reports whether keep keeps the base, list item and union
// members of t. Builtins and NoType are always kept.
func keepsDependencies(t *typeDef, keep []bool) bool {
	kept := func(id TypeID) bool {
		index, user := userTypeIndex(id, len(keep))
		return id < BuiltinTypeCount || id == NoType || user && keep[index]
	}
	if !kept(t.base) || !kept(t.listItem) {
		return false
	}
	for _, member := range t.union {
		if !kept(member) {
			return false
		}
	}
	return true
}

// discardUnkept replaces each unkept definition with the discarded marker. It
// drops only the record's references, never clears the arrays they point to:
// a discarded derived type may share the facet arrays of its kept base.
func (p *Program) discardUnkept(keep []bool) {
	for i := range p.types {
		if !keep[i] {
			p.types[i] = typeDef{variety: varietyDiscarded}
		}
	}
}

func (b *Builder) verifyComplete() error {
	for i, state := range b.program.complete {
		if state == completionReserved {
			return fmt.Errorf(msgTypeMetadata, userTypeID(i), ErrMetadata)
		}
	}
	return nil
}

func (b *Builder) recordFacetDependencyDepth(id TypeID, spec TypeSpec, depth *uint16) error {
	for _, bound := range []BoundFacet{spec.Facets.MinInclusive, spec.Facets.MaxInclusive, spec.Facets.MinExclusive, spec.Facets.MaxExclusive} {
		if bound.Present {
			if err := b.recordDependencyDepth(id, bound.Type, depth); err != nil {
				return err
			}
		}
	}
	for _, literal := range spec.Facets.Enumeration {
		if err := b.recordDependencyDepth(id, literal.Type, depth); err != nil {
			return err
		}
	}
	return nil
}

func (b *Builder) recordDependencyDepth(id, ref TypeID, depth *uint16) error {
	if ref == NoType || ref < BuiltinTypeCount || ref == id {
		return nil
	}
	t, ok := b.program.typeDef(ref)
	if !ok {
		return ErrMetadata
	}
	if t.dependencyDepth >= b.program.maxDepth-1 {
		return ErrLimit
	}
	candidate := t.dependencyDepth + 1
	if candidate > *depth {
		*depth = candidate
	}
	return nil
}

// completionState exists only during construction; SealKeeping drops the table once
// every slot is committed. Reserved slots are invisible to lookups. The one
// slot Complete is working on is in progress: it is visible to evaluation,
// InputRequirements and typeView (provisional metadata), while queries
// documented as "completed" require a committed slot.
type completionState uint8

const (
	completionReserved completionState = iota
	completionInProgress
	completionCommitted
)

// Program is immutable after construction. It stores normalized user records;
// builtin records are returned by pure builtinTypeDef lookups.
type Program struct {
	types    []typeDef
	complete []completionState
	maxDepth uint16
	sealed   bool
}

// userTypeID returns the ID of the user type at index. Reserve admits index
// only while BuiltinTypeCount+index+1 <= maxTypes, a uint32 count, so the ID
// is below NoType.
func userTypeID(index int) TypeID {
	//nolint:gosec // Reserve's maxTypes bound keeps BuiltinTypeCount+index within TypeID.
	return BuiltinTypeCount + TypeID(index)
}

// userTypeIndex returns the index of user type id in a table of n user types.
// It reports false for builtin IDs and for IDs past the table, and the index
// is meaningful only when it reports true.
func userTypeIndex(id TypeID, n int) (int, bool) {
	// A builtin ID wraps past every slice length, so one comparison rejects it.
	i := uint64(id) - uint64(BuiltinTypeCount)
	//nolint:gosec // n is a slice length, and the index is read only when i < n; a branching form exceeds typeDef's inlining budget.
	return int(i), i < uint64(n)
}

func typeSpecStorage(spec TypeSpec) (uint64, bool) {
	// This is a conservative admission estimate for copied source metadata and
	// the immutable facet records produced by SealKeeping. It intentionally charges
	// lexical and pattern bytes twice because both source and sealed records
	// may retain them during construction.
	estimate := storageEstimate{total: 512}
	if !estimate.addCount(uint64(len(spec.Union)), 4) {
		return 0, false
	}
	if !estimate.addLiterals(spec.Facets.Enumeration) {
		return 0, false
	}
	for _, bound := range []BoundFacet{
		spec.Facets.MinInclusive,
		spec.Facets.MaxInclusive,
		spec.Facets.MinExclusive,
		spec.Facets.MaxExclusive,
	} {
		if bound.Present && !estimate.addCount(uint64(len(bound.Lexical)), 2) {
			return 0, false
		}
	}
	if !estimate.addPatterns(spec.Facets.Patterns) {
		return 0, false
	}
	return estimate.total, true
}

func typeSlotStorage(slots int) (uint64, bool) {
	if slots < 0 {
		return 0, false
	}
	count := uint64(slots)
	if count != 0 && typeStorageBase > ^uint64(0)/count {
		return 0, false
	}
	return count * typeStorageBase, true
}

type storageEstimate struct {
	total uint64
}

func (e *storageEstimate) add(n uint64) bool {
	if e.total > ^uint64(0)-n {
		return false
	}
	e.total += n
	return true
}

func (e *storageEstimate) addCount(count, size uint64) bool {
	if count != 0 && size > ^uint64(0)/count {
		return false
	}
	return e.add(count * size)
}

func (e *storageEstimate) addLiterals(literals []LiteralSpec) bool {
	for _, literal := range literals {
		if !e.add(32) || !e.addCount(uint64(len(literal.Lexical)), 2) {
			return false
		}
	}
	return true
}

func (e *storageEstimate) addPatterns(groups [][]*Pattern) bool {
	for _, group := range groups {
		if !e.addPatternGroup(group) {
			return false
		}
	}
	return true
}

func (e *storageEstimate) addPatternGroup(group []*Pattern) bool {
	if !e.add(16) || !e.addCount(uint64(len(group)), 8) {
		return false
	}
	for _, pattern := range group {
		if pattern != nil && (!e.add(32) || !e.addCount(uint64(len(pattern.Source())), 2)) {
			return false
		}
	}
	return true
}

type typeDef struct {
	union           []TypeID
	facets          facetProgram
	base            TypeID
	listItem        TypeID
	variety         Variety
	primitive       PrimitiveKind
	whitespace      WhitespaceMode
	builtin         BuiltinKind
	carriers        identityCarriers
	dependencyDepth uint16
	needsQName      bool
	needsQNameKnown bool
	// inputs is inputRequirements of the completed type, kept so sealed
	// lookups on every validated value do not recompute it.
	inputs InputRequirements
}

type facetProgram struct {
	lower          []boundValue
	patterns       [][]*Pattern
	enumGroups     []enumerationGroup
	upper          []boundValue
	raw            rawEvaluationPlan
	minLength      CardinalityFacet
	fractionDigits CardinalityFacet
	totalDigits    CardinalityFacet
	maxLength      CardinalityFacet
	length         CardinalityFacet
	enumItemLimit  uint32
	enumBase64     bool
	present        FacetMask
	fixed          FacetMask
}

// boundValue is one compiled bound facet. timeDayOffset is, for an xs:time
// bound, how many days normalization moved the literal from its lexical day
// (parseTimeOnDay). It belongs to the facet, not to the value, and only the
// same-side restriction order reads it (compareDerivationBounds).
type boundValue struct {
	value         atomicValue
	exclusive     bool
	timeDayOffset int8
}

// newBoundValue returns the bound of an atomic value parsed from normalized.
func newBoundValue(atom atomicValue, normalized string) (boundValue, error) {
	bound := boundValue{value: atom}
	if atom.kind != primitiveTime {
		return bound, nil
	}
	_, days, err := parseTimeOnDay(normalized)
	if err != nil {
		return boundValue{}, ErrMetadata
	}
	bound.timeDayOffset = int8(days) // #nosec G115 -- the hour 24 and an offset of at most 14 hours move a time by at most one day.
	return bound, nil
}

func (p *Program) typeDef(id TypeID) (*typeDef, bool) {
	i, ok := userTypeIndex(id, len(p.types))
	if !ok {
		return builtinTypeDef(id)
	}
	if len(p.complete) != 0 && p.complete[i] == completionReserved {
		return nil, false
	}
	return &p.types[i], true
}

func (p *Program) normalize(spec TypeSpec) typeDef {
	d := typeDef{
		variety:    spec.Variety,
		primitive:  spec.Primitive,
		whitespace: spec.Whitespace,
		builtin:    spec.Builtin,
		base:       spec.Base,
		listItem:   spec.ListItem,
		union:      append([]TypeID(nil), spec.Union...),
	}
	if !spec.WhitespacePresent {
		d.whitespace = p.inheritedWhitespace(spec.Base, d.whitespace)
	}
	d.carriers = p.inheritedCarriers(&d)
	return d
}

// identityCarriers is the single type-level ID-ness predicate (I-016): a type
// carries ID or IDREF when it, its base, its list item, or any union member
// does. Schema constraints and instance ID accounting both read it, so a
// value constraint or second ID use cannot bypass the run-time ID table.
type identityCarriers uint8

const (
	carriesID identityCarriers = 1 << iota
	carriesIDREF
)

// inheritedCarriers reads only direct dependencies: admission completes base,
// item, and member types before their dependents, so each already holds its
// own transitive result.
func (p *Program) inheritedCarriers(d *typeDef) identityCarriers {
	var c identityCarriers
	if base, ok := p.typeDef(d.base); ok {
		c |= base.carriers
	}
	if item, ok := p.typeDef(d.listItem); ok {
		c |= item.carriers
	}
	for _, member := range d.union {
		if m, ok := p.typeDef(member); ok {
			c |= m.carriers
		}
	}
	return c
}

func (p *Program) inheritedWhitespace(base TypeID, fallback WhitespaceMode) WhitespaceMode {
	if parent, ok := p.typeDef(base); ok {
		return parent.whitespace
	}
	return fallback
}

// compileFacets installs the effective facet program of id and returns the
// storage retained for entries inherited from its base. It evaluates all bound
// and enumeration literals of the type under one fresh construction work
// budget, and each literal starts its own pattern budget.
func (p *Program) compileFacets(id TypeID, source FacetSpec, limits EvaluationLimits) (uint64, error) {
	budget, err := newEvaluationBudget(limits)
	if err != nil {
		return 0, err
	}
	t := &p.types[id-BuiltinTypeCount]
	mask, missing := facetMask(source)
	own := newFacetProgram(source, mask)
	if presenceErr := validateFacetPresence(source, mask, missing); presenceErr != nil {
		return 0, presenceErr
	}
	if sourceErr := validateFacetSource(*t, source, own, missing); sourceErr != nil {
		return 0, sourceErr
	}
	if batchErr := p.compileFacetBatch(id, t, source, &own, &budget); batchErr != nil {
		return 0, batchErr
	}
	facets, inherited, err := p.inheritFacets(t, own)
	if err != nil {
		return 0, err
	}
	t.facets = facets
	if err := validateEffectiveFacetShape(t.facets); err != nil {
		return 0, facetFailure(err.Error())
	}
	prepareRawValuePlans(p, t)
	return inherited, nil
}

// inheritFacets returns the effective facet program of t and the storage
// retained for entries inherited from its base.
func (p *Program) inheritFacets(t *typeDef, own facetProgram) (facetProgram, uint64, error) {
	if t.base == NoType {
		return clipFacetSides(own), 0, nil
	}
	base, ok := p.typeDef(t.base)
	if !ok {
		return facetProgram{}, 0, ErrMetadata
	}
	facets, err := deriveFacetProgram(*t, *base, own)
	if err != nil {
		return facetProgram{}, 0, err
	}
	inherited, fits := inheritedFacetStorage(base.facets, own)
	if !fits {
		return facetProgram{}, 0, ErrStorageLimit
	}
	return facets, inherited, nil
}

func (p *Program) compileFacetBatch(id TypeID, t *typeDef, source FacetSpec, own *facetProgram, budget *evaluationBudget) error {
	if err := p.compileBounds(id, t, source, own, budget); err != nil {
		return err
	}
	return p.compileEnumeration(id, source, own, budget)
}

func newFacetProgram(source FacetSpec, mask FacetMask) facetProgram {
	return facetProgram{
		present:        mask,
		fixed:          source.Fixed,
		length:         source.Length,
		minLength:      source.MinLength,
		maxLength:      source.MaxLength,
		totalDigits:    source.TotalDigits,
		fractionDigits: source.FractionDigits,
		patterns:       clonePatterns(source.Patterns),
	}
}

func (p *Program) compileBounds(id TypeID, t *typeDef, source FacetSpec, own *facetProgram, budget *evaluationBudget) error {
	entries := []struct {
		src       BoundFacet
		lower     bool
		exclusive bool
	}{
		{src: source.MinInclusive, lower: true},
		{src: source.MinExclusive, lower: true, exclusive: true},
		{src: source.MaxInclusive},
		{src: source.MaxExclusive, exclusive: true},
	}
	for _, entry := range entries {
		if !entry.src.Present {
			continue
		}
		bound, err := p.compileBound(id, t, entry.src, budget)
		if err != nil {
			return err
		}
		bound.exclusive = entry.exclusive
		if entry.lower {
			own.lower = append(own.lower, bound)
		} else {
			own.upper = append(own.upper, bound)
		}
	}
	return nil
}

func (p *Program) compileBound(id TypeID, t *typeDef, source BoundFacet, budget *evaluationBudget) (boundValue, error) {
	literalType := source.Type
	if literalType == NoType {
		literalType = id
	}
	var v parsedValue
	budget.beginPatternValue()
	normalized, err := p.eval(literalType, source.Lexical, evalOptions{
		resolver:      source.Resolver,
		enforceFacets: false,
		work:          budget,
	}, &v)
	if err != nil {
		return boundValue{}, fmt.Errorf(msgBoundValue, source.Lexical, err)
	}
	if t.variety != Atomic || v.isList || v.atom.kind != t.primitive {
		return boundValue{}, fmt.Errorf(msgIncompatibleBound, source.Lexical)
	}
	return newBoundValue(v.atom, normalized)
}

func (p *Program) compileEnumeration(id TypeID, source FacetSpec, own *facetProgram, budget *evaluationBudget) error {
	if len(source.Enumeration) == 0 {
		return nil
	}
	group := make([]parsedValue, 0, len(source.Enumeration))
	for _, entry := range source.Enumeration {
		literalType := entry.Type
		if literalType == NoType {
			literalType = id
		}
		// Enumeration literals retain typed list items for value-space
		// comparison and canonical text for failure diagnostics. Their
		// projections are construction data, not validation results. The
		// containing type's facets are skipped until its effective program is
		// installed; evalUnion and evalListField still enforce child facets.
		var v parsedValue
		budget.beginPatternValue()
		_, err := p.eval(literalType, entry.Lexical, evalOptions{
			resolver:           entry.Resolver,
			needs:              NeedCanonical | NeedIdentity,
			retainAllListItems: true,
			enforceFacets:      false,
			work:               budget,
		}, &v)
		if err != nil {
			return fmt.Errorf(msgEnumerationValue, entry.Lexical, err)
		}
		group = append(group, v)
		if v.isList && v.count > own.enumItemLimit {
			own.enumItemLimit = v.count
		}
		own.enumBase64 = own.enumBase64 || parsedValueContainsBase64(&v)
	}
	own.enumGroups = append(own.enumGroups, newEnumerationGroup(group))
	return nil
}

func mergeFacetPrograms(base, own facetProgram) facetProgram {
	if own.present == 0 {
		return base
	}
	out := base
	out.length = overrideCardinality(base.length, own.length)
	out.minLength = overrideCardinality(base.minLength, own.minLength)
	out.maxLength = overrideCardinality(base.maxLength, own.maxLength)
	out.totalDigits = overrideCardinality(base.totalDigits, own.totalDigits)
	out.fractionDigits = overrideCardinality(base.fractionDigits, own.fractionDigits)
	out.present |= own.present
	out.fixed |= own.fixed
	out.lower = concatExact(base.lower, own.lower)
	out.upper = concatExact(base.upper, own.upper)
	out.enumGroups = concatExact(base.enumGroups, own.enumGroups)
	out.enumItemLimit = max(base.enumItemLimit, own.enumItemLimit)
	out.enumBase64 = base.enumBase64 || own.enumBase64
	out.patterns = concatExact(base.patterns, own.patterns)
	return out
}

// concatExact returns base when own is empty, so a restriction that adds
// nothing on a side shares its base's entries. Otherwise it returns a new
// slice of exactly len(base)+len(own) entries, so the capacity that
// inheritedFacetStorage charges is the capacity retained. Entries are never
// appended into base, whose backing array other types share.
func concatExact[T any](base, own []T) []T {
	if len(own) == 0 {
		return base
	}
	out := make([]T, len(base)+len(own))
	copy(out, base)
	copy(out[len(base):], own)
	return out
}

// clipFacetSides copies each retained side to exact length, since the
// appends that built them leave capacity beyond the length.
func clipFacetSides(f facetProgram) facetProgram {
	f.lower = concatExact(nil, f.lower)
	f.upper = concatExact(nil, f.upper)
	f.enumGroups = concatExact(nil, f.enumGroups)
	f.patterns = concatExact(nil, f.patterns)
	return f
}

const (
	boundValueBytes         = uint64(unsafe.Sizeof(boundValue{}))
	enumerationGroupBytes   = uint64(unsafe.Sizeof(enumerationGroup{}))
	patternGroupHeaderBytes = uint64(unsafe.Sizeof([]*Pattern(nil)))
)

// inheritedFacetStorage returns the storage that mergeFacetPrograms retains
// for entries copied from base: base's entries on every side where own adds
// some. Own entries are covered by the type's spec charge.
func inheritedFacetStorage(base, own facetProgram) (uint64, bool) {
	var estimate storageEstimate
	for _, side := range []struct {
		inherited, added int
		weight           uint64
	}{
		{len(base.lower), len(own.lower), boundValueBytes},
		{len(base.upper), len(own.upper), boundValueBytes},
		{len(base.enumGroups), len(own.enumGroups), enumerationGroupBytes},
		{len(base.patterns), len(own.patterns), patternGroupHeaderBytes},
	} {
		//nolint:gosec // side.inherited is a slice length and never negative
		if side.added != 0 && !estimate.addCount(uint64(side.inherited), side.weight) {
			return 0, false
		}
	}
	return estimate.total, true
}

func overrideCardinality(base, own CardinalityFacet) CardinalityFacet {
	if own.Present {
		return own
	}
	return base
}

func facetMask(f FacetSpec) (mask, missing FacetMask) {
	// whiteSpace is stored on TypeSpec rather than as a numeric value. A fixed
	// whiteSpace declaration therefore has no source value to infer presence
	// from, but its fixed bit still identifies the facet family.
	mask = f.Present | (f.Fixed & FacetWhiteSpace)
	var supplied FacetMask
	for _, entry := range []struct {
		flag    FacetMask
		present bool
	}{
		{FacetLength, f.Length.Present},
		{FacetMinLength, f.MinLength.Present},
		{FacetMaxLength, f.MaxLength.Present},
		{FacetTotalDigits, f.TotalDigits.Present},
		{FacetFractionDigits, f.FractionDigits.Present},
		{FacetMinInclusive, f.MinInclusive.Present},
		{FacetMaxInclusive, f.MaxInclusive.Present},
		{FacetMinExclusive, f.MinExclusive.Present},
		{FacetMaxExclusive, f.MaxExclusive.Present},
		{FacetEnumeration, len(f.Enumeration) != 0},
		{FacetPattern, len(f.Patterns) != 0},
	} {
		if entry.present {
			supplied |= entry.flag
		}
	}
	mask |= supplied
	return mask, mask &^ (supplied | FacetWhiteSpace)
}

func validateFacetPresence(f FacetSpec, mask, missing FacetMask) error {
	if f.Fixed&^mask != 0 || missing&(FacetEnumeration|FacetPattern) != 0 {
		return ErrMetadata
	}
	if !validPatternGroups(f.Patterns) || missing&orderedFacetMask != 0 {
		return ErrMetadata
	}
	return nil
}

func validPatternGroups(groups [][]*Pattern) bool {
	for _, group := range groups {
		if len(group) == 0 {
			return false
		}
		for _, pattern := range group {
			if pattern == nil {
				return false
			}
		}
	}
	return true
}

func validateFacetShape(spec typeDef, f facetProgram) error {
	if invalidBoundKinds(f) {
		return errors.New(msgBoundKindsConflict)
	}
	if message := facetVarietyError(spec, f); message != "" {
		return errors.New(message)
	}
	if f.totalDigits.Present && f.totalDigits.Value == 0 {
		return errors.New(msgTotalDigitsPositive)
	}
	if facetCardinalityViolation(f) != nil {
		return errors.New(msgFacetCardinality)
	}
	return nil
}

func invalidBoundKinds(f facetProgram) bool {
	return f.present&(FacetMinInclusive|FacetMinExclusive) == FacetMinInclusive|FacetMinExclusive || f.present&(FacetMaxInclusive|FacetMaxExclusive) == FacetMaxInclusive|FacetMaxExclusive
}

func facetVarietyError(spec typeDef, f facetProgram) string {
	unsupported := f.present &^ allowedFacetMask(spec.variety, spec.primitive)
	if unsupported&orderedFacetMask != 0 {
		return msgOrderedAtomicRequired
	}
	if unsupported&(FacetTotalDigits|FacetFractionDigits) != 0 {
		return msgAtomicDecimalRequired
	}
	if unsupported&lengthFacetMask != 0 && spec.variety == Atomic {
		return msgLengthCapableRequired
	}
	if unsupported&lengthFacetMask != 0 && spec.variety == Union {
		return msgUnionLengthForbidden
	}
	return ""
}

func validateEffectiveFacetShape(f facetProgram) error {
	for _, lower := range f.lower {
		for _, upper := range f.upper {
			if !validBoundPair(lower, upper) {
				return errors.New(msgInvalidOrderedBounds)
			}
		}
	}
	return nil
}

func validBoundPair(lower, upper boundValue) bool {
	relation, ok := compareAtomic(&lower.value, &upper.value)
	// The pair constraints require the order to relate the endpoints, so
	// incomparable endpoints are inconsistent, the reading for unordered
	// values that docs/spec/INTERPRETATIONS.md records.
	return ok && (relation == orderedFacetLess || relation == orderedFacetEqual && lower.exclusive == upper.exclusive)
}

func validateTypeSpecShape(spec TypeSpec) error {
	if !spec.Whitespace.valid() || spec.Variety > Union || spec.Builtin > builtinEntity {
		return ErrMetadata
	}
	if spec.Variety == Atomic && !validPrimitiveKind(spec.Primitive) {
		return ErrMetadata
	}
	return nil
}

func validVarietyRefs(spec TypeSpec) bool {
	if spec.Variety == List && spec.ListItem == NoType || spec.Variety == Union && len(spec.Union) == 0 {
		return false
	}
	if spec.Variety == Atomic && (spec.ListItem != NoType || len(spec.Union) != 0) {
		return false
	}
	if spec.Variety == List && len(spec.Union) != 0 {
		return false
	}
	return spec.Variety != Union || spec.ListItem == NoType
}

func clonePatterns(in [][]*Pattern) [][]*Pattern {
	out := make([][]*Pattern, len(in))
	for i := range in {
		out[i] = concatExact(nil, in[i])
	}
	return out
}
