package value

import (
	"fmt"
	"iter"
	"slices"
	"unsafe"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

// Pattern is the compiled XSD regular-expression implementation. Syntax and
// matching resource policy belong to internal/xsdregex; value owns only facet
// grouping and inheritance.
type Pattern = xsdregex.Pattern

// EnumerationLiteral is an enumeration facet value that a Builder admitted
// against a restriction base (Builder.AdmitEnumeration). Only Complete of a
// restriction of that base, on that builder, accepts it, in any number of
// restrictions. The zero value was admitted against nothing.
type EnumerationLiteral struct {
	// canonical is the literal's canonical text, except that it names the
	// namespace of a QName or NOTATION by reference (writeNameReference). It
	// is also the equality key of a text literal: a non-list string, anyURI
	// or base64Binary value.
	canonical string
	// longKey is enumerationKey's encoding of any other literal when it
	// does not fit shortKey.
	longKey      string
	admission    literalAdmission
	lexicalBytes int
	listItems    uint32
	// shortKey holds an encoding of at most enumerationInlineKeyBytes bytes,
	// shortKeyBytes of them, so admitting such a literal allocates no key.
	// newEnumerationGroup copies the short keys of a group into one string.
	shortKey       [enumerationInlineKeyBytes]byte
	shortKeyBytes  uint8
	textKind       primitiveKind
	text           bool
	containsBase64 bool
}

// enumerationInlineKeyBytes is the longest value key an EnumerationLiteral
// holds inline. It fits a decimal of 19 digits and a dateTime with a timezone
// and microseconds.
const enumerationInlineKeyBytes = 23

// valueKeyBytes returns the length of the value key of a literal that is not
// a text literal.
func (l *EnumerationLiteral) valueKeyBytes() int {
	return len(l.longKey) + int(l.shortKeyBytes)
}

// BoundLiteral is an ordered-bound facet value that a Builder admitted
// against a restriction base for one facet (Builder.AdmitBound). Only
// Complete of a restriction of that base, on that builder, accepts it, in any
// number of restrictions and only in the field of that facet. The zero value
// is an absent bound.
type BoundLiteral struct {
	// bound is the compiled bound, the record a completed type keeps as the
	// effective bound of that side (compileBounds). Nothing writes it after
	// admission, so every type that holds it shares it.
	bound        *boundValue
	admission    literalAdmission
	lexicalBytes int
	facet        FacetMask
}

// literalAdmission records which builder admitted a facet literal, against
// which base, and how many Truncate calls the builder had run: a later
// Truncate may have given the ID of a user base to another type.
type literalAdmission struct {
	builder     *Builder
	base        TypeID
	truncations uint32
}

// FacetSpec is the temporary source form of a type's facets. Patterns are the
// alternatives of the one pattern group a type declares: a value must match
// one of them, and one of each group its base chain declares. Complete does
// not retain the slice. Bounds and enumeration values are literals the
// builder admitted against the restriction base, so only a restriction can
// hold them.
type FacetSpec struct {
	Patterns       []*Pattern
	Enumeration    []EnumerationLiteral
	MinInclusive   BoundLiteral
	MaxExclusive   BoundLiteral
	MinExclusive   BoundLiteral
	MaxInclusive   BoundLiteral
	MinLength      CardinalityFacet
	FractionDigits CardinalityFacet
	TotalDigits    CardinalityFacet
	MaxLength      CardinalityFacet
	Length         CardinalityFacet
	Whitespace     WhitespaceFacet
	Fixed          FacetMask
}

// WhitespaceFacet is an optional whiteSpace facet.
type WhitespaceFacet struct {
	Mode    WhitespaceMode
	Present bool
}

// TypeSpec defines one simple type for Builder.Complete in exactly one of
// three forms: a restriction of Base, a list of ListItem, or a union of
// Union. The type fields of the other forms are NoType and Union is empty. A
// restriction takes its variety, primitive, builtin kind, list item, union
// members and whitespace from its base; Facets constrain the defined type in
// every form.
type TypeSpec struct {
	Union    []TypeID
	Facets   FacetSpec
	Base     TypeID
	ListItem TypeID
}

// BuilderOptions bounds construction. Zero fields use package defaults.
// MaxTypes includes the fixed builtin records.
type BuilderOptions struct {
	// MaxDepth bounds the dependency depth of a type: the number of user
	// types on the longest chain below it through base, list item and union
	// members. Complete returns ErrDepthLimit for a type whose depth reaches it.
	// Evaluation of a committed type therefore nests at most MaxDepth user
	// types and two builtin types below them, a list and its item, and checks
	// no depth of its own.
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
// after SealKeeping; no source specs, resolver closures or matcher storage
// enter Program.
//
// The base, list item and union members of a committed type are committed
// types, and those references form no cycle: Complete commits a type only
// after the types it names, and Truncate removes no type a remaining type
// names.
type Builder struct {
	program *Program
	// scratch is the matcher storage of every evaluation the builder runs, so
	// a literal allocates none of its own. It is nil until Complete commits a
	// type that declares a pattern: a pattern reaches an evaluation only
	// through the facets of a committed type, and builtins declare none.
	scratch *Scratch
	// forwardReferrer[i] is the lowest ID among the committed types below
	// user type i that name it as base, list item or union member, or NoType,
	// which is above every ID. A type above i that names it is removed with
	// it, so only these can outlive a Truncate of i.
	forwardReferrer []TypeID
	// patternTotal is the only compile-time pattern account; every literal
	// evaluation is charged to it.
	patternTotal        PatternAccount
	maxStorage          uint64
	storageUsed         uint64
	maxConstructionWork uint64
	maxPatternWork      uint64
	prepaidSlots        int
	// issued counts every user-type ID Reserve has issued, including IDs
	// Truncate removed, so removal never raises the MaxTypes headroom.
	issued      uint32
	maxTypes    uint32
	truncations uint32
	maxDepth    uint16
}

func (b *Builder) mutable() bool {
	return b != nil && b.program != nil && !b.program.sealed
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
		program:             &Program{},
		maxDepth:            depth,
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
// builder.
func (b *Builder) Reserve() (TypeID, error) {
	if !b.mutable() {
		return NoType, ErrMetadata
	}
	if uint64(BuiltinTypeCount)+uint64(b.issued)+1 > uint64(b.maxTypes) {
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
// still count against MaxTypes. Every literal admitted against a user type
// before a Truncate is refused by Complete after it. Truncate fails with
// ErrMetadata on a sealed builder, when next is a builtin ID or past the user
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
	b.truncations++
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

// referencesOnlyBelow reports whether t's base, list item and declared union
// members are all builtins, NoType or user types below next.
func (t *typeDef) referencesOnlyBelow(next TypeID) bool {
	below := func(id TypeID) bool { return id == NoType || id < next }
	if !below(t.base) || !below(t.listItem) {
		return false
	}
	for _, member := range t.declaredMembers() {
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
	if !b.mutable() || userTypes < 0 || uint64(b.issued) != uint64(len(b.program.types)) {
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
// union members must already be committed, and this builder must have
// admitted each bound and enumeration literal against spec.Base, a bound for
// the facet that holds it; otherwise Complete returns ErrMetadata. Complete
// evaluates no text and runs no caller code. When it fails, the slot stays
// reserved, where it is unavailable to lookups and may be completed again, and
// no storage is charged.
func (b *Builder) Complete(id TypeID, spec TypeSpec) error {
	i, depth, err := b.prepareType(id, spec)
	if err != nil {
		return err
	}
	charge, err := b.completeStorage(spec)
	if err != nil {
		return err
	}
	d, ok := b.program.normalize(spec)
	if !ok {
		return ErrMetadata
	}
	if d.variety == Atomic && d.carriers == carriesID|carriesIDREF {
		return ErrMetadata
	}
	d.dependencyDepth = depth
	if err := b.program.compileFacets(&d, spec.Facets); err != nil {
		return err
	}
	d.inputs = inputRequirements(&d, b.program.readsBorrowedText(&d))
	if len(spec.Facets.Patterns) != 0 && b.scratch == nil {
		b.scratch = new(Scratch)
	}
	b.program.types[i] = d
	b.program.complete[i] = completionCommitted
	b.storageUsed += charge
	b.recordForwardReferences(id, &b.program.types[i])
	return nil
}

// declaredMembers returns the union members t names itself, those of a union
// definition. A restriction of a union shares the members of its base and
// depends on them through it: where the base and each type's declared
// members are below an ID, or kept, so are the restriction's members.
func (t *typeDef) declaredMembers() []TypeID {
	if t.base != AnySimpleTypeID {
		return nil
	}
	return t.union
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
	for _, member := range t.declaredMembers() {
		record(member)
	}
}

// prepareType returns the slot of reserved type id and the dependency depth
// of spec.
func (b *Builder) prepareType(id TypeID, spec TypeSpec) (slot int, depth uint16, err error) {
	slot, err = b.reservedTypeIndex(id)
	if err != nil {
		return 0, 0, err
	}
	if !validTypeSpecForm(spec) || !validFacetSpec(spec.Facets) || !b.admittedLiterals(spec) {
		return 0, 0, ErrMetadata
	}
	depth, err = b.admitCoreDependencies(spec)
	if err != nil {
		return 0, 0, err
	}
	return slot, depth, nil
}

// admission returns the record of a literal that b admits against base.
func (b *Builder) admission(base TypeID) literalAdmission {
	return literalAdmission{builder: b, base: base, truncations: b.truncations}
}

// admitted reports whether a is an admission by b against base that still
// names the type it was admitted against.
func (b *Builder) admitted(a literalAdmission, base TypeID) bool {
	return a.builder == b && a.base == base && (base < BuiltinTypeCount || a.truncations == b.truncations)
}

// admittedLiterals reports whether b admitted every literal of spec against
// spec.Base, each bound for the facet that holds it.
func (b *Builder) admittedLiterals(spec TypeSpec) bool {
	for _, bound := range spec.Facets.bounds() {
		if bound.literal.bound != nil && (bound.literal.facet != bound.facet || !b.admitted(bound.literal.admission, spec.Base)) {
			return false
		}
	}
	for i := range spec.Facets.Enumeration {
		if !b.admitted(spec.Facets.Enumeration[i].admission, spec.Base) {
			return false
		}
	}
	return true
}

// facetBound is one bound field of a FacetSpec with the facet it declares.
type facetBound struct {
	literal BoundLiteral
	facet   FacetMask
}

// bounds returns the four bound fields of f, lower bounds first.
func (f *FacetSpec) bounds() [4]facetBound {
	return [4]facetBound{
		{literal: f.MinInclusive, facet: FacetMinInclusive},
		{literal: f.MinExclusive, facet: FacetMinExclusive},
		{literal: f.MaxInclusive, facet: FacetMaxInclusive},
		{literal: f.MaxExclusive, facet: FacetMaxExclusive},
	}
}

// constructionLimits returns the limits of every builder evaluation, all
// charged to the builder's aggregate pattern account.
func (b *Builder) constructionLimits() EvaluationLimits {
	return EvaluationLimits{Work: b.maxConstructionWork, PatternWork: b.maxPatternWork, PatternTotal: &b.patternTotal}
}

// literalBudget returns the budget of one literal evaluation on an unsealed
// builder.
func (b *Builder) literalBudget() (evaluationBudget, error) {
	if !b.mutable() {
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
// fails as metadata because the slot is still reserved.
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
	if depth >= b.maxDepth {
		return 0, ErrDepthLimit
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
// SealKeeping fails without consuming the builder while any slot is reserved
// (naming the slot), when keep does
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

// keepsDependencies reports whether keep keeps the base, list item and
// declared union members of t. Builtins and NoType are always kept.
func keepsDependencies(t *typeDef, keep []bool) bool {
	kept := func(id TypeID) bool {
		index, user := userTypeIndex(id, len(keep))
		return id < BuiltinTypeCount || id == NoType || user && keep[index]
	}
	if !kept(t.base) || !kept(t.listItem) {
		return false
	}
	for _, member := range t.declaredMembers() {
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

// completionState exists only during construction; SealKeeping drops the table once
// every slot is committed. Reserved slots are invisible to lookups.
type completionState uint8

const (
	completionReserved completionState = iota
	completionCommitted
)

// Program is immutable after construction. It stores normalized user records;
// builtin records are returned by pure builtinTypeDef lookups.
type Program struct {
	// namespaces is nil until an enumeration literal is admitted against a
	// type that can hold a QName or NOTATION.
	namespaces *namespaceTable
	types      []typeDef
	complete   []completionState
	sealed     bool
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

// typeSpecStorage estimates the storage of the type spec defines: its slot
// and what it declares. What it inherits it shares with its base, the union
// members of a restricted union included.
func typeSpecStorage(spec TypeSpec) (uint64, bool) {
	// This is a conservative admission estimate for copied source metadata and
	// the immutable facet records produced by SealKeeping. It charges bound
	// text twice because both source and sealed records may retain it during
	// construction.
	estimate := storageEstimate{total: typeStorageBase}
	if !estimate.addCount(uint64(len(spec.Union)), 4) {
		return 0, false
	}
	if !estimate.addLiterals(spec.Facets.Enumeration) {
		return 0, false
	}
	for _, bound := range spec.Facets.bounds() {
		if bound.literal.bound == nil {
			continue
		}
		//nolint:gosec // lexicalBytes is a string length and never negative
		if !estimate.add(boundValueBytes) || !estimate.addCount(uint64(bound.literal.lexicalBytes), 2) {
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

// enumerationLiteralBytes is the fixed charge of one enumeration literal. It
// covers the literal's record, its index entry (a key slot and a control
// byte, at most 40 bytes at the 7/16 load a table sized by doubling can
// have), the prefix of a text literal's key in a value-keyed group and the
// allocator's rounding of its strings.
const enumerationLiteralBytes = uint64(96)

// addLiterals charges each literal enumerationLiteralBytes, its text and its
// key. The text is the longer of the lexical and the canonical form, because
// canonical text can share the lexical's storage; a text literal's key is its
// text once more when its group is value-keyed.
func (e *storageEstimate) addLiterals(literals []EnumerationLiteral) bool {
	for i := range literals {
		literal := &literals[i]
		key := literal.valueKeyBytes()
		if literal.text {
			key = len(literal.canonical)
		}
		if !e.add(enumerationLiteralBytes) || !e.add(uint64(max(literal.lexicalBytes, len(literal.canonical)))) || !e.add(uint64(key)) {
			return false
		}
	}
	return true
}

// addPatterns charges what a type keeps of the pattern group it declares: one
// patternGroup and one reference a pattern (patternGroup.restrictedBy). A
// compiled pattern's own bytes belong to whoever compiled it and are not
// charged here.
func (e *storageEstimate) addPatterns(alternatives []*Pattern) bool {
	return len(alternatives) == 0 || e.add(patternGroupBytes) && e.addCount(uint64(len(alternatives)), patternReferenceBytes)
}

type typeDef struct {
	union           []TypeID
	facets          facetProgram
	base            TypeID
	listItem        TypeID
	variety         Variety
	primitive       primitiveKind
	whitespace      WhitespaceMode
	builtin         builtinKind
	carriers        identityCarriers
	dependencyDepth uint16
	needsQName      bool
	// inputs is inputRequirements of the completed type, kept so sealed
	// lookups on every validated value do not recompute it.
	inputs InputRequirements
}

type facetProgram struct {
	// enumeration is the group of the nearest step that declares an
	// enumeration, or nil; enumItemLimit and enumBase64 describe its literals.
	// Rejected: holding the group by value, which saves its allocation but
	// makes every type of a program 32 bytes larger, the builtins included.
	enumeration *enumerationGroup
	// patterns is the last pattern group a value must match, or nil.
	patterns       *patternGroup
	lower          sideBounds
	upper          sideBounds
	raw            rawEvaluationKind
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

// sideBounds holds the bounds a type has on one side of its range, lower or
// upper: of each kind, inclusive and exclusive, the bound declared nearest
// the type along its restriction chain. Each is the record of the step that
// declared it, shared by every type that inherits it.
type sideBounds struct {
	// effective is the bound declared nearest the type, and the only bound a
	// value is ordered against. Builder.AdmitBound admits a bound literal as
	// a value of the base it restricts, or as a restatement of the base's
	// exclusive bound of its facet, so the order being transitive puts every
	// value within effective within each bound declared before it. That holds
	// for xs:time too: its restriction clause orders bounds by un-wrapped
	// time (compareDerivationBounds), but admission orders the literal as a
	// value.
	effective *boundValue
	// superseded is the nearest bound of the other kind when a step before
	// the one declaring effective declared it. Restriction derivation reads
	// it, because a fixed facet and a restated exclusive bound name the
	// bound of one kind (ofKind).
	superseded *boundValue
}

// ofKind returns the inclusive or the exclusive bound of the side, or nil.
//
//nolint:revive // Exclusivity is the kind of bound this lookup seeks.
func (s sideBounds) ofKind(exclusive bool) *boundValue {
	for _, bound := range s.declared() {
		if bound != nil && bound.exclusive == exclusive {
			return bound
		}
	}
	return nil
}

// declared returns the bounds of the side, nearest first; either may be nil.
func (s sideBounds) declared() [2]*boundValue {
	return [2]*boundValue{s.effective, s.superseded}
}

// restrictedBy returns the side of a type that restricts a type with side s
// and declares own, which may be nil. The bound of own's kind that s holds is
// dropped. own restricts it (validateDeclaredOrderedRestriction) and
// restriction is transitive, so a later step restricts it by restricting own,
// and a lookup by kind finds own, the nearer of the two.
func (s sideBounds) restrictedBy(own *boundValue) sideBounds {
	if own == nil {
		return s
	}
	if s.effective != nil && s.effective.exclusive != own.exclusive {
		return sideBounds{effective: own, superseded: s.effective}
	}
	return sideBounds{effective: own, superseded: s.superseded}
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

// normalize returns the definition spec describes. A list or union is a
// restriction of anySimpleType that chooses its variety; any other
// restriction keeps the value structure of its base and shares its base's
// union members, which no type writes once it is committed. A restriction
// reads its base alone, never the members it shares.
func (p *Program) normalize(spec TypeSpec) (typeDef, bool) {
	var d typeDef
	switch {
	case spec.ListItem != NoType:
		d = typeDef{variety: List, primitive: primitiveString, whitespace: WhitespaceCollapse, base: AnySimpleTypeID, listItem: spec.ListItem}
		d.carriers, d.needsQName = p.constituentFacts(spec.ListItem)
	case len(spec.Union) != 0:
		d = typeDef{
			variety: Union, primitive: primitiveString, whitespace: WhitespaceCollapse,
			base: AnySimpleTypeID, listItem: NoType, union: slices.Clone(spec.Union),
		}
		d.carriers, d.needsQName = p.constituentFacts(spec.Union...)
	default:
		base, ok := p.typeDef(spec.Base)
		if !ok {
			return typeDef{}, false
		}
		d = typeDef{
			variety: base.variety, primitive: base.primitive, whitespace: base.whitespace, builtin: base.builtin,
			base: spec.Base, listItem: base.listItem, union: base.union,
			carriers: base.carriers, needsQName: base.needsQName,
		}
	}
	if spec.Facets.Whitespace.Present {
		d.whitespace = spec.Facets.Whitespace.Mode
	}
	return d, true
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

// constituentFacts returns what a list or union takes from the item or member
// types it is built from: the identity it carries, and whether evaluating it
// needs a QName resolver. It reads only these direct dependencies: admission
// completes item and member types before their dependents, so each already
// holds its own transitive result.
func (p *Program) constituentFacts(constituents ...TypeID) (carriers identityCarriers, needsQName bool) {
	for _, id := range constituents {
		if t, ok := p.typeDef(id); ok {
			carriers |= t.carriers
			needsQName = needsQName || t.needsQName
		}
	}
	return carriers, needsQName
}

// compileFacets installs the effective facet program of t, the type being
// completed. A type shares with its base every facet entry it inherits, so
// its spec charge (typeSpecStorage) covers what it retains.
func (p *Program) compileFacets(t *typeDef, source FacetSpec) error {
	declared := declaredFacets(source)
	own := newFacetProgram(source, declared)
	if sourceErr := validateFacetSource(*t, source, declared, own); sourceErr != nil {
		return sourceErr
	}
	compileBounds(source, &own)
	compileEnumeration(source, &own, p.namespaces)
	base, ok := p.typeDef(t.base)
	if !ok {
		return ErrMetadata
	}
	facets, err := deriveFacetProgram(*t, *base, own)
	if err != nil {
		return err
	}
	facets.patterns = base.facets.patterns.restrictedBy(source.Patterns)
	t.facets = facets
	prepareRawValuePlans(p, t)
	return nil
}

// newFacetProgram starts the facet program of the declared facets. The
// whitespace mode lives on the type, so the program's presence mask leaves
// whiteSpace out and a type constrained only by whitespace has no facets to
// check.
func newFacetProgram(source FacetSpec, declared FacetMask) facetProgram {
	return facetProgram{
		present:        declared &^ FacetWhiteSpace,
		fixed:          source.Fixed,
		length:         source.Length,
		minLength:      source.MinLength,
		maxLength:      source.MaxLength,
		totalDigits:    source.TotalDigits,
		fractionDigits: source.FractionDigits,
	}
}

// compileBounds takes the bounds of source as the bounds a type declares. A
// restriction step declares at most one bound of each side
// (invalidBoundKinds).
func compileBounds(source FacetSpec, own *facetProgram) {
	for _, entry := range source.bounds() {
		if entry.literal.bound == nil {
			continue
		}
		if entry.facet&(FacetMinInclusive|FacetMinExclusive) != 0 {
			own.lower.effective = entry.literal.bound
		} else {
			own.upper.effective = entry.literal.bound
		}
	}
}

// compileEnumeration retains the admitted literals of source as one group.
func compileEnumeration(source FacetSpec, own *facetProgram, namespaces *namespaceTable) {
	if len(source.Enumeration) == 0 {
		return
	}
	for i := range source.Enumeration {
		literal := &source.Enumeration[i]
		own.enumItemLimit = max(own.enumItemLimit, literal.listItems)
		own.enumBase64 = own.enumBase64 || literal.containsBase64
	}
	own.enumeration = newEnumerationGroup(source.Enumeration, namespaces)
}

func mergeFacetPrograms(base, own facetProgram) facetProgram {
	if own.present == 0 && own.fixed == 0 {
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
	out.lower = base.lower.restrictedBy(own.lower.effective)
	out.upper = base.upper.restrictedBy(own.upper.effective)
	if own.enumeration != nil {
		out.enumeration, out.enumItemLimit, out.enumBase64 = own.enumeration, own.enumItemLimit, own.enumBase64
	}
	return out
}

const (
	boundValueBytes       = uint64(unsafe.Sizeof(boundValue{}))
	patternGroupBytes     = uint64(unsafe.Sizeof(patternGroup{}))
	patternReferenceBytes = uint64(unsafe.Sizeof((*Pattern)(nil)))
)

// patternGroup is one group of alternative patterns that a value must match
// and the group before it: a restriction adds its group to its base's by
// naming them, so every type derived from a base shares the base's groups. A
// type declares at most one group (FacetSpec.Patterns), so a type's groups
// number at most the user types on its base chain. A group is not written
// once a type holds it.
type patternGroup struct {
	inherited    *patternGroup
	alternatives []*Pattern
}

// restrictedBy returns the groups ending at g followed by the group of
// alternatives a restriction declares, or g when it declares none. The group
// holds a copy of alternatives without spare capacity.
func (g *patternGroup) restrictedBy(alternatives []*Pattern) *patternGroup {
	if len(alternatives) == 0 {
		return g
	}
	group := &patternGroup{inherited: g, alternatives: make([]*Pattern, len(alternatives))}
	copy(group.alternatives, alternatives)
	return group
}

// baseFirst yields the alternatives of each group ending at g in the order a
// value is matched against them: a base's groups before those a restriction
// adds.
func (g *patternGroup) baseFirst() iter.Seq[[]*Pattern] {
	return func(yield func([]*Pattern) bool) { g.yieldBaseFirst(yield) }
}

func (g *patternGroup) yieldBaseFirst(yield func([]*Pattern) bool) bool {
	return g == nil || g.inherited.yieldBaseFirst(yield) && yield(g.alternatives)
}

func overrideCardinality(base, own CardinalityFacet) CardinalityFacet {
	if own.Present {
		return own
	}
	return base
}

// declaredFacets returns the facets f declares.
func declaredFacets(f FacetSpec) FacetMask {
	var declared FacetMask
	for _, entry := range []struct {
		flag    FacetMask
		present bool
	}{
		{FacetLength, f.Length.Present},
		{FacetMinLength, f.MinLength.Present},
		{FacetMaxLength, f.MaxLength.Present},
		{FacetTotalDigits, f.TotalDigits.Present},
		{FacetFractionDigits, f.FractionDigits.Present},
		{FacetMinInclusive, f.MinInclusive.bound != nil},
		{FacetMaxInclusive, f.MaxInclusive.bound != nil},
		{FacetMinExclusive, f.MinExclusive.bound != nil},
		{FacetMaxExclusive, f.MaxExclusive.bound != nil},
		{FacetEnumeration, len(f.Enumeration) != 0},
		{FacetPattern, len(f.Patterns) != 0},
		{FacetWhiteSpace, f.Whitespace.Present},
	} {
		if entry.present {
			declared |= entry.flag
		}
	}
	return declared
}

func validFacetSpec(f FacetSpec) bool {
	return f.Fixed&^declaredFacets(f) == 0 && !slices.Contains(f.Patterns, nil) && (!f.Whitespace.Present || f.Whitespace.Mode.valid())
}

func validateFacetShape(spec typeDef, f facetProgram) error {
	if invalidBoundKinds(f) {
		return errBoundKindsConflict
	}
	if err := facetVarietyError(spec, f); err != nil {
		return err
	}
	if f.totalDigits.Present && f.totalDigits.Value == 0 {
		return errTotalDigitsPositive
	}
	if facetCardinalityViolation(f) != nil {
		return errFacetCardinality
	}
	return nil
}

func invalidBoundKinds(f facetProgram) bool {
	return f.present&(FacetMinInclusive|FacetMinExclusive) == FacetMinInclusive|FacetMinExclusive || f.present&(FacetMaxInclusive|FacetMaxExclusive) == FacetMaxInclusive|FacetMaxExclusive
}

func facetVarietyError(spec typeDef, f facetProgram) error {
	unsupported := f.present &^ allowedFacetMask(spec.variety, spec.primitive)
	if unsupported&orderedFacetMask != 0 {
		return errOrderedAtomicRequired
	}
	if unsupported&(FacetTotalDigits|FacetFractionDigits) != 0 {
		return errAtomicDecimalRequired
	}
	if unsupported&lengthFacetMask != 0 && spec.variety == Atomic {
		return errLengthCapableRequired
	}
	if unsupported&lengthFacetMask != 0 && spec.variety == Union {
		return errUnionLengthForbidden
	}
	return nil
}

// validTypeSpecForm reports whether spec has exactly one of its three forms.
func validTypeSpecForm(spec TypeSpec) bool {
	forms := 0
	if spec.Base != NoType {
		forms++
	}
	if spec.ListItem != NoType {
		forms++
	}
	if len(spec.Union) != 0 {
		forms++
	}
	return forms == 1
}
