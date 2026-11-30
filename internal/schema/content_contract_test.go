package schema

import (
	"math"
	"runtime"
	"testing"
	"unsafe"
)

func TestNextContentQNameBounds(t *testing.T) {
	t.Parallel()
	build := contentContractBuild(t, []QName{{Namespace: 3, Local: math.MaxUint32 - 4}, {Namespace: 3, Local: math.MaxUint32 - 1}})
	rt := contentContractSchema(build, testCompiledModelReads(build.CompiledContent.Models))
	for _, test := range []struct {
		name  string
		input RuntimeName
		want  ElementID
	}{
		{"first", RuntimeName{known: true, name: QName{Namespace: 3, Local: math.MaxUint32 - 4}}, 0},
		{"last", RuntimeName{known: true, name: QName{Namespace: 3, Local: math.MaxUint32 - 1}}, 1},
		{"different namespace", RuntimeName{known: true, name: QName{Namespace: 4, Local: math.MaxUint32 - 1}}, NoElement},
		{"unknown namespace", RuntimeName{ns: "urn:unknown", known: false, name: QName{Namespace: 3, Local: math.MaxUint32 - 1}}, NoElement},
		{"below", RuntimeName{known: true, name: QName{Namespace: 3, Local: 0}}, NoElement},
		{"hole", RuntimeName{known: true, name: QName{Namespace: 3, Local: math.MaxUint32 - 2}}, NoElement},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			st := ContentState{model: 0, present: true}
			transition, status := rt.NextContent(st, ContentInput{Name: test.input}, &ContentScratch{})
			if test.want == NoElement {
				if status != ContentTransitionNoMatch || transition != (ContentTransition{}) {
					t.Fatalf("missing name = %+v/%v, want no match", transition, status)
				}
				return
			}
			kind, element := transition.Match()
			if status != contentTransitionMatched || kind != ContentMatchDeclared || element != test.want {
				t.Fatalf("named match = %v/%v/%v, want declared %v", status, kind, element, test.want)
			}
			if !transition.Commit(&st, &ContentScratch{}) || st.state != 1 {
				t.Fatalf("commit = %+v, want state 1", st)
			}
		})
	}
	t.Run("above span", func(t *testing.T) {
		t.Parallel()
		lower := contentContractBuild(t, []QName{{Local: 10}, {Local: 11}})
		runtime := contentContractSchema(lower, testCompiledModelReads(lower.CompiledContent.Models))
		transition, status := runtime.NextContent(ContentState{model: 0, present: true}, ContentInput{Name: RuntimeName{known: true, name: QName{Local: 12}}}, &ContentScratch{})
		if status != ContentTransitionNoMatch || transition != (ContentTransition{}) {
			t.Fatalf("above-span name = %+v/%v, want no match", transition, status)
		}
	})
}

func TestNextContentExhaustedNamedCandidateContinuesToWildcard(t *testing.T) {
	t.Parallel()
	for _, named := range []int{2, 7} {
		t.Run(map[int]string{2: "three edges", 7: "eight edges"}[named], func(t *testing.T) {
			t.Parallel()
			names := contentContractNames(named)
			model := contentContractModel(names)
			row := &model.Rows[0]
			row.Counted, row.Min, row.Max = true, 1, 1
			row.CountParticle = row.Edges[0].Particle
			row.Edges[0].To = 0
			row.Edges = append(row.Edges, compiledModelEdge{Particle: wildcardParticle(0, occurrence{Min: 1, Max: 1}), To: 1})
			build := contentContractBuildFor(names, model)
			rt := contentContractSchema(build, testCompiledModelReads(build.CompiledContent.Models))
			rt.program.Wildcards = []WildcardView{newWildcardView(nil, &wildcardRuntime{Mode: wildcardAny, Process: ProcessSkip})}
			st := ContentState{model: 0, count: 1, present: true}
			transition, status := rt.NextContent(st, ContentInput{Name: RuntimeName{known: true, name: QName{Local: 1}}}, &ContentScratch{})
			kind, _ := transition.Match()
			if status != contentTransitionMatched || kind != ContentMatchSkip || !transition.Commit(&st, &ContentScratch{}) || st.state != 1 {
				t.Fatalf("exhausted named candidate = %+v/%v/%v, want wildcard exit", st, status, kind)
			}
		})
	}
}

func TestNextContentDuplicateNameKeepsCountedLoopAndExit(t *testing.T) {
	t.Parallel()
	for _, width := range []int{3, 8, 17} {
		t.Run(map[int]string{3: "narrow", 8: "wide", 17: "seventeen edges"}[width], func(t *testing.T) {
			t.Parallel()
			names := contentContractNames(width - 1)
			model := contentContractModel(names)
			row := &model.Rows[0]
			row.Counted, row.Min, row.Max = true, 2, 2
			row.CountParticle = row.Edges[0].Particle
			loop := row.Edges[0]
			loop.To = 0
			row.Edges = append([]compiledModelEdge{loop}, row.Edges...)
			build := contentContractBuildFor(names, model)
			reads := testCompiledModelReads(build.CompiledContent.Models)
			rt := contentContractSchema(build, reads)
			st := ContentState{model: 0, present: true}
			for _, want := range []ContentState{{model: 0, count: 1, present: true}, {model: 0, count: 2, present: true}, {model: 0, state: 1, present: true}} {
				transition, status := rt.NextContent(st, ContentInput{Name: RuntimeName{known: true, name: QName{Local: 1}}}, &ContentScratch{})
				if status != contentTransitionMatched || !transition.Commit(&st, &ContentScratch{}) || st != want {
					t.Fatalf("counted transition = %+v/%v, want %+v", st, status, want)
				}
			}
		})
	}
}

func contentContractNames(count int) []QName {
	names := make([]QName, count)
	for i := range names {
		local, ok := newUint32Index(i + 1)
		if !ok {
			panic("test local-name ID exceeds uint32")
		}
		names[i] = QName{Local: localNameID(local)}
	}
	return names
}

// contentContractModel is a two-row DFA whose start row takes element i,
// named names[i], to the accepting row.
func contentContractModel(names []QName) compiledModel {
	edges := make([]compiledModelEdge, len(names))
	for i := range names {
		edges[i] = compiledModelEdge{Particle: elementParticle(ElementID(i), occurrence{Min: 1, Max: 1}), To: 1}
	}
	return compiledModel{Kind: compiledModelDFA, Rows: []compiledModelRow{{Edges: edges}, {Accept: true}}}
}

func contentContractBuild(t *testing.T, names []QName) *schemaBuild {
	t.Helper()
	return contentContractBuildFor(names, contentContractModel(names))
}

// contentContractBuildFor declares element i as names[i] and compiles model
// as the only content model.
func contentContractBuildFor(names []QName, model compiledModel) *schemaBuild {
	build := &schemaBuild{Elements: make([]elementDecl, len(names))}
	for i, name := range names {
		build.Elements[i] = elementDecl{Name: name}
	}
	build.CompiledContent = compiledContent{
		Sources: []contentModelID{0},
		Models:  testIndexedModels(build, model),
	}
	return build
}

func contentContractSchema(build *schemaBuild, reads []compiledModelRead) *Schema {
	return &Schema{program: schemaProgram{CompiledModels: reads, Elements: newElementReadTable(build.Elements, allReachable(len(build.Elements))), Substitutions: build.Substitutions}}
}

func TestNextContentWarmNamedDispatchAllocatesNothing(t *testing.T) {
	for _, width := range []uint32{4, 8, 16} {
		t.Run(map[uint32]string{4: "four edges", 8: "eight edges", 16: "sixteen edges"}[width], func(t *testing.T) {
			names := make(map[ElementID]QName, width)
			edges := make([]compiledModelEdge, width)
			for i := range width {
				id := ElementID(i + 1)
				names[id] = QName{Local: localNameID(i + 1)}
				edges[i] = compiledModelEdge{Particle: elementParticle(id, occurrence{Min: 1, Max: 1}), To: 1}
			}
			model := compiledModel{Kind: compiledModelDFA, Rows: []compiledModelRow{{Edges: edges}, {Accept: true}}}
			rt := publishedContentSchema(contentSchemaFixture{models: map[contentModelID]compiledModel{0: model}, elementNames: names})
			initial := ContentState{model: 0, present: true}
			input := ContentInput{Name: RuntimeName{known: true, name: QName{Local: localNameID(width)}}}
			var scratch ContentScratch
			transition, status := rt.NextContent(initial, input, &scratch)
			check := func() {
				t.Helper()
				kind, element := transition.Match()
				if status != contentTransitionMatched || kind != ContentMatchDeclared || element != ElementID(width) {
					t.Fatalf("named dispatch = %v/%v/%v, want declaration %d", status, kind, element, width)
				}
				next := initial
				if !transition.Commit(&next, &scratch) || next.state != 1 || rt.CompleteContent(next, &scratch) != ContentCompletionComplete {
					t.Fatalf("named dispatch did not commit and complete: %+v", next)
				}
			}
			check()
			allocs := testing.AllocsPerRun(100, func() {
				transition, status = rt.NextContent(initial, input, &scratch)
			})
			check()
			if allocs != 0 {
				t.Fatalf("warm NextContent allocations = %v, want 0", allocs)
			}
		})
	}
}

func TestCompiledModelRowReadStorageCeiling(t *testing.T) {
	t.Parallel()
	var ceiling uintptr
	switch {
	case runtime.GOARCH == "arm64":
		ceiling = 80
	case runtime.GOARCH == "386" && runtime.Compiler == "gc":
		ceiling = 52
	default:
		t.Skip("row storage ceiling is specified for arm64 and gc/386")
	}
	size := unsafe.Sizeof(compiledModelRowRead{})
	if size > ceiling {
		t.Fatalf("compiled content row occupies %d bytes, ceiling %d", size, ceiling)
	}
	t.Logf("compiled content row occupies %d bytes", size)
}
