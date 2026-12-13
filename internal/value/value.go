package value

// Value is one validated value-space result. Its typed payload remains
// private so callers cannot construct a value that bypasses parsing or facets.
type Value struct {
	// namespaces holds the namespace names of the QName and NOTATION items
	// of a list when canonical or identity was requested; canonical and
	// identity then write each such item by reference (writeNameReference).
	// A QName or NOTATION atom with a namespace (valueNamespacedAtom) holds
	// its local name in identity and its namespace name in canonical. Either
	// way the value holds the names its resolver returned and copies none.
	namespaces *valueNamespace
	canonical  string
	// The immutable identity payload excludes framing until IdentityKey is used.
	identity string
	// projection holds the xs:ID projection followed by the xs:IDREF
	// projection; idsLength splits them. A list or union value can carry both.
	projection string
	facts      valueFacts
	typeID     TypeID
	idsLength  uint32
}

// NewUntypedValue constructs the lexical value used by mixed-content default
// and fixed constraints. It is deliberately outside validation: mixed text is
// not an XSD simple type, but it still needs the same immutable value carrier
// at the schema/validation boundary.
func NewUntypedValue(lexical string) Value {
	return Value{typeID: NoType, canonical: lexical}
}

// Type returns the type program ID that accepted the value.
func (v Value) Type() TypeID { return v.typeID }

// CanonicalText returns the canonical lexical projection when requested. It
// is empty for a value that holds a namespace name, which is a QName or
// NOTATION in a namespace or a list with one: no text free of a namespace
// context stands for such a value. DiagnosticText shows it, and Equal and
// IdentityKey compare it.
func (v Value) CanonicalText() string {
	if v.hasNamespaces() {
		return ""
	}
	return v.canonical
}

// hasNamespaces reports whether v holds a namespace name apart from its
// text.
func (v Value) hasNamespaces() bool {
	return v.facts.has(valueNamespacedAtom | valueListNamespaces)
}

// DiagnosticText returns the text of the value for diagnostictext.Quote: the
// canonical text, or, when the value has namespace names, a start longer than
// Quote reads of the text that writes every QName and NOTATION
// "{namespace}local", so that building it costs no more than a diagnostic
// shows.
func (v Value) DiagnosticText() string {
	if !v.hasNamespaces() {
		return v.canonical
	}
	return v.namedText()
}

// HasQualifiedNames reports whether the accepted value contains QName or NOTATION values.
func (v Value) HasQualifiedNames() bool { return v.facts.has(valueQualifiedNames) }

// HasIdentity reports whether the value-space identity projection was requested.
func (v Value) HasIdentity() bool { return v.facts.has(valueHasIdentity) }

// IdentityTextBytes returns the byte length of v's text when HasIdentity is
// true, and 0 otherwise: of its canonical text, or, for a value that holds a
// namespace name, of the text that writes a QName or NOTATION
// "{namespace}local". It counts each distinct namespace name of a list of
// QName or NOTATION items once, as IdentityKey holds it: an item whose
// namespace an earlier item has counts its local name alone.
func (v Value) IdentityTextBytes() int { return v.facts.identityTextBytes() }

// IdentityKey serializes the value-space identity projection when requested.
// The key holds each distinct namespace name of the value once. The empty
// string has an empty key. Use HasIdentity to test for a requested key.
func (v Value) IdentityKey() string {
	if !v.HasIdentity() {
		return ""
	}
	if v.hasNamespaces() {
		return v.namedIdentityKey()
	}
	if v.facts.has(valueList) {
		return listIdentityTag + v.identity
	}
	return primitiveIdentityKey(v.facts.identityKind(), v.identity)
}

// IDs returns the space-separated xs:ID document-identity projection.
func (v Value) IDs() string { return v.projection[:v.idsLength] }

// IDRefs returns the space-separated xs:IDREF document-identity projection.
func (v Value) IDRefs() string { return v.projection[v.idsLength:] }

// CarriesDocumentIdentity reports whether v has an ID or IDREF projection or
// an ID-carrying type, the facts document identity records.
func (v Value) CarriesDocumentIdentity() bool {
	return v.projection != "" || v.facts.has(valueIDTyped)
}

// IDTyped reports whether the validating type carries xs:ID (I-016),
// independently of whether this value selected an ID member or item.
func (v Value) IDTyped() bool { return v.facts.has(valueIDTyped) }

// Equal compares values in their typed value space. It does not compare source
// lexical or canonical spellings.
func (v Value) Equal(other Value) bool {
	// A list has no identity kind and frames each item with the item's, so
	// empty lists of any item type are equal (I-017).
	if v.facts&other.facts&valueFacts(valueHasIdentity) == 0 || (v.facts^other.facts)&valueIdentityShape != 0 {
		return false
	}
	return v.identity == other.identity &&
		(v.facts&valueFacts(valueNamespacedAtom) == 0 || v.canonical == other.canonical) &&
		v.namespaces.equal(other.namespaces)
}

// Needs selects optional projections in a validation result.
type Needs uint8

const (
	// NeedCanonical requests the canonical lexical projection in a validation result.
	NeedCanonical Needs = 1 << iota
	// NeedIdentity requests the value-space identity projection.
	NeedIdentity
)

// Has reports whether n includes any bit of want.
func (n Needs) Has(want Needs) bool { return n&want != 0 }

type valueFlags uint8

const (
	valueList valueFlags = 1 << iota
	valueIDTyped
	valueQualifiedNames
	valueHasIdentity
	// valueNamespacedAtom marks a QName or NOTATION atom with a namespace
	// whose canonical or identity was requested, and valueAtomCanonical that
	// canonical was. valueListNamespaces marks a list with namespaces.
	valueNamespacedAtom
	valueAtomCanonical
	valueListNamespaces
)

// valueFacts holds three facts of a Value in one word: its valueFlags in the
// low byte, the primitive kind of its identity in the next, and above them
// the byte length IdentityTextBytes returns. Every validation call returns a
// Value by value, and one word here keeps a Value at 72 bytes on a 64-bit
// platform and its results in ten registers: with the namespaces pointer and
// these three as fields of their own, 80 bytes in twelve registers, those
// calls measured about a tenth slower (BenchmarkUnprojectedProbeOpposing).
// A length of maxIdentityTextBytes or more is held as maxIdentityTextBytes;
// the heap of a Go program is smaller.
type valueFacts uint64

const (
	valueFactsKindShift  = 8
	valueFactsTextShift  = 16
	maxIdentityTextBytes = 1<<48 - 1
	// valueIdentityShape is what two equal values agree on beside their
	// texts: being a list, being a QName or NOTATION atom with a namespace,
	// and the identity kind.
	valueIdentityShape = valueFacts(valueList|valueNamespacedAtom) | 0xff<<valueFactsKindShift
)

func (f valueFacts) has(flags valueFlags) bool { return f&valueFacts(flags) != 0 }

func (f valueFacts) with(flags valueFlags) valueFacts { return f | valueFacts(flags) }

func (f valueFacts) identityKind() primitiveKind {
	//nolint:gosec // the conversion keeps the byte that holds the kind.
	return primitiveKind(f >> valueFactsKindShift)
}

func (f valueFacts) identityTextBytes() int {
	// withIdentity holds at most maxIdentityTextBytes, which an int holds on
	// a 64-bit platform, and on a 32-bit one a length an int held.
	return int(f >> valueFactsTextShift)
}

// withIdentity returns f with an identity of kind whose canonical text is
// textBytes long.
func (f valueFacts) withIdentity(kind primitiveKind, textBytes int) valueFacts {
	//nolint:gosec // textBytes is a length, which is not negative.
	length := min(uint64(textBytes), maxIdentityTextBytes)
	return f | valueFacts(valueHasIdentity) | valueFacts(kind)<<valueFactsKindShift | valueFacts(length)<<valueFactsTextShift
}

// primitiveValueNeed reports which projections a primitive parser must
// retain for the enclosing value evaluation.
type primitiveValueNeed uint8

const (
	// primitiveNeedCanonical asks a primitive parser to retain canonical text.
	primitiveNeedCanonical primitiveValueNeed = 1 << iota
	// primitiveNeedLength asks a primitive parser to retain its length.
	primitiveNeedLength
	// primitiveNeedIdentity asks a primitive parser to retain identity data.
	primitiveNeedIdentity
)

// has reports whether n includes any primitive projection of want.
func (n primitiveValueNeed) has(want primitiveValueNeed) bool { return n&want != 0 }
