package schema

import (
	"math"
	"slices"
	"strconv"
	"testing"
	"unsafe"
)

func TestElementFrameUsesCompiledModelInitialState(t *testing.T) {
	t.Parallel()

	typ := complexRef(1)
	modelID := contentModelID(2)
	rt := publishedContentSchema(contentSchemaFixture{
		contentModels: map[TypeID]contentModelID{
			typ: modelID,
		},
		models: map[contentModelID]compiledModel{
			modelID: {Start: 7, AllBitLen: 130},
		},
	})
	read, ok := elementFrame(rt, typ, NoElement)
	if !ok {
		t.Fatal("ElementFrame() failed for valid complex type")
	}
	state := read.Content.ContentState()
	if state.model != modelID || state.state != 7 || read.Content.AllBitLen() != 130 {
		t.Fatalf("ElementFrame().Content = %+v, want model %v state 7 bitLen 130", read.Content, modelID)
	}

	read, ok = elementFrame(publishedContentSchema(contentSchemaFixture{
		contentModels: map[TypeID]contentModelID{typ: noContentModel},
	}), typ, NoElement)
	if !ok {
		t.Fatal("ElementFrame() failed for valid complex type without content model")
	}
	if read.Content.ContentState().HasModel() {
		t.Fatalf("ElementFrame(no model) = %+v, want no model", read.Content)
	}
}

func TestContentScratchAllBitInvariants(t *testing.T) {
	t.Parallel()

	scratch := ContentScratch{}
	if _, ok := scratch.AllSeen(0); ok {
		t.Fatal("AllSeen accepted zero-length bitset")
	}
	if scratch.SetAllSeen(0) {
		t.Fatal("SetAllSeen accepted zero-length bitset")
	}

	scratch = NewContentScratch(nil, 0, 1)
	if _, ok := scratch.AllSeen(0); ok {
		t.Fatal("AllSeen accepted missing bit storage")
	}
	if scratch.SetAllSeen(0) {
		t.Fatal("SetAllSeen accepted missing bit storage")
	}
}

func TestCompiledModelReadProjectionIsolatesEachModelsTables(t *testing.T) {
	t.Parallel()

	models := []compiledModel{
		{},
		{Rows: []compiledModelRow{{}}},
		{
			Rows: []compiledModelRow{
				{Edges: []compiledModelEdge{{To: 1}}},
				{Edges: []compiledModelEdge{{To: 2}}},
			},
			All: []compiledAllTerm{{Required: true}},
		},
		{
			Rows: []compiledModelRow{{Edges: []compiledModelEdge{{To: 3}}}},
			All:  []compiledAllTerm{{Required: false}},
		},
	}

	reads := make([]compiledModelRead, len(models))
	for i, model := range models {
		reads[i] = testProjectedModel(model)
	}
	if reads[0].Rows != nil || reads[0].All != nil {
		t.Fatalf("empty model projection = rows %#v all %#v, want nil slices", reads[0].Rows, reads[0].All)
	}
	if reads[1].Rows == nil || reads[1].Rows[0].Edges != nil {
		t.Fatalf("empty row projection = rows %#v, want non-nil rows and nil edges", reads[1].Rows)
	}
	for i := 2; i < len(reads); i++ {
		if cap(reads[i].Rows) != len(reads[i].Rows) || cap(reads[i].All) != len(reads[i].All) {
			t.Fatalf("model %d projection capacities = rows %d/%d all %d/%d", i, len(reads[i].Rows), cap(reads[i].Rows), len(reads[i].All), cap(reads[i].All))
		}
		for j := range reads[i].Rows {
			if cap(reads[i].Rows[j].Edges) != len(reads[i].Rows[j].Edges) {
				t.Fatalf("model %d row %d edge capacity = %d/%d", i, j, len(reads[i].Rows[j].Edges), cap(reads[i].Rows[j].Edges))
			}
		}
	}

	reads[2].Rows[0].Edges = append(reads[2].Rows[0].Edges, compiledModelEdgeRead{To: 97})
	reads[2].Rows[0].Edges[0].To = 99
	reads[2].All[0].Required = false
	if reads[2].Rows[1].Edges[0].To != 2 || reads[3].Rows[0].Edges[0].To != 3 || reads[3].All[0].Required {
		t.Fatalf("projected tables overlap: model 2 = %+v, model 3 = %+v", reads[2], reads[3])
	}
	if models[2].Rows[0].Edges[0].To != 1 || !models[2].All[0].Required {
		t.Fatalf("projection aliases source: model 2 = %+v", models[2])
	}
}

func TestPublishedContentModelsKeepsEnteredOrder(t *testing.T) {
	t.Parallel()

	models := make([]compiledModelRead, 5)
	for i := range models {
		models[i] = testProjectedModel(compiledModel{
			Rows: []compiledModelRow{{Edges: []compiledModelEdge{{To: uint32(10 + i)}}}},
			All:  []compiledAllTerm{{Required: i%2 == 0}},
		})
	}
	content := &compiledContent{Models: models, Runs: make([][]compiledModelEdgeRead, len(models))}
	entered := []int{1, 3, 4}
	reads, err := publishedContentModels(content, entered, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(reads) != len(entered) {
		t.Fatalf("published %d models, want %d", len(reads), len(entered))
	}
	for i, id := range entered {
		if int(reads[i].Rows[0].Edges[0].To) != 10+id || reads[i].All[0].Required != (id%2 == 0) {
			t.Fatalf("published model %d = %+v, want source model %d", i, reads[i], id)
		}
	}
}

var compiledModelReadAllocationSink compiledModelRead

func TestCompiledModelReadProjectionAllocatesOneTablePerKind(t *testing.T) {
	model := compiledModel{All: []compiledAllTerm{{Required: true}}}
	for i := range 1_000 {
		model.Rows = append(model.Rows, compiledModelRow{Edges: []compiledModelEdge{{To: uint32(i)}, {To: uint32(i + 1)}}})
	}
	allocs := testing.AllocsPerRun(3, func() {
		read, _, err := newCompiledModelRead(model, unlimitedContentModelWork, identityElements(1))
		if err != nil {
			panic(err)
		}
		compiledModelReadAllocationSink = read
	})
	if allocs > 3 {
		t.Fatalf("newCompiledModelRead() allocations = %v, want one table each for rows, edges and xs:all terms", allocs)
	}
}

func TestNextContentAnyReturnsGlobalElement(t *testing.T) {
	t.Parallel()

	name := QName{Local: 1}
	elem := ElementID(2)
	rt := publishedContentSchema(contentSchemaFixture{
		models:         map[contentModelID]compiledModel{0: {Kind: compiledModelAny}},
		globalElements: map[QName]ElementID{name: elem},
	})
	st := ContentState{model: 0, present: true}
	transition, status := rt.NextContent(st, ContentInput{
		Name: RuntimeName{known: true, name: name, local: "e"},
	}, &ContentScratch{})
	kind, element := transition.Match()
	if status != contentTransitionMatched || kind != ContentMatchDeclared || element != elem {
		t.Fatalf("NextContent(any) = %v/%v/%v, want declared element", kind, element, status)
	}
}

func TestNextContentEmptyReturnsNoMatchWithoutMutation(t *testing.T) {
	t.Parallel()

	rt := publishedContentSchema(contentSchemaFixture{
		models: map[contentModelID]compiledModel{0: {Kind: compiledModelEmpty}},
	})
	state := ContentState{model: 0, present: true}
	bits := []uint64{0x5a}
	scratch := NewContentScratch(bits, 0, 1)
	wantBits := slices.Clone(bits)
	transition, status := rt.NextContent(state, ContentInput{
		Name: RuntimeName{known: true, name: QName{Local: 1}, local: "child"},
	}, &scratch)
	if status != ContentTransitionNoMatch {
		t.Fatalf("NextContent(empty) status = %v, want no match", status)
	}
	if transition != (ContentTransition{}) {
		t.Fatalf("NextContent(empty) transition = %+v, want zero transition", transition)
	}
	if !slices.Equal(bits, wantBits) {
		t.Fatalf("NextContent(empty) mutated scratch = %v, want %v", bits, wantBits)
	}
}

func TestNextContentRejectsInvalidModelState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		state ContentState
		model compiledModel
	}{
		{name: "missing state", state: ContentState{present: false}, model: compiledModel{Kind: compiledModelEmpty}},
		{name: "out of range model", state: ContentState{model: 1, present: true}, model: compiledModel{Kind: compiledModelEmpty}},
		{name: "unknown model kind", state: ContentState{model: 0, present: true}, model: compiledModel{Kind: compiledModelKind(99)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rt := publishedContentSchema(contentSchemaFixture{
				models: map[contentModelID]compiledModel{0: tt.model},
			})
			_, status := rt.NextContent(tt.state, ContentInput{}, &ContentScratch{})
			if status != ContentTransitionInvalid {
				t.Fatalf("NextContent(%s) status = %v, want invalid", tt.name, status)
			}
		})
	}
}

func TestNextContentAllDefersScratchUntilCommit(t *testing.T) {
	t.Parallel()

	name := QName{Local: 1}
	elem := ElementID(2)
	model := contentModelID(3)
	rt := publishedContentSchema(contentSchemaFixture{
		models: map[contentModelID]compiledModel{
			model: {
				Kind:      compiledModelAll,
				AllBitLen: 1,
				All: []compiledAllTerm{
					{Particle: elementParticle(elem, occurrence{Min: 1, Max: 1}), Required: true},
				},
			},
		},
		elementNames: map[ElementID]QName{elem: name},
	})
	scratch := NewContentScratch(make([]uint64, 1), 0, 1)
	st := ContentState{model: model, present: true}
	transition, status := rt.NextContent(st, ContentInput{
		Name: RuntimeName{known: true, name: name, local: "e"},
	}, &scratch)
	kind, element := transition.Match()
	if status != contentTransitionMatched || kind != ContentMatchDeclared || element != elem {
		t.Fatalf("NextContent(all) = %v/%v/%v, want declared element", kind, element, status)
	}
	seen, ok := scratch.AllSeen(0)
	if !ok || seen {
		t.Fatalf("AllSeen(0) before commit = %v/%v, want false/true", seen, ok)
	}
	if !transition.Commit(&st, &scratch) {
		t.Fatal("ContentTransition.Commit() rejected current all-group state")
	}
	seen, ok = scratch.AllSeen(0)
	if !ok || !seen {
		t.Fatalf("AllSeen(0) after commit = %v/%v, want true/true", seen, ok)
	}
	if status := rt.CompleteContent(st, &scratch); status != ContentCompletionComplete {
		t.Fatalf("CompleteContent(all) = %v, want complete", status)
	}
}

func TestContentTransitionRejectsStaleAllStateWithoutMutation(t *testing.T) {
	t.Parallel()

	name := QName{Local: 1}
	elem := ElementID(2)
	model := contentModelID(3)
	rt := publishedContentSchema(contentSchemaFixture{
		models: map[contentModelID]compiledModel{
			model: {
				Kind:      compiledModelAll,
				AllBitLen: 1,
				All: []compiledAllTerm{
					{Particle: elementParticle(elem, occurrence{Min: 1, Max: 1}), Required: true},
				},
			},
		},
		elementNames: map[ElementID]QName{elem: name},
	})
	bits := make([]uint64, 1)
	scratch := NewContentScratch(bits, 0, 1)
	state := ContentState{model: model, present: true}
	transition, status := rt.NextContent(state, ContentInput{Name: RuntimeName{known: true, name: name}}, &scratch)
	if status != contentTransitionMatched {
		t.Fatalf("NextContent(all) status = %v, want matched", status)
	}
	state.state++
	wantState := state
	wantBits := slices.Clone(bits)
	if transition.Commit(&state, &scratch) {
		t.Fatal("ContentTransition.Commit() accepted stale state")
	}
	if state != wantState || !slices.Equal(bits, wantBits) {
		t.Fatalf("stale commit mutated state: state=%+v bits=%v, want %+v/%v", state, bits, wantState, wantBits)
	}
}

func TestNextContentIndexedSubstitutionReturnsMember(t *testing.T) {
	t.Parallel()

	head := ElementID(1)
	member := ElementID(2)
	headName := QName{Local: 1}
	memberName := QName{Local: 2}
	model := contentModelID(3)
	rt := publishedContentSchema(contentSchemaFixture{
		models: map[contentModelID]compiledModel{
			model: {
				Kind: compiledModelDFA,
				Rows: []compiledModelRow{
					{
						Edges: []compiledModelEdge{{
							Particle: elementParticle(head, occurrence{Min: 1, Max: 1}),
							To:       1,
						}},
					},
					{Accept: true},
				},
			},
		},
		elementNames: map[ElementID]QName{head: headName},
		substitutionLookup: map[ElementID]map[QName]ElementID{
			head: {memberName: member},
		},
		rowIndexes: map[contentModelID]map[int]publishedDFAIndex{
			model: {0: {nameToEdge: map[QName]uint32{memberName: 0}}},
		},
	})
	st := ContentState{model: model, present: true}
	transition, status := rt.NextContent(st, ContentInput{
		Name: RuntimeName{known: true, name: memberName, local: "member"},
	}, &ContentScratch{})
	kind, element := transition.Match()
	if status != contentTransitionMatched || kind != ContentMatchDeclared || element != member || st.state != 0 {
		t.Fatalf("NextContent(indexed substitution) = %v/%v/%v state %d, want declared member and unchanged state 0", kind, element, status, st.state)
	}
	if !transition.Commit(&st, &ContentScratch{}) || st.state != 1 {
		t.Fatalf("ContentTransition.Commit() state = %d, want 1", st.state)
	}
}

func TestNextContentIndexedPreservesWildcardBeforeElement(t *testing.T) {
	t.Parallel()

	elem := ElementID(1)
	wildcard := WildcardID(2)
	name := QName{Local: 1}
	model := contentModelID(3)
	rt := publishedContentSchema(contentSchemaFixture{
		models: map[contentModelID]compiledModel{
			model: {
				Kind: compiledModelDFA,
				Rows: []compiledModelRow{
					{
						Edges: []compiledModelEdge{
							{
								Particle: wildcardParticle(wildcard, occurrence{Min: 1, Max: 1}),
								To:       1,
							},
							{
								Particle: elementParticle(elem, occurrence{Min: 1, Max: 1}),
								To:       2,
							},
						},
					},
					{Accept: true},
					{Accept: true},
				},
			},
		},
		elementNames: map[ElementID]QName{elem: name},
		wildcards:    map[WildcardID]wildcardRuntime{wildcard: {Mode: wildcardAny, Process: ProcessSkip}},
		rowIndexes: map[contentModelID]map[int]publishedDFAIndex{
			model: {0: {nameToEdge: map[QName]uint32{name: 1}, data: []uint32{0}}},
		},
	})
	st := ContentState{model: model, present: true}
	transition, status := rt.NextContent(st, ContentInput{
		Name: RuntimeName{known: true, name: name, local: "e"},
	}, &ContentScratch{})
	kind, element := transition.Match()
	if status != contentTransitionMatched || kind != ContentMatchSkip || element != NoElement || st.state != 0 {
		t.Fatalf("NextContent(indexed order) = %v/%v/%v state %d, want wildcard skip and unchanged state 0", kind, element, status, st.state)
	}
	if !transition.Commit(&st, &ContentScratch{}) || st.state != 1 {
		t.Fatalf("ContentTransition.Commit() state = %d, want 1", st.state)
	}
}

func TestNextContentWildcardProcessContents(t *testing.T) {
	t.Parallel()

	name := QName{Local: 1}
	elem := ElementID(2)
	model := contentModelID(3)
	tests := []struct {
		name        string
		process     ProcessContents
		xsiType     bool
		global      bool
		wantKind    ContentMatchKind
		wantElement ElementID
	}{
		{
			name:        "strict missing",
			process:     processStrict,
			wantKind:    ContentMatchStrictMissing,
			wantElement: NoElement,
		},
		{
			name:        "strict missing with xsi type",
			process:     processStrict,
			xsiType:     true,
			wantKind:    ContentMatchAssessUndeclared,
			wantElement: NoElement,
		},
		{
			name:        "lax declared",
			process:     ProcessLax,
			global:      true,
			wantKind:    ContentMatchDeclared,
			wantElement: elem,
		},
		{
			name:        "lax undeclared",
			process:     ProcessLax,
			wantKind:    ContentMatchAssessUndeclared,
			wantElement: NoElement,
		},
		{
			name:        "skip",
			process:     ProcessSkip,
			wantKind:    ContentMatchSkip,
			wantElement: NoElement,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			wildcard := WildcardID(4)
			var globalElements map[QName]ElementID
			if tt.global {
				globalElements = map[QName]ElementID{name: elem}
			}
			rt := publishedContentSchema(contentSchemaFixture{
				models: map[contentModelID]compiledModel{
					model: {
						Kind: compiledModelDFA,
						Rows: []compiledModelRow{
							{
								Edges: []compiledModelEdge{{
									Particle: wildcardParticle(wildcard, occurrence{Min: 1, Max: 1}),
									To:       1,
								}},
							},
							{Accept: true},
						},
					},
				},
				globalElements: globalElements,
				wildcards:      map[WildcardID]wildcardRuntime{wildcard: {Mode: wildcardAny, Process: tt.process}},
			})
			st := ContentState{model: model, present: true}
			transition, status := rt.NextContent(st, ContentInput{
				Name:       RuntimeName{known: true, name: name, local: "e"},
				HasXSIType: tt.xsiType,
			}, &ContentScratch{})
			kind, element := transition.Match()
			if status != contentTransitionMatched || kind != tt.wantKind || element != tt.wantElement {
				t.Fatalf("NextContent(wildcard) = %v/%v/%v, want %v/%v/%v", kind, element, status, tt.wantKind, tt.wantElement, contentTransitionMatched)
			}
		})
	}
}

func TestNextContentInvalidParticleReferenceIsInvalidState(t *testing.T) {
	t.Parallel()

	model := contentModelID(4)
	child := ElementID(3)
	childName := QName{Namespace: emptyNamespaceID, Local: 1}
	dense := []uint32{uint32(childName.Namespace), uint32(childName.Local), 1}
	tests := []struct {
		name  string
		index *publishedDFAIndex
		kind  publishedDFAIndexKind
	}{
		{name: "linear"},
		{name: "indexed", index: &publishedDFAIndex{nameToEdge: map[QName]uint32{childName: 0}}, kind: publishedDFAMap},
		{name: "dense", index: &publishedDFAIndex{data: dense}, kind: publishedDFADense},
		{name: "run", index: &publishedDFAIndex{nameToEdge: map[QName]uint32{childName: 0}, data: []uint32{0}}, kind: publishedDFARun},
		{name: "dense run", index: &publishedDFAIndex{data: dense}, kind: publishedDFARunDense},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var rowIndexes map[contentModelID]map[int]publishedDFAIndex
			var rowIndexKinds map[contentModelID]map[int]publishedDFAIndexKind
			if tc.index != nil {
				rowIndexes = map[contentModelID]map[int]publishedDFAIndex{model: {0: *tc.index}}
				rowIndexKinds = map[contentModelID]map[int]publishedDFAIndexKind{model: {0: tc.kind}}
			}
			rt := publishedContentSchema(contentSchemaFixture{
				models: map[contentModelID]compiledModel{
					model: {
						Kind: compiledModelDFA,
						Rows: []compiledModelRow{
							{
								Edges: []compiledModelEdge{{
									Particle: elementParticle(child, occurrence{Min: 1, Max: 1}),
									To:       1,
								}},
							},
							{Accept: true},
						},
					},
				},
				rowIndexes:    rowIndexes,
				rowIndexKinds: rowIndexKinds,
			})
			st := ContentState{model: model, present: true}
			transition, status := rt.NextContent(st, ContentInput{
				Name: RuntimeName{known: true, name: childName, local: "child"},
			}, &ContentScratch{})
			if status != ContentTransitionInvalid {
				kind, element := transition.Match()
				t.Fatalf("NextContent() = %v/%v/%v, want invalid state", kind, element, status)
			}
		})
	}
}

func TestCompleteContentInvalidDFAStateIsInvalid(t *testing.T) {
	t.Parallel()

	model := contentModelID(4)
	rt := publishedContentSchema(contentSchemaFixture{
		models: map[contentModelID]compiledModel{
			model: {
				Kind: compiledModelDFA,
				Rows: []compiledModelRow{{Accept: true}},
			},
		},
	})
	status := rt.CompleteContent(ContentState{model: model, state: 1, present: true}, &ContentScratch{})
	if status != ContentCompletionInvalid {
		t.Fatalf("CompleteContent() = %v, want invalid", status)
	}
}

func TestNextContentCountSaturatesAtUint32Max(t *testing.T) {
	t.Parallel()

	name := QName{Local: 1}
	elem := ElementID(2)
	model := contentModelID(3)
	particle := elementParticle(elem, occurrence{Min: 2, Unbounded: true})
	rt := publishedContentSchema(contentSchemaFixture{
		models: map[contentModelID]compiledModel{
			model: {
				Kind: compiledModelDFA,
				Rows: []compiledModelRow{{
					Accept:        true,
					Counted:       true,
					Unbounded:     true,
					Min:           2,
					CountParticle: particle,
					Edges: []compiledModelEdge{{
						Particle: particle,
						To:       0,
					}},
				}},
			},
		},
		elementNames: map[ElementID]QName{elem: name},
	})
	st := ContentState{model: model, count: math.MaxUint32, present: true}
	transition, status := rt.NextContent(st, ContentInput{
		Name: RuntimeName{known: true, name: name, local: "e"},
	}, &ContentScratch{})
	kind, element := transition.Match()
	if status != contentTransitionMatched || kind != ContentMatchDeclared || element != elem {
		t.Fatalf("NextContent() = %v/%v/%v, want matched valid transition", kind, element, status)
	}
	if !transition.Commit(&st, &ContentScratch{}) {
		t.Fatal("ContentTransition.Commit() rejected current counted state")
	}
	if st.count != math.MaxUint32 {
		t.Fatalf("Count = %d, want saturation at %d", st.count, uint32(math.MaxUint32))
	}
	if status := rt.CompleteContent(st, &ContentScratch{}); status != ContentCompletionComplete {
		t.Fatalf("CompleteContent() after saturated count = %v, want complete", status)
	}
}

func TestContentTransitionRejectsNonMatchKinds(t *testing.T) {
	t.Parallel()

	state := ContentState{model: 1, present: true}
	transition := newContentTransition(state, state, contentMatch{})
	if transition != (ContentTransition{}) {
		t.Fatal("newContentTransition(zero) planned a transition")
	}
	kind, element := transition.Match()
	if kind != ContentMatchInvalid || element != NoElement {
		t.Fatalf("rejected transition match = %v/%v, want invalid/no element", kind, element)
	}
}

func TestContentMatchRepresentationDoesNotGrow(t *testing.T) {
	t.Parallel()

	if got := unsafe.Sizeof(contentMatch{}); got > 8 {
		t.Fatalf("contentMatch size = %d, want at most 8", got)
	}
	wantTransition := uintptr(48)
	if strconv.IntSize == 64 {
		wantTransition = 56
	}
	if got := unsafe.Sizeof(ContentTransition{}); got > wantTransition {
		t.Fatalf("ContentTransition size = %d, want at most %d", got, wantTransition)
	}
}

type contentSchemaFixture struct {
	contentModels      map[TypeID]contentModelID
	models             map[contentModelID]compiledModel
	globalElements     map[QName]ElementID
	elementNames       map[ElementID]QName
	wildcards          map[WildcardID]wildcardRuntime
	substitutionLookup map[ElementID]map[QName]ElementID
	// rowIndexes replaces the index of the named rows after compilation's
	// indexing, so a fixture can index a row below the index threshold.
	rowIndexes map[contentModelID]map[int]publishedDFAIndex
	// rowIndexKinds gives the kind of a row in rowIndexes; a row it omits is
	// map-indexed.
	rowIndexKinds map[contentModelID]map[int]publishedDFAIndexKind
}

func publishedContentSchema(s contentSchemaFixture) *Schema {
	maxComplex := -1
	for typ := range s.contentModels {
		if id, ok := typ.Complex(); ok && int(id) > maxComplex {
			maxComplex = int(id)
		}
	}
	complexTypes := make([]complexTypeRead, maxComplex+1)
	for typ, model := range s.contentModels {
		if id, ok := typ.Complex(); ok {
			complexTypes[id].contentModel = model
		}
	}

	maxModel := -1
	for id := range s.models {
		if int(id) > maxModel {
			maxModel = int(id)
		}
	}
	compiled := make([]compiledModel, maxModel+1)
	for id, model := range s.models {
		compiled[id] = model
	}
	models := testIndexedModels((dfaRowIndexFixture{elementNames: s.elementNames, substitutionByName: s.substitutionLookup}).build(), compiled...)
	for id, rows := range s.rowIndexes {
		for row, index := range rows {
			models[id].Rows[row].index = index
			kind, ok := s.rowIndexKinds[id][row]
			if !ok {
				kind = publishedDFAMap
			}
			models[id].Rows[row].indexKind = kind
		}
	}

	maxElement := -1
	for id := range s.elementNames {
		if int(id) > maxElement {
			maxElement = int(id)
		}
	}
	elementNames := make([]QName, maxElement+1)
	elements := make([]elementDecl, maxElement+1)
	for id, name := range s.elementNames {
		elementNames[id] = name
		elements[id] = elementDecl{Name: name}
	}

	maxWildcard := -1
	for id := range s.wildcards {
		if int(id) > maxWildcard {
			maxWildcard = int(id)
		}
	}
	names, err := newNameTable(0, nil, nil)
	if err != nil {
		panic(err)
	}
	wildcards := make([]WildcardView, maxWildcard+1)
	for id, wildcard := range s.wildcards {
		wildcards[id] = newWildcardView(&names, &wildcard)
	}

	return &Schema{program: schemaProgram{
		GlobalElements: s.globalElements,
		Substitutions:  testSubstitutionTable(s.substitutionLookup, len(elements)),
		ComplexTypes:   complexTypes,
		CompiledModels: testCompiledModelReads(models),
		Elements:       newElementReadTable(elements, allReachable(len(elements))),
		Wildcards:      wildcards,
	}}
}

func testSubstitutionTable(lookup map[ElementID]map[QName]ElementID, elementCount int) substitutionTable {
	if len(lookup) == 0 {
		return substitutionTable{}
	}
	spans := make([]substitutionSpan, elementCount)
	var entries []substitutionEntry
	for head := range elementCount {
		members := lookup[ElementID(head)]
		spans[head] = substitutionSpan{start: len(entries), count: len(members)}
		for name, member := range members {
			entries = append(entries, substitutionEntry{name: name, member: member, effective: true})
		}
	}
	return newSubstitutionTable(spans, entries, compareQName)
}
