package schema

import (
	"cmp"
	"slices"
	"strings"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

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
	return QName{namespace: noNamespace, local: noLocalName}
}

const (
	// emptyNamespaceID is the name-table ID for the empty namespace URI.
	emptyNamespaceID namespaceID = 0
	// noNamespace is the absent namespace sentinel.
	noNamespace = namespaceID(invalidID)
	// noLocalName is the absent local-name sentinel.
	noLocalName = localNameID(invalidID)
)

var (
	// errNameLimit reports that the configured total name limit was exceeded.
	errNameLimit = xsderrors.New(xsderrors.CodeSchemaLimit, "schema names exceed "+optionMaxSchemaNames, nil)
	// errNamespaceLimit reports that no namespace ID below nameIDLimit is left.
	errNamespaceLimit = xsderrors.New(xsderrors.CodeSchemaLimit, "schema namespace limit exceeded", nil)
	// errLocalNameLimit reports that no local-name ID below nameIDLimit is left.
	errLocalNameLimit = xsderrors.New(xsderrors.CodeSchemaLimit, "schema local-name limit exceeded", nil)
)

// ExpandedName is a namespace URI and local-name pair.
type ExpandedName struct {
	Namespace string
	Local     string
}

// nameTable interns namespace URIs and local names for a runtime schema.
type nameTable struct {
	nsIndex    map[string]namespaceID
	localIndex map[string]localNameID
	// arena holds the bytes of the names this table copied. Copies of the
	// table share it, so every copy appends to the same unwritten tail.
	arena      *nameArena
	namespaces []string
	locals     []string
	maxNames   int
}

// nameArenaChunk is the size of a full nameArena chunk. A name longer than a
// quarter chunk gets its own allocation, so at most a quarter chunk is left
// unused when a chunk is replaced. The first chunk is nameArenaFirstChunk
// bytes, which holds the names every runtime name table is seeded with
// (newRuntimeNameTable), and each next chunk doubles up to a full one, so a
// schema with few names does not pay for a full chunk.
const (
	nameArenaChunk      = 4096
	nameArenaFirstChunk = 512
)

// nameArena stores the bytes of copied names in chunks, one allocation per
// chunk instead of one per name. Each chunk is a strings.Builder grown once to
// its capacity, so writing a name never moves the bytes of names already
// stored, and each name is a substring of the chunk's String. A nameArena
// holds a strings.Builder, so it is used through one pointer.
type nameArena struct {
	chunk strings.Builder
}

func newNameArena() *nameArena {
	return new(nameArena)
}

// store returns a copy of name that shares no memory with name.
func (a *nameArena) store(name string) string {
	if name == "" {
		return ""
	}
	if len(name) > nameArenaChunk/4 {
		return strings.Clone(name)
	}
	if a.chunk.Cap()-a.chunk.Len() < len(name) {
		size := nameArenaFirstChunk
		if a.chunk.Cap() > 0 {
			size = min(2*a.chunk.Cap(), nameArenaChunk)
		}
		a.chunk = strings.Builder{}
		a.chunk.Grow(max(size, len(name)))
	}
	start := a.chunk.Len()
	a.chunk.WriteString(name)
	return a.chunk.String()[start:]
}

// nameReadView is a validation view over published names.
type nameReadView struct {
	nsIndex    map[string]namespaceID
	localIndex map[string]localNameID
	namespaces []publishedNamespace
}

// publishedNamespace is a namespace name of a published schema and its rank,
// the position of the name among the names of the schema in the order of
// compareNamespaceURI. A diagnostic orders namespaces by rank and so reads
// no name.
type publishedNamespace struct {
	name string
	rank uint32
	// id is the ID of the namespace, the index of its entry.
	// newNameReadView finds the entry by it after ordering the entries by
	// name.
	id namespaceID
}

// newNameReadView returns the read view of names. It shares the indexes of
// names, which must not intern another name afterwards, and copies the
// namespace list to drop the capacity interning grew it with.
func newNameReadView(names *nameTable) nameReadView {
	namespaces := make([]publishedNamespace, len(names.namespaces))
	for id, name := range names.namespaces {
		namespaces[id] = publishedNamespace{name: name, id: namespaceID(id)}
	}
	slices.SortFunc(namespaces, func(a, b publishedNamespace) int {
		return compareNamespaceURI(a.name, b.name)
	})
	for rank := range namespaces {
		namespaces[rank].rank = uint32(rank)
	}
	for at := range namespaces {
		for id := namespaces[at].id; int(id) != at; id = namespaces[at].id {
			namespaces[at], namespaces[id] = namespaces[id], namespaces[at]
		}
	}
	return nameReadView{
		nsIndex:    names.nsIndex,
		localIndex: names.localIndex,
		namespaces: namespaces,
	}
}

// compareNamespaces orders namespaces a and b as compareNamespaceURI orders
// their names, by rank.
func (v nameReadView) compareNamespaces(a, b namespaceID) int {
	return cmp.Compare(v.namespaces[a].rank, v.namespaces[b].rank)
}

// namespaceID returns the ID of a namespace name; the empty string names no
// namespace.
func (v nameReadView) namespaceID(ns string) (namespaceID, bool) {
	if ns == "" {
		return emptyNamespaceID, true
	}
	id, ok := v.nsIndex[ns]
	return id, ok
}

// Namespace returns the URI for id, or "" when id is not valid.
func (v nameReadView) Namespace(id namespaceID) string {
	if !validRuntimeID(uint32(id), len(v.namespaces)) {
		return ""
	}
	return v.namespaces[id].name
}

var requiredRuntimeNamespaces = []string{
	vocab.EmptyNamespaceURI,
	vocab.XSDNamespaceURI,
	vocab.XSINamespaceURI,
	vocab.XMLNamespaceURI,
	vocab.XMLNSNamespaceURI,
}

var requiredRuntimeNames = builtinXSIAttributeNames()

// newRuntimeNameTable returns a runtime name table seeded with required XML
// Schema namespaces and XSI attribute names.
func newRuntimeNameTable(maxNames int) (nameTable, error) {
	return newBoundedNameTable(
		maxNames,
		requiredRuntimeNamespaces,
		requiredRuntimeNames,
		runtimeNameLocalCapacity(),
	)
}

func newBoundedNameTable(maxNames int, requiredNamespaces []string, requiredNames []ExpandedName, localCap int) (nameTable, error) {
	namespaceCap := max(1, len(requiredNamespaces))
	localCap = max(localCap, len(requiredNames))
	n := nameTable{
		nsIndex:    make(map[string]namespaceID, namespaceCap),
		localIndex: make(map[string]localNameID, localCap),
		namespaces: make([]string, 0, namespaceCap),
		locals:     make([]string, 0, localCap),
		maxNames:   maxNames,
	}
	interner := newNameInterner(&n)
	if _, err := interner.InternNamespace(vocab.EmptyNamespaceURI); err != nil {
		return nameTable{}, err
	}
	for _, uri := range requiredNamespaces {
		if uri == vocab.EmptyNamespaceURI {
			continue
		}
		if _, err := interner.InternNamespace(uri); err != nil {
			return nameTable{}, err
		}
	}
	for _, name := range requiredNames {
		if _, err := interner.InternQName(name.Namespace, name.Local); err != nil {
			return nameTable{}, err
		}
	}
	return n, nil
}

func runtimeNameLocalCapacity() int {
	return len(requiredRuntimeNames) +
		int(builtinSchemaSimpleTypeCount) +
		1 // xs:anyType
}

// NameCount returns the total number of interned namespace URIs and local names.
func (n *nameTable) NameCount() int {
	return len(n.namespaces) + len(n.locals)
}

// Validate reports whether n is internally consistent and contains required names.
func (n *nameTable) Validate(requiredNamespaces []string, requiredNames []ExpandedName) error {
	if len(n.namespaces) == 0 || n.namespaces[emptyNamespaceID] != vocab.EmptyNamespaceURI {
		return newBuildDefect("name table must reserve namespace zero for the empty namespace")
	}
	if len(n.nsIndex) != len(n.namespaces) {
		return newBuildDefect("name table namespace index size does not match namespace slice")
	}
	if len(n.localIndex) != len(n.locals) {
		return newBuildDefect("name table local index size does not match local slice")
	}
	if err := n.validateNamespaceIndex(); err != nil {
		return err
	}
	if err := n.validateLocalIndex(); err != nil {
		return err
	}
	if err := n.validateRequiredNamespaces(requiredNamespaces); err != nil {
		return err
	}
	return n.validateRequiredNames(requiredNames)
}

func (n *nameTable) validateNamespaceIndex() error {
	for i, uri := range n.namespaces {
		id, ok := n.nsIndex[uri]
		if !ok || id != namespaceID(i) {
			return newBuildDefect("name table namespace index does not match namespace slice")
		}
	}
	for uri, id := range n.nsIndex {
		if !validRuntimeID(uint32(id), len(n.namespaces)) || n.namespaces[id] != uri {
			return newBuildDefect("name table namespace slice does not match namespace index")
		}
	}
	return nil
}

func (n *nameTable) validateLocalIndex() error {
	for i, local := range n.locals {
		id, ok := n.localIndex[local]
		if !ok || id != localNameID(i) {
			return newBuildDefect("name table local index does not match local slice")
		}
	}
	for local, id := range n.localIndex {
		if !validRuntimeID(uint32(id), len(n.locals)) || n.locals[id] != local {
			return newBuildDefect("name table local slice does not match local index")
		}
	}
	return nil
}

func (n *nameTable) validateRequiredNamespaces(required []string) error {
	for _, uri := range required {
		id, ok := n.LookupNamespace(uri)
		if !ok || n.Namespace(id) != uri {
			return newBuildDefect("name table is missing required namespace")
		}
	}
	return nil
}

func (n *nameTable) validateRequiredNames(required []ExpandedName) error {
	for _, name := range required {
		q, ok := n.LookupQName(name.Namespace, name.Local)
		if !ok || !n.ValidQName(q) {
			return newBuildDefect("name table is missing required name")
		}
	}
	return nil
}

// ValidQName reports whether q indexes interned namespace and local names.
func (n *nameTable) ValidQName(q QName) bool {
	return validRuntimeID(uint32(q.namespace), len(n.namespaces)) &&
		validRuntimeID(uint32(q.local), len(n.locals))
}

// ValidNamespaceID reports whether id indexes an interned namespace URI.
func (n *nameTable) ValidNamespaceID(id namespaceID) bool {
	return validRuntimeID(uint32(id), len(n.namespaces))
}

// LookupNamespace returns the interned namespace ID for uri.
func (n *nameTable) LookupNamespace(uri string) (namespaceID, bool) {
	id, ok := n.nsIndex[uri]
	return id, ok
}

// LookupLocal returns the interned local-name ID for local.
func (n *nameTable) LookupLocal(local string) (localNameID, bool) {
	id, ok := n.localIndex[local]
	return id, ok
}

// LookupQName returns the interned QName for ns and local.
func (n *nameTable) LookupQName(ns, local string) (QName, bool) {
	if ns == "" {
		localID, ok := n.LookupLocal(local)
		if !ok {
			return QName{}, false
		}
		return QName{namespace: emptyNamespaceID, local: localID}, true
	}
	nsID, ok := n.LookupNamespace(ns)
	if !ok {
		return QName{}, false
	}
	localID, ok := n.LookupLocal(local)
	if !ok {
		return QName{}, false
	}
	return QName{namespace: nsID, local: localID}, true
}

// Namespace returns the URI for id, or "" when id is not valid.
func (n *nameTable) Namespace(id namespaceID) string {
	if !n.ValidNamespaceID(id) {
		return ""
	}
	return n.namespaces[id]
}

// Local returns the local name for id, or "" when id is not valid.
func (n *nameTable) Local(id localNameID) string {
	if !validRuntimeID(uint32(id), len(n.locals)) {
		return ""
	}
	return n.locals[id]
}

// Format returns q as a bounded, escaped expanded name for diagnostics.
func (n *nameTable) Format(q QName) string {
	return diagnostictext.ExpandedName(n.Namespace(q.namespace), n.Local(q.local))
}

// nameInterner interns names into a nameTable. A name the table does not hold
// yet is copied into the table's nameArena before it is stored: callers pass
// substrings of attribute values and XPath expressions, and the table outlives
// them, so storing the substring would retain the whole source string for the
// life of the engine. A name the table already holds is found without copying.
//
// Finding a namespace reads its name. A schema can name one long namespace
// any number of times, and only a charge bounds that work, so an interner
// with a work budget first charges it one step for each
// namespaceNameBytesPerStep bytes of the namespace name. An interner without
// one interns a fixed set of names.
type nameInterner struct {
	table *nameTable
	work  *workBudget
}

// namespaceNameBytesPerStep is how much of a namespace name one step of the
// compiler's dependency work pays for each time the compiler looks the name
// up.
const namespaceNameBytesPerStep = 4 << 10

// newNameInterner returns an interner that writes to table and charges
// nothing.
func newNameInterner(table *nameTable) nameInterner {
	return nameInterner{table: table}
}

// chargeNamespaceLookup charges one lookup of the namespace name uri.
func (n nameInterner) chargeNamespaceLookup(uri string) error {
	if n.work == nil {
		return nil
	}
	return n.work.spend(len(uri) / namespaceNameBytesPerStep)
}

// own returns the string the table stores for a name it does not hold yet.
func (n nameInterner) own(name string) string {
	if n.table.arena == nil {
		n.table.arena = newNameArena()
	}
	return n.table.arena.store(name)
}

// InternNamespace interns uri and returns its namespace ID.
func (n nameInterner) InternNamespace(uri string) (namespaceID, error) {
	if err := n.chargeNamespaceLookup(uri); err != nil {
		return noNamespace, err
	}
	table := n.table
	if id, ok := table.nsIndex[uri]; ok {
		return id, nil
	}
	if err := table.checkLimit(1); err != nil {
		return noNamespace, err
	}
	id, err := nextNamespaceID(len(table.namespaces))
	if err != nil {
		return noNamespace, err
	}
	uri = n.own(uri)
	table.namespaces = append(table.namespaces, uri)
	table.nsIndex[uri] = id
	return id, nil
}

// InternQName interns ns and local and returns the corresponding QName.
func (n nameInterner) InternQName(ns, local string) (QName, error) {
	if err := n.chargeNamespaceLookup(ns); err != nil {
		return QName{}, err
	}
	table := n.table
	nsID, nsOK := table.nsIndex[ns]
	localID, localOK := table.localIndex[local]
	need := 0
	if !nsOK {
		need++
	}
	if !localOK {
		need++
	}
	if err := table.checkLimit(need); err != nil {
		return QName{}, err
	}
	if !nsOK {
		next, err := nextNamespaceID(len(table.namespaces))
		if err != nil {
			return QName{}, err
		}
		nsID = next
		ns = n.own(ns)
		table.namespaces = append(table.namespaces, ns)
		table.nsIndex[ns] = nsID
	}
	if !localOK {
		next, err := n.addLocal(local)
		if err != nil {
			return QName{}, err
		}
		localID = next
	}
	return QName{namespace: nsID, local: localID}, nil
}

// InternLocalName interns local and returns the QName it has in namespace,
// which the table interns. It reads no namespace name and so charges nothing.
func (n nameInterner) InternLocalName(namespace namespaceID, local string) (QName, error) {
	table := n.table
	id, ok := table.localIndex[local]
	if !ok {
		if err := table.checkLimit(1); err != nil {
			return QName{}, err
		}
		next, err := n.addLocal(local)
		if err != nil {
			return QName{}, err
		}
		id = next
	}
	return QName{namespace: namespace, local: id}, nil
}

// addLocal stores a local name the table does not hold, after checkLimit
// admitted it.
func (n nameInterner) addLocal(local string) (localNameID, error) {
	table := n.table
	id, err := nextLocalNameID(len(table.locals))
	if err != nil {
		return noLocalName, err
	}
	local = n.own(local)
	table.locals = append(table.locals, local)
	table.localIndex[local] = id
	return id, nil
}

func (n *nameTable) checkLimit(need int) error {
	if n.maxNames <= 0 || need <= 0 {
		return nil
	}
	if n.NameCount()+need > n.maxNames {
		return errNameLimit
	}
	return nil
}

func nextNamespaceID(n int) (namespaceID, error) {
	id, ok := newNameID(n)
	if !ok {
		return noNamespace, errNamespaceLimit
	}
	return namespaceID(id), nil
}

func nextLocalNameID(n int) (localNameID, error) {
	id, ok := newNameID(n)
	if !ok {
		return noLocalName, errLocalNameLimit
	}
	return localNameID(id), nil
}

func newNameID(n int) (uint32, bool) {
	if n < 0 || uint64(n) >= uint64(nameIDLimit) {
		return 0, false
	}
	return uint32(n), true
}
