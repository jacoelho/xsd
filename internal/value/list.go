package value

import (
	"math"
	"strings"

	"github.com/jacoelho/xsd/internal/lex"
)

func (p *Program) evalList(id TypeID, t *typeDef, normalized string, options evalOptions) (parsedValue, error) {
	key, err := startListKey(t, normalized, options)
	if err != nil {
		return parsedValue{}, err
	}
	itemType := p.recordedTypeDef(t.listItem)
	if key == nil && options.needs == 0 && itemType.inputs.UnconstrainedString {
		return plainStringList(id, normalized, options.work)
	}
	// The record is about 800 bytes, so a constructor returning it would clear
	// and copy that much for every list.
	builder := listValueBuilder{
		value:      parsedValue{typeID: id, isList: true, listKey: key},
		needs:      options.needs,
		enumerated: p.namespaces,
		admitting:  options.admitting,
	}
	if itemType.variety == Atomic {
		builder.canonicalProjection = itemType.carriers
	} else {
		builder.collectItemIDs = t.carriers != 0
	}
	// Literal construction may skip the containing list's own facets, but an
	// item is a value of its declared item type and must always satisfy that
	// type's facets.
	options.enforceFacets = true
	// eval overwrites item whole, so one record serves every field.
	var item parsedValue
	for field := range lex.XMLFieldsSeq(normalized) {
		if builder.value.count == ^uint32(0) {
			return parsedValue{}, ErrLimit
		}
		builder.value.count++
		if _, err := p.eval(t.listItem, itemType, field, options, &item); err != nil {
			return parsedValue{}, err
		}
		builder.append(&item)
	}
	return builder.finish(), nil
}

// A nonempty collapsed list has one space between items. When no item
// can fail or contribute a projection, their byte lengths plus one per
// item cost exactly the normalized length plus one.
func plainStringList(id TypeID, normalized string, work *evaluationBudget) (parsedValue, error) {
	count, err := nonemptyListLength(normalized)
	if err != nil {
		return parsedValue{}, err
	}
	return parsedValue{typeID: id, isList: true, count: count}, work.charge(lexicalLength(len(normalized)))
}

// listValueBuilder accumulates one list value. enumerated is the program's
// table of enumeration namespaces. keyID is the ID the resolver gave the
// namespace of the last QName or NOTATION item of the key that is in one, and
// keyNumber the number of that namespace in the table.
type listValueBuilder struct {
	canonical  strings.Builder
	identity   ListIdentity
	ids        strings.Builder
	idrefs     strings.Builder
	namespaces listNamespaces
	enumerated *namespaceTable
	value      parsedValue
	keyNumber  uint32
	keyID      uint32
	needs      Needs
	admitting  bool
	// canonicalProjection is the carrier of an atomic item type: each item
	// projects its canonical text, so the canonical list is the projection.
	canonicalProjection identityCarriers
	// collectItemIDs concatenates the ID/IDREF projection of each item when
	// the projection depends on the union member that accepted it.
	collectItemIDs bool
}

// startListKey returns the start of a list's enumeration key, or nil when no
// enumeration can accept the list. One can for every list of a literal being
// admitted (keyEveryList), and otherwise for a list of at most K items, K
// being the largest item count of a list literal of any applicable
// enumeration. A longer list equals no literal and gets no key, so the key is
// the only storage a list holds for an enumeration. Every item is still
// evaluated and charged. A list of no items, whose normalized text is empty,
// has the key every such list shares.
func startListKey(t *typeDef, normalized string, options evalOptions) ([]byte, error) {
	if normalized == "" {
		return emptyListEnumerationKey[:], nil
	}
	itemLimit := max(options.listItemLimit, t.facets.enumItemLimit)
	if !options.keyEveryList && itemLimit == 0 {
		return nil, nil
	}
	count, err := nonemptyListLength(normalized)
	if err != nil {
		return nil, err
	}
	if !options.keyEveryList && count > itemLimit {
		return nil, nil
	}
	return append(make([]byte, 0, listKeyCapacity(len(normalized), uint64(count))), enumerationListKeyTag), nil
}

func nonemptyListLength(normalized string) (uint32, error) {
	return checkedUint32(1+strings.Count(normalized, " "), ErrLimit)
}

// listKeyCapacity returns the capacity a list key starts with, for a list of
// count items in textBytes of normalized text: the text and eight bytes an
// item. It holds a key whose items each encode to at most nine bytes more
// than their text, as a one-character float does. A key that needs more
// grows by appending.
func listKeyCapacity(textBytes int, count uint64) int {
	//nolint:gosec // textBytes is a string length and never negative; the sum is clamped to int.
	return int(min(uint64(textBytes)+8*count+2, math.MaxInt))
}

func (b *listValueBuilder) append(item *parsedValue) {
	if item.hasQualifiedNames() {
		b.value.listQualifiedNames = true
		b.appendName(&item.atom)
		return
	}
	if b.value.listKey != nil {
		// Items are atomic and their keys self-delimiting, so the tag and the
		// item sequence determine the list.
		b.value.listKey = appendAtomicEnumerationKey(b.value.listKey, &item.atom, b.enumerated)
	}
	if b.needs.Has(NeedCanonical) || b.canonicalProjection != 0 {
		b.appendCanonical(item.canonical)
	}
	if b.needs.Has(NeedIdentity) {
		b.identity.appendAtom(item.atom.kind, item.identity, item.textBytes())
	}
	if b.collectItemIDs {
		appendProjection(&b.ids, item.ids)
		appendProjection(&b.idrefs, item.idrefs)
	}
}

// appendName appends a QName or NOTATION item, which the list writes by the
// number of its namespace (listNamespaces).
func (b *listValueBuilder) appendName(atom *atomicValue) {
	kind, name := atom.kind, &atom.expandedName
	if b.admitting {
		b.appendAdmittedName(atom)
		return
	}
	if b.value.listKey != nil {
		b.appendNameKey(atom)
	}
	canonical, identity := b.needs.Has(NeedCanonical), b.needs.Has(NeedIdentity)
	if !canonical && !identity {
		return
	}
	var number uint32
	counted := len(name.Local)
	switch {
	case name.Namespace == "":
	case b.namespaces.isFirst(atom.namespaceID):
		number = 1
	default:
		var nameBytes int
		number, nameBytes = b.namespaces.number(name.Namespace, atom.namespaceID)
		counted += nameBytes
	}
	if canonical {
		b.separateCanonical()
		writeNameReference(&b.canonical, number, name.Local)
	}
	if identity {
		b.identity.appendName(kind, number, name.Local, counted)
	}
}

// appendAdmittedName appends a QName or NOTATION item of a literal being
// admitted, which has a key and asks for canonical text alone
// (Builder.AdmitEnumeration). It interns the item's namespace and writes the
// item by reference.
func (b *listValueBuilder) appendAdmittedName(atom *atomicValue) {
	name := &atom.expandedName
	number := b.enumerated.intern(name.Namespace, atom.namespaceID)
	b.value.listKey = appendNameEnumerationKey(append(b.value.listKey, byte(atom.kind)), number, name.Local)
	b.separateCanonical()
	writeNameReference(&b.canonical, number, name.Local)
}

func (b *listValueBuilder) separateCanonical() {
	if b.canonical.Len() != 0 {
		b.canonical.WriteByte(' ')
	}
}

// appendNameKey appends the key of a QName or NOTATION item, or drops the
// list's key when no enumeration literal has the item's namespace: the list
// then equals no literal. An item in the namespace of the item before it
// repeats no lookup.
func (b *listValueBuilder) appendNameKey(atom *atomicValue) {
	kind, name := atom.kind, &atom.expandedName
	var number uint32
	if name.Namespace != "" {
		if atom.namespaceID != b.keyID {
			looked, known := b.enumerated.lookup(name.Namespace, atom.namespaceID)
			if !known {
				b.value.listKey = nil
				return
			}
			b.keyID, b.keyNumber = atom.namespaceID, looked
		}
		number = b.keyNumber
	}
	b.value.listKey = appendNameEnumerationKey(append(b.value.listKey, byte(kind)), number, name.Local)
}

func (b *listValueBuilder) appendCanonical(text string) {
	b.separateCanonical()
	b.canonical.WriteString(text)
}

func appendProjection(out *strings.Builder, text string) {
	if text == "" {
		return
	}
	if out.Len() != 0 {
		out.WriteByte(' ')
	}
	out.WriteString(text)
}

func (b *listValueBuilder) finish() parsedValue {
	b.value.canonical = b.canonical.String()
	b.value.namespaces = b.namespaces.first
	if b.needs.Has(NeedIdentity) {
		b.value.identity = b.identity.framed.String()
		b.value.canonicalTextBytes = b.identity.textBytes
		b.value.identityReady = true
	}
	switch {
	case b.collectItemIDs:
		b.value.ids = b.ids.String()
		b.value.idrefs = b.idrefs.String()
	case b.canonicalProjection&carriesID != 0:
		b.value.ids = b.value.canonical
	case b.canonicalProjection != 0:
		b.value.idrefs = b.value.canonical
	}
	return b.value
}
