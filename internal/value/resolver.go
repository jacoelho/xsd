package value

// Resolver supplies the context-sensitive QName and NOTATION decisions that
// value validation cannot own. A nil function means no namespace context.
type Resolver struct {
	QName    QNameResolver
	Notation func(name ExpandedName) bool
}

// ExpandedName is the namespace URI and local-name pair returned by QName
// resolution. A QName or NOTATION value keeps the two names and not
// NamespaceID.
type ExpandedName struct {
	Namespace string
	Local     string
	// NamespaceID identifies Namespace among the names the resolvers of one
	// program return, or is zero when the resolver identifies none. Names
	// with equal non-zero IDs are in one namespace and names with different
	// non-zero IDs are in different ones, so value compares the IDs and
	// reads neither name. A resolver gives one namespace the same ID, or
	// none, throughout a value. Builder.AdmitEnumeration requires the ID of
	// every namespace of a literal, so a program finds an identified
	// namespace among its literals by ID.
	NamespaceID uint32
}

// equalExpandedNames reports whether two QName or NOTATION values are the
// same name.
func equalExpandedNames(a, b atomName) bool {
	return a == b
}

// QNameResolver resolves one lexical QName into an expanded name. The boolean
// reports whether the lexical value was resolved in the active namespace
// context. The namespace name is the resolver's to vouch for: it is one an XML
// reader decoded, and value does not validate it. A Value holds the string
// returned, not a copy, so a resolver that returns one string for a namespace
// lets every value in it share the name.
type QNameResolver func(string) (ExpandedName, bool)
