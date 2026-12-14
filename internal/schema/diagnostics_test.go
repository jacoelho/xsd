package schema

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/pkg/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestSchemaDTDDiagnosticPreservesCause(t *testing.T) {
	_, err := Compile(Options{}, []source.Source{source.Bytes("dtd.xsd", []byte("\n<!DOCTYPE xs:schema>"+`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`))})
	if feature, ok := xmlstream.UnsupportedFeatureOf(err); !ok || feature != xmlstream.UnsupportedDTD {
		t.Fatalf("DTD cause lost: %v", err)
	}
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || diagnostic.Line() != 2 || diagnostic.Column() != 1 {
		t.Fatalf("diagnostic = %v, want located at 2:1", err)
	}
}

func TestContentExpectationsDoNotConsumeState(t *testing.T) {
	for _, model := range []string{`<xs:sequence><xs:element name="a"/><xs:element name="b"/></xs:sequence>`, `<xs:all><xs:element name="a"/><xs:element name="b"/></xs:all>`} {
		rt, err := Compile(Options{}, []source.Source{source.Bytes("test.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType>`+model+`</xs:complexType></xs:element></xs:schema>`))})
		if err != nil {
			t.Fatal(err)
		}
		start := globalTypeStart(t, rt, "root")
		frame := start.Frame
		state := frame.Content
		bits := make([]uint64, frame.AllWords)
		scratch := NewContentScratch(bits, 0, len(bits))
		expected, err := rt.ExpectedContent(state, &scratch, ExpectedNextChild)
		if err != nil || expected.Len() == 0 {
			t.Fatalf("expected children missing: %v", err)
		}
		for _, word := range bits {
			if word != 0 {
				t.Fatal("diagnostic marked an all-group child seen")
			}
		}
		first, _ := rt.ResolveName("", "a").LookupQName()
		if kind, _ := rt.NextContent(&state, ContentInput{Name: RuntimeName{known: true, name: first, local: "a"}}, &scratch); kind != ContentMatchDeclared {
			t.Fatal("diagnostic changed child admission")
		}
		after, err := rt.ExpectedContent(state, &scratch, ExpectedNextChild)
		if err != nil || after.Len() != 1 {
			t.Fatalf("after first child: %+v, %v", after, err)
		}
		item := after.At(0)
		if item.Name.Local != "b" {
			t.Fatalf("next child=%+v", item)
		}
	}
}

func TestContentExpectationsBoundAlternativesAndTraversal(t *testing.T) {
	var model strings.Builder
	model.WriteString(`<xs:choice>`)
	for i := range 300 {
		model.WriteString(`<xs:element name="child`)
		model.WriteString(strconv.Itoa(i))
		model.WriteString(`"/>`)
	}
	model.WriteString(`</xs:choice>`)
	rt, err := Compile(Options{}, []source.Source{source.Bytes("test.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType>`+model.String()+`</xs:complexType></xs:element></xs:schema>`))})
	if err != nil {
		t.Fatal(err)
	}
	start := globalTypeStart(t, rt, "root")
	frame := start.Frame
	state := frame.Content
	scratch := NewContentScratch(nil, 0, 0)
	expected, err := rt.ExpectedContent(state, &scratch, ExpectedNextChild)
	if err != nil || expected.Len() != 8 || !expected.More {
		t.Fatalf("expected bounded alternatives: len=%d more=%v err=%v", expected.Len(), expected.More, err)
	}
	_, err = rt.ExpectedContent(ContentState{}, &scratch, ExpectedNextChild)
	expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func TestContentExpectationsBoundSkippedAllTerms(t *testing.T) {
	var model strings.Builder
	model.WriteString(`<xs:all>`)
	for i := range 300 {
		model.WriteString(`<xs:element name="child`)
		model.WriteString(strconv.Itoa(i))
		model.WriteString(`"/>`)
	}
	model.WriteString(`</xs:all>`)
	rt, err := Compile(Options{}, []source.Source{source.Bytes("test.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType>`+model.String()+`</xs:complexType></xs:element></xs:schema>`))})
	if err != nil {
		t.Fatal(err)
	}
	start := globalTypeStart(t, rt, "root")
	frame := start.Frame
	state := frame.Content
	bits := make([]uint64, frame.AllWords)
	scratch := NewContentScratch(bits, 0, len(bits))
	for i := range 299 {
		child, _ := rt.ResolveName("", "child"+strconv.Itoa(i)).LookupQName()
		if kind, _ := rt.NextContent(&state, ContentInput{Name: RuntimeName{known: true, name: child}}, &scratch); kind != ContentMatchDeclared {
			t.Fatalf("child%d was not accepted", i)
		}
	}
	expected, err := rt.ExpectedContent(state, &scratch, ExpectedNextChild)
	if err != nil || expected.Len() != 0 || !expected.More {
		t.Fatalf("traversal was not bounded before the 300th term: len=%d more=%v err=%v", expected.Len(), expected.More, err)
	}
	if seen, valid := scratch.allSeen(299); !valid || seen {
		t.Fatal("projection changed the unseen child")
	}
}

func TestContentExpectationsShowTheFirstWildcardNamespacesWithoutAllocating(t *testing.T) {
	const count = 5000
	var namespaces strings.Builder
	for i := count - 1; i >= 0; i-- {
		namespaces.WriteString(" urn:")
		namespaces.WriteString(strconv.Itoa(100000 + i))
	}
	rt, err := Compile(Options{}, []source.Source{source.Bytes("test.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:any namespace="`+namespaces.String()+`"/></xs:sequence></xs:complexType></xs:element></xs:schema>`))})
	if err != nil {
		t.Fatal(err)
	}
	start := globalTypeStart(t, rt, "root")
	frame := start.Frame
	state := frame.Content
	scratch := NewContentScratch(nil, 0, 0)

	expected, err := rt.ExpectedContent(state, &scratch, ExpectedNextChild)
	if err != nil || expected.Len() != 1 {
		t.Fatalf("ExpectedContent() = %+v, %v; want one truncated wildcard", expected, err)
	}
	wildcard := expected.At(0)
	if !wildcard.IsWildcard || !wildcard.wildcard.moreNamespaces {
		t.Fatalf("ExpectedContent() = %+v; want one truncated wildcard", expected)
	}
	want := []string{"urn:100000", "urn:100001", "urn:100002", "urn:100003", "urn:100004", "urn:100005", "urn:100006", "urn:100007"}
	shown := wildcard.wildcard.namespaces
	got := make([]string, len(shown))
	for i, id := range shown {
		got[i] = rt.program.Names.Namespace(id)
	}
	if !slices.Equal(got, want) || cap(shown) != len(want) {
		t.Fatalf("wildcard namespaces = %q (cap %d), want %q with no spare capacity", got, cap(shown), want)
	}
	if allocs := testing.AllocsPerRun(10, func() {
		if _, err := rt.ExpectedContent(state, &scratch, ExpectedNextChild); err != nil {
			t.Error(err)
		}
	}); allocs != 0 {
		t.Fatalf("ExpectedContent() over %d namespaces allocated %v times, want none", count, allocs)
	}
}

func TestContentExpectationsListAnAlternativeOnceHoweverManyParticlesRenderIt(t *testing.T) {
	t.Parallel()

	names, err := newNameTable(0, []string{"urn:t"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	listed, _ := names.LookupNamespace("urn:t")
	projection := contentExpectationProjection{schema: &Schema{program: schemaProgram{Names: newNameReadView(&names)}}}
	for range 8 {
		projection.add(ContentExpectation{IsWildcard: true, wildcard: wildcardExpectation{mode: wildcardAny}})
	}
	projection.add(ContentExpectation{IsWildcard: true, wildcard: wildcardExpectation{mode: wildcardList, namespaces: []namespaceID{listed}}})
	projection.add(ContentExpectation{IsWildcard: true, wildcard: wildcardExpectation{mode: wildcardList, namespaces: []namespaceID{listed}}})
	projection.add(ContentExpectation{Name: ExpandedName{Local: "last"}})
	projection.add(ContentExpectation{Name: ExpandedName{Local: "last"}})

	got := projection.result()
	if got.Len() != 3 || got.More {
		t.Fatalf("result = %+v, want the any wildcard, the urn:t wildcard and last, each once, with nothing more", got)
	}
	if first := got.At(0); !first.IsWildcard || first.wildcard.mode != wildcardAny {
		t.Fatalf("first alternative = %+v, want the any wildcard", first)
	}
	if second := got.At(1); !second.IsWildcard || !slices.Equal(second.wildcard.namespaces, []namespaceID{listed}) {
		t.Fatalf("second alternative = %+v, want the urn:t wildcard", second)
	}
	if third := got.At(2); third.IsWildcard || third.Name.Local != "last" {
		t.Fatalf("third alternative = %+v, want element last", third)
	}
}

func TestSchemaStreamErrorMapsReaderMisuseToInternalInvariant(t *testing.T) {
	var reader xmlstream.Reader
	_, misuse := reader.Next()
	err := schemaStreamError(&reader, misuse, compileLimits{})
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || diagnostic.Category() != xsderrors.CategoryInternal || diagnostic.Code() != xsderrors.CodeInternalInvariant {
		t.Fatalf("error = %v, want internal.invariant", err)
	}
}

func TestDiagnosticTypeNameNamesAGlobalTypeAndMarksAnAnonymousOne(t *testing.T) {
	t.Parallel()

	rt, err := Compile(Options{}, []source.Source{source.Bytes("test.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
<xs:complexType name="row"/>
<xs:element name="typed" type="row"/>
<xs:element name="anon"><xs:complexType/></xs:element>
</xs:schema>`))})
	if err != nil {
		t.Fatal(err)
	}
	typed, err := rt.DiagnosticTypeName(globalTypeStart(t, rt, "typed").Type)
	if err != nil || typed != (TypeDiagnosticName{Name: ExpandedName{Local: "row"}}) {
		t.Fatalf("DiagnosticTypeName(row) = %+v, %v; want row", typed, err)
	}
	anon, err := rt.DiagnosticTypeName(globalTypeStart(t, rt, "anon").Type)
	if err != nil || anon != (TypeDiagnosticName{Anonymous: true}) {
		t.Fatalf("DiagnosticTypeName(anonymous) = %+v, %v; want anonymous", anon, err)
	}
}

func TestDiagnosticReadsOfAnUnpublishedIDAreInternalInvariants(t *testing.T) {
	t.Parallel()

	rt, err := Compile(Options{}, []source.Source{source.Bytes("test.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="e"/></xs:schema>`))})
	if err != nil {
		t.Fatal(err)
	}
	unpublished := uint32(1 << 30)
	_, nameErr := rt.DiagnosticName(QName{local: localNameID(unpublished)})
	_, namespaceErr := rt.DiagnosticName(QName{namespace: namespaceID(unpublished)})
	_, elementErr := rt.DiagnosticElementName(ElementID(unpublished))
	_, noElementErr := rt.DiagnosticElementName(NoElement)
	_, simpleErr := rt.DiagnosticTypeName(simpleRef(SimpleTypeID(unpublished)))
	_, complexErr := rt.DiagnosticTypeName(complexRef(complexTypeID(unpublished)))
	_, identityErr := rt.DiagnosticIdentityName(IdentityConstraintID(unpublished))
	for name, err := range map[string]error{
		"local name":          nameErr,
		"namespace":           namespaceErr,
		"element":             elementErr,
		"no element":          noElementErr,
		"simple type":         simpleErr,
		"complex type":        complexErr,
		"identity constraint": identityErr,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}
