package schema

import (
	"math"
	"reflect"
	"strconv"
	"testing"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/source"
)

func compileRuntimeNameFixture(t *testing.T) *Schema {
	t.Helper()
	rt, err := Compile(Options{}, []source.Source{source.Bytes("names.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a" xmlns:a="urn:a">
<xs:element name="r"><xs:complexType>
<xs:attribute name="x" form="qualified" type="xs:string"/>
<xs:attribute name="y" type="xs:string"/>
</xs:complexType></xs:element></xs:schema>`))})
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func TestRuntimeNameQuoted(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeNameFixture(t)
	qualified := rt.ResolveName("urn:a", "x")
	if _, ok := qualified.LookupQName(); !ok {
		t.Fatal("fixture lacks {urn:a}x")
	}
	unqualified := rt.ResolveName("", "y")
	if _, ok := unqualified.LookupQName(); !ok {
		t.Fatal("fixture lacks y")
	}
	tests := []struct {
		name string
		want string
		in   RuntimeName
	}{
		{name: "known qualified", in: qualified, want: `"{urn:a}x"`},
		{name: "known unqualified", in: unqualified, want: `"y"`},
		{name: "unknown qualified", in: rt.ResolveName("urn:missing", "item"), want: `"{urn:missing}item"`},
		{name: "unknown unqualified", in: rt.ResolveName("", "missing"), want: `"missing"`},
		{name: "zero", in: RuntimeName{}, want: diagnostictext.Quote("")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.in.Quoted(); got != tt.want {
				t.Fatalf("Quoted() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestValidUint32Index(t *testing.T) {
	t.Parallel()

	if !validUint32Index(2, 3) {
		t.Fatal("2 should be a valid index into length 3")
	}
	if validUint32Index(3, 3) {
		t.Fatal("3 should not be a valid index into length 3")
	}
	if validUint32Index(0, -1) {
		t.Fatal("negative length should reject all indexes")
	}
}

func TestTypedIDValidators(t *testing.T) {
	t.Parallel()

	tests := []struct {
		valid  func(uint32, int) bool
		absent func(int) bool
		name   string
	}{
		{
			name:   "simple type",
			valid:  func(id uint32, n int) bool { return validSimpleTypeID(SimpleTypeID(id), n) },
			absent: func(n int) bool { return validSimpleTypeID(NoSimpleType, n) },
		},
		{
			name:   "complex type",
			valid:  func(id uint32, n int) bool { return validComplexTypeID(complexTypeID(id), n) },
			absent: func(n int) bool { return validComplexTypeID(noComplexType, n) },
		},
		{
			name:   "element",
			valid:  func(id uint32, n int) bool { return validElementID(ElementID(id), n) },
			absent: func(n int) bool { return validElementID(NoElement, n) },
		},
		{
			name:   "attribute",
			valid:  func(id uint32, n int) bool { return validAttributeID(AttributeID(id), n) },
			absent: func(n int) bool { return validAttributeID(noAttribute, n) },
		},
		{
			name:   "content model",
			valid:  func(id uint32, n int) bool { return validContentModelID(contentModelID(id), n) },
			absent: func(n int) bool { return validContentModelID(noContentModel, n) },
		},
		{
			name:   "attribute use set",
			valid:  func(id uint32, n int) bool { return validAttributeUseSetID(attributeUseSetID(id), n) },
			absent: func(n int) bool { return validAttributeUseSetID(noAttributeUseSet, n) },
		},
		{
			name:   "wildcard",
			valid:  func(id uint32, n int) bool { return validWildcardID(WildcardID(id), n) },
			absent: func(n int) bool { return validWildcardID(NoWildcard, n) },
		},
		{
			name:   "identity constraint",
			valid:  func(id uint32, n int) bool { return validIdentityConstraintID(IdentityConstraintID(id), n) },
			absent: func(n int) bool { return validIdentityConstraintID(noIdentityConstraint, n) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if !tt.valid(2, 3) {
				t.Fatal("2 should be a valid ID into length 3")
			}
			if tt.valid(3, 3) {
				t.Fatal("3 should not be a valid ID into length 3")
			}
			if tt.valid(0, -1) {
				t.Fatal("negative length should reject all IDs")
			}
			if tt.absent(3) {
				t.Fatal("absent sentinel should not be a valid ID")
			}
			if strconv.IntSize > 32 {
				maxID := uint64(invalidID)
				if tt.absent(int(maxID + 1)) {
					t.Fatal("absent sentinel should not be valid for an oversized table")
				}
			}
		})
	}
}

func TestIDTableLengthAdmitsNoRowAtItsLimit(t *testing.T) {
	t.Parallel()

	if strconv.IntSize <= 32 {
		t.Skip("ID table boundary requires a 64-bit int")
	}
	for _, limit := range []uint32{invalidID, nameIDLimit} {
		rows := int(limit)
		if !validIDTableLength(rows, limit) {
			t.Errorf("a table of %d rows, the largest below ID %d, should be valid", rows, limit)
		}
		if validIDTableLength(rows+1, limit) {
			t.Errorf("a table of %d rows, which holds ID %d, should be invalid", rows+1, limit)
		}
	}
}

func TestElementIndexIDRejectsAbsentSentinel(t *testing.T) {
	t.Parallel()

	if strconv.IntSize <= 32 {
		t.Skip("absent sentinel cannot be represented as a non-negative int")
	}
	maxID := uint64(invalidID)
	if id, ok := elementIndexID(int(maxID)); ok || id != NoElement {
		t.Fatalf("elementIndexID(invalidID) = %d, %v, want NoElement, false", id, ok)
	}
}

func TestNewUint32Index(t *testing.T) {
	t.Parallel()

	largest := min(math.MaxInt, math.MaxUint32)
	id, ok := newUint32Index(largest)
	if !ok || uint64(id) != uint64(largest) {
		t.Fatalf("newUint32Index(%d) = %d, %v, want %d, true", largest, id, ok, largest)
	}
	if _, ok := newUint32Index(-1); ok {
		t.Fatal("negative index should fail")
	}
}

func TestTypeID(t *testing.T) {
	t.Parallel()

	simple := SimpleTypeID(7)
	if !simpleRef(simple).isSimple() || simpleRef(simple).IsComplex() {
		t.Fatalf("simpleRef(%d) has wrong classification", simple)
	}
	if got, ok := simpleRef(simple).simpleID(); !ok || got != simple {
		t.Fatalf("simpleRef(%d).Simple() = %d, %v; want %d, true", simple, got, ok, simple)
	}
	if got, ok := simpleRef(simple).complexID(); ok || got != noComplexType {
		t.Fatalf("simpleRef(%d).Complex() = %d, %v; want NoComplexType, false", simple, got, ok)
	}

	complexID := complexTypeID(11)
	if !complexRef(complexID).IsComplex() || complexRef(complexID).isSimple() {
		t.Fatalf("complexRef(%d) has wrong classification", complexID)
	}
	if got, ok := complexRef(complexID).complexID(); !ok || got != complexID {
		t.Fatalf("complexRef(%d).Complex() = %d, %v; want %d, true", complexID, got, ok, complexID)
	}
	if got, ok := complexRef(complexID).simpleID(); ok || got != NoSimpleType {
		t.Fatalf("complexRef(%d).Simple() = %d, %v; want NoSimpleType, false", complexID, got, ok)
	}
	if (TypeID{}).isSimple() || (TypeID{}).IsComplex() {
		t.Fatal("zero TypeID has a concrete classification")
	}
	invalid := TypeID{kind: typeKind(255), id: 1}
	if invalid.isSimple() || invalid.IsComplex() {
		t.Fatal("invalid TypeID tag has a concrete classification")
	}
}

func TestTypeIDRepresentationIsOpaque(t *testing.T) {
	typ := reflect.TypeFor[TypeID]()
	for field := range typ.Fields() {
		if field.IsExported() {
			t.Fatalf("TypeID field %s is exported", field.Name)
		}
	}
}

func TestValidTypeID(t *testing.T) {
	t.Parallel()

	if !validTypeID(simpleRef(2), 3, 0) {
		t.Fatal("simpleRef(2) should be valid into simple length 3")
	}
	if validTypeID(simpleRef(3), 3, 0) {
		t.Fatal("simpleRef(3) should be invalid into simple length 3")
	}
	if !validTypeID(complexRef(2), 0, 3) {
		t.Fatal("complexRef(2) should be valid into complex length 3")
	}
	if validTypeID(complexRef(3), 0, 3) {
		t.Fatal("complexRef(3) should be invalid into complex length 3")
	}
	if validTypeID(TypeID{}, 3, 3) {
		t.Fatal("zero TypeID should be invalid")
	}
	if validTypeID(simpleRef(0), -1, 3) || validTypeID(complexRef(0), 3, -1) {
		t.Fatal("negative table length should reject type IDs")
	}
}

func TestNoQNameReturnsIndependentValue(t *testing.T) {
	first := noQName()
	first.namespace = emptyNamespaceID
	first.local = 0
	if first == noQName() {
		t.Fatal("mutating returned QName did not change the caller-owned value")
	}
	if second := noQName(); second.namespace != namespaceID(invalidID) || second.local != localNameID(invalidID) {
		t.Fatalf("NoQName() after caller mutation = %+v", second)
	}
}

func TestDerivationMaskBitsAreDistinct(t *testing.T) {
	t.Parallel()

	bits := []DerivationMask{
		DerivationExtension,
		DerivationRestriction,
		derivationSubstitution,
		derivationList,
		derivationUnion,
	}
	var seen DerivationMask
	for _, bit := range bits {
		if bit == 0 || bit&(bit-1) != 0 {
			t.Fatalf("derivation bit %08b is not a single non-zero bit", bit)
		}
		if seen&bit != 0 {
			t.Fatalf("derivation bit %08b is duplicated in %08b", bit, seen)
		}
		seen |= bit
	}
}

func TestDerivationMaskClasses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		check func(DerivationMask) bool
		name  string
		mask  DerivationMask
		valid bool
	}{
		{name: "element block allows substitution", mask: derivationSubstitution, valid: true, check: validElementBlockMask},
		{name: "element block rejects list", mask: derivationList, check: validElementBlockMask},
		{name: "element final allows extension restriction", mask: derivationComplexMask, valid: true, check: validElementFinalMask},
		{name: "element final rejects union", mask: derivationUnion, check: validElementFinalMask},
		{name: "complex block allows complex mask", mask: derivationComplexMask, valid: true, check: validComplexBlockMask},
		{name: "complex block rejects substitution", mask: derivationSubstitution, check: validComplexBlockMask},
		{name: "complex final allows complex mask", mask: derivationComplexMask, valid: true, check: validComplexFinalMask},
		{name: "complex final rejects list", mask: derivationList, check: validComplexFinalMask},
		{name: "simple final allows simple mask", mask: derivationSimpleFinalMask, valid: true, check: validSimpleFinalMask},
		{name: "simple final rejects extension", mask: DerivationExtension, check: validSimpleFinalMask},
		{name: "final default allows simple and complex derivations", mask: derivationFinalDefaultMask, valid: true, check: func(mask DerivationMask) bool {
			return mask&^derivationFinalDefaultMask == 0
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.check(tt.mask); got != tt.valid {
				t.Fatalf("check(%08b) = %v, want %v", tt.mask, got, tt.valid)
			}
		})
	}
}
