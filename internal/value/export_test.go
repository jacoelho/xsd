package value

import "sync"

// Aliases expose unexported identifiers to the external value_test package.

const (
	OrderedFacetEqual   = orderedFacetEqual
	OrderedFacetLess    = orderedFacetLess
	PrimitiveAnyURI     = primitiveAnyURI
	PrimitiveFloat      = primitiveFloat
	PrimitiveGDay       = primitiveGDay
	PrimitiveGMonth     = primitiveGMonth
	PrimitiveGMonthDay  = primitiveGMonthDay
	PrimitiveGYear      = primitiveGYear
	PrimitiveGYearMonth = primitiveGYearMonth
	PrimitiveString     = primitiveString
)

type (
	OrderedFacetRelation = orderedFacetRelation
	PrimitiveKind        = primitiveKind
)

var (
	ErrFacet              = errFacet
	PrimitiveIdentityKey  = primitiveIdentityKey
	CompareTemporalValues = compareTemporalValues
	CompareTimePartial    = compareTimePartial
	ParseDateTimeValue    = parseDateTimeValue
	ParseTimeValue        = parseTimeValue
)

var testNamespaceIDs = struct {
	byName map[string]uint32
	mu     sync.Mutex
}{byName: make(map[string]uint32)}

// NamespaceIDForTest returns the ExpandedName.NamespaceID a test resolver
// gives namespace: one ID for each name, and none for the empty name.
func NamespaceIDForTest(namespace string) uint32 {
	if namespace == "" {
		return 0
	}
	testNamespaceIDs.mu.Lock()
	defer testNamespaceIDs.mu.Unlock()
	id, ok := testNamespaceIDs.byName[namespace]
	if !ok {
		//nolint:gosec // A test process names far fewer than MaxUint32 namespaces.
		id = uint32(len(testNamespaceIDs.byName)) + 1
		testNamespaceIDs.byName[namespace] = id
	}
	return id
}

// DateTimeTemporal returns the ordered value of v, which ParseDateTimeValue
// returned.
func DateTimeTemporal(v dateTimeValue) temporalValue { return v.temporal() }
