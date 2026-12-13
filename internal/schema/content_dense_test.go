package schema

import (
	"fmt"
	"maps"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestDenseDFAAdmissionPolicy(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		names []QName
		want  bool
	}{
		{"seven", contentContractNames(7), false}, {"eight", contentContractNames(8), false},
		{"fifteen", contentContractNames(15), false}, {"sixteen", contentContractNames(16), true},
		{"seventeen", contentContractNames(17), true}, {"two hundred", contentContractNames(200), true},
		{"density boundary", append(contentContractNames(15), QName{local: 32}), true},
		{"too sparse", append(contentContractNames(15), QName{local: 33}), false},
		{"maximum span", append(contentContractNames(127), QName{local: 256}), true},
		{"excess span", append(contentContractNames(128), QName{local: 257}), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			build := contentContractBuild(t, test.names)
			reads := testCompiledModelReads(build.CompiledContent.Models)
			row := &reads[0].Rows[0]
			if (row.indexKind() == publishedDFADense) != test.want {
				t.Fatalf("dense admission = %v, want %v", row.indexKind() == publishedDFADense, test.want)
			}
			if test.want && (row.index.nameToEdge != nil) {
				t.Fatal("dense row retained fallback index storage")
			}
		})
	}
}

func TestDenseDFAUsesFullQNameAndBounds(t *testing.T) {
	t.Parallel()
	names := contentContractNames(16)
	for i := range uint32(16) {
		names[i] = QName{namespace: 1000, local: localNameID(math.MaxUint32 - 32 + i*2)}
	}
	build := contentContractBuild(t, names)
	reads := testCompiledModelReads(build.CompiledContent.Models)
	if reads[0].Rows[0].indexKind() != publishedDFADense {
		t.Fatal("wide high-ID row was not admitted")
	}
	rt := contentContractSchema(build, reads)
	for _, test := range []struct {
		name  string
		input RuntimeName
		want  ElementID
	}{
		{"first", RuntimeName{known: true, name: QName{namespace: 1000, local: math.MaxUint32 - 32}}, 0},
		{"middle", RuntimeName{known: true, name: QName{namespace: 1000, local: math.MaxUint32 - 16}}, 8},
		{"last", RuntimeName{known: true, name: QName{namespace: 1000, local: math.MaxUint32 - 2}}, 15},
		{"other namespace", RuntimeName{known: true, name: QName{namespace: 1001, local: math.MaxUint32 - 2}}, NoElement},
		{"unknown", RuntimeName{ns: "urn:unknown", name: QName{namespace: 1000, local: math.MaxUint32 - 2}}, NoElement},
		{"below", RuntimeName{known: true, name: QName{namespace: 1000, local: 0}}, NoElement},
		{"hole", RuntimeName{known: true, name: QName{namespace: 1000, local: math.MaxUint32 - 3}}, NoElement},
		{"above", RuntimeName{known: true, name: QName{namespace: 1000, local: math.MaxUint32 - 1}}, NoElement},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			st := ContentState{model: 0, present: true}
			kind, element := rt.NextContent(&st, ContentInput{Name: test.input}, &ContentScratch{})
			if test.want == NoElement {
				if kind != ContentMatchNone || element != NoElement || st.state != 0 {
					t.Fatalf("missing QName = %v/%v state %d, want no match at state 0", kind, element, st.state)
				}
				return
			}
			if kind != ContentMatchDeclared || element != test.want || st.state != 1 {
				t.Fatalf("match = %v/%v state %d, want declaration %d at state 1", kind, element, st.state, test.want)
			}
		})
	}
}

func TestDenseDFAUniqueCountedRowPreservesAdmission(t *testing.T) {
	t.Parallel()
	names := contentContractNames(16)
	model := contentContractModel(names)
	row := &model.Rows[0]
	row.Accept, row.Counter, row.Min, row.Max = true, countParticle, 1, 1
	row.Edges[0].To = 0
	build := contentContractBuildFor(names, model)
	reads := testCompiledModelReads(build.CompiledContent.Models)
	if reads[0].Rows[0].indexKind() != publishedDFADense {
		t.Fatal("unambiguous counted row was not admitted")
	}
	rt := contentContractSchema(build, reads)
	st := ContentState{model: 0, present: true}
	input := ContentInput{Name: RuntimeName{known: true, name: QName{local: 1}}}
	kind, _ := rt.NextContent(&st, input, &ContentScratch{})
	if kind != ContentMatchDeclared || st.count != 1 {
		t.Fatalf("first counted match = %+v/%v", st, kind)
	}
	before := st
	kind, _ = rt.NextContent(&st, input, &ContentScratch{})
	if kind != ContentMatchNone || st != before {
		t.Fatalf("exhausted count = %+v/%v, want no match and the state before it", st, kind)
	}
	if !rt.CompleteContent(st) {
		t.Fatal("satisfied counted row did not complete")
	}
}

func TestDenseDFAExcludesWildcardAndAmbiguousRows(t *testing.T) {
	t.Parallel()
	for _, ambiguous := range []bool{false, true} {
		t.Run(map[bool]string{false: "wildcard", true: "loop and exit"}[ambiguous], func(t *testing.T) {
			t.Parallel()
			names := contentContractNames(16)
			model := contentContractModel(names)
			row := &model.Rows[0]
			if ambiguous {
				loop := row.Edges[0]
				loop.To = 0
				row.Counter, row.Min, row.Max = countParticle, 2, 2
				row.Edges = append([]compiledModelEdge{loop}, row.Edges...)
			} else {
				row.Edges = append(row.Edges, compiledModelEdge{Particle: wildcardParticle(0, occurrence{Min: 1, Max: 1}), To: 1})
			}
			build := contentContractBuildFor(names, model)
			reads := testCompiledModelReads(build.CompiledContent.Models)
			if reads[0].Rows[0].indexKind() == publishedDFADense {
				t.Fatal("excluded row admitted a dense index")
			}
			read := &reads[0].Rows[0]
			if ambiguous && read.index != nil {
				t.Fatal("ambiguous row did not retain the canonical linear representation")
			}
			if !ambiguous && read.indexKind() != publishedDFAMap {
				t.Fatal("wildcard row lost the canonical map representation")
			}
			if !ambiguous {
				rt := contentContractSchema(build, reads)
				rt.program.Wildcards = []WildcardView{newWildcardView(&wildcardComponent{Mode: wildcardAny, Process: ProcessSkip})}
				st := ContentState{model: 0, present: true}
				kind, _ := rt.NextContent(&st, ContentInput{Name: RuntimeName{ns: "urn:unknown"}}, &ContentScratch{})
				if kind != ContentMatchSkip {
					t.Fatalf("wildcard fallback = %v, want skip", kind)
				}
			}
		})
	}
}

func TestDenseDFAEffectiveSubstitutionReturnsActualMember(t *testing.T) {
	t.Parallel()
	for _, exclusion := range []string{"none", "abstract", "blocked"} {
		t.Run(exclusion, func(t *testing.T) {
			t.Parallel()
			expanded := make([]ExpandedName, 17)
			for i := range expanded {
				expanded[i] = ExpandedName{Local: "n" + strconv.Itoa(i)}
			}
			names, err := newNameTable(18, nil, expanded)
			if err != nil {
				t.Fatal(err)
			}
			elements := make([]elementDecl, 17)
			for i, name := range expanded {
				qname, _ := names.LookupQName("", name.Local)
				elements[i] = elementDecl{Name: qname, Type: complexRef(0), SubstitutionGroupAffiliation: NoElement}
			}
			elements[16].SubstitutionGroupAffiliation = 0
			elements[16].Abstract = exclusion == "abstract"
			if exclusion == "blocked" {
				elements[0].Block = derivationSubstitution
			}
			derivations := derivationFixture{anyType: 0, complex: []complexTypeDerivation{{Kind: derivationKindNone}}}
			table, tableErr := buildSubstitutionTable(derivations.build(), &names, elements, substitutionGlobals(elements), 1, unboundedTypeDerivationWork)
			if tableErr != nil {
				t.Fatal(tableErr)
			}
			build := &schemaBuild{Elements: elements, Substitutions: table}
			build.CompiledContent = compiledContent{
				Sources: []contentModelID{0},
				Models:  testIndexedModels(build, contentContractModel(contentContractNames(16))),
			}
			reads := testCompiledModelReads(build.CompiledContent.Models)
			if reads[0].Rows[0].indexKind() != publishedDFADense {
				t.Fatal("wide contiguous substitution row was not admitted")
			}
			rt := contentContractSchema(build, reads)
			st := ContentState{model: 0, present: true}
			kind, member := rt.NextContent(&st, ContentInput{Name: RuntimeName{known: true, name: elements[16].Name}}, &ContentScratch{})
			if exclusion == "none" {
				if kind != ContentMatchDeclared || member != 16 {
					t.Fatalf("substitution = %v/%v, want actual member 16", kind, member)
				}
			} else if kind != ContentMatchNone || member != NoElement {
				t.Fatalf("excluded substitution = %v/%v, want no match", kind, member)
			}
		})
	}
}

func TestPublishedWidthSixteenContentDispatchIsDense(t *testing.T) {
	t.Parallel()
	published, err := Compile(Options{}, []source.Source{source.Bytes("choice-sixteen.xsd", []byte(publishedWidthSixteenSchema))})
	if err != nil {
		t.Fatal(err)
	}
	rootName, _ := published.ResolveName("", "r").LookupQName()
	root := published.program.GlobalElements[rootName]
	var start TypeStart
	published.ElementStart(root, &start)
	frame := start.Frame
	st := frame.Content
	var scratch ContentScratch
	for i := range 16 {
		row := &published.program.CompiledModels[st.model].Rows[st.state]
		if row.indexKind() != publishedDFADense || len(row.Edges) != 16 || row.index.nameToEdge != nil {
			t.Fatalf("public width16 state %d did not use dense named dispatch", st.state)
		}
		name, known := published.ResolveName("", "n"+strconv.Itoa(i)).LookupQName()
		if !known {
			t.Fatalf("missing child QName n%d", i)
		}
		kind, element := published.NextContent(&st, ContentInput{Name: RuntimeName{known: true, name: name}}, &scratch)
		if kind != ContentMatchDeclared || published.program.Elements.name(element) != name {
			t.Fatalf("public child n%d did not select its declaration", i)
		}
	}
	if !published.CompleteContent(st) {
		t.Fatal("public width16 content did not complete")
	}
	t.Log("exact public16 fixture: initial and repeated child states use dense dispatch")
}

const publishedWidthSixteenSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r"><xs:complexType><xs:choice minOccurs="0" maxOccurs="unbounded"><xs:element name="n0" type="xs:string"/><xs:element name="n1" type="xs:string"/><xs:element name="n2" type="xs:string"/><xs:element name="n3" type="xs:string"/><xs:element name="n4" type="xs:string"/><xs:element name="n5" type="xs:string"/><xs:element name="n6" type="xs:string"/><xs:element name="n7" type="xs:string"/><xs:element name="n8" type="xs:string"/><xs:element name="n9" type="xs:string"/><xs:element name="n10" type="xs:string"/><xs:element name="n11" type="xs:string"/><xs:element name="n12" type="xs:string"/><xs:element name="n13" type="xs:string"/><xs:element name="n14" type="xs:string"/><xs:element name="n15" type="xs:string"/></xs:choice></xs:complexType></xs:element></xs:schema>`

func TestPublishedMapIndexPreservesWildcardOrder(t *testing.T) {
	t.Parallel()
	for _, width := range []int{8, 15, 17} {
		for _, before := range []bool{true, false} {
			name := strconv.Itoa(width) + map[bool]string{true: "/before", false: "/after"}[before]
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				names := contentContractNames(width - 1)
				model := contentContractModel(names)
				row := &model.Rows[0]
				wild := compiledModelEdge{Particle: wildcardParticle(0, occurrence{Min: 1, Max: 1}), To: 1}
				if before {
					row.Edges = append([]compiledModelEdge{wild}, row.Edges...)
				} else {
					row.Edges = append(row.Edges, wild)
				}
				build := contentContractBuildFor(names, model)
				rt := contentContractSchema(build, testCompiledModelReads(build.CompiledContent.Models))
				rt.program.Wildcards = []WildcardView{newWildcardView(&wildcardComponent{Mode: wildcardAny, Process: ProcessSkip})}
				st := ContentState{model: 0, present: true}
				kind, element := rt.NextContent(&st, ContentInput{Name: RuntimeName{known: true, name: QName{local: 1}}}, &ContentScratch{})
				if (before && kind != ContentMatchSkip) || (!before && (kind != ContentMatchDeclared || element != 0)) {
					t.Fatalf("ordered fallback = %v/%v", kind, element)
				}
				st = ContentState{model: 0, present: true}
				kind, _ = rt.NextContent(&st, ContentInput{Name: RuntimeName{ns: "urn:unknown"}}, &ContentScratch{})
				if kind != ContentMatchSkip {
					t.Fatalf("unknown-name fallback = %v, want wildcard skip", kind)
				}
			})
		}
	}
}

func TestDenseDFAVisitAndArrayAdmissionBounds(t *testing.T) {
	t.Parallel()
	// The first row needs model+row visits (2), N=16 complete scan units,
	// and 2N+S+4=52 array/header units: 70 work and 4*(16+2)=72 bytes.
	for _, test := range []struct {
		name      string
		bytes     uint64
		work      uint64
		remaining uint64
		want      bool
	}{
		{"no model visit", 72, 0, 0, false}, {"no row visit", 72, 1, 0, false},
		{"scan below", 72, 17, 15, false}, {"work below", 72, 69, 51, false},
		{"work at", 72, 70, 0, true}, {"final empty row visit", 72, 71, 0, true},
		{"bytes below", 71, 71, 53, false}, {"bytes above", 73, 71, 0, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			build := contentContractBuild(t, contentContractNames(16))
			reads := testPublishedReads(build.CompiledContent.Models...)
			budget := denseIndexBudget{bytes: test.bytes, work: test.work}
			if err := addDenseDFAIndexes(reads, &budget); err != nil {
				t.Fatal(err)
			}
			row := &reads[0].Rows[0]
			if (row.indexKind() == publishedDFADense) != test.want || budget.work != test.remaining {
				t.Fatalf("admission = %v, remaining work %d; want %v/%d", row.indexKind() == publishedDFADense, budget.work, test.want, test.remaining)
			}
			if test.want {
				if budget.bytes != test.bytes-72 || row.index.nameToEdge != nil {
					t.Fatal("dense admission did not own only its admitted array")
				}
			} else if budget.bytes != test.bytes || row.indexKind() != publishedDFAMap {
				t.Fatal("failed admission changed complete fallback storage")
			}
		})
	}
}

func TestDenseDFAExhaustionStopsRemainingConversion(t *testing.T) {
	t.Parallel()
	build := contentContractBuild(t, contentContractNames(200))
	other := contentContractBuild(t, contentContractNames(16))
	reads := testPublishedReads(build.CompiledContent.Models[0], other.CompiledContent.Models[0])
	budget := denseIndexBudget{bytes: 72, work: 1000}
	if err := addDenseDFAIndexes(reads, &budget); err != nil {
		t.Fatal(err)
	}
	if reads[0].Rows[0].indexKind() != publishedDFAMap || reads[1].Rows[0].indexKind() != publishedDFAMap || budget.work != 798 || budget.bytes != 72 {
		t.Fatalf("exhaustion did not stop after two visits and 200 scan units: %+v", budget)
	}
}

func TestDenseDFAAggregateAdmissionIsStable(t *testing.T) {
	t.Parallel()
	for _, limit := range []string{"bytes", "work"} {
		t.Run(limit, func(t *testing.T) {
			t.Parallel()
			first := contentContractBuild(t, contentContractNames(16))
			second := contentContractBuild(t, contentContractNames(16))
			reads := testPublishedReads(first.CompiledContent.Models[0], second.CompiledContent.Models[0])
			budget := defaultDenseIndexBudget()
			if limit == "bytes" {
				budget.bytes = 72
			} else {
				budget.work = 70
			}
			if err := addDenseDFAIndexes(reads, &budget); err != nil {
				t.Fatal(err)
			}
			if reads[0].Rows[0].indexKind() != publishedDFADense || reads[1].Rows[0].indexKind() != publishedDFAMap {
				t.Fatal("aggregate budget did not retain the first dense row and remaining map")
			}
		})
	}
}

func TestDenseDFAWideMapScanIsOrderIndependent(t *testing.T) {
	t.Parallel()
	for rotation := range uint32(32) {
		first := contentContractBuild(t, contentContractNames(16))
		second := contentContractBuild(t, contentContractNames(16))
		reads := testPublishedReads(first.CompiledContent.Models[0], second.CompiledContent.Models[0])
		index := make(map[QName]uint32, 16)
		for i := range uint32(16) {
			pos := (i + rotation) % 16
			index[QName{namespace: namespaceID(pos % 2), local: localNameID(pos + 1)}] = pos
		}
		reads[0].Rows[0].index.nameToEdge = index
		budget := denseIndexBudget{bytes: 72, work: 90}
		if err := addDenseDFAIndexes(reads, &budget); err != nil {
			t.Fatal(err)
		}
		if reads[0].Rows[0].indexKind() != publishedDFAMap || reads[1].Rows[0].indexKind() != publishedDFADense || budget.work != 0 || budget.bytes != 0 {
			t.Fatalf("map traversal changed full scan/visit accounting: %+v", budget)
		}
	}
}

func addDenseDFAIndexes(models []compiledModelRead, budget *denseIndexBudget) error {
	indexes, err := prepareDenseDFAIndexes(models, budget)
	if err == nil {
		indexes.install()
	}
	return err
}

func TestRejectedDenseIndexLeavesSchemaBuildPublishable(t *testing.T) {
	build := compiledTestBuild(t, fmt.Sprintf(publishedElementsSchema, "", wideChoice))
	index := wideChoiceIndex(t, build)
	for name, position := range index {
		index[name] = math.MaxUint32
		_, err := publishSchema(build, unlimitedContentModelWork)
		expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		index[name] = position
		if _, err = publishSchema(build, unlimitedContentModelWork); err != nil {
			t.Fatalf("publishing after repairing the row: %v", err)
		}
		return
	}
	t.Fatal("empty choice index")
}

func wideChoiceIndex(t *testing.T, build *schemaBuild) map[QName]uint32 {
	t.Helper()
	for _, model := range build.CompiledContent.Models {
		for i := range model.Rows {
			row := &model.Rows[i]
			if mayUseDenseDFA(row) {
				return row.index.nameToEdge
			}
		}
	}
	t.Fatal("no indexed choice row")
	return nil
}

func TestDenseDFAIndexPositionOutsideRowRejectsConversion(t *testing.T) {
	t.Parallel()
	first := contentContractBuild(t, contentContractNames(16))
	second := contentContractBuild(t, contentContractNames(16))
	reads := testPublishedReads(first.CompiledContent.Models[0], second.CompiledContent.Models[0])
	index := maps.Clone(reads[1].Rows[0].index.nameToEdge)
	index[QName{local: 1}] = math.MaxUint32 - 1
	reads[1].Rows[0].index.nameToEdge = index
	budget := defaultDenseIndexBudget()
	err := addDenseDFAIndexes(reads, &budget)
	expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	if reads[0].Rows[0].indexKind() != publishedDFAMap || reads[1].Rows[0].indexKind() != publishedDFAMap {
		t.Fatal("rejected conversion changed a row representation")
	}
}

func TestDenseDFAConversionOwnsOneRepresentation(t *testing.T) {
	t.Parallel()
	for _, mixed := range []bool{false, true} {
		t.Run(map[bool]string{false: "dense", true: "map fallback"}[mixed], func(t *testing.T) {
			t.Parallel()
			names := contentContractNames(16)
			if mixed {
				names[15].namespace = 1
			}
			build := contentContractBuild(t, names)
			reads := testPublishedReads(build.CompiledContent.Models...)
			budget := defaultDenseIndexBudget()
			if err := addDenseDFAIndexes(reads, &budget); err != nil {
				t.Fatal(err)
			}
			row := &reads[0].Rows[0]
			if mixed && row.indexKind() != publishedDFAMap {
				t.Fatal("mixed names lost map fallback")
			}
			if !mixed && (row.indexKind() != publishedDFADense || row.index.nameToEdge != nil) {
				t.Fatal("dense conversion retained a competing map")
			}
			rt := contentContractSchema(build, reads)
			build.Elements[15].Name = QName{local: 99}
			st := ContentState{model: 0, present: true}
			kind, element := rt.NextContent(&st, ContentInput{Name: RuntimeName{known: true, name: names[15]}}, &ContentScratch{})
			if kind != ContentMatchDeclared || element != 15 {
				t.Fatalf("source alias changed publication = %v/%v", kind, element)
			}
		})
	}
}

func TestIdentityXPathNamesDoNotChangeWhichContentModelRowsAreDense(t *testing.T) {
	t.Parallel()

	var types, choice strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&types, `<xs:complexType name="t%02d"/>`, i)
	}
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&choice, `<xs:element name="a%02d" type="xs:string"/>`, i)
	}
	schema := func(identity string) string {
		return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">` + types.String() +
			`<xs:element name="root"><xs:complexType><xs:choice maxOccurs="unbounded">` + choice.String() +
			`</xs:choice></xs:complexType>` + identity + `</xs:element></xs:schema>`
	}
	denseRows := func(text string) int {
		rt, err := Compile(Options{}, []source.Source{source.Bytes("schema.xsd", []byte(text))})
		if err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		count := 0
		for _, model := range rt.program.CompiledModels {
			for _, row := range model.Rows {
				if row.indexKind() == publishedDFADense {
					count++
				}
			}
		}
		return count
	}
	without := denseRows(schema(""))
	if without == 0 {
		t.Fatal("schema without an identity constraint has no dense rows; the fixture no longer exercises dense indexing")
	}
	for _, identity := range []string{
		`<xs:key name="k"><xs:selector xpath="a20"/><xs:field xpath="."/></xs:key>`,
		`<xs:key name="k"><xs:selector xpath="."/><xs:field xpath="a20"/></xs:key>`,
		`<xs:key name="a20"><xs:selector xpath="."/><xs:field xpath="."/></xs:key>`,
	} {
		if with := denseRows(schema(identity)); with != without {
			t.Fatalf("dense rows with %s = %d, want %d as without it", identity, with, without)
		}
	}
}

func TestIdentityConstraintNamesDoNotChangeWhichContentModelRowsAreDense(t *testing.T) {
	t.Parallel()

	var fillers, choice strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&fillers, `<xs:element name="f%02d" type="xs:string"/>`, i)
	}
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&choice, `<xs:element name="a%02d" type="xs:string"/>`, i)
	}
	schema := func(identity string) string {
		return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">` +
			`<xs:complexType name="A"><xs:sequence>` + fillers.String() + `</xs:sequence></xs:complexType>` +
			`<xs:complexType name="B"><xs:choice maxOccurs="unbounded">` + choice.String() + `</xs:choice></xs:complexType>` +
			`<xs:element name="root" type="B">` + identity + `</xs:element></xs:schema>`
	}
	denseRows := func(text string) int {
		rt, err := Compile(Options{}, []source.Source{source.Bytes("schema.xsd", []byte(text))})
		if err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		count := 0
		for _, model := range rt.program.CompiledModels {
			for _, row := range model.Rows {
				if row.indexKind() == publishedDFADense {
					count++
				}
			}
		}
		return count
	}
	without := denseRows(schema(""))
	if without == 0 {
		t.Fatal("schema without an identity constraint has no dense rows; the fixture no longer exercises dense indexing")
	}
	identity := `<xs:key name="a20"><xs:selector xpath="."/><xs:field xpath="."/></xs:key>`
	if with := denseRows(schema(identity)); with != without {
		t.Fatalf("dense rows with %s = %d, want %d as without it", identity, with, without)
	}
}
