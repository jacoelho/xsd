package value

import (
	"slices"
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

// TypeID indexes a simple type in a Program. IDs are stable within one
// program; they are not valid across programs.
type TypeID uint32

// NoType is the absent simple-type sentinel.
const NoType TypeID = ^TypeID(0)

// Variety identifies the shape of a simple type.
type Variety uint8

const (
	// Atomic identifies a simple type with one primitive value.
	Atomic Variety = iota
	// List identifies a whitespace-separated sequence of item values.
	List
	// Union identifies a choice among member value spaces.
	Union
	// varietyDiscarded marks a sealed type SealKeeping did not keep. No
	// TypeSpec can carry it, and every variety switch rejects it, so the
	// per-value type lookup needs no check of its own.
	varietyDiscarded
)

// WhitespaceMode is the XSD whiteSpace facet mode.
type WhitespaceMode uint8

const (
	// WhitespacePreserve retains XML whitespace during lexical normalization.
	WhitespacePreserve WhitespaceMode = iota
	// WhitespaceReplace maps XML whitespace characters to spaces.
	WhitespaceReplace
	// WhitespaceCollapse trims and coalesces XML whitespace runs.
	WhitespaceCollapse
)

func (m WhitespaceMode) valid() bool { return m <= WhitespaceCollapse }

// userTypeID returns the ID of the user type at index. Reserve admits index
// only below userTypeCapacity, maxTypes less the builtins, and maxTypes is a
// uint32 count, so the ID is below NoType.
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
	// holdsList reports that a value of the type can be a list: the type is
	// a list or a union with such a member. No list item holds a list, since
	// a list evaluates its items as atoms.
	holdsList bool
	// inputs is inputRequirements of the completed type, kept so sealed
	// lookups on every validated value do not recompute it.
	inputs InputRequirements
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

// recordedTypeDef returns the definition of id, a type the program recorded
// as the base, list item or union member of a type it holds, or the type under
// evaluation after a lookup admitted it. Complete commits a type only after the
// types it names, Truncate removes no type a remaining type names, and
// SealKeeping keeps every type a kept type names, so the definition exists and
// a miss is a corrupt program: an ID past the table panics on the index.
func (p *Program) recordedTypeDef(id TypeID) *typeDef {
	if id < BuiltinTypeCount {
		return &builtinDefinitions[id]
	}
	return &p.types[id-BuiltinTypeCount]
}

// admittedSpec is a TypeSpec whose types Complete admitted
// (admitCoreDependencies): it holds the definitions the completed type is
// built from, so the later steps of Complete read definitions and look up no
// type ID.
type admittedSpec struct {
	// base is the definition of spec.Base, or anySimpleType for a list or a
	// union.
	base *typeDef
	// item is the list item of the completed type, spec.ListItem or the item
	// of base, and nil when the type is not a list.
	item *typeDef
	// firstMember is the first union member of the completed type, of
	// spec.Union or of base, and nil when the type is not a union.
	firstMember *typeDef
	spec        TypeSpec
	// carriers and needsQName are what the completed type takes from its
	// base, list item or union members.
	carriers   identityCarriers
	needsQName bool
	holdsList  bool
	depth      uint16
}

// definition returns the definition the spec describes. A list or union is a
// restriction of anySimpleType that chooses its variety; any other
// restriction keeps the value structure of its base and shares its base's
// union members, which no type writes once it is committed. A restriction
// reads its base alone, never the members it shares.
func (a *admittedSpec) definition() typeDef {
	spec := a.spec
	var d typeDef
	switch {
	case spec.ListItem != NoType:
		d = typeDef{variety: List, primitive: primitiveString, whitespace: WhitespaceCollapse, base: AnySimpleTypeID, listItem: spec.ListItem}
	case len(spec.Union) != 0:
		d = typeDef{
			variety: Union, primitive: primitiveString, whitespace: WhitespaceCollapse,
			base: AnySimpleTypeID, listItem: NoType, union: slices.Clone(spec.Union),
		}
	default:
		base := a.base
		d = typeDef{
			variety: base.variety, primitive: base.primitive, whitespace: base.whitespace, builtin: base.builtin,
			base: spec.Base, listItem: base.listItem, union: base.union,
		}
	}
	d.carriers, d.needsQName, d.dependencyDepth = a.carriers, a.needsQName, a.depth
	d.holdsList = d.variety == List || a.holdsList
	if spec.Facets.Whitespace.Present {
		d.whitespace = spec.Facets.Whitespace.Mode
	}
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

// addConstituent gives a list or union what it takes from t, its item or a
// member: the identity t carries, and whether evaluating t needs a QName
// resolver. It reads only this direct dependency: admission completes item and
// member types before their dependents, so each already holds its own
// transitive result.
func (a *admittedSpec) addConstituent(t *typeDef) {
	a.carriers |= t.carriers
	a.needsQName = a.needsQName || t.needsQName
}
