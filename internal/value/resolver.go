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
	// program return: names in namespaces have equal IDs exactly when they
	// are in one namespace, so value compares the IDs and reads neither
	// name. It is not zero for a name in a namespace, which fails with
	// ErrMetadata otherwise, and is not read for a name in none.
	NamespaceID uint32
}

// QNameResolver resolves one lexical QName into an expanded name. The boolean
// reports whether the lexical value was resolved in the active namespace
// context. The namespace name is the resolver's to vouch for: it is one an XML
// reader decoded, and value does not validate it. A Value holds the string
// returned, not a copy, so a resolver that returns one string for a namespace
// lets every value in it share the name.
type QNameResolver func(string) (ExpandedName, bool)
