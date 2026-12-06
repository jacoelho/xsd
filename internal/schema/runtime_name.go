package schema

import (
	"math"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/value"
)

// RuntimeName is an XML name resolved against the runtime name table when known.
// The zero value is the absent name. Build one with Schema.ResolveName or
// Schema.ResolveSymbols.
type RuntimeName struct {
	ns    string
	local string
	// name holds the ID of each part the name table interns and nameIDLimit
	// for a part it does not, so it identifies the namespace of a name whose
	// local name the schema does not know.
	name  QName
	known bool
}

// Namespace returns the namespace URI of n.
func (n RuntimeName) Namespace() string { return n.ns }

// Local returns the local name of n.
func (n RuntimeName) Local() string { return n.local }

// LookupQName returns the runtime LookupQName of n and whether the schema knows it. The
// LookupQName of a name the schema does not know still finds the name tests of its
// namespace in an IdentityDispatchRead.
func (n RuntimeName) LookupQName() (QName, bool) { return n.name, n.known }

// Quoted renders n as a quoted expanded name for diagnostics.
func (n RuntimeName) Quoted() string {
	return diagnostictext.ExpandedName(n.ns, n.local)
}

// ResolveName returns the runtime name for a namespace URI and local name,
// known when the schema's name table interns both.
func (rt *Schema) ResolveName(ns, local string) RuntimeName {
	return runtimeNameOf(rt.NamespaceSymbol(ns), rt.LocalSymbol(local), ns, local)
}

// ResolveSymbols returns what ResolveName returns for ns and local, without
// looking up the part whose symbol namespace or local is. A zero symbol
// stands for one the caller does not have, and only that part is looked up:
// a namespace symbol is kept whether or not the local name has one, so the
// namespace name is not read.
func (rt *Schema) ResolveSymbols(namespace, local uint32, ns, name string) RuntimeName {
	if namespace == 0 {
		namespace = rt.NamespaceSymbol(ns)
	}
	if local == 0 {
		local = rt.LocalSymbol(name)
	}
	return runtimeNameOf(namespace, local, ns, name)
}

// runtimeNameOf returns the runtime name of ns and local from their symbols,
// neither of them zero.
func runtimeNameOf(namespace, local uint32, ns, name string) RuntimeName {
	return RuntimeName{
		ns:    ns,
		local: name,
		name:  QName{namespace: namespaceOfSymbol(namespace), local: localNameID(local - 1)},
		known: namespace != unknownNameSymbol && local != unknownNameSymbol,
	}
}

// NamespaceSymbol returns the symbol of a namespace name for ResolveSymbols;
// the empty string names no namespace.
func (rt *Schema) NamespaceSymbol(uri string) uint32 {
	id, ok := rt.program.Names.namespaceID(uri)
	if !ok {
		return unknownNameSymbol
	}
	return namespaceSymbol(id)
}

// LocalSymbol returns the symbol of a local name for ResolveSymbols.
func (rt *Schema) LocalSymbol(local string) uint32 {
	id, ok := rt.program.Names.localIndex[local]
	if !ok {
		return unknownNameSymbol
	}
	return uint32(id) + 1
}

// unknownNameSymbol is the symbol of a name the name table does not intern.
// Every other symbol is the name's ID plus one, so no symbol is zero, and
// unknownNameSymbol stands for the ID nameIDLimit.
const unknownNameSymbol = ^uint32(0)

// nameIDLimit is the first ID no namespace or local name takes, so that no
// name's symbol is unknownNameSymbol.
const nameIDLimit = unknownNameSymbol - 1

func namespaceSymbol(id namespaceID) uint32 { return uint32(id) + 1 }

// namespaceOfSymbol returns the namespace that symbol, a result of
// namespaceSymbol, stands for.
func namespaceOfSymbol(symbol uint32) namespaceID { return namespaceID(symbol - 1) }

// NamespaceInterned reports whether symbol, which a reader holds for a
// namespace (NamespaceSymbol), is not that of a name the name table lacks.
// It is true of a zero symbol, which stands for one the reader does not hold.
func NamespaceInterned(symbol uint32) bool { return symbol != unknownNameSymbol }

// ScopedNamespaceID returns the value.ExpandedName NamespaceID of a
// namespace the name table does not intern. scoped tells the namespace from
// the others in scope and is zero when nothing does, as is then the ID. The
// ID of a namespace the table interns is its symbol, which no ID returned
// here equals.
func (rt *Schema) ScopedNamespaceID(scoped uint32) uint32 {
	//nolint:gosec // nextNamespaceID keeps the count below nameIDLimit.
	interned := uint32(len(rt.program.Names.namespaces))
	if scoped == 0 || scoped > math.MaxUint32-interned {
		return 0
	}
	return interned + scoped
}

// LookupValueName returns the runtime QName of a name a QName resolver
// returned. A namespace the resolver identified (NamespaceSymbol,
// ScopedNamespaceID) is found by its ID, and its name is not read.
func (rt *Schema) LookupValueName(name value.ExpandedName) (QName, bool) {
	names := &rt.program.Names
	local, ok := names.localIndex[name.Local]
	if !ok {
		return QName{}, false
	}
	switch id := name.NamespaceID; {
	case name.Namespace == "":
		return QName{namespace: emptyNamespaceID, local: local}, true
	case id == 0:
		namespace, interned := names.nsIndex[name.Namespace]
		return QName{namespace: namespace, local: local}, interned
	case uint64(id) > uint64(len(names.namespaces)):
		return QName{}, false
	default:
		return QName{namespace: namespaceOfSymbol(id), local: local}, true
	}
}
