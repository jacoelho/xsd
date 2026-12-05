package schema

import (
	"errors"
	"slices"
)

// wildcardMode identifies the form of a wildcard's namespace constraint
// (Structures §3.10.1): any, a negation, or a set. Each namespace set has one
// representation, so two wildcards admit the same namespaces exactly when
// their mode, negated namespace and list are equal.
type wildcardMode uint8

const (
	// wildcardAny allows every namespace.
	wildcardAny wildcardMode = iota
	// wildcardOther allows every non-empty namespace except OtherThan.
	wildcardOther
	// wildcardList allows the sorted namespace IDs in Namespaces, the empty
	// ID standing for the absent namespace.
	wildcardList
)

// ProcessContents identifies how wildcard matches are validated.
type ProcessContents uint8

const (
	// ProcessStrict requires a declaration for wildcard matches.
	ProcessStrict ProcessContents = iota
	// ProcessLax validates wildcard matches when a declaration is available.
	ProcessLax
	// ProcessSkip accepts wildcard matches without declaration validation.
	ProcessSkip
)

// wildcardComponent is the build record of an element or attribute wildcard:
// its namespace constraint and process contents (Structures §3.10.1).
type wildcardComponent struct {
	Namespaces []namespaceID
	OtherThan  namespaceID
	Mode       wildcardMode
	Process    ProcessContents
}

// wildcardByID resolves a wildcard from a wildcard table. The result shares
// the admitted namespace list, which is immutable.
func wildcardByID(wildcards []wildcardComponent, id WildcardID) (wildcardComponent, bool) {
	if !validWildcardID(id, len(wildcards)) {
		return wildcardComponent{}, false
	}
	return wildcards[id], true
}

// WildcardView is a read-only validation view over a published wildcard. It
// holds its namespaces by ID, in ascending order, which Allows
// binary-searches, and reads no namespace name.
type WildcardView struct {
	namespaces []namespaceID
	otherThan  namespaceID
	mode       wildcardMode
	process    ProcessContents
	valid      bool
}

// newWildcardView returns a read-only validation view over wildcard.
func newWildcardView(names *nameTable, wildcard *wildcardComponent) WildcardView {
	view := WildcardView{
		mode:    wildcard.Mode,
		process: wildcard.Process,
		valid:   true,
	}
	switch wildcard.Mode {
	case wildcardAny:
		return view
	case wildcardOther:
		return newOtherWildcardView(view, names, wildcard.OtherThan)
	case wildcardList:
		return newFiniteWildcardView(view, names, wildcard.Namespaces)
	default:
		view.valid = false
		return view
	}
}

func newOtherWildcardView(view WildcardView, names *nameTable, otherThan namespaceID) WildcardView {
	if !names.ValidNamespaceID(otherThan) {
		view.valid = false
		return view
	}
	view.otherThan = otherThan
	return view
}

func newFiniteWildcardView(view WildcardView, names *nameTable, namespaces []namespaceID) WildcardView {
	for _, ns := range namespaces {
		if !names.ValidNamespaceID(ns) {
			view.valid = false
			return view
		}
	}
	view.namespaces = slices.Clone(namespaces)
	slices.Sort(view.namespaces)
	return view
}

// newWildcardViews returns read-only validation views over wildcards.
func newWildcardViews(names *nameTable, wildcards []wildcardComponent) []WildcardView {
	out := make([]WildcardView, len(wildcards))
	for i := range wildcards {
		out[i] = newWildcardView(names, &wildcards[i])
	}
	return out
}

// Process reports the wildcard processContents mode.
func (v WildcardView) Process() ProcessContents {
	if !v.valid {
		return ProcessStrict
	}
	return v.process
}

// Allows reports whether the wildcard admits the namespace of name. A
// namespace the schema does not intern is in no list and is not the one a
// wildcard of other namespaces excludes.
func (v WildcardView) Allows(name RuntimeName) bool {
	if !v.valid {
		return false
	}
	namespace := name.name.namespace
	switch v.mode {
	case wildcardAny:
		return true
	case wildcardOther:
		return namespace != emptyNamespaceID && namespace != v.otherThan
	case wildcardList:
		if len(v.namespaces) == 1 {
			return v.namespaces[0] == namespace
		}
		_, found := slices.BinarySearch(v.namespaces, namespace)
		return found
	default:
		return false
	}
}

// wildcardViewByID returns a validation wildcard view from the published
// wildcard read projection table.
func wildcardViewByID(views []WildcardView, id WildcardID) (WildcardView, bool) {
	if !validWildcardID(id, len(views)) {
		return WildcardView{}, false
	}
	return views[id], true
}

// validateWildcard validates wildcard metadata when a schema build is
// published.
func validateWildcard(names *nameTable, w wildcardComponent) error {
	if !validProcessContents(w.Process) {
		return newBuildDefect("wildcard has invalid process contents")
	}
	return validateWildcardNamespaceShape(names, w)
}

func validProcessContents(process ProcessContents) bool {
	switch process {
	case ProcessStrict, ProcessLax, ProcessSkip:
		return true
	default:
		return false
	}
}

// weakerThan reports whether p validates less strictly than base, which a
// wildcard restricting base may not.
func (p ProcessContents) weakerThan(base ProcessContents) bool {
	return p > base
}

func validateWildcardNamespaceShape(names *nameTable, w wildcardComponent) error {
	switch w.Mode {
	case wildcardAny:
		return validateInactiveWildcardNamespaces(w)
	case wildcardOther:
		return validateOtherWildcardNamespace(names, w)
	case wildcardList:
		return validateListWildcardNamespaces(names, w)
	default:
		return newBuildDefect("wildcard has invalid mode")
	}
}

func validateInactiveWildcardNamespaces(w wildcardComponent) error {
	if len(w.Namespaces) != 0 || w.OtherThan != emptyNamespaceID {
		return newBuildDefect("wildcard stores inactive namespace fields")
	}
	return nil
}

func validateOtherWildcardNamespace(names *nameTable, w wildcardComponent) error {
	if len(w.Namespaces) != 0 || !names.ValidNamespaceID(w.OtherThan) {
		return newBuildDefect("wildcard other namespace is invalid")
	}
	return nil
}

func validateListWildcardNamespaces(names *nameTable, w wildcardComponent) error {
	if w.OtherThan != emptyNamespaceID {
		return newBuildDefect("namespace list wildcard stores inactive other namespace")
	}
	if !validWildcardNamespaceList(names, w.Namespaces) {
		return newBuildDefect("namespace list wildcard is invalid")
	}
	return nil
}

func validWildcardNamespaceList(names *nameTable, namespaces []namespaceID) bool {
	var prev namespaceID
	for i, ns := range namespaces {
		if !names.ValidNamespaceID(ns) {
			return false
		}
		if i != 0 && ns <= prev {
			return false
		}
		prev = ns
	}
	return true
}

// normalizeNamespaceList sorts namespaces and removes duplicate IDs.
func normalizeNamespaceList(namespaces []namespaceID) []namespaceID {
	slices.Sort(namespaces)
	return slices.Compact(namespaces)
}

// Admitted namespace lists are immutable, sorted and strictly increasing
// (validWildcardNamespaceList), so readers share them and set operations look
// namespaces up by binary search or merge two lists. An operation charges spend
// before it visits a list: one step per namespace it looks up or merges.
// Overlap and intersection look up the shorter of the two runs that lie inside
// the range the other list spans, since no namespace outside it can match;
// subset looks up each namespace of the subset list; union merges both lists;
// intersection with ##other copies the finite list; equality compares lists
// of equal length. Membership of one namespace is one
// binary search, and a list compared with ##other, which rejects at most two
// namespaces, visits at most three; callers do these once per item they have
// already charged, a name, a particle pair or an attribute use. Unique
// Particle Attribution overlap, sequence wildcard equivalence and content
// restriction subset pass MaxContentModelAnalysisSteps work; attribute-wildcard
// intersection, union and restriction subset pass MaxSchemaDependencySteps
// work.

// wildcardNamespaceEqual reports whether two wildcards represent the same
// namespace set, ignoring process contents.
func wildcardNamespaceEqual(a, b wildcardComponent, spend func(int) error) (bool, error) {
	if a.Mode != b.Mode || a.OtherThan != b.OtherThan || len(a.Namespaces) != len(b.Namespaces) {
		return false, nil
	}
	if err := spend(len(a.Namespaces)); err != nil {
		return false, err
	}
	return slices.Equal(a.Namespaces, b.Namespaces), nil
}

// wildcardAllowsNamespace reports whether w admits namespace id.
func wildcardAllowsNamespace(w wildcardComponent, ns namespaceID) bool {
	switch w.Mode {
	case wildcardAny:
		return true
	case wildcardOther:
		return ns != emptyNamespaceID && ns != w.OtherThan
	case wildcardList:
		return containsNamespace(w.Namespaces, ns)
	default:
		return false
	}
}

// wildcardSubset reports whether derived admits only namespaces admitted by
// base and is no less strict in processContents.
func wildcardSubset(derived, base wildcardComponent, spend func(int) error) (bool, error) {
	if derived.Process.weakerThan(base.Process) {
		return false, nil
	}
	return wildcardNamespaceSubset(derived, base, spend)
}

func wildcardNamespaceSubset(derived, base wildcardComponent, spend func(int) error) (bool, error) {
	switch derived.Mode {
	case wildcardAny:
		return base.Mode == wildcardAny, nil
	case wildcardOther:
		return base.Mode == wildcardAny || (base.Mode == wildcardOther && base.OtherThan == derived.OtherThan), nil
	case wildcardList:
		return wildcardAllowsNamespaces(base, derived.Namespaces, spend)
	default:
		return false, nil
	}
}

func wildcardAllowsNamespaces(w wildcardComponent, namespaces []namespaceID, spend func(int) error) (bool, error) {
	switch w.Mode {
	case wildcardAny:
		return true, nil
	case wildcardOther:
		return !containsNamespace(namespaces, emptyNamespaceID) && !containsNamespace(namespaces, w.OtherThan), nil
	case wildcardList:
		return sortedNamespaceSubset(namespaces, w.Namespaces, spend)
	default:
		return len(namespaces) == 0, nil
	}
}

// wildcardsOverlap reports whether two wildcards can admit the same namespace.
func wildcardsOverlap(a, b wildcardComponent, spend func(int) error) (bool, error) {
	if a.Mode == wildcardList && len(a.Namespaces) == 0 ||
		b.Mode == wildcardList && len(b.Namespaces) == 0 {
		return false, nil
	}
	if wildcardsAlwaysOverlap(a, b) {
		return true, nil
	}
	if a.Mode == wildcardOther {
		return otherAllowsAnyNamespace(a, b.Namespaces), nil
	}
	if b.Mode == wildcardOther {
		return otherAllowsAnyNamespace(b, a.Namespaces), nil
	}
	return sortedNamespacesOverlap(a.Namespaces, b.Namespaces, spend)
}

func wildcardsAlwaysOverlap(a, b wildcardComponent) bool {
	return a.Mode == wildcardAny || b.Mode == wildcardAny ||
		a.Mode == wildcardOther && b.Mode == wildcardOther
}

func otherAllowsAnyNamespace(other wildcardComponent, namespaces []namespaceID) bool {
	for _, ns := range namespaces {
		if wildcardAllowsNamespace(other, ns) {
			return true
		}
	}
	return false
}

// unionWildcard returns the union of two wildcard namespace sets.
func unionWildcard(wa, wb wildcardComponent, process ProcessContents, spend func(int) error) (wildcardComponent, error) {
	switch {
	case wa.Mode == wildcardList && wb.Mode == wildcardList:
		namespaces, err := mergeNamespaceLists(wa.Namespaces, wb.Namespaces, spend)
		if err != nil {
			return wildcardComponent{}, err
		}
		return wildcardComponent{Mode: wildcardList, Namespaces: namespaces, Process: process}, nil
	case sameUnlistedNamespaces(wa, wb):
		wa.Process = process
		return wa, nil
	case wa.Mode == wildcardAny || wb.Mode == wildcardAny:
		return wildcardComponent{Mode: wildcardAny, Process: process}, nil
	case wa.Mode == wildcardOther && wb.Mode == wildcardOther:
		return wildcardComponent{Mode: wildcardOther, OtherThan: emptyNamespaceID, Process: process}, nil
	case wa.Mode == wildcardOther:
		return unionOtherWithFinite(wa, wb, process)
	default:
		return unionOtherWithFinite(wb, wa, process)
	}
}

// intersectWildcard returns the intersection of two wildcard namespace sets.
func intersectWildcard(wa, wb wildcardComponent, process ProcessContents, spend func(int) error) (wildcardComponent, error) {
	switch {
	case wa.Mode == wildcardList && wb.Mode == wildcardList:
		namespaces, err := intersectNamespaceLists(wa.Namespaces, wb.Namespaces, spend)
		if err != nil {
			return wildcardComponent{}, err
		}
		return wildcardComponent{Mode: wildcardList, Namespaces: namespaces, Process: process}, nil
	case sameUnlistedNamespaces(wa, wb), wb.Mode == wildcardAny:
		wa.Process = process
		return wa, nil
	case wa.Mode == wildcardAny:
		wb.Process = process
		return wb, nil
	case wa.Mode == wildcardOther && wb.Mode == wildcardOther:
		return intersectOtherWildcards(wa, wb, process)
	case wa.Mode == wildcardOther:
		return intersectOtherWithFinite(wa, wb, process, spend)
	default:
		return intersectOtherWithFinite(wb, wa, process, spend)
	}
}

func sameUnlistedNamespaces(wa, wb wildcardComponent) bool {
	return wa.Mode == wb.Mode && wa.OtherThan == wb.OtherThan && len(wa.Namespaces) == 0 && len(wb.Namespaces) == 0
}

func intersectOtherWildcards(wa, wb wildcardComponent, process ProcessContents) (wildcardComponent, error) {
	if wa.OtherThan == emptyNamespaceID {
		wb.Process = process
		return wb, nil
	}
	if wb.OtherThan == emptyNamespaceID {
		wa.Process = process
		return wa, nil
	}
	return wildcardComponent{}, errors.New("attribute wildcard intersection is not expressible")
}

func intersectOtherWithFinite(other, finite wildcardComponent, process ProcessContents, spend func(int) error) (wildcardComponent, error) {
	candidates := finite.Namespaces
	if err := spend(len(candidates)); err != nil {
		return wildcardComponent{}, err
	}
	var namespaces []namespaceID
	for _, ns := range candidates {
		if wildcardAllowsNamespace(other, ns) {
			namespaces = append(namespaces, ns)
		}
	}
	return wildcardComponent{Mode: wildcardList, Namespaces: namespaces, Process: process}, nil
}

func unionOtherWithFinite(other, finite wildcardComponent, process ProcessContents) (wildcardComponent, error) {
	namespaces := finite.Namespaces
	hasAbsent := containsNamespace(namespaces, emptyNamespaceID)
	hasNegated := containsNamespace(namespaces, other.OtherThan)
	if other.OtherThan == emptyNamespaceID {
		if hasAbsent {
			return wildcardComponent{Mode: wildcardAny, Process: process}, nil
		}
		return wildcardComponent{Mode: wildcardOther, OtherThan: other.OtherThan, Process: process}, nil
	}
	switch {
	case hasAbsent && hasNegated:
		return wildcardComponent{Mode: wildcardAny, Process: process}, nil
	case hasNegated:
		return wildcardComponent{Mode: wildcardOther, OtherThan: emptyNamespaceID, Process: process}, nil
	case hasAbsent:
		return wildcardComponent{}, errors.New("attribute wildcard union is not expressible")
	default:
		return wildcardComponent{Mode: wildcardOther, OtherThan: other.OtherThan, Process: process}, nil
	}
}

func containsNamespace(namespaces []namespaceID, ns namespaceID) bool {
	_, found := slices.BinarySearch(namespaces, ns)
	return found
}

// namespacesWithin returns the run of sorted namespaces inside the range that
// the sorted list bounds spans.
func namespacesWithin(namespaces, bounds []namespaceID) []namespaceID {
	if len(namespaces) == 0 || len(bounds) == 0 {
		return nil
	}
	start, _ := slices.BinarySearch(namespaces, bounds[0])
	end, found := slices.BinarySearch(namespaces, bounds[len(bounds)-1])
	if found {
		end++
	}
	return namespaces[start:end]
}

// overlappingRuns returns the runs of a and b inside the range the other list
// spans, the shorter first.
func overlappingRuns(a, b []namespaceID) (shorter, longer []namespaceID) {
	runA, runB := namespacesWithin(a, b), namespacesWithin(b, a)
	if len(runA) <= len(runB) {
		return runA, runB
	}
	return runB, runA
}

func sortedNamespacesOverlap(a, b []namespaceID, spend func(int) error) (bool, error) {
	shorter, longer := overlappingRuns(a, b)
	if err := spend(len(shorter)); err != nil {
		return false, err
	}
	for _, ns := range shorter {
		if containsNamespace(longer, ns) {
			return true, nil
		}
	}
	return false, nil
}

func sortedNamespaceSubset(subset, set []namespaceID, spend func(int) error) (bool, error) {
	if err := spend(len(subset)); err != nil {
		return false, err
	}
	for _, ns := range subset {
		if !containsNamespace(set, ns) {
			return false, nil
		}
	}
	return true, nil
}

func intersectNamespaceLists(a, b []namespaceID, spend func(int) error) ([]namespaceID, error) {
	shorter, longer := overlappingRuns(a, b)
	if err := spend(len(shorter)); err != nil {
		return nil, err
	}
	var out []namespaceID
	for _, ns := range shorter {
		if containsNamespace(longer, ns) {
			out = append(out, ns)
		}
	}
	return out, nil
}

func mergeNamespaceLists(a, b []namespaceID, spend func(int) error) ([]namespaceID, error) {
	if err := spend(len(a) + len(b)); err != nil {
		return nil, err
	}
	out := make([]namespaceID, 0, len(a)+len(b))
	for len(a) != 0 && len(b) != 0 {
		switch {
		case a[0] < b[0]:
			out, a = append(out, a[0]), a[1:]
		case a[0] > b[0]:
			out, b = append(out, b[0]), b[1:]
		default:
			out, a, b = append(out, a[0]), a[1:], b[1:]
		}
	}
	out = append(out, a...)
	return append(out, b...), nil
}
