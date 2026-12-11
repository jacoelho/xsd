package schema

import (
	"math"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

const invalidID = ^uint32(0)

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

// SimpleTypeID is the canonical value-program type ID. Schema declarations
// use the same ID space so compiler, value validation, and published reads do
// not need unchecked numeric conversions.
type SimpleTypeID = value.TypeID

const (
	// NoSimpleType is the absent simple-type sentinel.
	NoSimpleType = value.NoType
	// noComplexType is the absent complex-type sentinel.
	noComplexType complexTypeID = complexTypeID(invalidID)
	// NoElement is the absent element-declaration sentinel.
	NoElement ElementID = ElementID(invalidID)
	// noAttribute is the absent attribute-declaration sentinel.
	noAttribute AttributeID = AttributeID(invalidID)
	// noContentModel is the absent content-model sentinel.
	noContentModel contentModelID = contentModelID(invalidID)
	// noAttributeUseSet is the absent attribute-use-set sentinel.
	noAttributeUseSet attributeUseSetID = attributeUseSetID(invalidID)
	// NoWildcard is the absent wildcard sentinel.
	NoWildcard WildcardID = WildcardID(invalidID)
	// noIdentityConstraint is the absent identity-constraint sentinel.
	noIdentityConstraint IdentityConstraintID = IdentityConstraintID(invalidID)
)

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

// complexIndex returns the complex-type ID of t, or noComplexType, which
// indexes no table, when t references no complex type.
func (t TypeID) complexIndex() complexTypeID {
	if !t.IsComplex() {
		return noComplexType
	}
	return complexTypeID(t.id)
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
		return validID(id, simpleCount)
	}
	if id, ok := typ.complexID(); ok {
		return validID(id, complexCount)
	}
	return false
}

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

// validID reports whether id indexes a table of n rows. The absent sentinel
// of every ID type indexes none.
func validID[ID ~uint32](id ID, n int) bool {
	return uint32(id) != invalidID && validUint32Index(uint32(id), n)
}

// validIDTableLength reports whether a table of n rows holds no row whose ID
// is limit or above.
func validIDTableLength(n int, limit uint32) bool {
	return n >= 0 && uint64(n) <= uint64(limit)
}

// validUint32Index reports whether id is a valid index into a slice of length n.
func validUint32Index(id uint32, n int) bool {
	if n < 0 {
		return false
	}
	return uint64(id) < uint64(n)
}

// checkedUint32Index returns n as a uint32 index with a schema-limit diagnostic.
func checkedUint32Index(n int, msg string) (uint32, error) {
	id, ok := newUint32Index(n)
	if !ok {
		return 0, xsderrors.New(xsderrors.CodeSchemaLimit, msg, nil)
	}
	return id, nil
}

// nextID returns n as the ID of the next row of a table of what, or a
// schema-limit diagnostic when n is not a representable ID.
func nextID[ID ~uint32](n int, what string) (ID, error) {
	raw, ok := newRuntimeID(n)
	if !ok {
		return ID(invalidID), xsderrors.New(xsderrors.CodeSchemaLimit, what+" limit exceeded", nil)
	}
	return ID(raw), nil
}

// typeNameByID resolves a runtime type ID against simple and complex type
// declaration tables.
func typeNameByID(simpleTypes []simpleType, complexTypes []complexTypeMetadata, typ TypeID) (QName, bool) {
	if !validTypeID(typ, len(simpleTypes), len(complexTypes)) {
		return QName{}, false
	}
	if id, ok := typ.simpleID(); ok {
		return simpleTypes[id].Name, true
	}
	id, _ := typ.complexID()
	return complexTypes[id].Name, true
}
