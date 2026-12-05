package schema

type elementReadFlags uint8

const (
	elementReadAbstract elementReadFlags = 1 << iota
	elementReadNillable
)

type elementReadMeta struct {
	typ           TypeID
	identityStart uint32
	identityCount uint32
	constraint    int
	block         DerivationMask
	flags         elementReadFlags
}

// elementReadTable is the sole published owner of element declaration facts.
// Names stay columnar because content-model matching reads them without the
// colder start, identity, and value-constraint metadata.
//
// Rejected: an additional element-value slice projection, because publication
// and validation already read this table; tests observe published reads and
// corrupt this table directly instead of preserving a second representation.
type elementReadTable struct {
	names       []QName
	meta        []elementReadMeta
	identities  []IdentityConstraintID
	constraints []ElementValueConstraint
}

// newElementReadTable publishes the declarations of decls that have a
// published ID, each at that ID. An unreached declaration is not published:
// no instance element is assessed against it.
func newElementReadTable(decls []elementDecl, published publishedElements) elementReadTable {
	identityCount, constraintCount := elementReadStorageCounts(decls, published)
	table := elementReadTable{
		names:       make([]QName, published.count),
		meta:        make([]elementReadMeta, published.count),
		identities:  make([]IdentityConstraintID, 0, identityCount),
		constraints: make([]ElementValueConstraint, 0, constraintCount),
	}
	for i := range decls {
		if id, ok := published.id(ElementID(i)); ok { // #nosec G115 -- decls is an element-declaration table.
			table.addDeclaration(int(id), decls[i])
		}
	}
	return table
}

func elementReadStorageCounts(decls []elementDecl, published publishedElements) (identityCount, constraintCount int) {
	for i := range decls {
		if _, ok := published.id(ElementID(i)); !ok { // #nosec G115 -- decls is an element-declaration table.
			continue
		}
		identityCount += len(decls[i].Identity)
		if decls[i].ValueConstraint != nil {
			constraintCount++
		}
	}
	return identityCount, constraintCount
}

func (t *elementReadTable) addDeclaration(index int, decl elementDecl) {
	t.names[index] = decl.Name
	meta := elementReadMeta{
		typ:           decl.Type,
		block:         decl.Block,
		identityStart: uint32(len(t.identities)),  // #nosec G115 -- each identity constraint has one owner (validateIdentityConstraintOwnership), so identities is no longer than the uint32-indexed identity table.
		identityCount: uint32(len(decl.Identity)), // #nosec G115 -- as identityStart.
		constraint:    -1,
		flags:         elementFlags(decl),
	}
	t.identities = append(t.identities, decl.Identity...)
	meta.constraint = t.addValueConstraint(decl)
	t.meta[index] = meta
}

func elementFlags(decl elementDecl) elementReadFlags {
	var flags elementReadFlags
	if decl.Abstract {
		flags |= elementReadAbstract
	}
	if decl.Nillable {
		flags |= elementReadNillable
	}
	return flags
}

func (t *elementReadTable) addValueConstraint(decl elementDecl) int {
	value, ok := newValueConstraintReadFromConstraint(decl.ValueConstraint)
	if !ok {
		return -1
	}
	t.constraints = append(t.constraints, ElementValueConstraint{value: value, owner: decl.Type, fixed: decl.ValueConstraint.Fixed})
	return len(t.constraints) - 1
}

func (t *elementReadTable) name(id ElementID) (QName, bool) {
	if !validElementID(id, len(t.names)) {
		return QName{}, false
	}
	return t.names[id], true
}

func (t *elementReadTable) start(id ElementID) (ElementStartInfo, bool) {
	if !validElementID(id, len(t.meta)) {
		return ElementStartInfo{}, false
	}
	constraint, valid := t.valueConstraint(id)
	if !valid {
		return ElementStartInfo{}, false
	}
	meta := t.meta[id]
	return ElementStartInfo{
		typ:        meta.typ,
		constraint: constraint,
		Block:      meta.block,
		Abstract:   meta.flags&elementReadAbstract != 0,
		Nillable:   meta.flags&elementReadNillable != 0,
	}, true
}

func (t *elementReadTable) identityConstraints(id ElementID) (IdentityConstraintIDs, bool) {
	if !validElementID(id, len(t.meta)) {
		return IdentityConstraintIDs{}, false
	}
	meta := t.meta[id]
	end := uint64(meta.identityStart) + uint64(meta.identityCount)
	if end > uint64(len(t.identities)) {
		return IdentityConstraintIDs{}, false
	}
	return borrowedIdentityConstraintIDs(t.identities[meta.identityStart:end]), true
}

// valueConstraint returns the value constraint of declaration id, nil when it
// has none. It is the one reading of that fact for element start.
func (t *elementReadTable) valueConstraint(id ElementID) (constraint *ElementValueConstraint, valid bool) {
	if id == NoElement {
		return nil, true
	}
	if !validElementID(id, len(t.meta)) {
		return nil, false
	}
	index := t.meta[id].constraint
	if index < 0 {
		return nil, true
	}
	if index >= len(t.constraints) {
		return nil, false
	}
	return &t.constraints[index], true
}
