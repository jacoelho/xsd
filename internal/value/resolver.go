package value

import (
	"errors"

	"github.com/jacoelho/xsd/internal/lex"
)

// Resolver supplies the context-sensitive QName and NOTATION decisions that
// value validation cannot own. A nil function means no namespace context.
type Resolver struct {
	Namespace NamespaceResolver
	Notation  func(name ExpandedName) bool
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

// Namespace pairs a borrowed namespace name with its identity in the program.
type Namespace struct {
	URI string
	ID  uint32
}

// NamespaceResolver looks up a prefix, including the empty default prefix.
// Return the zero namespace for no default, ErrUnresolvedQName for an unbound
// prefix and any other error to abort evaluation, even within a union.
type NamespaceResolver func(prefix string) (Namespace, error)

// ErrUnresolvedQName reports a well-formed QName with no prefix binding.
var ErrUnresolvedQName error = lexicalError("unresolved QName")

// NamespaceError preserves a resolver failure through member selection and
// diagnostic rendering so the caller can recover the original diagnostic.
type NamespaceError struct{ cause error }

func (e *NamespaceError) Error() string { return e.cause.Error() }
func (e *NamespaceError) Unwrap() error { return e.cause }

// ResolveQName resolves a whitespace-normalized lexical QName. Without
// namespace context only an unprefixed name resolves.
func (resolve NamespaceResolver) ResolveQName(normalized string) (ExpandedName, error) {
	parts, ok := lex.SplitQName(normalized)
	if !ok {
		return ExpandedName{}, errInvalidQName
	}
	if resolve == nil {
		if parts.Prefix != "" {
			return ExpandedName{}, ErrUnresolvedQName
		}
		return ExpandedName{Local: parts.Local}, nil
	}
	ns, err := resolve(parts.Prefix)
	if err != nil {
		if errors.Is(err, ErrUnresolvedQName) {
			return ExpandedName{}, ErrUnresolvedQName
		}
		return ExpandedName{}, &NamespaceError{cause: err}
	}
	if ns.URI != "" && ns.ID == 0 {
		return ExpandedName{}, ErrMetadata
	}
	return ExpandedName{Namespace: ns.URI, Local: parts.Local, NamespaceID: ns.ID}, nil
}
