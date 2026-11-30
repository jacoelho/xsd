package schema

import (
	"fmt"
	"testing"
)

type contentDispatchBenchmarkCase struct {
	name     string
	width    uint32
	position string
	shape    string
}

func BenchmarkContentDispatch(b *testing.B) {
	cases := []contentDispatchBenchmarkCase{
		{"dense/1/first", 1, "first", "dense"},
		{"dense/2/last", 2, "last", "dense"},
		{"dense/4/first", 4, "first", "dense"},
		{"dense/4/last", 4, "last", "dense"},
		{"dense/4/missing", 4, "missing", "dense"},
		{"dense/8/last", 8, "last", "dense"},
		{"dense/16/last", 16, "last", "dense"},
		{"dense/200/last", 200, "last", "dense"},
		{"sparse/4/last", 4, "last", "sparse"},
		{"fullQName/4/last", 4, "last", "fullQName"},
		{"substitution/4/member-last", 4, "member-last", "substitution"},
	}
	for _, test := range cases {
		b.Run(test.name, func(b *testing.B) {
			setup := contentDispatchBenchmarkFixture(b, test)
			rt, initial, input, wantElement := setup.rt, setup.initial, setup.input, setup.wantElement
			var scratch ContentScratch
			check := func(next ContentState, kind ContentMatchKind, element ElementID) {
				b.Helper()
				if test.position == "missing" {
					if kind != ContentMatchNone || element != NoElement || next != initial {
						b.Fatalf("missing child = %v/%v state %+v, want no match at the initial state", kind, element, next)
					}
					return
				}
				if kind != ContentMatchDeclared || element != wantElement {
					b.Fatalf("match = %v/%v, want declared/%v", kind, element, wantElement)
				}
				if next.state != 1 || next.model != initial.model {
					b.Fatalf("state = %+v, want destination1", next)
				}
				if got := rt.CompleteContent(next, &scratch); got != ContentCompletionComplete {
					b.Fatalf("completion = %v, want complete", got)
				}
			}
			next := initial
			kind, element := rt.NextContent(&next, input, &scratch)
			check(next, kind, element)
			b.ReportAllocs()
			for b.Loop() {
				next = initial
				kind, element = rt.NextContent(&next, input, &scratch)
			}
			check(next, kind, element)
			b.ReportMetric(float64(test.width), "row_edges")
			expanded := test.width
			if test.shape == "substitution" {
				expanded++
			}
			b.ReportMetric(float64(expanded), "expanded_names")
		})
	}
}

type contentDispatchBenchmarkSetup struct {
	rt          *Schema
	initial     ContentState
	input       ContentInput
	wantElement ElementID
	wantKind    ContentMatchKind
}

func contentDispatchBenchmarkFixture(b *testing.B, test contentDispatchBenchmarkCase) contentDispatchBenchmarkSetup {
	b.Helper()
	names := make(map[ElementID]QName, test.width+2)
	edges := make([]compiledModelEdge, test.width)
	for i := range edges {
		id := ElementID(i + 1)
		name := QName{Local: localNameID(i + 1)}
		if test.shape == "sparse" {
			name.Local = localNameID(1 + 4096*i)
		}
		if test.shape == "wildcard-name" || test.shape == "wildcard-skip" {
			name.Namespace = 1
		}
		if test.shape == "fullQName" {
			name = QName{Namespace: namespaceID(i + 1), Local: 1}
		}
		names[id] = name
		edges[i] = compiledModelEdge{Particle: elementParticle(id, occurrence{Min: 1, Max: 1}), To: 1}
	}
	// Keep the ordinary span table present even when every row head has no members.
	extra := ElementID(test.width + 1)
	if test.shape == "substitution" {
		extra++
	}
	names[extra] = QName{Local: localNameID(test.width + 2)}
	if test.shape == "sparse" {
		names[extra] = QName{Local: localNameID(1 + 4096*test.width)}
	}
	substitutions := map[ElementID]map[QName]ElementID{extra: {}}
	selected := ElementID(test.width)
	switch test.position {
	case "first":
		selected = 1
	case "middle":
		selected = ElementID(test.width/2 + 1)
	case "last", "member-last", "missing":
	default:
		b.Fatalf("unknown benchmark position %q", test.position)
	}
	want := selected
	inputName := names[selected]
	if test.shape == "substitution" {
		member := ElementID(test.width + 1)
		names[member] = QName{Local: 77}
		substitutions[selected] = map[QName]ElementID{names[member]: member}
		inputName, want = names[member], member
	}
	if test.position == "missing" {
		inputName, want = names[extra], NoElement
	}
	wildcards := map[WildcardID]wildcardComponent{}
	wantKind := ContentMatchDeclared
	initial := ContentState{model: 0, present: true}
	row := compiledModelRow{Edges: edges}
	switch test.shape {
	case "wildcard-name", "wildcard-skip":
		wildcards[0] = wildcardComponent{Mode: wildcardList, Namespaces: []namespaceID{emptyNamespaceID}, Process: ProcessSkip}
		row.Edges = append([]compiledModelEdge{{Particle: wildcardParticle(0, occurrence{Min: 1, Max: 1}), To: 1}}, edges...)
		if test.shape == "wildcard-skip" {
			inputName, want, wantKind = QName{}, NoElement, ContentMatchSkip
		}
	case "counted":
		wildcards[0] = wildcardComponent{Mode: wildcardAny, Process: ProcessSkip}
		row.Counted, row.Min, row.Max, row.CountParticle = true, 1, 1, edges[0].Particle
		row.Edges[0].To = 0
		row.Edges = append(row.Edges, compiledModelEdge{Particle: wildcardParticle(0, occurrence{Min: 1, Max: 1}), To: 1})
		initial.count = 1
		inputName, want, wantKind = names[1], NoElement, ContentMatchSkip
	}
	model := compiledModel{Kind: compiledModelDFA, Rows: []compiledModelRow{row, {Accept: true}}}
	rt := publishedContentSchema(contentSchemaFixture{models: map[contentModelID]compiledModel{0: model}, elementNames: names, substitutionLookup: substitutions, wildcards: wildcards})
	input := ContentInput{Name: RuntimeName{known: true, name: inputName, local: fmt.Sprintf("fixture-%d", inputName.Local)}}
	if test.shape == "wildcard-name" {
		input.Name.ns = "urn:fixture"
	}
	if test.shape == "wildcard-skip" {
		input.Name.known = false
	}
	return contentDispatchBenchmarkSetup{rt: rt, initial: initial, input: input, wantElement: want, wantKind: wantKind}
}

func BenchmarkContentDispatchPolicy(b *testing.B) {
	cases := []contentDispatchBenchmarkCase{
		{"dense/7/last", 7, "last", "dense"},
		{"dense/8/first", 8, "first", "dense"},
		{"dense/15/last", 15, "last", "dense"},
		{"dense/17/last", 17, "last", "dense"},
		{"dense/16/first", 16, "first", "dense"},
		{"dense/16/middle", 16, "middle", "dense"},
		{"dense/16/missing", 16, "missing", "dense"},
		{"dense/16/fixed-mixed", 16, "fixed-mixed", "dense"},
		{"dense/200/first", 200, "first", "dense"},
		{"dense/200/middle", 200, "middle", "dense"},
		{"dense/200/missing", 200, "missing", "dense"},
		{"dense/200/fixed-mixed", 200, "fixed-mixed", "dense"},
		{"sparse/16/last", 16, "last", "sparse"},
		{"fullQName/16/last", 16, "last", "fullQName"},
		{"substitution/16/member77", 16, "member-last", "substitution"},
		{"wildcard/16/name-last", 16, "last", "wildcard-name"},
		{"wildcard/16/skip-first", 16, "first", "wildcard-skip"},
		{"counted/16/exhausted-to-wildcard", 16, "first", "counted"},
	}
	for _, test := range cases {
		b.Run(test.name, func(b *testing.B) {
			fixture := test
			if fixture.position == "fixed-mixed" {
				fixture.position = "first"
			}
			setup := contentDispatchBenchmarkFixture(b, fixture)
			inputs := []ContentInput{setup.input}
			wants := []contentDispatchBenchmarkWant{{setup.wantKind, setup.wantElement}}
			if test.position == "missing" {
				wants[0] = contentDispatchBenchmarkWant{ContentMatchNone, NoElement}
			}
			if test.position == "fixed-mixed" {
				inputs, wants = contentDispatchBenchmarkMixed(test.width)
			}
			var scratch ContentScratch
			var (
				next    ContentState
				kind    ContentMatchKind
				element ElementID
			)
			for i, input := range inputs {
				next = setup.initial
				kind, element = setup.rt.NextContent(&next, input, &scratch)
				checkContentDispatchBenchmark(b, setup, &scratch, next, contentDispatchBenchmarkWant{kind, element}, wants[i])
			}
			index, last := 0, 0
			b.ReportAllocs()
			for b.Loop() {
				last = index
				next = setup.initial
				kind, element = setup.rt.NextContent(&next, inputs[index], &scratch)
				index++
				if index == len(inputs) {
					index = 0
				}
			}
			checkContentDispatchBenchmark(b, setup, &scratch, next, contentDispatchBenchmarkWant{kind, element}, wants[last])
			for i, input := range inputs {
				next = setup.initial
				kind, element = setup.rt.NextContent(&next, input, &scratch)
				checkContentDispatchBenchmark(b, setup, &scratch, next, contentDispatchBenchmarkWant{kind, element}, wants[i])
			}
			edges, expanded := test.width, test.width
			switch test.shape {
			case "substitution":
				expanded++
			case "wildcard-name", "wildcard-skip", "counted":
				edges++
			}
			b.ReportMetric(float64(edges), "row_edges")
			b.ReportMetric(float64(expanded), "expanded_names")
		})
	}
}

type contentDispatchBenchmarkWant struct {
	kind    ContentMatchKind
	element ElementID
}

func contentDispatchBenchmarkMixed(width uint32) ([]ContentInput, []contentDispatchBenchmarkWant) {
	positions := [4]uint32{1, width/2 + 1, width, width + 2}
	inputs := make([]ContentInput, 64)
	wants := make([]contentDispatchBenchmarkWant, 64)
	for i := range inputs {
		position := positions[i%4]
		inputs[i] = ContentInput{Name: RuntimeName{known: true, name: QName{Local: localNameID(position)}, local: fmt.Sprintf("fixture-%d", position)}}
		wants[i] = contentDispatchBenchmarkWant{ContentMatchDeclared, ElementID(position)}
		if i%4 == 3 {
			wants[i] = contentDispatchBenchmarkWant{ContentMatchNone, NoElement}
		}
	}
	return inputs, wants
}

func checkContentDispatchBenchmark(b *testing.B, setup contentDispatchBenchmarkSetup, scratch *ContentScratch, next ContentState, got, want contentDispatchBenchmarkWant) {
	b.Helper()
	if got != want {
		b.Fatalf("match = %v/%v, want %v/%v", got.kind, got.element, want.kind, want.element)
	}
	if want.kind == ContentMatchNone {
		if next != setup.initial {
			b.Fatalf("rejected child moved the state to %+v, want %+v", next, setup.initial)
		}
		return
	}
	if next.model != setup.initial.model || next.state != 1 || next.count != 0 {
		b.Fatalf("state = %+v, want model0/state1/count0", next)
	}
	if setup.rt.CompleteContent(next, scratch) != ContentCompletionComplete {
		b.Fatal("destination is incomplete")
	}
}
