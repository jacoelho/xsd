package schema

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestBuildSubstitutionTableBuildsSortedRawAndEffectiveEntries(t *testing.T) {
	t.Parallel()

	names, qnames := substitutionNameFixture(t)
	rt := derivationFixture{
		anyType: 0,
		complex: []complexTypeDerivation{
			{Kind: derivationKindNone},
			{Base: complexRef(0), Kind: derivationKindExtension},
			{Base: complexRef(1), Kind: derivationKindRestriction},
		},
	}
	elements := []elementDecl{
		{Name: qnames["head"], Type: complexRef(0), SubstitutionGroupAffiliation: NoElement},
		{Name: qnames["member"], Type: complexRef(1), SubstitutionGroupAffiliation: 0, Abstract: true, Block: derivationSubstitution},
		{Name: qnames["child"], Type: complexRef(2), SubstitutionGroupAffiliation: 1},
	}
	table, err := buildSubstitutionTable(rt.build(), &names, elements, substitutionGlobals(elements), 3, unboundedTypeDerivationWork)
	if err != nil {
		t.Fatalf("BuildSubstitutionTable() error = %v", err)
	}
	var raw []ElementID
	table.forEachEntryByName(0, func(entry rawSubstitutionEntry) bool {
		raw = append(raw, entry.member)
		return true
	})
	wantRaw := []ElementID{1, 2}
	slices.SortFunc(wantRaw, func(a, b ElementID) int {
		return compareQNameText(&names, elements[a].Name, elements[b].Name)
	})
	if !slices.Equal(raw, wantRaw) {
		t.Fatalf("raw members = %v, want expanded-name order %v", raw, wantRaw)
	}
	var effective []ElementID
	for _, entry := range table.effectiveEntries(0) {
		effective = append(effective, entry.member)
	}
	if !slices.Equal(effective, []ElementID{2}) {
		t.Fatalf("effective members under original head = %v, want [2]", effective)
	}
	if _, ok := table.MemberByName(0, qnames["member"]); ok {
		t.Fatal("MemberByName() returned abstract member")
	}
	if got, ok := table.MemberByName(0, qnames["child"]); !ok || got != 2 {
		t.Fatalf("MemberByName(child) = %d, %v; want 2, true", got, ok)
	}
	if _, ok := table.MemberByName(1, qnames["child"]); ok {
		t.Fatal("MemberByName() ignored the original head's substitution block")
	}
	published := publishedContentSchema(contentSchemaFixture{
		elementNames: map[ElementID]QName{0: qnames["head"], 1: qnames["member"], 2: qnames["child"]},
		models: map[contentModelID]compiledModel{
			0: {Kind: compiledModelDFA, Rows: []compiledModelRow{{Edges: []compiledModelEdge{{Particle: elementParticle(0, occurrence{Min: 1, Max: 1}), To: 1}}}, {Accept: true}}},
			1: {Kind: compiledModelDFA, Rows: []compiledModelRow{{Edges: []compiledModelEdge{{Particle: elementParticle(1, occurrence{Min: 1, Max: 1}), To: 1}}}, {Accept: true}}},
		},
	})
	published.program.Substitutions = table.substitutionTable
	for _, excluded := range []struct {
		model contentModelID
		name  QName
	}{{0, qnames["member"]}, {1, qnames["child"]}} {
		st := ContentState{model: excluded.model, present: true}
		kind, element := published.NextContent(&st, ContentInput{Name: RuntimeName{known: true, name: excluded.name}}, &ContentScratch{})
		if kind != ContentMatchNone || element != NoElement {
			t.Fatalf("NextContent admitted an excluded substitution: %v/%v", kind, element)
		}
	}
}

func TestSubstitutionMembersOfEveryHeadIterateInExpandedNameOrderWhateverTheNameIDs(t *testing.T) {
	t.Parallel()

	interned := []ExpandedName{
		{Namespace: "urn:b", Local: "a"},
		{Namespace: "urn:a", Local: "z"},
		{Namespace: "urn:a", Local: "m"},
		{Namespace: "", Local: "y"},
		{Namespace: "urn:a", Local: "b"},
		{Namespace: "", Local: "x"},
	}
	names, err := newNameTable(16, []string{EmptyNamespaceURI, "urn:a", "urn:b"}, interned)
	if err != nil {
		t.Fatalf("newNameTable() error = %v", err)
	}
	qname := func(n ExpandedName) QName {
		q, ok := names.LookupQName(n.Namespace, n.Local)
		if !ok {
			t.Fatalf("missing QName for %v", n)
		}
		return q
	}
	heads := []ElementID{NoElement, 0, 1, 0, 1, 3}
	elements := make([]elementDecl, len(interned))
	for i, name := range interned {
		elements[i] = elementDecl{Name: qname(name), Type: complexRef(0), SubstitutionGroupAffiliation: heads[i]}
	}
	rt := derivationFixture{anyType: 0, complex: []complexTypeDerivation{{Kind: derivationKindNone}}}
	table, err := buildSubstitutionTable(rt.build(), &names, elements, substitutionGlobals(elements), 16, unboundedTypeDerivationWork)
	if err != nil {
		t.Fatalf("buildSubstitutionTable() error = %v", err)
	}
	for head, want := range map[ElementID][]ElementID{
		0: {5, 3, 4, 2, 1},
		1: {4, 2},
		3: {5},
	} {
		var got []ElementID
		table.forEachEntryByName(head, func(entry rawSubstitutionEntry) bool {
			got = append(got, entry.member)
			return true
		})
		if !slices.Equal(got, want) {
			t.Fatalf("forEachEntryByName(%d) = %v, want %v", head, got, want)
		}
	}
}

func TestSubstitutionTableHandsOutOnlyEffectiveMembersWhereverExcludedMembersSort(t *testing.T) {
	t.Parallel()

	interned := []ExpandedName{
		{Namespace: "urn:a", Local: "head"},
		{Namespace: "urn:a", Local: "f"},
		{Namespace: "urn:a", Local: "e"},
		{Namespace: "urn:a", Local: "d"},
		{Namespace: "urn:a", Local: "c"},
		{Namespace: "urn:a", Local: "b"},
		{Namespace: "urn:a", Local: "a"},
	}
	abstract := []bool{false, true, false, false, true, false, true}
	names, err := newNameTable(16, []string{EmptyNamespaceURI, "urn:a"}, interned)
	if err != nil {
		t.Fatalf("newNameTable() error = %v", err)
	}
	elements := make([]elementDecl, len(interned))
	for i, name := range interned {
		q, ok := names.LookupQName(name.Namespace, name.Local)
		if !ok {
			t.Fatalf("missing QName for %v", name)
		}
		elements[i] = elementDecl{Name: q, Type: complexRef(0), SubstitutionGroupAffiliation: 0, Abstract: abstract[i]}
	}
	elements[0].SubstitutionGroupAffiliation = NoElement
	rt := derivationFixture{anyType: 0, complex: []complexTypeDerivation{{Kind: derivationKindNone}}}
	table, err := buildSubstitutionTable(rt.build(), &names, elements, substitutionGlobals(elements), 16, unboundedTypeDerivationWork)
	if err != nil {
		t.Fatalf("buildSubstitutionTable() error = %v", err)
	}

	wantEffective := []ElementID{2, 3, 5}
	slices.SortFunc(wantEffective, func(a, b ElementID) int {
		return compareQName(elements[a].Name, elements[b].Name)
	})
	var effective []ElementID
	for _, entry := range table.effectiveEntries(0) {
		effective = append(effective, entry.member)
	}
	if !slices.Equal(effective, wantEffective) {
		t.Fatalf("effectiveEntries(head) = %v, want the concrete members in name-ID order %v", effective, wantEffective)
	}
	for id := ElementID(1); int(id) < len(elements); id++ {
		got, ok := table.MemberByName(0, elements[id].Name)
		if want := !abstract[id]; ok != want || (ok && got != id) {
			t.Errorf("MemberByName(head, %s) = %d, %v; want found %v", interned[id].Local, got, ok, want)
		}
	}

	type yielded struct {
		member    ElementID
		effective bool
	}
	var byName []yielded
	table.forEachEntryByName(0, func(entry rawSubstitutionEntry) bool {
		byName = append(byName, yielded{entry.member, entry.effective})
		return true
	})
	wantByName := []yielded{{6, false}, {5, true}, {4, false}, {3, true}, {2, true}, {1, false}}
	if !slices.Equal(byName, wantByName) {
		t.Fatalf("forEachEntryByName(head) = %v, want every member in expanded-name order %v", byName, wantByName)
	}

	_ = append(table.effectiveEntries(0), substitutionEntry{member: 99})
	if got, ok := table.MemberByName(0, elements[2].Name); !ok || got != 2 {
		t.Fatalf("MemberByName(head, e) = %d, %v after an append to the effective entries; want 2, true", got, ok)
	}
	var after []yielded
	table.forEachEntryByName(0, func(entry rawSubstitutionEntry) bool {
		after = append(after, yielded{entry.member, entry.effective})
		return true
	})
	if !slices.Equal(after, wantByName) {
		t.Fatalf("forEachEntryByName(head) = %v after an append to the effective entries, want %v", after, wantByName)
	}
}

func TestBuildSubstitutionTableTreatsEqualTypeEdgesAsNeutral(t *testing.T) {
	t.Parallel()

	names, qnames := substitutionNameFixture(t)
	rt := derivationFixture{
		anyType: 0,
		complex: []complexTypeDerivation{
			{Kind: derivationKindNone, Block: DerivationExtension},
			{Base: complexRef(0), Kind: derivationKindRestriction},
			{Base: complexRef(1), Kind: derivationKindExtension},
		},
	}
	elements := []elementDecl{
		{Name: qnames["head"], Type: complexRef(1), SubstitutionGroupAffiliation: NoElement},
		{Name: qnames["member"], Type: complexRef(1), SubstitutionGroupAffiliation: 0},
		{Name: qnames["child"], Type: complexRef(2), SubstitutionGroupAffiliation: 1},
	}
	table, err := buildSubstitutionTable(rt.build(), &names, elements, substitutionGlobals(elements), 3, unboundedTypeDerivationWork)
	if err != nil {
		t.Fatalf("BuildSubstitutionTable() error = %v", err)
	}
	if got, ok := table.MemberByName(0, qnames["child"]); !ok || got != 2 {
		t.Fatalf("MemberByName(head, child) = %d, %v; want 2, true", got, ok)
	}
}

func TestBuildSubstitutionTableClosureLimitIsExactAndTyped(t *testing.T) {
	t.Parallel()

	names, qnames := substitutionNameFixture(t)
	rt := derivationFixture{
		anyType: 0,
		complex: []complexTypeDerivation{
			{Kind: derivationKindNone},
			{Base: complexRef(0), Kind: derivationKindExtension},
			{Base: complexRef(1), Kind: derivationKindRestriction},
		},
	}
	elements := []elementDecl{
		{Name: qnames["head"], Type: complexRef(0), SubstitutionGroupAffiliation: NoElement, Block: derivationSubstitution},
		{Name: qnames["member"], Type: complexRef(1), SubstitutionGroupAffiliation: 0, Abstract: true},
		{Name: qnames["child"], Type: complexRef(2), SubstitutionGroupAffiliation: 1, Abstract: true},
	}
	if _, err := buildSubstitutionTable(rt.build(), &names, elements, substitutionGlobals(elements), 3, unboundedTypeDerivationWork); err != nil {
		t.Fatalf("exact closure limit failed: %v", err)
	}
	_, err := buildSubstitutionTable(rt.build(), &names, elements, substitutionGlobals(elements), 2, unboundedTypeDerivationWork)
	var limit substitutionClosureLimitError
	if !errors.As(err, &limit) || limit.Limit != 2 {
		t.Fatalf("BuildSubstitutionTable() error = %T %v, want limit 2", err, err)
	}
}

func TestBuildSubstitutionTableBoundsDerivationWorkByDirectEdges(t *testing.T) {
	const count = 200
	names, elements, derivations := substitutionChainFixture(t, count)
	rt := (derivationFixture{complex: derivations}).build()
	budget := 1600
	table, err := buildSubstitutionTable(rt, &names, elements, substitutionGlobals(elements), 19900, func(steps int) error {
		budget -= steps
		if budget < 0 {
			return errors.New("derivation work exhausted")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("BuildSubstitutionTable() error = %v", err)
	}
	if member, ok := table.MemberByName(0, elements[199].Name); !ok || member != 199 {
		t.Fatalf("last member = %d,%v; want199,true", member, ok)
	}
	var rawCount int
	table.forEachEntryByName(0, func(rawSubstitutionEntry) bool { rawCount++; return true })
	if rawCount != 199 {
		t.Fatalf("first head has%d members,want199", rawCount)
	}
}
func TestBuildSubstitutionTableChecksClosureLimitBeforeDerivationWork(t *testing.T) {
	names, elements, derivations := substitutionChainFixture(t, 100)
	rt := (derivationFixture{complex: derivations}).build()
	calls := 0
	sentinel := errors.New("work callback failure")
	work := func(int) error { calls++; return sentinel }
	_, err := buildSubstitutionTable(rt, &names, elements, substitutionGlobals(elements), 1, work)
	if diagnostic, ok := errors.AsType[substitutionClosureLimitError](err); !ok || diagnostic.Limit != 1 {
		t.Fatalf("error = %T %v,want closure limit1", err, err)
	}
	if calls != 0 {
		t.Fatalf("work callbacks = %d,want0 before limit rejection", calls)
	}
	_, err = buildSubstitutionTable(rt, &names, elements, substitutionGlobals(elements), 4950, work)
	if !errors.Is(err, sentinel) || calls != 1 {
		t.Fatalf("sufficient closure error/calls = %v/%d,want sentinel/1", err, calls)
	}
}

func TestBuildSubstitutionTableRejectsInvalidDirectEdgeBeforeEffectiveFiltering(t *testing.T) {
	t.Parallel()

	names, qnames := substitutionNameFixture(t)
	rt := derivationFixture{
		anyType: 0,
		complex: []complexTypeDerivation{
			{Kind: derivationKindNone},
			{Base: complexRef(0), Kind: derivationKindRestriction},
			{Base: complexRef(0), Kind: derivationKindRestriction},
		},
	}
	elements := []elementDecl{
		{Name: qnames["head"], Type: complexRef(1), SubstitutionGroupAffiliation: NoElement, Block: derivationSubstitution},
		{Name: qnames["member"], Type: complexRef(2), SubstitutionGroupAffiliation: 0, Abstract: true},
	}
	_, err := buildSubstitutionTable(rt.build(), &names, elements, substitutionGlobals(elements), 1, unboundedTypeDerivationWork)
	if err == nil || !strings.Contains(err.Error(), "member is not allowed by head") {
		t.Fatalf("BuildSubstitutionTable() error = %v, want invalid direct membership", err)
	}
	var membership substitutionMembershipError
	if !errors.As(err, &membership) || membership.Member != 1 || membership.Head != 0 ||
		!errors.Is(err, errSubstitutionMemberTypeNotDerived) {
		t.Fatalf("BuildSubstitutionTable() error = %#v, want typed member 1/head 0 derivation failure", err)
	}
}

func TestBuildSubstitutionTableValidatesEveryDirectGlobalBindingWithPresence(t *testing.T) {
	t.Parallel()

	names, qnames := substitutionNameFixture(t)
	rt := derivationFixture{anyType: 0, complex: []complexTypeDerivation{{Kind: derivationKindNone}}}
	elements := []elementDecl{
		{Name: qnames["head"], Type: complexRef(0), SubstitutionGroupAffiliation: NoElement},
		{Name: qnames["member"], Type: complexRef(0), SubstitutionGroupAffiliation: 0},
	}
	tests := []struct {
		name    string
		globals map[QName]ElementID
		want    string
	}{
		{name: "missing member whose zero value aliases head", globals: map[QName]ElementID{qnames["head"]: 0}, want: "member is not a global"},
		{name: "missing head whose zero value matches", globals: map[QName]ElementID{qnames["member"]: 1}, want: "head is not a global"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := buildSubstitutionTable(rt.build(), &names, elements, tt.globals, 1, unboundedTypeDerivationWork)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("BuildSubstitutionTable() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestBuildSubstitutionTableReportsACycleAsABuildDefect(t *testing.T) {
	t.Parallel()

	names, qnames := substitutionNameFixture(t)
	rt := derivationFixture{anyType: 0, complex: []complexTypeDerivation{{Kind: derivationKindNone}}}
	elements := []elementDecl{
		{Name: qnames["head"], Type: complexRef(0), SubstitutionGroupAffiliation: 1},
		{Name: qnames["member"], Type: complexRef(0), SubstitutionGroupAffiliation: 0},
	}
	_, err := buildSubstitutionTable(rt.build(), &names, elements, substitutionGlobals(elements), 2, unboundedTypeDerivationWork)
	if !isBuildDefect(err) {
		t.Fatalf("BuildSubstitutionTable() error = %T %v, want a build defect", err, err)
	}
}

func TestBuildSubstitutionTableReportsADeepCycleWithoutRecursion(t *testing.T) {
	const count = 20_000

	expanded := make([]ExpandedName, count)
	for i := range expanded {
		expanded[i] = ExpandedName{Namespace: EmptyNamespaceURI, Local: "e" + strconv.Itoa(i)}
	}
	names, err := newNameTable(count+1, []string{EmptyNamespaceURI}, expanded)
	if err != nil {
		t.Fatal(err)
	}
	elements := make([]elementDecl, count)
	globals := make(map[QName]ElementID, count)
	for i, name := range expanded {
		qname, ok := names.LookupQName(name.Namespace, name.Local)
		if !ok {
			t.Fatalf("missing QName %d", i)
		}
		head := NoElement
		if i != 0 {
			head = ElementID(i - 1)
		}
		elements[i] = elementDecl{Name: qname, SubstitutionGroupAffiliation: head}
		globals[qname] = ElementID(i)
	}
	elements[0].SubstitutionGroupAffiliation = ElementID(count - 1)
	_, err = buildSubstitutionTable((derivationFixture{}).build(), &names, elements, globals, 0, unboundedTypeDerivationWork)
	if !isBuildDefect(err) {
		t.Fatalf("BuildSubstitutionTable() error = %T %v, want a build defect", err, err)
	}
}

func TestPublishedSubstitutionTableNamesPublishedMembersAndLeavesTheBuildTable(t *testing.T) {
	t.Parallel()

	table := newSubstitutionTable(
		[]substitutionSpan{{}, {start: 0, effective: 1, count: 1}, {start: 1}},
		[]substitutionEntry{{name: QName{local: 1}, member: 2}},
		make([]elementDecl, 3),
		compareQName,
	)
	build := schemaBuild{
		Substitutions:     table,
		Elements:          make([]elementDecl, 3),
		ReachableElements: []bool{false, true, true},
		ComplexTypes:      []complexTypeMetadata{{Derivation: derivationKindNone}},
		AttributeUseSets:  []attributeUseSet{{}},
		CompiledContent:   compiledContent{Sources: []contentModelID{0}, Models: []compiledModelRead{{}}, Runs: [][]compiledModelEdgeRead{nil}},
	}
	renumberCompiledContent(t, &build)
	reads, err := newSchemaProgram(&build, unlimitedContentModelWork)
	if err != nil {
		t.Fatalf("newSchemaProgram() error = %v", err)
	}
	var members []ElementID
	reads.Substitutions.forEachEntryByName(0, func(entry rawSubstitutionEntry) bool {
		members = append(members, entry.member)
		return true
	})
	if !slices.Equal(members, []ElementID{1}) {
		t.Fatalf("published members of head 0 = %v, want [1]", members)
	}
	if build.Substitutions.entries[0].member != 2 {
		t.Fatalf("build substitution member = %d after publication, want 2", build.Substitutions.entries[0].member)
	}
}

func TestSubstitutionTableSkipsValidatedEmptySpan(t *testing.T) {
	t.Parallel()

	table := newSubstitutionTable(
		[]substitutionSpan{{start: 0, count: 0}},
		[]substitutionEntry{{member: 1}},
		make([]elementDecl, 1),
		compareQName,
	)
	called := false
	table.forEachEntryByName(0, func(rawSubstitutionEntry) bool {
		called = true
		return true
	})
	if called {
		t.Fatal("forEachEntryByName() called callback for an empty span")
	}
	if got := table.effectiveEntries(0); len(got) != 0 {
		t.Fatalf("effectiveEntries() = %v for an empty span, want none", got)
	}
	if got, ok := table.MemberByName(0, QName{local: 1}); ok || got != NoElement {
		t.Fatalf("MemberByName() = %d, %v for empty span, want %d, false", got, ok, NoElement)
	}
	if table.HasMembers(0) {
		t.Fatal("HasMembers() = true for an empty span")
	}
}

func TestValidateSubstitutionEdgeMembership(t *testing.T) {
	t.Parallel()

	rt := derivationFixture{
		anyType: 0,
		complex: []complexTypeDerivation{
			{Kind: derivationKindNone},
			{Base: complexRef(0), Kind: derivationKindRestriction},
			{Base: complexRef(1), Kind: derivationKindExtension},
			{Base: complexRef(0), Kind: derivationKindRestriction},
		},
	}
	elements := []elementDecl{{Type: complexRef(1)}, {Type: complexRef(2)}}
	if _, err := validateSubstitutionEdge(rt.build(), elements, 1, 0, new(unionMemberWalk), unboundedTypeDerivationWork); err != nil {
		t.Fatalf("derived member rejected: %v", err)
	}
	elements[0].Final = DerivationExtension
	_, err := validateSubstitutionEdge(rt.build(), elements, 1, 0, new(unionMemberWalk), unboundedTypeDerivationWork)
	if !errors.Is(err, errSubstitutionMemberTypeExcludedDerivation) {
		t.Fatalf("final error = %v", err)
	}
	membership, ok := errors.AsType[substitutionMembershipError](err)
	if !ok || !errors.Is(membership.Cause, errSubstitutionMemberTypeExcludedDerivation) || membership.Member != 1 || membership.Head != 0 {
		t.Fatalf("final error = %#v, want excluded derivation for member1/head0", err)
	}
	elements[0] = elementDecl{Type: complexRef(1)}
	elements[1] = elementDecl{Type: complexRef(3)}
	_, err = validateSubstitutionEdge(rt.build(), elements, 1, 0, new(unionMemberWalk), unboundedTypeDerivationWork)
	if !errors.Is(err, errSubstitutionMemberTypeNotDerived) {
		t.Fatalf("unrelated error = %v", err)
	}
	membership, ok = errors.AsType[substitutionMembershipError](err)
	if !ok || !errors.Is(membership.Cause, errSubstitutionMemberTypeNotDerived) || membership.Member != 1 || membership.Head != 0 {
		t.Fatalf("unrelated error = %#v, want not derived for member1/head0", err)
	}
}

func substitutionChainFixture(t *testing.T, count int) (nameTable, []elementDecl, []complexTypeDerivation) {
	t.Helper()
	expanded := make([]ExpandedName, count)
	for i := range expanded {
		expanded[i] = ExpandedName{Namespace: EmptyNamespaceURI, Local: "e" + strconv.Itoa(i)}
	}
	names, err := newNameTable(count+1, []string{EmptyNamespaceURI}, expanded)
	if err != nil {
		t.Fatal(err)
	}
	elements := make([]elementDecl, count)
	derivations := make([]complexTypeDerivation, count)
	for i, name := range expanded {
		qname, ok := names.LookupQName(name.Namespace, name.Local)
		if !ok {
			t.Fatalf("missing QName %d", i)
		}
		head := NoElement
		if i != 0 {
			head = ElementID(i - 1)
			derivations[i] = complexTypeDerivation{Base: complexRef(complexTypeID(i - 1)), Kind: derivationKindExtension}
		}
		elements[i] = elementDecl{Name: qname, Type: complexRef(complexTypeID(i)), SubstitutionGroupAffiliation: head}
	}
	return names, elements, derivations
}

func substitutionGlobals(elements []elementDecl) map[QName]ElementID {
	globals := make(map[QName]ElementID, len(elements))
	for id, element := range elements {
		globals[element.Name] = ElementID(id)
	}
	return globals
}

func substitutionNameFixture(t *testing.T) (nameTable, map[string]QName) {
	t.Helper()

	names, err := newNameTable(16, []string{EmptyNamespaceURI}, []ExpandedName{
		{Namespace: EmptyNamespaceURI, Local: "head"},
		{Namespace: EmptyNamespaceURI, Local: "member"},
		{Namespace: EmptyNamespaceURI, Local: "child"},
	})
	if err != nil {
		t.Fatalf("NewNameTable() error = %v", err)
	}
	qnames := make(map[string]QName)
	for _, local := range []string{"head", "member", "child"} {
		q, ok := names.LookupQName(EmptyNamespaceURI, local)
		if !ok {
			t.Fatalf("missing QName for %s", local)
		}
		qnames[local] = q
	}
	return names, qnames
}

func fixtureSubstitutions(names []elementDecl, raw map[ElementID][]ElementID, effective map[ElementID]map[QName]ElementID) compileSubstitutionTable {
	count := len(names)
	for id := range raw {
		count = max(count, int(id)+1)
	}
	for id := range effective {
		count = max(count, int(id)+1)
	}
	spans := make([]substitutionSpan, count)
	var all []substitutionEntry
	var start uint32
	for head := range count {
		excluded := make(map[ElementID]substitutionEntry)
		for _, id := range raw[ElementID(head)] {
			var name QName
			if validElementID(id, len(names)) {
				name = names[id].Name
			}
			excluded[id] = substitutionEntry{name: name, member: id}
		}
		members := make(map[ElementID]substitutionEntry)
		for name, id := range effective[ElementID(head)] {
			delete(excluded, id)
			members[id] = substitutionEntry{name: name, member: id}
		}
		span := substitutionSpan{start: start}
		for _, entry := range members {
			all = append(all, entry)
			span.effective++
		}
		span.count = span.effective
		for _, entry := range excluded {
			all = append(all, entry)
			span.count++
		}
		spans[head] = span
		start += span.count
	}
	return newSubstitutionTable(spans, all, make([]elementDecl, len(spans)), compareQName)
}

func TestSchemaPublicationRejectsASubstitutionNameOrderThatIsNotAPermutationOfEachSpan(t *testing.T) {
	t.Parallel()

	spans := []substitutionSpan{{start: 0, count: 3}, {start: 3, count: 2}}
	entries := make([]substitutionEntry, 5)
	for _, tt := range []struct {
		name   string
		spans  []substitutionSpan
		byName []uint32
	}{
		{name: "missing", spans: spans},
		{name: "short", spans: spans, byName: []uint32{2, 0, 1, 4}},
		{name: "long", spans: spans, byName: []uint32{2, 0, 1, 4, 3, 0}},
		{name: "repeated position", spans: spans, byName: []uint32{2, 0, 2, 4, 3}},
		{name: "position of another span", spans: spans, byName: []uint32{2, 0, 3, 4, 1}},
		{name: "position past the entries", spans: spans, byName: []uint32{2, 0, 1, 4, 5}},
		{name: "span past the entries", spans: []substitutionSpan{{start: 3, count: 3}}, byName: []uint32{0, 1, 2, 3, 4}},
		{name: "effective part past the span", spans: []substitutionSpan{{start: 0, effective: 3, count: 2}, {start: 2, count: 3}}, byName: []uint32{1, 0, 4, 2, 3}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			build := schemaBuild{Substitutions: compileSubstitutionTable{spans: tt.spans, entries: entries, byName: slices.Clone(tt.byName)}}
			expectDiagnostic(t, validateSchemaBuildIDDomain(&build), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if !slices.Equal(build.Substitutions.byName, tt.byName) {
				t.Fatalf("name order after the audit = %v, want it unchanged, %v", build.Substitutions.byName, tt.byName)
			}
		})
	}
}

func TestSchemaPublicationAcceptsAndKeepsASubstitutionNameOrderThatPermutesEachSpan(t *testing.T) {
	byName := []uint32{2, 0, 1, 4, 3}
	build := schemaBuild{Substitutions: compileSubstitutionTable{
		spans:   []substitutionSpan{{start: 0, count: 3}, {start: 3, count: 2}, {start: 5}},
		entries: make([]substitutionEntry, 5),
		byName:  slices.Clone(byName),
	}}
	if err := validateSchemaBuildIDDomain(&build); err != nil {
		t.Fatalf("validateSchemaBuildIDDomain() error = %v", err)
	}
	if !slices.Equal(build.Substitutions.byName, byName) {
		t.Fatalf("name order after the audit = %v, want it unchanged, %v", build.Substitutions.byName, byName)
	}
}

func TestSubstitutionClosureLimitNeverExceedsTheEntriesAPositionCanAddress(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ configured, want int }{
		{configured: 0, want: 0},
		{configured: 4950, want: 4950},
		{configured: min(math.MaxInt, math.MaxUint32), want: min(math.MaxInt, math.MaxUint32)},
		{configured: math.MaxInt, want: min(math.MaxInt, math.MaxUint32)},
	} {
		if got := substitutionClosureLimit(tt.configured); got != tt.want {
			t.Fatalf("substitutionClosureLimit(%d) = %d, want %d", tt.configured, got, tt.want)
		}
	}
}

func TestValidateSubstitutionEdgeOmitsUnionMembershipFromBlockingMethodsButNotFromFinal(t *testing.T) {
	t.Parallel()

	const (
		atomic SimpleTypeID = value.BuiltinTypeCount + iota
		restrictsAtomic
		unionAtomicFirst
		unionRestrictionFirst
		unionOfAtomic
		facetedUnion
		restrictsFacetedUnion
		nestedUnion
	)
	const (
		anyType complexTypeID = iota
		extendsAtomic
		restrictsExtension
		extendsUnion
	)
	rt := derivationFixture{
		anyType: anyType,
		simple: map[SimpleTypeID]simpleTypeDerivation{
			atomic:                {Base: NoSimpleType, Variety: value.Atomic},
			restrictsAtomic:       {Base: atomic, Variety: value.Atomic},
			unionAtomicFirst:      {Base: NoSimpleType, Variety: value.Union, Union: []SimpleTypeID{atomic, restrictsAtomic}},
			unionRestrictionFirst: {Base: NoSimpleType, Variety: value.Union, Union: []SimpleTypeID{restrictsAtomic, atomic}},
			unionOfAtomic:         {Base: NoSimpleType, Variety: value.Union, Union: []SimpleTypeID{atomic}},
			facetedUnion:          {Base: unionOfAtomic, Variety: value.Union, Union: []SimpleTypeID{atomic}, UnionHasFacets: true},
			restrictsFacetedUnion: {Base: facetedUnion, Variety: value.Union, Union: []SimpleTypeID{atomic}, UnionHasFacets: true},
			nestedUnion:           {Base: NoSimpleType, Variety: value.Union, Union: []SimpleTypeID{unionAtomicFirst}},
		},
		complex: []complexTypeDerivation{
			anyType:            {Kind: derivationKindNone},
			extendsAtomic:      {Base: simpleRef(atomic), Kind: derivationKindExtension},
			restrictsExtension: {Base: complexRef(extendsAtomic), Kind: derivationKindRestriction},
			extendsUnion:       {Base: simpleRef(unionAtomicFirst), Kind: derivationKindExtension},
		},
	}
	const (
		ext  = DerivationExtension
		rest = DerivationRestriction
	)
	tests := []struct {
		name          string
		member, head  TypeID
		methods, full DerivationMask
	}{
		{name: "restriction of a non-union head", member: simpleRef(restrictsAtomic), head: simpleRef(atomic), methods: rest, full: rest},
		{name: "member type equal to the union head", member: simpleRef(unionAtomicFirst), head: simpleRef(unionAtomicFirst)},
		{name: "union member", member: simpleRef(atomic), head: simpleRef(unionAtomicFirst), full: rest},
		{name: "member of a member union", member: simpleRef(atomic), head: simpleRef(nestedUnion), full: rest},
		{name: "restriction of a union member", member: simpleRef(restrictsAtomic), head: simpleRef(unionOfAtomic), methods: rest, full: rest},
		{name: "member that restricts an earlier member", member: simpleRef(restrictsAtomic), head: simpleRef(unionAtomicFirst), full: rest},
		{name: "member that restricts a later member", member: simpleRef(restrictsAtomic), head: simpleRef(unionRestrictionFirst), full: rest},
		{name: "restriction of a faceted union", member: simpleRef(restrictsFacetedUnion), head: simpleRef(facetedUnion), methods: rest, full: rest},
		{name: "simple content extending a union member", member: complexRef(extendsAtomic), head: simpleRef(unionAtomicFirst), methods: ext, full: ext | rest},
		{name: "restricted simple content over a union member", member: complexRef(restrictsExtension), head: simpleRef(unionAtomicFirst), methods: ext | rest, full: ext | rest},
		{name: "simple content extending the union head", member: complexRef(extendsUnion), head: simpleRef(unionAtomicFirst), methods: ext, full: ext},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			elements := []elementDecl{{Type: tt.head}, {Type: tt.member, SubstitutionGroupAffiliation: 0}}
			edge, err := validateSubstitutionEdge(rt.build(), elements, 1, 0, new(unionMemberWalk), unboundedTypeDerivationWork)
			if err != nil {
				t.Fatalf("validateSubstitutionEdge() error = %v", err)
			}
			if edge.methods != tt.methods {
				t.Fatalf("methods = %08b, want %08b", edge.methods, tt.methods)
			}
			for _, final := range []DerivationMask{ext, rest} {
				elements[0].Final = final
				_, err := validateSubstitutionEdge(rt.build(), elements, 1, 0, new(unionMemberWalk), unboundedTypeDerivationWork)
				if excluded := errors.Is(err, errSubstitutionMemberTypeExcludedDerivation); excluded != (tt.full&final != 0) {
					t.Fatalf("head final %08b: error = %v, want excluded = %v", final, err, tt.full&final != 0)
				}
			}
		})
	}
	t.Run("one walk across every edge in both orders", func(t *testing.T) {
		t.Parallel()

		reversed := slices.Clone(tests)
		slices.Reverse(reversed)
		walk := new(unionMemberWalk)
		for _, tt := range append(slices.Clone(tests), reversed...) {
			elements := []elementDecl{{Type: tt.head}, {Type: tt.member, SubstitutionGroupAffiliation: 0}}
			edge, err := validateSubstitutionEdge(rt.build(), elements, 1, 0, walk, unboundedTypeDerivationWork)
			if err != nil {
				t.Fatalf("%s: validateSubstitutionEdge() error = %v", tt.name, err)
			}
			if edge.methods != tt.methods {
				t.Fatalf("%s: methods = %08b, want %08b", tt.name, edge.methods, tt.methods)
			}
		}
	})
}

func TestSubstitutionTablePlacesAHeadAmongItsMembersByName(t *testing.T) {
	t.Parallel()

	const head, both ElementID = 0, 2
	names := []QName{head: {local: 25}, 1: {local: 10}, both: {local: 30}, 3: {local: 20}, 4: {local: 40}}
	elements := make([]elementDecl, len(names))
	for id, name := range names {
		elements[id].Name = name
	}
	table := newSubstitutionTable(
		[]substitutionSpan{head: {start: 0, effective: 3, count: 3}, both: {start: 3, effective: 1, count: 1}, 4: {}},
		[]substitutionEntry{{name: names[1], member: 1}, {name: names[both], member: both}, {name: names[3], member: 3}, {name: names[4], member: 4}},
		elements,
		compareQName,
	)
	for _, pair := range [][2]ElementID{{head, 1}, {head, both}, {head, 3}, {both, 4}} {
		if got, want := table.namedBefore(pair[0], pair[1]), compareQName(names[pair[0]], names[pair[1]]) < 0; got != want {
			t.Errorf("namedBefore(%d, %d) = %v, want %v, the order of their names", pair[0], pair[1], got, want)
		}
	}
}
