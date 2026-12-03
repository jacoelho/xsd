package schema

import (
	"math"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/value"
)

const invalidID = ^uint32(0)

// namespaceID indexes a namespace URI in a runtime name table.
type namespaceID uint32

// localNameID indexes a local name in a runtime name table.
type localNameID uint32

// QName identifies an expanded XML name through runtime name-table IDs.
type QName struct {
	namespace namespaceID
	local     localNameID
}

// noQName returns the absent QName: the sentinel of runtime identity paths and
// the name of an anonymous type, which interns no name.
func noQName() QName {
	return QName{namespace: namespaceID(invalidID), local: localNameID(invalidID)}
}

// emptyNamespaceID is the name-table ID for the empty namespace URI.
const emptyNamespaceID namespaceID = 0

// SimpleTypeID is the canonical value-program type ID. Schema declarations
// use the same ID space so compiler, value validation, and published reads do
// not need unchecked numeric conversions.
type SimpleTypeID = value.TypeID

// complexTypeID indexes a complex type in a runtime schema.
type complexTypeID uint32

// ElementID indexes an element declaration in a runtime schema.
type ElementID uint32

// AttributeID indexes an attribute declaration in a runtime schema.
type AttributeID uint32

// contentModelID indexes a content model in a runtime schema.
type contentModelID uint32

// attributeUseSetID indexes an attribute-use set in a runtime schema.
type attributeUseSetID uint32

// WildcardID indexes a wildcard in a runtime schema.
type WildcardID uint32

// IdentityConstraintID indexes an identity constraint in a runtime schema.
type IdentityConstraintID uint32

// IdentityKind identifies identity-constraint table semantics.
type IdentityKind uint8

const (
	// IdentityUnique records optional unique tuples.
	IdentityUnique IdentityKind = iota
	// IdentityKey records required key tuples.
	IdentityKey
	// IdentityKeyRef records key references resolved against another key.
	IdentityKeyRef
)

// DerivationMask stores XSD block/final derivation set bits.
type DerivationMask uint8

const (
	// DerivationExtension blocks or records derivation by extension.
	DerivationExtension DerivationMask = 1 << iota
	// DerivationRestriction blocks or records derivation by restriction.
	DerivationRestriction
	// DerivationSubstitution blocks element substitution.
	DerivationSubstitution
	// DerivationList blocks derivation by list.
	DerivationList
	// DerivationUnion blocks derivation by union.
	DerivationUnion
)

const (
	// derivationComplexMask is the derivation set allowed for complex-type block/final.
	derivationComplexMask = DerivationExtension | DerivationRestriction
	// derivationBlockDefaultMask is the derivation set allowed for schema blockDefault.
	derivationBlockDefaultMask = DerivationExtension | DerivationRestriction | DerivationSubstitution
	// derivationFinalDefaultMask is the derivation set allowed for schema finalDefault.
	derivationFinalDefaultMask = DerivationExtension | DerivationRestriction | DerivationList | DerivationUnion
	// derivationSimpleFinalMask is the derivation set allowed for simple-type final.
	derivationSimpleFinalMask = DerivationRestriction | DerivationList | DerivationUnion
)

// validElementBlockMask reports whether mask is valid for an element block.
func validElementBlockMask(mask DerivationMask) bool {
	return mask&^derivationBlockDefaultMask == 0
}

// validElementFinalMask reports whether mask is valid for an element final.
func validElementFinalMask(mask DerivationMask) bool {
	return mask&^derivationComplexMask == 0
}

// validComplexBlockMask reports whether mask is valid for a complex-type block.
func validComplexBlockMask(mask DerivationMask) bool {
	return mask&^derivationComplexMask == 0
}

// validComplexFinalMask reports whether mask is valid for a complex-type final.
func validComplexFinalMask(mask DerivationMask) bool {
	return mask&^derivationComplexMask == 0
}

// validSimpleFinalMask reports whether mask is valid for a simple-type final.
func validSimpleFinalMask(mask DerivationMask) bool {
	return mask&^derivationSimpleFinalMask == 0
}

const (
	// NoSimpleType is the absent simple-type sentinel.
	NoSimpleType = value.NoType
	// noComplexType is the absent complex-type sentinel.
	noComplexType complexTypeID = complexTypeID(invalidID)
	// NoElement is the absent element-declaration sentinel.
	NoElement ElementID = ElementID(invalidID)
	// noContentModel is the absent content-model sentinel.
	noContentModel contentModelID = contentModelID(invalidID)
	// noAttributeUseSet is the absent attribute-use-set sentinel.
	noAttributeUseSet attributeUseSetID = attributeUseSetID(invalidID)
	// NoWildcard is the absent wildcard sentinel.
	NoWildcard WildcardID = WildcardID(invalidID)
	// noIdentityConstraint is the absent identity-constraint sentinel.
	noIdentityConstraint IdentityConstraintID = IdentityConstraintID(invalidID)
)

// maxUint32Index is the largest index that is both an int and a uint32: int
// binds it on 32-bit platforms, uint32 elsewhere.
const maxUint32Index = min(math.MaxInt, math.MaxUint32)

// newUint32Index returns n as a uint32 index when it is representable.
func newUint32Index(n int) (uint32, bool) {
	if n < 0 || n > maxUint32Index {
		return 0, false
	}
	return uint32(n), true
}

func newRuntimeID(n int) (uint32, bool) {
	if n < 0 || uint64(n) >= uint64(invalidID) {
		return 0, false
	}
	return uint32(n), true
}

func validRuntimeID(id uint32, n int) bool {
	return id != invalidID && validUint32Index(id, n)
}

// validIDTableLength reports whether a table of n rows holds no row whose ID
// is limit or above.
func validIDTableLength(n int, limit uint32) bool {
	return n >= 0 && uint64(n) <= uint64(limit)
}

type typeKind uint8

const (
	typeNone typeKind = iota
	typeSimple
	typeComplex
)

// TypeID identifies either a simple type or complex type in a runtime schema.
type TypeID struct {
	kind typeKind
	id   uint32
}

// simpleRef returns a runtime reference to a simple type.
func simpleRef(id SimpleTypeID) TypeID {
	return TypeID{kind: typeSimple, id: uint32(id)}
}

// complexRef returns a runtime reference to a complex type.
func complexRef(id complexTypeID) TypeID {
	return TypeID{kind: typeComplex, id: uint32(id)}
}

// isSimple reports whether t references the simple-type table.
func (t TypeID) isSimple() bool {
	return t.kind == typeSimple
}

// IsComplex reports whether t references the complex-type table.
func (t TypeID) IsComplex() bool {
	return t.kind == typeComplex
}

// simpleID returns the simple-type ID if t references a simple type.
func (t TypeID) simpleID() (SimpleTypeID, bool) {
	if !t.isSimple() {
		return NoSimpleType, false
	}
	return SimpleTypeID(t.id), true
}

// complexID returns the complex-type ID if t references a complex type.
func (t TypeID) complexID() (complexTypeID, bool) {
	if !t.IsComplex() {
		return noComplexType, false
	}
	return complexTypeID(t.id), true
}

func validTypeID(typ TypeID, simpleCount, complexCount int) bool {
	if id, ok := typ.simpleID(); ok {
		return validSimpleTypeID(id, simpleCount)
	}
	if id, ok := typ.complexID(); ok {
		return validComplexTypeID(id, complexCount)
	}
	return false
}

// validUint32Index reports whether id is a valid index into a slice of length n.
func validUint32Index(id uint32, n int) bool {
	if n < 0 {
		return false
	}
	return uint64(id) < uint64(n)
}

// validSimpleTypeID reports whether id indexes a simple-type table of length n.
func validSimpleTypeID(id SimpleTypeID, n int) bool {
	return validRuntimeID(uint32(id), n)
}

// validComplexTypeID reports whether id indexes a complex-type table of length n.
func validComplexTypeID(id complexTypeID, n int) bool {
	return validRuntimeID(uint32(id), n)
}

// validElementID reports whether id indexes an element-declaration table of length n.
func validElementID(id ElementID, n int) bool {
	return validRuntimeID(uint32(id), n)
}

// validAttributeID reports whether id indexes an attribute-declaration table of length n.
func validAttributeID(id AttributeID, n int) bool {
	return validRuntimeID(uint32(id), n)
}

// validContentModelID reports whether id indexes a content-model table of length n.
func validContentModelID(id contentModelID, n int) bool {
	return validRuntimeID(uint32(id), n)
}

// validAttributeUseSetID reports whether id indexes an attribute-use-set table of length n.
func validAttributeUseSetID(id attributeUseSetID, n int) bool {
	return validRuntimeID(uint32(id), n)
}

// validWildcardID reports whether id indexes a wildcard table of length n.
func validWildcardID(id WildcardID, n int) bool {
	return validRuntimeID(uint32(id), n)
}

// validIdentityConstraintID reports whether id indexes an identity-constraint table of length n.
func validIdentityConstraintID(id IdentityConstraintID, n int) bool {
	return validRuntimeID(uint32(id), n)
}

// RuntimeName is an XML name resolved against the runtime name table when known.
// The zero value is the absent name. Build one with Schema.ResolveName or
// Schema.ResolveSymbols.
type RuntimeName struct {
	ns    string
	local string
	// name holds the ID of each part the name table interns and nameIDLimit
	// for a part it does not, so it identifies the namespace of a name whose
	// local name the schema does not know.
	name  QName
	known bool
}

// Namespace returns the namespace URI of n.
func (n RuntimeName) Namespace() string { return n.ns }

// Local returns the local name of n.
func (n RuntimeName) Local() string { return n.local }

// QName returns the runtime QName of n and whether the schema knows it. The
// QName of a name the schema does not know still finds the name tests of its
// namespace in an IdentityDispatchRead.
func (n RuntimeName) QName() (QName, bool) { return n.name, n.known }

// Quoted renders n as a quoted expanded name for diagnostics.
func (n RuntimeName) Quoted() string {
	return diagnostictext.ExpandedName(n.ns, n.local)
}

// ResolveName returns the runtime name for a namespace URI and local name,
// known when the schema's name table interns both.
func (rt *Schema) ResolveName(ns, local string) RuntimeName {
	return runtimeNameOf(rt.NamespaceSymbol(ns), rt.LocalSymbol(local), ns, local)
}

// runtimeNameOf returns the runtime name of ns and local from their symbols,
// neither of them zero.
func runtimeNameOf(namespace, local uint32, ns, name string) RuntimeName {
	return RuntimeName{
		ns:    ns,
		local: name,
		name:  QName{namespace: namespaceOfSymbol(namespace), local: localNameID(local - 1)},
		known: namespace != unknownNameSymbol && local != unknownNameSymbol,
	}
}

// unknownNameSymbol is the symbol of a name the name table does not intern.
// Every other symbol is the name's ID plus one, so no symbol is zero, and
// unknownNameSymbol stands for the ID nameIDLimit.
const unknownNameSymbol = ^uint32(0)

// nameIDLimit is the first ID no namespace or local name takes, so that no
// name's symbol is unknownNameSymbol.
const nameIDLimit = unknownNameSymbol - 1

// NamespaceSymbol returns the symbol of a namespace name for ResolveSymbols;
// the empty string names no namespace.
func (rt *Schema) NamespaceSymbol(uri string) uint32 {
	id, ok := rt.program.Names.namespaceID(uri)
	if !ok {
		return unknownNameSymbol
	}
	return namespaceSymbol(id)
}

func namespaceSymbol(id namespaceID) uint32 { return uint32(id) + 1 }

// namespaceOfSymbol returns the namespace that symbol, a result of
// namespaceSymbol, stands for.
func namespaceOfSymbol(symbol uint32) namespaceID { return namespaceID(symbol - 1) }

// LocalSymbol returns the symbol of a local name for ResolveSymbols.
func (rt *Schema) LocalSymbol(local string) uint32 {
	id, ok := rt.program.Names.localIndex[local]
	if !ok {
		return unknownNameSymbol
	}
	return uint32(id) + 1
}

// ResolveSymbols returns what ResolveName returns for ns and local, without
// looking up the part whose symbol namespace or local is. A zero symbol
// stands for one the caller does not have, and only that part is looked up:
// a namespace symbol is kept whether or not the local name has one, so the
// namespace name is not read.
func (rt *Schema) ResolveSymbols(namespace, local uint32, ns, name string) RuntimeName {
	if namespace == 0 {
		namespace = rt.NamespaceSymbol(ns)
	}
	if local == 0 {
		local = rt.LocalSymbol(name)
	}
	return runtimeNameOf(namespace, local, ns, name)
}

// identityConstraintSpec is canonical construction metadata for an XSD identity constraint.
type identityConstraintSpec struct {
	Selector []identityPath
	Fields   []identityField
	Name     QName
	Refer    IdentityConstraintID
	Kind     IdentityKind
	// Declarer is the element declaration whose source declares the
	// constraint, or NoElement for one declared under an xs:element with
	// minOccurs and maxOccurs 0, which maps to no declaration.
	Declarer ElementID
	// Detached marks a constraint whose declarer no instance element reaches,
	// or that has none (detachUnreachableComponents). It is a component of the
	// schema (Structures §3.11.2), but no instance element evaluates it.
	Detached bool
}

// identityPath is one parsed selector XPath branch.
type identityPath struct {
	Steps      []identityStep
	Descendant bool
}

// identityStep is one interned identity XPath name test, of an element step
// or of the attribute a field path ends in. A QName test holds its name in
// Name. The test * sets Wildcard and holds no name. The test prefix:* sets
// Wildcard and NamespaceSet and holds the namespace in Name.Namespace, with no
// local name.
type identityStep struct {
	Name         QName
	Wildcard     bool
	NamespaceSet bool
}

// noIdentityStep is the name test of a path that tests no attribute.
func noIdentityStep() identityStep {
	return identityStep{Name: noQName()}
}

// matches reports whether the name test admits name. A QName test holds an
// interned name, so only a wildcard admits a name the schema does not know,
// and prefix:* compares the namespace by its ID.
func (s identityStep) matches(name RuntimeName) bool {
	if !s.Wildcard {
		return name.known && s.Name == name.name
	}
	return !s.NamespaceSet || s.Name.namespace == name.name.namespace
}

// identityField is one identity field with all parsed XPath alternatives.
type identityField struct {
	Paths []identityFieldPath
}

// identityFieldPath is one parsed field XPath branch. Attribute is the name
// test of the attribute the branch ends in when Attr is set, and
// noIdentityStep otherwise.
type identityFieldPath struct {
	Steps      []identityStep
	Attribute  identityStep
	Descendant bool
	Attr       bool
}
