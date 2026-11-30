package schema

import "github.com/jacoelho/xsd/internal/diagnostictext"

// WildcardDescription describes the elements a wildcard expectation admits.
// It is the one wording of a wildcard's namespace constraint in schema and
// instance diagnostics; in a list the absent namespace is written "".
func (e ContentExpectation) WildcardDescription() string {
	switch e.WildcardMode {
	case wildcardAny:
		return "any element"
	case wildcardOther:
		return "an element in a non-empty namespace other than " + diagnostictext.Quote(e.ExcludedNamespace)
	case wildcardList:
		if len(e.Namespaces) == 1 && e.Namespaces[0] == "" && !e.MoreNamespaces {
			return "an element with no namespace"
		}
		if e.MoreNamespaces {
			return "an element in namespace " + diagnostictext.QuoteTruncatedList(e.Namespaces)
		}
		return "an element in namespace " + diagnostictext.QuoteList(e.Namespaces)
	default:
		return "an element matching the namespace wildcard"
	}
}

func wildcardExpectation(names *nameTable, wildcard wildcardRuntime) ContentExpectation {
	expectation := ContentExpectation{IsWildcard: true, WildcardMode: wildcard.Mode}
	switch wildcard.Mode {
	case wildcardOther:
		expectation.ExcludedNamespace = names.Namespace(wildcard.OtherThan)
	case wildcardList:
		expectation.Namespaces, expectation.MoreNamespaces = firstNamespacesInTextOrder(names, wildcard.Namespaces)
	case wildcardAny:
	}
	return expectation
}

func firstNamespacesInTextOrder(names *nameTable, ids []namespaceID) ([]string, bool) {
	shown := make([]string, 0, min(len(ids), diagnostictext.MaxAlternatives))
	for _, id := range ids {
		uri := names.Namespace(id)
		at := len(shown)
		for at > 0 && compareNamespaceURI(uri, shown[at-1]) < 0 {
			at--
		}
		if at == diagnostictext.MaxAlternatives {
			continue
		}
		if len(shown) < diagnostictext.MaxAlternatives {
			shown = append(shown, "")
		}
		copy(shown[at+1:], shown[at:len(shown)-1])
		shown[at] = uri
	}
	return shown, len(shown) < len(ids)
}
