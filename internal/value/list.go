package value

import (
	"math"
	"strings"

	"github.com/jacoelho/xsd/internal/lex"
)

func (p *Program) evalList(id TypeID, t *typeDef, normalized string, options evalOptions) (parsedValue, error) {
	builder, err := p.newListValueBuilder(id, t, normalized, options)
	if err != nil {
		return parsedValue{}, err
	}
	// Literal construction may skip the containing list's own facets, but an
	// item is a value of its declared item type and must always satisfy that
	// type's facets.
	options.enforceFacets = true
	// eval overwrites item whole, so one record serves every field.
	var item parsedValue
	for start := 0; ; {
		field, next, ok := lex.NextXMLField(normalized, start)
		if !ok {
			break
		}
		if builder.value.count == ^uint32(0) {
			return parsedValue{}, ErrLimit
		}
		builder.value.count++
		if _, err := p.eval(t.listItem, field, options, &item); err != nil {
			return parsedValue{}, err
		}
		builder.append(&item)
		start = next
	}
	return builder.finish(), nil
}

// listValueBuilder accumulates one list value. enumerated is the program's
// table of enumeration namespaces. keyNamespace is the namespace name of the
// last QName or NOTATION item the key holds and keyID the ID its resolver
// gave it, with its number in the table (keyNumber) unless no literal has it
// (keyUnknown).
type listValueBuilder struct {
	canonical      strings.Builder
	identity       strings.Builder
	ids            strings.Builder
	idrefs         strings.Builder
	namespaces     listNamespaces
	enumerated     *namespaceTable
	keyNamespace   string
	value          parsedValue
	keyNumber      uint32
	keyID          uint32
	identityLength [20]byte
	needs          Needs
	keyUnknown     bool
	admitting      bool
	// canonicalProjection is the carrier of an atomic item type: each item
	// projects its canonical text, so the canonical list is the projection.
	canonicalProjection identityCarriers
	// collectItemIDs concatenates the ID/IDREF projection of each item when
	// the projection depends on the union member that accepted it.
	collectItemIDs bool
}

// newListValueBuilder starts the list's enumeration key only when an
// enumeration can accept the list: for every list of a literal being admitted
// (keyEveryList), and otherwise for a list of at most K items, K being the
// largest item count of a list literal of any applicable enumeration. A longer
// list equals no literal and gets no key, so the key is the only storage a
// list holds for an enumeration. Every item is still evaluated and charged.
// A list of no items, whose normalized text is empty, has the key every such
// list shares.
func (p *Program) newListValueBuilder(id TypeID, t *typeDef, normalized string, options evalOptions) (listValueBuilder, error) {
	itemLimit := max(options.listItemLimit, t.facets.enumItemLimit)
	b := listValueBuilder{
		value:      parsedValue{typeID: id, isList: true},
		needs:      options.needs,
		enumerated: p.namespaces,
		admitting:  options.admitting,
	}
	if item, ok := p.typeDef(t.listItem); ok && item.variety == Atomic {
		b.canonicalProjection = item.carriers
	} else {
		b.collectItemIDs = t.carriers != 0
	}
	if normalized == "" {
		b.value.listKey = emptyListEnumerationKey[:]
		return b, nil
	}
	if !options.keyEveryList && itemLimit == 0 {
		return b, nil
	}
	count := uint64(lex.XMLFieldCount(normalized)) //nolint:gosec // A field count is non-negative.
	if count > uint64(^uint32(0)) {
		return listValueBuilder{}, ErrLimit
	}
	if !options.keyEveryList && count > uint64(itemLimit) {
		return b, nil
	}
	b.value.listKey = append(make([]byte, 0, listKeyCapacity(len(normalized), count)), enumerationListKeyTag)
	return b, nil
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
		b.appendIdentity(item)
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
	case b.namespaces.isFirst(name.Namespace, atom.namespaceID):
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
		if b.value.count > 1 {
			b.value.canonicalTextBytes++
		}
		b.value.canonicalTextBytes += counted
		appendPrimitiveIdentityItemFrame(&b.identity, kind, nameReferenceBytes(number, name.Local), &b.identityLength)
		writeNameReference(&b.identity, number, name.Local)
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
// costs no lookup, which would read the namespace name.
func (b *listValueBuilder) appendNameKey(atom *atomicValue) {
	kind, name := atom.kind, &atom.expandedName
	if !b.keyNamespaceOf(name.Namespace, atom.namespaceID) {
		number, known := b.enumerated.lookup(name.Namespace, atom.namespaceID)
		b.keyNamespace, b.keyID, b.keyNumber, b.keyUnknown = name.Namespace, atom.namespaceID, number, !known
	}
	if b.keyUnknown {
		b.value.listKey = nil
		return
	}
	b.value.listKey = appendNameEnumerationKey(append(b.value.listKey, byte(kind)), b.keyNumber, name.Local)
}

// keyNamespaceOf reports whether namespace, which the resolver gave id, is
// that of the item before: by ID when the resolver identifies both.
func (b *listValueBuilder) keyNamespaceOf(namespace string, id uint32) bool {
	if id != 0 && b.keyID != 0 {
		return id == b.keyID
	}
	return namespace == b.keyNamespace
}

func (b *listValueBuilder) appendCanonical(text string) {
	if b.canonical.Len() != 0 {
		b.canonical.WriteByte(' ')
	}
	b.canonical.WriteString(text)
}

func (b *listValueBuilder) appendIdentity(item *parsedValue) {
	if b.value.count > 1 {
		b.value.canonicalTextBytes++
	}
	b.value.canonicalTextBytes += item.textBytes()
	appendPrimitiveIdentityItem(&b.identity, item.atom.kind, item.identity, &b.identityLength)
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
		b.value.identity = b.identity.String()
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
