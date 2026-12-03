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
}

func TestContentScratchReportsBitsOutsideItsStorageAsInvalid(t *testing.T) {
	t.Parallel()

	scratch := ContentScratch{}
	if _, ok := scratch.allSeen(0); ok {
		t.Fatal("allSeen accepted zero-length bitset")
	}

	scratch = NewContentScratch(nil, 0, 1)
	if _, ok := scratch.allSeen(0); ok {
		t.Fatal("allSeen accepted missing bit storage")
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

	name := QName{local: 1}
	elem := ElementID(2)
	rt := publishedContentSchema(contentSchemaFixture{
		models:         map[contentModelID]compiledModel{0: {Kind: compiledModelAny}},
		globalElements: map[QName]ElementID{name: elem},
	})
	st := ContentState{model: 0, present: true}
	kind, element := rt.NextContent(&st, ContentInput{
		Name: RuntimeName{known: true, name: name, local: "e"},
	}, &ContentScratch{})
	if kind != ContentMatchDeclared || element != elem {
		t.Fatalf("NextContent(any) = %v/%v, want declared element", kind, element)
	}
}

func TestNextContentEmptyAcceptsNoChildAndChangesNothing(t *testing.T) {
	t.Parallel()

	rt := publishedContentSchema(contentSchemaFixture{
		models: map[contentModelID]compiledModel{0: {Kind: compiledModelEmpty}},
	})
	state := ContentState{model: 0, present: true}
	bits := []uint64{0x5a}
	scratch := NewContentScratch(bits, 0, 1)
	wantState := state
	wantBits := slices.Clone(bits)
	kind, element := rt.NextContent(&state, ContentInput{
		Name: RuntimeName{known: true, name: QName{local: 1}, local: "child"},
	}, &scratch)
	if kind != ContentMatchNone || element != NoElement {
		t.Fatalf("NextContent(empty) = %v/%v, want no match and no element", kind, element)
	}
	if state != wantState || !slices.Equal(bits, wantBits) {
		t.Fatalf("NextContent(empty) changed state %+v and scratch %v, want %+v and %v", state, bits, wantState, wantBits)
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
			state := tt.state
			kind, _ := rt.NextContent(&state, ContentInput{}, &ContentScratch{})
			if kind != ContentMatchInvalid || state != tt.state {
				t.Fatalf("NextContent(%s) = %v with state %+v, want invalid and state %+v", tt.name, kind, state, tt.state)
			}
		})
	}
}

func TestNextContentAllAcceptsEachTermOnce(t *testing.T) {
	t.Parallel()

	name := QName{local: 1}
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
	st := ContentState{model: model, present: true}
	input := ContentInput{Name: RuntimeName{known: true, name: name, local: "e"}}
	if status := rt.CompleteContent(st); status != ContentCompletionIncomplete {
		t.Fatalf("CompleteContent(all) before its required term = %v, want incomplete", status)
	}
	kind, element := rt.NextContent(&st, input, &scratch)
	if kind != ContentMatchDeclared || element != elem {
		t.Fatalf("NextContent(all) = %v/%v, want declared element", kind, element)
	}
	if status := rt.CompleteContent(st); status != ContentCompletionComplete {
		t.Fatalf("CompleteContent(all) = %v, want complete", status)
	}
	wantState, wantBits := st, slices.Clone(bits)
	kind, element = rt.NextContent(&st, input, &scratch)
	if kind != ContentMatchNone || element != NoElement {
		t.Fatalf("NextContent(all) on a repeated term = %v/%v, want no match and no element", kind, element)
	}
	if st != wantState || !slices.Equal(bits, wantBits) {
		t.Fatalf("rejected term changed state %+v and scratch %v, want %+v and %v", st, bits, wantState, wantBits)
	}
}

func TestCompleteContentAllNeedsEveryRequiredTermUnlessEmptiableAndEmpty(t *testing.T) {
	t.Parallel()

	const firstRequired, secondRequired, optional ElementID = 0, 1, 2
	tests := []struct {
		name      string
		children  []ElementID
		emptiable bool
		want      ContentCompletionStatus
	}{
		{name: "no child of an emptiable group", emptiable: true, want: ContentCompletionComplete},
		{name: "no child of a required group", want: ContentCompletionIncomplete},
		{name: "an optional term alone in an emptiable group", children: []ElementID{optional}, emptiable: true, want: ContentCompletionIncomplete},
		{name: "one of two required terms", children: []ElementID{firstRequired}, emptiable: true, want: ContentCompletionIncomplete},
		{name: "one required term offered twice", children: []ElementID{firstRequired, firstRequired}, want: ContentCompletionIncomplete},
		{name: "one required term and an optional one", children: []ElementID{optional, secondRequired}, want: ContentCompletionIncomplete},
		{name: "every required term", children: []ElementID{secondRequired, firstRequired}, want: ContentCompletionComplete},
		{name: "every required term of an emptiable group", children: []ElementID{firstRequired, secondRequired}, emptiable: true, want: ContentCompletionComplete},
		{name: "every required term and an optional one", children: []ElementID{optional, firstRequired, secondRequired}, want: ContentCompletionComplete},
	}
	for _, width := range []uint32{3, compiledDFARowIndexMinEdges} {
		for _, tt := range tests {
			t.Run(strconv.FormatUint(uint64(width), 10)+" terms/"+tt.name, func(t *testing.T) {
				t.Parallel()
				names := make(map[ElementID]QName, width)
				all := make([]compiledAllTerm, width)
				for i := range width {
					element := ElementID(i)
					names[element] = QName{local: localNameID(i + 1)}
					required := element == firstRequired || element == secondRequired
					minimum := uint32(0)
					if required {
						minimum = 1
					}
					all[i] = compiledAllTerm{Particle: elementParticle(element, occurrence{Min: minimum, Max: 1}), Required: required}
				}
				rt := publishedContentSchema(contentSchemaFixture{
					models:       map[contentModelID]compiledModel{0: {Kind: compiledModelAll, AllBitLen: 1, All: all, Empty: tt.emptiable}},
					elementNames: names,
				})
				if indexed := rt.program.CompiledModels[0].allNames != nil; indexed != (width >= compiledDFARowIndexMinEdges) {
					t.Fatalf("group of %d terms steps through its name index: %v", width, indexed)
				}
				scratch := NewContentScratch(make([]uint64, 1), 0, 1)
				st := ContentState{model: 0, present: true}
				for _, child := range tt.children {
					rt.NextContent(&st, ContentInput{Name: RuntimeName{known: true, name: names[child]}}, &scratch)
				}
				if got := rt.CompleteContent(st); got != tt.want {
					t.Fatalf("CompleteContent(all) after terms %v = %v, want %v", tt.children, got, tt.want)
				}
			})
		}
	}
}

func TestNextContentAllReportsScratchSmallerThanItsTermsAsInvalid(t *testing.T) {
	t.Parallel()

	for _, terms := range []uint32{1, 70} {
		t.Run(strconv.FormatUint(uint64(terms), 10), func(t *testing.T) {
			t.Parallel()
			names := make(map[ElementID]QName, terms)
			all := make([]compiledAllTerm, terms)
			for i := range terms {
				names[ElementID(i)] = QName{local: localNameID(i + 1)}
				all[i] = compiledAllTerm{Particle: elementParticle(ElementID(i), occurrence{Min: 1, Max: 1}), Required: true}
			}
			words := (terms + 63) / 64
			rt := publishedContentSchema(contentSchemaFixture{
				models:       map[contentModelID]compiledModel{0: {Kind: compiledModelAll, AllBitLen: words, All: all}},
				elementNames: names,
			})
			st := ContentState{model: 0, present: true}
			last := ContentInput{Name: RuntimeName{known: true, name: names[ElementID(terms-1)]}}
			short := NewContentScratch(make([]uint64, words-1), 0, int(words-1))
			if kind, _ := rt.NextContent(&st, last, &short); kind != ContentMatchInvalid {
				t.Fatalf("NextContent(all) with a short scratch = %v, want invalid", kind)
			}
		})
	}
}

func TestNextContentIndexedSubstitutionReturnsMember(t *testing.T) {
	t.Parallel()

	head := ElementID(1)
	member := ElementID(2)
	headName := QName{local: 1}
	memberName := QName{local: 2}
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
	kind, element := rt.NextContent(&st, ContentInput{
		Name: RuntimeName{known: true, name: memberName, local: "member"},
	}, &ContentScratch{})
	if kind != ContentMatchDeclared || element != member || st.state != 1 {
		t.Fatalf("NextContent(indexed substitution) = %v/%v state %d, want declared member and state 1", kind, element, st.state)
	}
}

func TestNextContentIndexedPreservesWildcardBeforeElement(t *testing.T) {
	t.Parallel()

	elem := ElementID(1)
	wildcard := WildcardID(2)
	name := QName{local: 1}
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
		wildcards:    map[WildcardID]wildcardComponent{wildcard: {Mode: wildcardAny, Process: ProcessSkip}},
		rowIndexes: map[contentModelID]map[int]publishedDFAIndex{
			model: {0: {nameToEdge: map[QName]uint32{name: 1}, data: []uint32{0}}},
		},
	})
	st := ContentState{model: model, present: true}
	kind, element := rt.NextContent(&st, ContentInput{
		Name: RuntimeName{known: true, name: name, local: "e"},
	}, &ContentScratch{})
	if kind != ContentMatchSkip || element != NoElement || st.state != 1 {
		t.Fatalf("NextContent(indexed order) = %v/%v state %d, want wildcard skip and state 1", kind, element, st.state)
	}
}

func TestNextContentWildcardProcessContents(t *testing.T) {
	t.Parallel()

	name := QName{local: 1}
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
			process:     ProcessStrict,
			wantKind:    ContentMatchStrictMissing,
			wantElement: NoElement,
		},
		{
			name:        "strict missing with xsi type",
			process:     ProcessStrict,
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
				wildcards:      map[WildcardID]wildcardComponent{wildcard: {Mode: wildcardAny, Process: tt.process}},
			})
			st := ContentState{model: model, present: true}
			kind, element := rt.NextContent(&st, ContentInput{
				Name:       RuntimeName{known: true, name: name, local: "e"},
				HasXSIType: tt.xsiType,
			}, &ContentScratch{})
			if kind != tt.wantKind || element != tt.wantElement {
				t.Fatalf("NextContent(wildcard) = %v/%v, want %v/%v", kind, element, tt.wantKind, tt.wantElement)
			}
		})
	}
}

func TestNextContentInvalidParticleReferenceIsInvalidState(t *testing.T) {
	t.Parallel()

	model := contentModelID(4)
	child := ElementID(3)
	childName := QName{namespace: emptyNamespaceID, local: 1}
	dense := []uint32{uint32(childName.namespace), uint32(childName.local), 1}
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
			kind, element := rt.NextContent(&st, ContentInput{
				Name: RuntimeName{known: true, name: childName, local: "child"},
			}, &ContentScratch{})
			if kind != ContentMatchInvalid {
				t.Fatalf("NextContent() = %v/%v, want invalid state", kind, element)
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
	status := rt.CompleteContent(ContentState{model: model, state: 1, present: true})
	if status != ContentCompletionInvalid {
		t.Fatalf("CompleteContent() = %v, want invalid", status)
	}
}

func TestNextContentCountSaturatesAtUint32Max(t *testing.T) {
	t.Parallel()

	name := QName{local: 1}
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
	kind, element := rt.NextContent(&st, ContentInput{
		Name: RuntimeName{known: true, name: name, local: "e"},
	}, &ContentScratch{})
	if kind != ContentMatchDeclared || element != elem {
		t.Fatalf("NextContent() = %v/%v, want declared element", kind, element)
	}
	if st.count != math.MaxUint32 {
		t.Fatalf("Count = %d, want saturation at %d", st.count, uint32(math.MaxUint32))
	}
	if status := rt.CompleteContent(st); status != ContentCompletionComplete {
		t.Fatalf("CompleteContent() after saturated count = %v, want complete", status)
	}
}

func TestContentMatchRepresentationDoesNotGrow(t *testing.T) {
	t.Parallel()

	if got := unsafe.Sizeof(contentMatch{}); got > 8 {
		t.Fatalf("contentMatch size = %d, want at most 8", got)
	}
}

type contentSchemaFixture struct {
	contentModels      map[TypeID]contentModelID
	models             map[contentModelID]compiledModel
	globalElements     map[QName]ElementID
	elementNames       map[ElementID]QName
	wildcards          map[WildcardID]wildcardComponent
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
		if id, ok := typ.complexID(); ok && int(id) > maxComplex {
			maxComplex = int(id)
		}
	}
	complexTypes := make([]complexTypeRead, maxComplex+1)
	for typ, model := range s.contentModels {
		if id, ok := typ.complexID(); ok {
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
		Substitutions:  fixtureSubstitutions(elements, nil, s.substitutionLookup).substitutionTable,
		ComplexTypes:   complexTypes,
		CompiledModels: testCompiledModelReads(models),
		Elements:       newElementReadTable(elements, allReachable(len(elements))),
		Wildcards:      wildcards,
	}}
}
