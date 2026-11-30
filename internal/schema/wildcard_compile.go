package schema

import (
	"strings"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"

	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/xsderrors"
)

const (
	wildcardNamespaceAny             = "##any"
	wildcardNamespaceOther           = "##other"
	wildcardNamespaceLocal           = "##local"
	wildcardNamespaceTargetNamespace = "##targetNamespace"
)

// wildcardNamespaceSyntax is a wildcard namespace attribute as its start tag
// admitted it. The zero value is ##any, which an absent attribute means.
// ##targetNamespace stays symbolic because a chameleon document is compiled
// once per target namespace it adopts.
type wildcardNamespaceSyntax struct {
	// members is the admitted list when mode is wildcardList: each field is
	// ##local, ##targetNamespace or a namespace name.
	members string
	mode    wildcardMode
}

// parseWildcardNamespaceSyntax parses a wildcard namespace attribute: ##any
// or ##other alone, or a list of namespace names, ##local and
// ##targetNamespace.
func parseWildcardNamespaceSyntax(nsSpec string) (wildcardNamespaceSyntax, error) {
	switch nsSpec {
	case wildcardNamespaceAny:
		return wildcardNamespaceSyntax{mode: wildcardAny}, nil
	case wildcardNamespaceOther:
		return wildcardNamespaceSyntax{mode: wildcardOther}, nil
	case wildcardNamespaceLocal:
		return wildcardNamespaceSyntax{mode: wildcardLocal}, nil
	case wildcardNamespaceTargetNamespace:
		return wildcardNamespaceSyntax{mode: wildcardTargetNamespace}, nil
	}
	for part := range lex.XMLFieldsSeq(nsSpec) {
		if err := checkWildcardNamespaceMember(part); err != nil {
			return wildcardNamespaceSyntax{}, err
		}
	}
	return wildcardNamespaceSyntax{members: nsSpec, mode: wildcardList}, nil
}

// newWildcardRuntime builds the wildcard that an admitted namespace attribute
// and processContents mode denote in a document whose target namespace is
// targetNS, and interns its namespaces.
func newWildcardRuntime(names nameInterner, namespace wildcardNamespaceSyntax, process ProcessContents, targetNS string) (wildcardRuntime, error) {
	wildcard := wildcardRuntime{Mode: namespace.mode, Process: process}
	switch namespace.mode {
	case wildcardAny, wildcardLocal:
	case wildcardOther:
		ns, err := internWildcardNamespace(names, targetNS)
		if err != nil {
			return wildcardRuntime{}, err
		}
		wildcard.OtherThan = ns
	case wildcardTargetNamespace:
		ns, err := internWildcardNamespace(names, targetNS)
		if err != nil {
			return wildcardRuntime{}, err
		}
		wildcard.Namespaces = []namespaceID{ns}
	case wildcardList:
		var namespaces []namespaceID
		for part := range lex.XMLFieldsSeq(namespace.members) {
			ns, err := internWildcardNamespace(names, wildcardNamespaceMember(part, targetNS))
			if err != nil {
				return wildcardRuntime{}, err
			}
			namespaces = append(namespaces, ns)
		}
		wildcard.Namespaces = normalizeNamespaceList(namespaces)
	default:
		return wildcardRuntime{}, xsderrors.InternalInvariant("unknown wildcard namespace mode", nil)
	}
	return wildcard, nil
}

// wildcardNamespaceMember returns the namespace name that part, a member of
// an admitted namespace list, denotes.
func wildcardNamespaceMember(part, targetNS string) string {
	switch part {
	case wildcardNamespaceLocal:
		return ""
	case wildcardNamespaceTargetNamespace:
		return targetNS
	default:
		return part
	}
}

func checkWildcardNamespaceMember(part string) error {
	switch part {
	case wildcardNamespaceLocal, wildcardNamespaceTargetNamespace:
		return nil
	}
	if strings.HasPrefix(part, "##") {
		return xsderrors.SchemaCompile(xsderrors.CodeSchemaInvalidAttribute, "invalid wildcard namespace "+diagnostictext.Quote(part), nil)
	}
	if _, err := uriref.Check(part); err != nil {
		return xsderrors.SchemaCompile(xsderrors.CodeSchemaInvalidAttribute, "invalid wildcard namespace "+diagnostictext.Quote(part), nil)
	}
	return nil
}

// parseWildcardProcessContents parses a processContents attribute. An absent
// attribute means strict, the zero ProcessContents.
func parseWildcardProcessContents(process string) (ProcessContents, error) {
	switch process {
	case "skip":
		return ProcessSkip, nil
	case "lax":
		return ProcessLax, nil
	case "strict":
		return processStrict, nil
	default:
		return 0, xsderrors.SchemaCompile(xsderrors.CodeSchemaInvalidAttribute, "invalid processContents", nil)
	}
}

func internWildcardNamespace(names nameInterner, uri string) (namespaceID, error) {
	if names.table == nil {
		return 0, xsderrors.InternalInvariant("wildcard parser requires namespace interner", nil)
	}
	return names.InternNamespace(uri)
}
