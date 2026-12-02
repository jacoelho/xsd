package value

import (
	"encoding/binary"
	"slices"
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
// Builder.AdmitEnumeration is the only writer. No name is removed: Truncate and SealKeeping keep the names of the types they
// discard, and their charge stays spent.
type namespaceTable struct {
	numbers map[string]uint32
	names   []string
	// available is the storage the running admission may charge, spent what
	// it has charged, and exceeded reports that it refused a name.
	available uint64
	spent     uint64
	exceeded  bool
}

// namespaceEntryBytes is the fixed charge of one namespace name: its two
// string headers and its index entry.
const namespaceEntryBytes = uint64(64)

// begin starts an admission that may charge available bytes of storage.
func (t *namespaceTable) begin(available uint64) {
	t.available, t.spent, t.exceeded = available, 0, false
}

// lookup returns the number of namespace. A table of one name compares it
// instead of hashing.
func (t *namespaceTable) lookup(namespace string) (uint32, bool) {
	if namespace == "" {
		return 0, true
	}
	if t == nil {
		return 0, false
	}
	if len(t.names) == 1 {
		return 1, t.names[0] == namespace
	}
	number, ok := t.numbers[namespace]
	return number, ok
}

// intern returns the number of namespace, which it gives one and charges
// when the table holds none. A name the allowance refuses gets number 0 and
// sets exceeded, which fails the admission. A name stays when the literal
// that brought it is then rejected, or is accepted by another union member.
func (t *namespaceTable) intern(namespace string) uint32 {
	if number, ok := t.lookup(namespace); ok {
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
	var digits [10]byte
	var text strings.Builder
	text.Grow(len(local) + len(strconv.AppendUint(digits[:0], uint64(number), 10)) + 2)
	writeNameReference(&text, number, local)
	return text.String()
}

// writeNameReference writes a QName or NOTATION value as an enumeration
// literal retains it.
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
// retains text. It reads and builds at most literalTextBytes, whatever the
// length of the literal and of its namespace names.
func (t *namespaceTable) quoteLiteral(text string) string {
	if strings.IndexByte(text[:min(len(text), literalTextBytes)], nameReference) < 0 {
		return diagnostictext.Quote(text)
	}
	var buffer [literalTextBytes]byte
	return diagnostictext.Quote(t.appendCanonicalText(buffer[:0], text))
}

// appendCanonicalText appends the canonical text of a literal that retains
// text until dst holds literalTextBytes. It writes a namespace as
// Value.CanonicalText does: in full for the first name that has it, and by
// its order of first occurrence in the literal for a later one.
func (t *namespaceTable) appendCanonicalText(dst []byte, text string) []byte {
	var seenBuffer [8]uint32
	seen := seenBuffer[:0]
	for len(dst) < literalTextBytes && text != "" {
		window := text[:min(len(text), literalTextBytes-len(dst))]
		reference := strings.IndexByte(window, nameReference)
		if reference < 0 {
			return append(dst, window...)
		}
		dst = append(dst, text[:reference]...)
		var number uint32
		number, text = readNameReference(text[reference+1:])
		if ordinal := slices.Index(seen, number); ordinal >= 0 {
			dst = append(dst, listNameReference)
			dst = strconv.AppendUint(dst, uint64(ordinal)+1, 10)
			dst = append(dst, ':')
			continue
		}
		seen = append(seen, number)
		name := t.names[number-1]
		dst = append(dst, '{')
		dst = append(dst, name[:min(len(name), literalTextBytes)]...)
		dst = append(dst, '}')
	}
	return dst
}
