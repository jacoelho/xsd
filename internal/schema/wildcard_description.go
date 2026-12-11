package schema

import "github.com/jacoelho/xsd/internal/diagnostictext"

// WildcardDescription describes the elements the wildcard expectation e of
// rt admits.
func (rt *Schema) WildcardDescription(e ContentExpectation) string {
	return describeWildcard(rt.program.Names, e.wildcard)
}

// describeWildcard describes the elements a wildcard admits, whose namespaces
// names holds. It is the one wording of a wildcard's namespace constraint in
// schema and instance diagnostics; in a list the absent namespace is written
// "".
func describeWildcard[N interface{ Namespace(id namespaceID) string }](names N, e wildcardExpectation) string {
	switch e.mode {
	case wildcardAny:
		return "any element"
	case wildcardOther:
		return "an element in a non-empty namespace other than " + diagnostictext.Quote(names.Namespace(e.excluded))
	case wildcardList:
		var shown [diagnostictext.MaxAlternatives]string
		namespaces := shown[:len(e.namespaces)]
		for i, id := range e.namespaces {
			namespaces[i] = names.Namespace(id)
		}
		if len(namespaces) == 0 {
			return "no element"
		}
		if len(namespaces) == 1 && namespaces[0] == "" && !e.moreNamespaces {
			return "an element with no namespace"
		}
		if e.moreNamespaces {
			return "an element in namespace " + diagnostictext.QuoteTruncatedList(namespaces)
		}
		return "an element in namespace " + diagnostictext.QuoteList(namespaces)
	default:
		return "an element matching the namespace wildcard"
	}
}

// newWildcardExpectation returns what a diagnostic says of wildcard, with the
// namespaces of a list in the order names gives them.
func newWildcardExpectation[N interface{ compareNamespaces(a, b namespaceID) int }](names N, wildcard wildcardComponent) wildcardExpectation {
	expectation := wildcardExpectation{mode: wildcard.Mode}
	switch wildcard.Mode {
	case wildcardOther:
		expectation.excluded = wildcard.OtherThan
	case wildcardList:
		expectation.namespaces, expectation.moreNamespaces = firstNamespacesInOrder(names, wildcard.Namespaces)
	case wildcardAny:
	}
	return expectation
}

func firstNamespacesInOrder[N interface{ compareNamespaces(a, b namespaceID) int }](names N, ids []namespaceID) ([]namespaceID, bool) {
	shown := make([]namespaceID, 0, min(len(ids), diagnostictext.MaxAlternatives))
	for _, id := range ids {
		at := len(shown)
		for at > 0 && names.compareNamespaces(id, shown[at-1]) < 0 {
			at--
		}
		if at == diagnostictext.MaxAlternatives {
			continue
		}
		if len(shown) < diagnostictext.MaxAlternatives {
			shown = append(shown, 0)
		}
		copy(shown[at+1:], shown[at:len(shown)-1])
		shown[at] = id
	}
	return shown, len(shown) < len(ids)
}
