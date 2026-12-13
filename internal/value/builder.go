package value

import (
	"fmt"
	"slices"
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

func (b *Builder) mutable() bool {
	return b.program != nil && !b.program.sealed
}

// userTypeCapacity returns how many user types MaxTypes leaves beside the
// builtin records, and ErrLimit when the builtins alone exceed it.
func (b *Builder) userTypeCapacity() (uint64, error) {
	if b.maxTypes < uint32(BuiltinTypeCount) {
		return 0, ErrLimit
	}
	return uint64(b.maxTypes - uint32(BuiltinTypeCount)), nil
}

// Reserve allocates one user-type ID, stable until a Truncate at or below it.
// The slot remains incomplete until Complete succeeds; builtins occupy the
// fixed prefix below this ID. Reserve fails with ErrMetadata on a sealed
// builder.
func (b *Builder) Reserve() (TypeID, error) {
	if !b.mutable() {
		return NoType, ErrMetadata
	}
	capacity, err := b.userTypeCapacity()
	if err != nil {
		return NoType, err
	}
	if uint64(b.issued) >= capacity {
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
	capacity, err := b.userTypeCapacity()
	if err != nil {
		return err
	}
	if uint64(userTypes) > capacity {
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
	//nolint:gosec // additional is positive and at most capacity, below 1<<32, so the charge cannot overflow.
	charge := uint64(additional) * typeStorageBase
	if charge > b.maxStorage || b.storageUsed > b.maxStorage-charge {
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
// union members must already be committed, its list item must not be a list
// or a union with a list member, and this builder must have
// admitted each bound and enumeration literal against spec.Base, a bound for
// the facet that holds it; otherwise Complete returns ErrMetadata. Complete
// evaluates no text and runs no caller code. When it fails, the slot stays
// reserved, where it is unavailable to lookups and may be completed again, and
// no storage is charged.
func (b *Builder) Complete(id TypeID, spec TypeSpec) error {
	i, admitted, err := b.prepareType(id, spec)
	if err != nil {
		return err
	}
	charge, err := b.completeStorage(spec)
	if err != nil {
		return err
	}
	d := admitted.definition()
	if d.variety == Atomic && d.carriers == carriesID|carriesIDREF {
		return ErrMetadata
	}
	if err := compileFacets(&d, &admitted, b.program.namespaces); err != nil {
		return err
	}
	d.inputs = inputRequirements(&d, readsBorrowedText(&d, admitted.firstMember))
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

// prepareType returns the slot of reserved type id and spec with the types it
// names admitted.
func (b *Builder) prepareType(id TypeID, spec TypeSpec) (slot int, admitted admittedSpec, err error) {
	slot, err = b.reservedTypeIndex(id)
	if err != nil {
		return 0, admittedSpec{}, err
	}
	if !validTypeSpecForm(spec) || !validFacetSpec(spec.Facets) || !b.admittedLiterals(spec) {
		return 0, admittedSpec{}, ErrMetadata
	}
	admitted, err = b.admitCoreDependencies(spec)
	if err != nil {
		return 0, admittedSpec{}, err
	}
	return slot, admitted, nil
}

// constructionLimits returns the limits of every builder evaluation, all
// charged to the builder's aggregate pattern account.
func (b *Builder) constructionLimits() EvaluationLimits {
	return EvaluationLimits{Work: b.maxConstructionWork, PatternWork: b.maxPatternWork, PatternTotal: &b.patternTotal}
}

func (b *Builder) beginLiteral(base TypeID) (*typeDef, evaluationBudget, error) {
	if !b.mutable() {
		return nil, evaluationBudget{}, ErrMetadata
	}
	t, ok := b.program.typeDef(base)
	if !ok {
		return nil, evaluationBudget{}, ErrMetadata
	}
	budget, err := newEvaluationBudget(b.constructionLimits())
	return t, budget, err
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

// admitCoreDependencies looks up every type spec names, a form
// validTypeSpecForm admitted, and the list item and first union member a
// restriction takes from its base, and returns their definitions. It is the
// only step of Complete that looks up a type ID. Admit all core references
// before checking depth: a later malformed member takes metadata-error
// priority over an earlier deep member. A self reference fails as metadata
// because the slot is still reserved.
func (b *Builder) admitCoreDependencies(spec TypeSpec) (admittedSpec, error) {
	a := admittedSpec{spec: spec, base: &builtinDefinitions[AnySimpleTypeID]}
	var err error
	switch {
	case spec.ListItem != NoType:
		err = b.admitListItem(&a)
	case len(spec.Union) != 0:
		err = b.admitUnionMembers(&a)
	default:
		err = b.admitBase(&a)
	}
	if err != nil {
		return admittedSpec{}, err
	}
	if a.depth >= b.maxDepth {
		return admittedSpec{}, ErrDepthLimit
	}
	return a, nil
}

func (b *Builder) admitListItem(a *admittedSpec) error {
	item, depth, err := b.admitReference(a.spec.ListItem)
	if err != nil {
		return err
	}
	if item.holdsList {
		return ErrMetadata
	}
	a.item, a.depth = item, depth
	a.addConstituent(item)
	return nil
}

func (b *Builder) admitUnionMembers(a *admittedSpec) error {
	for _, member := range a.spec.Union {
		if member == NoType {
			return ErrMetadata
		}
		t, depth, err := b.admitReference(member)
		if err != nil {
			return err
		}
		if a.firstMember == nil {
			a.firstMember = t
		}
		a.depth = max(a.depth, depth)
		a.holdsList = a.holdsList || t.holdsList
		a.addConstituent(t)
	}
	return nil
}

// admitBase admits the base of a restriction, and the list item and first
// union member the restriction shares with it.
func (b *Builder) admitBase(a *admittedSpec) error {
	base, depth, err := b.admitReference(a.spec.Base)
	if err != nil {
		return err
	}
	a.base, a.depth = base, depth
	a.carriers, a.needsQName, a.holdsList = base.carriers, base.needsQName, base.holdsList
	if base.listItem != NoType {
		a.item = b.program.recordedTypeDef(base.listItem)
	}
	if len(base.union) != 0 {
		a.firstMember = b.program.recordedTypeDef(base.union[0])
	}
	return nil
}

// admitReference returns the definition of ref, a committed type, and the
// dependency depth a type naming it reaches.
func (b *Builder) admitReference(ref TypeID) (*typeDef, uint16, error) {
	if ref < BuiltinTypeCount {
		return &builtinDefinitions[ref], 0, nil
	}
	t, ok := b.program.typeDef(ref)
	if !ok {
		return nil, 0, ErrMetadata
	}
	// Visible depths are below maxDepth, so adding one fits uint16.
	return t, t.dependencyDepth + 1, nil
}

func (b *Builder) completeStorage(spec TypeSpec) (uint64, error) {
	storage, ok := typeSpecStorage(spec)
	if !ok || storage > b.maxStorage {
		return 0, ErrStorageLimit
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
	if _, err := b.userTypeCapacity(); err != nil {
		return nil, err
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
