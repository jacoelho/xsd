package value

import (
	"encoding/binary"
	"strings"
)

// enumerationIndexMinLiterals is the smallest group that gets an index;
// smaller groups are scanned. Membership work per value is therefore at most
// enumerationIndexMinLiterals-1 key comparisons or one lookup, after at most
// one key encoding.
//
// Rejected: a threshold of 16 or 32, because it saved 6-13% on first-literal
// matches but slowed last-literal matches 36-131% and misses 5-32% at 8-16
// literals; and a threshold of 4, because it slowed first-literal matches
// 11-23% and gained only 10-14% on the last literal and misses.
const enumerationIndexMinLiterals = 8

// enumerationKeyBuffer is the stack capacity for one probe key; longer keys
// spill to the heap.
const enumerationKeyBuffer = 128

// enumerationListKeyTag starts a list key. Atomic keys start with their
// primitiveKind, which never takes this value.
const enumerationListKeyTag = 0xff

// enumerationLiteral is what a sealed program keeps of an enumeration literal:
// the key membership compares and the text diagnostics list, which is
// EnumerationLiteral.canonical.
type enumerationLiteral struct {
	key       string
	canonical string
}

// enumerationGroup is one derivation step's enumeration literals in declaration
// order. A value satisfies the group when its key is the key of a literal. A
// type checks only the group of the nearest step that declares an enumeration:
// Builder.AdmitEnumeration admits a literal only as a value of the base, so a
// value that equals a literal of that group satisfies every enumeration the
// base inherits. Two key schemes exist:
//   - text-keyed (text is set): every literal is a non-list value of textKind,
//     a primitive whose canonical text is its equality key: string after
//     whitespace normalization, anyURI, or base64Binary (literals are compact,
//     and prepareBase64EnumerationValue compacts a value before membership).
//     The key is that text, so membership copies nothing and membership from
//     borrowed bytes (containsBytes) needs no value.
//     Rejected: value-keying base64 groups, because the encoded copy spilled
//     past enumerationKeyBuffer (construction +222-261% B/op at 512-byte
//     payloads; text keys cost +5-10% B/op and up to +17% time on 8-byte
//     payloads, from building the index).
//   - value-keyed: any other group; the key is enumerationKey's
//     encoding, which two values share exactly when they are equal. It names
//     the namespace of a QName or NOTATION by its number in namespaces, the
//     program's table when the group was made and so the table of every
//     literal the group holds.
//
// A group of at least enumerationIndexMinLiterals literals has an index of its
// keys; a smaller group compares the keys of its literals in turn.
//
// newEnumerationGroup is the only constructor.
type enumerationGroup struct {
	index      map[string]struct{}
	namespaces *namespaceTable
	literals   []enumerationLiteral
	textKind   primitiveKind
	text       bool
}

// scannedEnumerationGroup is a group too small to index and the array its
// literals occupy, in one allocation. S is an array of enumerationLiteral.
type scannedEnumerationGroup[S any] struct {
	literals S
	group    enumerationGroup
}

// allocateEnumerationGroup returns a group of count zero literals. Each count
// below enumerationIndexMinLiterals has an array of exactly that length, so
// sharing the allocation retains at most one size class more than the group
// and its literals do apart.
//
// Rejected: holding the keys of a small group inline in its literals, which
// saves the string of keys instead, because a group would then hold one of two
// literal layouts and membership would choose between them for every value.
func allocateEnumerationGroup(count int) *enumerationGroup {
	// Fails to compile unless enumerationIndexMinLiterals is 8, one more than
	// the largest count with a case.
	_ = [1]struct{}{}[enumerationIndexMinLiterals-8]
	switch count {
	case 1:
		scanned := new(scannedEnumerationGroup[[1]enumerationLiteral])
		scanned.group.literals = scanned.literals[:]
		return &scanned.group
	case 2:
		scanned := new(scannedEnumerationGroup[[2]enumerationLiteral])
		scanned.group.literals = scanned.literals[:]
		return &scanned.group
	case 3:
		scanned := new(scannedEnumerationGroup[[3]enumerationLiteral])
		scanned.group.literals = scanned.literals[:]
		return &scanned.group
	case 4:
		scanned := new(scannedEnumerationGroup[[4]enumerationLiteral])
		scanned.group.literals = scanned.literals[:]
		return &scanned.group
	case 5:
		scanned := new(scannedEnumerationGroup[[5]enumerationLiteral])
		scanned.group.literals = scanned.literals[:]
		return &scanned.group
	case 6:
		scanned := new(scannedEnumerationGroup[[6]enumerationLiteral])
		scanned.group.literals = scanned.literals[:]
		return &scanned.group
	case 7:
		scanned := new(scannedEnumerationGroup[[7]enumerationLiteral])
		scanned.group.literals = scanned.literals[:]
		return &scanned.group
	}
	return &enumerationGroup{literals: make([]enumerationLiteral, count)}
}

// newEnumerationGroup returns the group of the admitted literals of one facet
// set, which holds at least one. The keys the literals hold inline share one
// string.
func newEnumerationGroup(admitted []EnumerationLiteral, namespaces *namespaceTable) *enumerationGroup {
	group := allocateEnumerationGroup(len(admitted))
	group.namespaces = namespaces
	group.textKind, group.text = enumerationTextKind(admitted)
	var shortKeys strings.Builder
	shortKeys.Grow(shortKeyBytes(admitted))
	for i := range admitted {
		literal := &admitted[i]
		key := literal.longKey
		switch {
		case literal.text && group.text:
			key = literal.canonical
		case literal.text:
			key = textLiteralValueKey(literal.textKind, literal.canonical, namespaces)
		case literal.shortKeyBytes != 0:
			start := shortKeys.Len()
			shortKeys.Write(literal.shortKey[:literal.shortKeyBytes])
			key = shortKeys.String()[start:]
		}
		group.literals[i] = enumerationLiteral{key: key, canonical: literal.canonical}
	}
	if len(admitted) < enumerationIndexMinLiterals {
		return group
	}
	group.index = make(map[string]struct{}, len(admitted))
	for i := range group.literals {
		group.index[group.literals[i].key] = struct{}{}
	}
	return group
}

// shortKeyBytes returns the total length of the keys literals hold inline.
func shortKeyBytes(literals []EnumerationLiteral) int {
	total := 0
	for i := range literals {
		total += int(literals[i].shortKeyBytes)
	}
	return total
}

// textEnumerationKind reports whether the canonical text of a non-list value
// of kind is its equality key.
func textEnumerationKind(kind primitiveKind) bool {
	return kind == primitiveString || kind == primitiveAnyURI || kind == primitiveBase64Binary
}

func enumerationTextKind(literals []EnumerationLiteral) (primitiveKind, bool) {
	kind := literals[0].textKind
	for i := range literals {
		if !literals[i].text || literals[i].textKind != kind {
			return 0, false
		}
	}
	return kind, true
}

// textLiteralValueKey returns the value key of a text literal that shares a
// group with literals of another kind.
func textLiteralValueKey(kind primitiveKind, canonical string, namespaces *namespaceTable) string {
	var buf [enumerationKeyBuffer]byte
	atom := atomicValue{kind: kind, lexical: lexicalValue{canonical: canonical, canonicalReady: true}}
	return string(appendAtomicEnumerationKey(buf[:0], &atom, namespaces))
}

// contains reports whether value equals a literal of the group.
func (g *enumerationGroup) contains(value *parsedValue) bool {
	if g.text {
		return g.containsTextValue(value)
	}
	var buf [enumerationKeyBuffer]byte
	// A value without an encoding has a nil key, which no group holds: every
	// encoding is non-empty.
	return g.containsBytes(enumerationKey(buf[:0], value, g.namespaces))
}

func (g *enumerationGroup) containsTextValue(value *parsedValue) bool {
	return !value.isList && value.atom.kind == g.textKind && g.containsText(value.atom.lexical.canonical)
}

func (g *enumerationGroup) containsText(key string) bool {
	if g.index != nil {
		_, ok := g.index[key]
		return ok
	}
	for i := range g.literals {
		if g.literals[i].key == key {
			return true
		}
	}
	return false
}

// containsBytes is containsText for a key held as bytes; the conversions in
// place copy nothing.
func (g *enumerationGroup) containsBytes(key []byte) bool {
	if g.index != nil {
		_, ok := g.index[string(key)]
		return ok
	}
	for i := range g.literals {
		if g.literals[i].key == string(key) {
			return true
		}
	}
	return false
}

// enumerationKey returns a self-delimiting encoding of exactly the
// value-space fields equalAtomic compares, item by item for a list, so two
// values share a key exactly when they are equal. It reads only fields every
// validation fills, never the canonical projections that depend on requested
// needs. An atomic value is encoded into buf, which is not nil. A list's key
// is the one its builder encoded (newListValueBuilder). The key is nil for a
// value without one: a list no enumeration can accept, a QName or NOTATION in
// a namespace no literal of namespaces has, or an unknown primitive. Every
// other key is not nil.
func enumerationKey(buf []byte, v *parsedValue, namespaces *namespaceTable) []byte {
	if !v.isList {
		return appendAtomicEnumerationKey(buf, &v.atom, namespaces)
	}
	return v.listKey
}

// emptyListEnumerationKey is the key of every list of no items. Nothing
// writes it.
var emptyListEnumerationKey = [1]byte{enumerationListKeyTag}

func appendAtomicEnumerationKey(b []byte, a *atomicValue, namespaces *namespaceTable) []byte {
	b = append(b, byte(a.kind))
	switch a.kind {
	case primitiveString, primitiveAnyURI:
		return appendTextEnumerationKey(b, &a.lexical)
	case primitiveBoolean:
		return appendKeyBool(b, a.boolean)
	case primitiveDecimal:
		return appendDecimalEnumerationKey(b, &a.decimal)
	case primitiveFloat, primitiveDouble:
		return appendFloatEnumerationKey(b, a.float)
	case primitiveDuration:
		return appendDurationEnumerationKey(b, &a.duration)
	case primitiveDate, primitiveDateTime:
		return appendTemporalEnumerationKey(b, a.temporal)
	case primitiveTime:
		return appendTimeEnumerationKey(b, a.time)
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return appendTemporalEnumerationKey(b, a.g.temporal())
	case primitiveHexBinary:
		return appendHexBinaryEnumerationKey(b, &a.lexical)
	case primitiveBase64Binary:
		return appendBase64BinaryEnumerationKey(b, &a.lexical)
	case primitiveQName, primitiveNotation:
		number, ok := namespaces.lookup(a.expandedName.Namespace, a.namespaceID)
		if !ok {
			return nil
		}
		return appendNameEnumerationKey(b, number, a.expandedName.Local)
	default:
		return nil
	}
}

func appendKeyBool(b []byte, v bool) []byte { //nolint:revive // v is an encoded value-space field, not a control flag.
	if v {
		return append(b, 1)
	}
	return append(b, 0)
}

func appendKeyText(b []byte, s string) []byte {
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}
