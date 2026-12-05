package schema

import (
	"cmp"
	"math"
	"slices"
)

// IdentityConstraintIDs is an immutable ordered view of identity-constraint
// handles. Its backing slice is never exposed.
type IdentityConstraintIDs struct {
	values []IdentityConstraintID
}

func borrowedIdentityConstraintIDs(values []IdentityConstraintID) IdentityConstraintIDs {
	return IdentityConstraintIDs{values: values}
}

// Len returns the number of constraint handles.
func (r IdentityConstraintIDs) Len() int {
	return len(r.values)
}

// At returns the constraint handle at index.
func (r IdentityConstraintIDs) At(index int) (IdentityConstraintID, bool) {
	if index < 0 || index >= len(r.values) {
		return noIdentityConstraint, false
	}
	return r.values[index], true
}

// isSubsetOf reports whether every constraint handle in r occurs in base.
func (r IdentityConstraintIDs) isSubsetOf(base IdentityConstraintIDs) bool {
	for _, id := range r.values {
		if !slices.Contains(base.values, id) {
			return false
		}
	}
	return true
}

// IdentityPathProgramRead is the immutable execution projection of one
// selector or field path. It is built once with the published schema and
// shared by every validation session using that schema.
//
//nolint:recvcheck // BaseDepths avoids copying this immutable program on the hot validation path; accessors remain value reads.
type IdentityPathProgramRead struct {
	steps      []identityStep
	descendant bool
	// attributePath marks a field path that ends in an attribute. The dispatch
	// index holds its attribute name test.
	attributePath bool
}

func identitySelectorPathProgramRead(path identityPath) IdentityPathProgramRead {
	return IdentityPathProgramRead{
		steps:      slices.Clone(path.Steps),
		descendant: path.Descendant,
	}
}

func identityFieldPathProgramRead(path identityFieldPath) IdentityPathProgramRead {
	return IdentityPathProgramRead{
		steps:         slices.Clone(path.Steps),
		descendant:    path.Descendant,
		attributePath: path.Attr,
	}
}

// finalStep returns the terminal element step when the path has one.
func (p IdentityPathProgramRead) finalStep() (identityStep, bool) {
	if len(p.steps) == 0 {
		return identityStep{}, false
	}
	return p.steps[len(p.steps)-1], true
}

// selectsSelf reports whether the path selects the current node. It is
// derived from the path shape, so "." and "./." have one representation: a
// non-descendant path with no element steps and no attribute test.
func (p IdentityPathProgramRead) selectsSelf() bool {
	return !p.descendant && len(p.steps) == 0 && !p.attributePath
}

// BaseDepths returns the half-open range [from, to) of base depths from which
// the path of rt matches the element at currentDepth of namePath. A path
// matches from one depth, or with a ".//" prefix from that depth and every
// depth above it. The range is empty (from == to) when a name step fails or
// the element has fewer ancestors than the path has steps. BaseDepths is the
// only reading of the depth rule of selector and field paths.
func (p *IdentityPathProgramRead) BaseDepths(namePath []RuntimeName, currentDepth int) (from, to int) {
	deepest := currentDepth - len(p.steps)
	if deepest < 0 || currentDepth > len(namePath) {
		return 0, 0
	}
	for index, step := range p.steps {
		if !step.matches(namePath[deepest+index]) {
			return 0, 0
		}
	}
	if p.descendant {
		return 0, deepest + 1
	}
	return deepest, deepest + 1
}

// IdentityConstraintProgramRead is the immutable dispatch program for one
// identity constraint.
type IdentityConstraintProgramRead struct {
	selectors []IdentityPathProgramRead
	refer     IdentityConstraintID
	kind      IdentityKind
	// selectsSelf is derived from selectors at construction.
	selectsSelf bool
	fieldCount  int
}

// SelectsSelf reports whether any selector path selects the node that opened
// the constraint's scope.
func (p IdentityConstraintProgramRead) SelectsSelf() bool { return p.selectsSelf }

// Refer returns the referenced key for keyref constraints.
func (p IdentityConstraintProgramRead) Refer() IdentityConstraintID { return p.refer }

// Kind returns the identity constraint kind.
func (p IdentityConstraintProgramRead) Kind() IdentityKind { return p.kind }

// FieldCount returns the declared identity field count.
func (p IdentityConstraintProgramRead) FieldCount() int { return p.fieldCount }

// IdentitySelectorDispatchRead is one immutable selector dispatch candidate.
type IdentitySelectorDispatchRead struct {
	path       IdentityPathProgramRead
	constraint IdentityConstraintID
}

// Constraint returns the owning identity constraint.
func (r IdentitySelectorDispatchRead) Constraint() IdentityConstraintID { return r.constraint }

// Path returns the selector path program.
func (r IdentitySelectorDispatchRead) Path() IdentityPathProgramRead { return r.path }

// IdentitySelectorDispatchReads is an immutable selector candidate view.
type IdentitySelectorDispatchReads struct {
	values []IdentitySelectorDispatchRead
}

// Len returns the number of selector candidates.
func (r IdentitySelectorDispatchReads) Len() int { return len(r.values) }

// At returns a selector candidate by index.
func (r IdentitySelectorDispatchReads) At(index int) (IdentitySelectorDispatchRead, bool) {
	if index < 0 || index >= len(r.values) {
		return IdentitySelectorDispatchRead{}, false
	}
	return r.values[index], true
}

// IdentityFieldDispatchRead is one immutable field dispatch candidate: a field
// path of a constraint, held under the name test it ends in.
type IdentityFieldDispatchRead struct {
	path       IdentityPathProgramRead
	field      int
	constraint IdentityConstraintID
	// widestRun is the most candidates one constraint has under the name test
	// that holds the candidate. Every candidate of a name test carries it,
	// where a header for each name test would widen every entry of the index:
	// it fits the padding of the record on a 64-bit build and adds its four
	// bytes on a 32-bit one.
	widestRun uint32
}

// Constraint returns the owning identity constraint.
func (r IdentityFieldDispatchRead) Constraint() IdentityConstraintID { return r.constraint }

// Path returns the field path program.
func (r IdentityFieldDispatchRead) Path() IdentityPathProgramRead { return r.path }

// Field returns the declared field index.
func (r IdentityFieldDispatchRead) Field() int { return r.field }

// IdentityFieldDispatchReads is an immutable field candidate view. Its
// candidates are in ascending constraint order, those of a constraint in
// field order, and those of a field by ascending count of path steps: each
// path of a field matches an element from base depths at or below those the
// path before it matches from.
type IdentityFieldDispatchReads struct {
	values []IdentityFieldDispatchRead
}

// ForConstraint returns the candidates of constraint. It reads them where
// they start when the constraints of r up to constraint have consecutive IDs
// and the widest run of candidates each, as constraints declared together
// with one field under a name have, and searches r otherwise.
func (r IdentityFieldDispatchReads) ForConstraint(constraint IdentityConstraintID) IdentityFieldDispatchReads {
	start, found := 0, false
	if len(r.values) != 0 && constraint >= r.values[0].constraint {
		guess := uint64(constraint-r.values[0].constraint) * uint64(r.values[0].widestRun)
		if guess < uint64(len(r.values)) && r.values[guess].constraint == constraint &&
			(guess == 0 || r.values[guess-1].constraint != constraint) {
			//nolint:gosec // guess is less than the length of a slice.
			start, found = int(guess), true
		}
	}
	if !found {
		start, _ = slices.BinarySearchFunc(r.values, constraint, func(candidate IdentityFieldDispatchRead, target IdentityConstraintID) int {
			return cmp.Compare(candidate.constraint, target)
		})
	}
	end := start
	for end < len(r.values) && r.values[end].constraint == constraint {
		end++
	}
	return IdentityFieldDispatchReads{values: r.values[start:end]}
}

// WidestConstraintRun returns the most candidates one constraint has under
// the name test r was read from, which bounds what
// [IdentityFieldDispatchReads.ForConstraint] returns for any constraint. A
// view ForConstraint returned reports the run of its whole name test.
func (r IdentityFieldDispatchReads) WidestConstraintRun() int {
	if len(r.values) == 0 {
		return 0
	}
	return int(r.values[0].widestRun)
}

// Len returns the number of field candidates.
func (r IdentityFieldDispatchReads) Len() int { return len(r.values) }

// At returns a field candidate by index.
func (r IdentityFieldDispatchReads) At(index int) (IdentityFieldDispatchRead, bool) {
	if index < 0 || index >= len(r.values) {
		return IdentityFieldDispatchRead{}, false
	}
	return r.values[index], true
}

// identityDispatchIndex holds dispatch branches by the final name test of
// their path: a QName test under its name, prefix:* under the ID of its
// namespace, and * in any. No reader of the index reads a namespace name.
type identityDispatchIndex[B any] struct {
	exact     map[QName][]B
	namespace map[namespaceID][]B
	any       []B
}

// each calls visit with the branches of every name test of the index.
func (index *identityDispatchIndex[B]) each(visit func([]B)) {
	for _, branches := range index.exact {
		visit(branches)
	}
	for _, branches := range index.namespace {
		visit(branches)
	}
	visit(index.any)
}

func (index *identityDispatchIndex[B]) add(step identityStep, branch B) {
	if !step.Wildcard {
		if index.exact == nil {
			index.exact = make(map[QName][]B)
		}
		index.exact[step.Name] = append(index.exact[step.Name], branch)
		return
	}
	if !step.NamespaceSet {
		index.any = append(index.any, branch)
		return
	}
	if index.namespace == nil {
		index.namespace = make(map[namespaceID][]B)
	}
	index.namespace[step.Name.namespace] = append(index.namespace[step.Name.namespace], branch)
}

// IdentityDispatchRead is the immutable identity selector and field index
// derived while publishing a schema. Validation sessions retain only their
// active scope membership and scratch slices.
type IdentityDispatchRead struct {
	// programs holds, per constraint ID, the program of an owned constraint
	// or nil for a detached one.
	programs    []*IdentityConstraintProgramRead
	selectors   identityDispatchIndex[IdentitySelectorDispatchRead]
	elements    identityDispatchIndex[IdentityFieldDispatchRead]
	elementSelf []IdentityFieldDispatchRead
	// attributes holds attribute field paths by their attribute name test.
	attributes          identityDispatchIndex[IdentityFieldDispatchRead]
	attributeFieldSteps identityAttributeFieldSteps
}

// identityAttributeFieldSteps summarizes the element steps of every published
// attribute field path across all constraints. The zero value describes a
// schema without attribute field paths.
type identityAttributeFieldSteps struct {
	fewest     int  // fewest steps of any path
	mostDirect int  // most steps of any non-descendant path
	descendant bool // some path has a ".//" prefix
	present    bool
}

func (s *identityAttributeFieldSteps) include(path IdentityPathProgramRead) {
	steps := len(path.steps)
	if !s.present || steps < s.fewest {
		s.fewest = steps
	}
	s.present = true
	if path.descendant {
		s.descendant = true
		return
	}
	s.mostDirect = max(s.mostDirect, steps)
}

// AttributeFieldBaseDepths returns a half-open range [from, to) of base depths
// that contains every base depth from which some published attribute field
// path can match an attribute of an element at currentDepth. A base depth
// outside the range matches no attribute field path of any constraint. The
// range is schema-wide and ignores element names: a base depth inside it must
// still be checked with [IdentityPathProgramRead.BaseDepths].
//
// The result satisfies 0 <= from <= to <= currentDepth+1. It is empty
// (from == to) when no attribute field path can match at currentDepth. to is
// one past the highest base depth from which some path can match. from is the
// lowest such base depth when no path has a ".//" prefix and currentDepth is at
// least the most steps of any path; otherwise it may be lower.
//
// Rejected: an exact window over every distinct direct step count, because it
// narrows only at elements shallower than the deepest direct path or than
// every descendant path, and its search kept this call from inlining.
func (d IdentityDispatchRead) AttributeFieldBaseDepths(currentDepth int) (from, to int) {
	s := d.attributeFieldSteps
	if !s.present || currentDepth < s.fewest {
		return 0, 0
	}
	if !s.descendant {
		from = max(0, currentDepth-s.mostDirect)
	}
	return from, currentDepth - s.fewest + 1
}

// Program returns the immutable dispatch program for an identity constraint.
// It reports false for an invalid ID and for a detached constraint, which no
// scope evaluates and so has no program.
func (d IdentityDispatchRead) Program(id IdentityConstraintID) (IdentityConstraintProgramRead, bool) {
	if !validIdentityConstraintID(id, len(d.programs)) || d.programs[id] == nil {
		return IdentityConstraintProgramRead{}, false
	}
	return *d.programs[id], true
}

// SelectorExact returns selector candidates keyed by an interned name.
func (d IdentityDispatchRead) SelectorExact(name QName) IdentitySelectorDispatchReads {
	return IdentitySelectorDispatchReads{values: d.selectors.exact[name]}
}

// SelectorNamespace returns selector candidates whose final test is prefix:*
// for the namespace of name, the QName of a RuntimeName, known or not.
func (d IdentityDispatchRead) SelectorNamespace(name QName) IdentitySelectorDispatchReads {
	return IdentitySelectorDispatchReads{values: d.selectors.namespace[name.namespace]}
}

// SelectorAny returns selectors without a terminal name test.
func (d IdentityDispatchRead) SelectorAny() IdentitySelectorDispatchReads {
	return IdentitySelectorDispatchReads{values: d.selectors.any}
}

// ElementExact returns element field candidates keyed by an interned name.
func (d IdentityDispatchRead) ElementExact(name QName) IdentityFieldDispatchReads {
	return IdentityFieldDispatchReads{values: d.elements.exact[name]}
}

// ElementNamespace returns element field candidates whose final test is
// prefix:* for the namespace of name, the QName of a RuntimeName, known or
// not.
func (d IdentityDispatchRead) ElementNamespace(name QName) IdentityFieldDispatchReads {
	return IdentityFieldDispatchReads{values: d.elements.namespace[name.namespace]}
}

// ElementAny returns element field candidates without a terminal name test.
func (d IdentityDispatchRead) ElementAny() IdentityFieldDispatchReads {
	return IdentityFieldDispatchReads{values: d.elements.any}
}

// ElementSelf returns element field candidates matching the current node.
func (d IdentityDispatchRead) ElementSelf() IdentityFieldDispatchReads {
	return IdentityFieldDispatchReads{values: d.elementSelf}
}

// AttributeExact returns attribute field candidates whose attribute test is
// the interned name.
func (d IdentityDispatchRead) AttributeExact(name QName) IdentityFieldDispatchReads {
	return IdentityFieldDispatchReads{values: d.attributes.exact[name]}
}

// AttributeNamespace returns attribute field candidates whose attribute test
// is prefix:* for the namespace of name, the QName of a RuntimeName, known or
// not.
func (d IdentityDispatchRead) AttributeNamespace(name QName) IdentityFieldDispatchReads {
	return IdentityFieldDispatchReads{values: d.attributes.namespace[name.namespace]}
}

// AttributeAny returns attribute field candidates whose attribute test is *.
func (d IdentityDispatchRead) AttributeAny() IdentityFieldDispatchReads {
	return IdentityFieldDispatchReads{values: d.attributes.any}
}

// newIdentityDispatchRead publishes a program and dispatch branches for each
// owned constraint. A detached constraint keeps its ID, which a keyref refer
// and diagnostics name, but no scope ever opens it, so a program or branch
// for it would be retained and scanned without being evaluated.
func newIdentityDispatchRead(identities []identityConstraintSpec) IdentityDispatchRead {
	dispatch := IdentityDispatchRead{programs: make([]*IdentityConstraintProgramRead, len(identities))}
	owned := 0
	for _, identity := range identities {
		if !identity.Detached {
			owned++
		}
	}
	// Sized for every owned program, so appending never moves one that
	// dispatch.programs already points to.
	programs := make([]IdentityConstraintProgramRead, 0, owned)
	constraint := IdentityConstraintID(0)
	for i, identity := range identities {
		if !identity.Detached {
			programs = append(programs, newIdentityConstraintProgramRead(identity))
			program := &programs[len(programs)-1]
			dispatch.programs[i] = program
			addIdentitySelectorDispatchBranches(&dispatch, constraint, program.selectors)
			addIdentityFieldDispatchBranches(&dispatch, constraint, identity.Fields)
		}
		constraint++
	}
	sealIdentityFieldCandidates(dispatch.elementSelf)
	dispatch.elements.each(sealIdentityFieldCandidates)
	dispatch.attributes.each(sealIdentityFieldCandidates)
	return dispatch
}

// sealIdentityFieldCandidates gives the candidates of one name test the order
// and the widest run that [IdentityFieldDispatchReads] publishes. Constraints
// and their fields are added in ascending order, so the sort moves only the
// paths of one field.
func sealIdentityFieldCandidates(candidates []IdentityFieldDispatchRead) {
	slices.SortStableFunc(candidates, func(a, b IdentityFieldDispatchRead) int {
		return cmp.Or(
			cmp.Compare(a.constraint, b.constraint),
			cmp.Compare(a.field, b.field),
			cmp.Compare(len(a.path.steps), len(b.path.steps)),
		)
	})
	widest, run := 0, 0
	for index := range candidates {
		if index == 0 || candidates[index].constraint != candidates[index-1].constraint {
			run = 0
		}
		run++
		widest = max(widest, run)
	}
	// A run past the range of the record reads as the largest: the run only
	// prices a join, and a higher price selects the join by path.
	published := uint32(min(uint64(widest), math.MaxUint32))
	for index := range candidates {
		candidates[index].widestRun = published
	}
}

// addIdentitySelectorDispatchBranches indexes selector branches by their
// terminal step. A self branch matches only at its scope element, so it is
// not indexed: validation reads it from the constraint program of a scope
// opened at the current element.
func addIdentitySelectorDispatchBranches(d *IdentityDispatchRead, constraint IdentityConstraintID, paths []IdentityPathProgramRead) {
	for _, path := range paths {
		if path.selectsSelf() {
			continue
		}
		branch := IdentitySelectorDispatchRead{path: path, constraint: constraint}
		if step, ok := path.finalStep(); ok {
			d.selectors.add(step, branch)
		} else {
			d.selectors.any = append(d.selectors.any, branch)
		}
	}
}

// addIdentityFieldDispatchBranches indexes the field paths of constraint in
// field order. Constraints are added in ascending order;
// sealIdentityFieldCandidates orders the paths of each field.
func addIdentityFieldDispatchBranches(d *IdentityDispatchRead, constraint IdentityConstraintID, fields []identityField) {
	for fieldIndex, field := range fields {
		for _, path := range field.Paths {
			branch := IdentityFieldDispatchRead{path: identityFieldPathProgramRead(path), field: fieldIndex, constraint: constraint}
			if path.Attr {
				d.attributes.add(path.Attribute, branch)
				d.attributeFieldSteps.include(branch.path)
				continue
			}
			if step, ok := branch.path.finalStep(); ok {
				d.elements.add(step, branch)
			} else {
				d.elementSelf = append(d.elementSelf, branch)
			}
		}
	}
}

func newIdentityConstraintProgramRead(identity identityConstraintSpec) IdentityConstraintProgramRead {
	program := IdentityConstraintProgramRead{
		selectors:  newIdentitySelectorPathProgramReads(identity.Selector),
		refer:      identity.Refer,
		kind:       identity.Kind,
		fieldCount: len(identity.Fields),
	}
	program.selectsSelf = slices.ContainsFunc(program.selectors, IdentityPathProgramRead.selectsSelf)
	return program
}

func newIdentitySelectorPathProgramReads(paths []identityPath) []IdentityPathProgramRead {
	programs := make([]IdentityPathProgramRead, len(paths))
	for index, path := range paths {
		programs[index] = identitySelectorPathProgramRead(path)
	}
	return programs
}
