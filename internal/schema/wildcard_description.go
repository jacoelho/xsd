package schema

import "github.com/jacoelho/xsd/internal/diagnostictext"

// WildcardDescription describes the elements a wildcard expectation admits.
// It is the one wording of a wildcard's namespace constraint in schema and
// instance diagnostics; in a list the absent namespace is written "".
func (e ContentExpectation) WildcardDescription() string {
	switch e.wildcardMode {
	case wildcardAny:
		return "any element"
	case wildcardOther:
		return "an element in a non-empty namespace other than " + diagnostictext.Quote(e.excludedNamespace)
	case wildcardList:
		if len(e.namespaces) == 1 && e.namespaces[0] == "" && !e.moreNamespaces {
			return "an element with no namespace"
		}
		if e.moreNamespaces {
			return "an element in namespace " + diagnostictext.QuoteTruncatedList(e.namespaces)
		}
		return "an element in namespace " + diagnostictext.QuoteList(e.namespaces)
	default:
		return "an element matching the namespace wildcard"
	}
}

func wildcardExpectation(names *nameTable, wildcard wildcardComponent) ContentExpectation {
	expectation := ContentExpectation{IsWildcard: true, wildcardMode: wildcard.Mode}
	switch wildcard.Mode {
	case wildcardOther:
		expectation.excludedNamespace = names.Namespace(wildcard.OtherThan)
	case wildcardList:
		expectation.namespaces, expectation.moreNamespaces = firstNamespacesInTextOrder(names, wildcard.Namespaces)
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
