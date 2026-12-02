package value

import (
	"encoding/binary"
	"strconv"
	"strings"

	"github.com/jacoelho/xsd/internal/diagnostictext"
)

// namespaceTable numbers from 1, in order of admission, the distinct
// namespace names of the QName and NOTATION values among the enumeration
// literals of a program. An enumeration key and the text a literal retains
// name a namespace by that number (appendNameEnumerationKey,
// writeNameReference), so the program holds each name once however many
// literals share it. A value whose namespace has no number equals no literal.
// The empty namespace name has number 0. A program without such a literal has
// no table: a nil table holds no name.
//
// Builder.AdmitEnumeration is the only writer of names. No name is removed:
// Truncate and SealKeeping keep the names of the types they discard, and
// their charge stays spent.
//
// Builder.IdentifyNamespaces gives the table the ID the program's resolvers
// return for each name (ExpandedName.NamespaceID): firstID is that of
// names[0], and byID numbers every name of a table of more than one. A value
// whose resolver identifies its namespace is then looked up by ID, which
// reads no name. firstID is zero while the table is not identified, and a
// name interned later ends the identification.
type namespaceTable struct {
	numbers map[string]uint32
	byID    map[uint32]uint32
	names   []string
	// available is the storage the running admission may charge, spent what
	// it has charged, and exceeded reports that it refused a name.
	available uint64
	spent     uint64
	firstID   uint32
	exceeded  bool
}

// namespaceEntryBytes is the fixed charge of one namespace name: its two
// string headers and its index entry.
const namespaceEntryBytes = uint64(64)

// begin starts an admission that may charge available bytes of storage.
func (t *namespaceTable) begin(available uint64) {
	t.available, t.spent, t.exceeded = available, 0, false
}

// lookup returns the number of namespace, which the resolver gave id
// (ExpandedName.NamespaceID): by the ID when it is not zero and the table is
// identified, and by the name otherwise. A table of one name compares
// instead of hashing.
func (t *namespaceTable) lookup(namespace string, id uint32) (uint32, bool) {
	if namespace == "" {
		return 0, true
	}
	if t == nil {
		return 0, false
	}
	if id != 0 && t.firstID != 0 {
		if t.byID == nil {
			return 1, id == t.firstID
		}
		number, ok := t.byID[id]
		return number, ok
	}
	if len(t.names) == 1 {
		return 1, t.names[0] == namespace
	}
	number, ok := t.numbers[namespace]
	return number, ok
}

// identify records the ID that id returns for each name. An ID of zero, or
// one two names share, leaves the table unidentified.
func (t *namespaceTable) identify(id func(namespace string) (uint32, error)) error {
	t.firstID, t.byID = 0, nil
	if len(t.names) == 0 {
		return nil
	}
	first, err := id(t.names[0])
	if err != nil {
		return err
	}
	if len(t.names) == 1 {
		t.firstID = first
		return nil
	}
	byID := make(map[uint32]uint32, len(t.names))
	byID[first] = 1
	for i, name := range t.names[1:] {
		identity, err := id(name)
		if err != nil {
			return err
		}
		if _, shared := byID[identity]; shared {
			return nil
		}
		byID[identity] = uint32(i) + 2
	}
	if _, unidentified := byID[0]; unidentified {
		return nil
	}
	t.firstID, t.byID = first, byID
	return nil
}

// intern returns the number of namespace, which it gives one and charges
// when the table holds none. A name the allowance refuses gets number 0 and
// sets exceeded, which fails the admission. A name stays when the literal
// that brought it is then rejected, or is accepted by another union member.
func (t *namespaceTable) intern(namespace string) uint32 {
	if number, ok := t.lookup(namespace, 0); ok {
		return number
	}
	charge := namespaceEntryBytes + uint64(len(namespace))
	if t.exceeded || charge > t.available-t.spent {
		t.exceeded = true
		return 0
	}
	t.spent += charge
	if t.numbers == nil {
		t.numbers = make(map[string]uint32)
	}
	name := strings.Clone(namespace)
	t.names = append(t.names, name)
	//nolint:gosec // Each name is charged at least namespaceEntryBytes of a uint64 allowance, so the count fits.
	number := uint32(len(t.names))
	t.numbers[name] = number
	t.firstID, t.byID = 0, nil
	return number
}

// appendNameEnumerationKey appends, after its kind, the enumeration key of a
// QName or NOTATION value whose namespace has number.
func appendNameEnumerationKey(b []byte, number uint32, local string) []byte {
	b = binary.AppendUvarint(b, uint64(number))
	return appendKeyText(b, local)
}

// nameReference starts a QName or NOTATION value with a namespace in the
// text an enumeration literal retains: the byte, the number of the namespace,
// a colon and the local name. Canonical text is UTF-8, which never holds the
// byte, so a reference is told from every other part of the text.
const nameReference = '\xff'

// nameReferenceText returns what writeNameReference writes, in a string of
// exactly that length.
func nameReferenceText(number uint32, local string) string {
	if number == 0 {
		return local
	}
	var text strings.Builder
	text.Grow(nameReferenceBytes(number, local))
	writeNameReference(&text, number, local)
	return text.String()
}

// nameReferenceBytes returns the length of what writeNameReference writes.
func nameReferenceBytes(number uint32, local string) int {
	if number == 0 {
		return len(local)
	}
	var digits [10]byte
	return 2 + len(strconv.AppendUint(digits[:0], uint64(number), 10)) + len(local)
}

// writeNameReference writes a QName or NOTATION value as an enumeration
// literal retains it and as a list value holds it (valueNamespace).
func writeNameReference(b *strings.Builder, number uint32, local string) {
	if number != 0 {
		var digits [10]byte
		b.WriteByte(nameReference)
		b.Write(strconv.AppendUint(digits[:0], uint64(number), 10))
		b.WriteByte(':')
	}
	b.WriteString(local)
}

// readNameReference returns the number writeNameReference wrote at the start
// of text, after nameReference, and the text that follows its colon.
func readNameReference(text string) (number uint32, rest string) {
	i := 0
	for ; text[i] != ':'; i++ {
		number = number*10 + uint32(text[i]-'0')
	}
	return number, text[i+1:]
}

// literalTextBytes is how much of a literal's canonical text a diagnostic
// builds, more than diagnostictext.Quote reads of a value.
const literalTextBytes = diagnostictext.MaxEscapedValueBytes

// quoteLiteral quotes for a diagnostic the canonical text of a literal that
// retains text, every name written "{namespace}local". It reads and builds at
// most literalTextBytes, whatever the length of the literal and of its
// namespace names.
func (t *namespaceTable) quoteLiteral(text string) string {
	if strings.IndexByte(text[:min(len(text), literalTextBytes)], nameReference) < 0 {
		return diagnostictext.Quote(text)
	}
	var buffer [literalTextBytes]byte
	return diagnostictext.Quote(appendNamedText(buffer[:0], text, t.name, literalTextBytes))
}

// name returns the name with number, which the table holds.
func (t *namespaceTable) name(number uint32) string { return t.names[number-1] }
