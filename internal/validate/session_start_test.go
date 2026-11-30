package validate

import (
	"encoding/xml"
	"testing"

	"github.com/jacoelho/xsd/internal/xmlstream"
)

func TestSessionStartAndEndReuseStorage(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)
	var s session
	if err := initializeSessionForTest(&s, rt, Options{}); err != nil {
		t.Fatal(err)
	}
	end := xmlstream.EndElement{Name: xml.Name{Local: "root"}}
	run := func() {
		if err := startForTest(t, &s, 1, 1, testXMLStart(xml.Name{Local: "root"})); err != nil {
			panic(err)
		}
		if err := endForTest(t, &s, 1, 8, end); err != nil {
			panic(err)
		}
		s.reset()
		sessionXMLState(&s).ready = false
	}
	run()
	if allocs := testing.AllocsPerRun(100, run); allocs != 0 {
		t.Fatalf("start and end allocations = %v, want 0 after warmup", allocs)
	}
}

func TestSessionIdentitySelectionsKeepDocumentPathsLazy(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="A"><xs:sequence><xs:element ref="a" minOccurs="0"/></xs:sequence></xs:complexType>
  <xs:element name="a" type="A"/>
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element ref="a" minOccurs="0"/></xs:sequence></xs:complexType>
    <xs:unique name="values"><xs:selector xpath=".//a"/><xs:field xpath="@missing"/></xs:unique>
  </xs:element>
</xs:schema>`)
	var s session
	if err := initializeSessionForTest(&s, rt, Options{}); err != nil {
		t.Fatal(err)
	}
	if err := startForTest(t, &s, 1, 1, testXMLStart(xml.Name{Local: "root"})); err != nil {
		t.Fatal(err)
	}
	if err := startForTest(t, &s, 2, 1, testXMLStart(xml.Name{Local: "a"})); err != nil {
		t.Fatal(err)
	}
	if err := startForTest(t, &s, 3, 1, testXMLStart(xml.Name{Local: "a"})); err != nil {
		t.Fatal(err)
	}
	if len(s.doc.retainedPaths.nodes) != 0 {
		t.Fatalf("selector starts retained %d document path nodes", len(s.doc.retainedPaths.nodes))
	}

	if err := endForTest(t, &s, 3, 1, xmlstream.EndElement{Name: xml.Name{Local: "a"}}); err != nil {
		t.Fatal(err)
	}
}

func TestSessionChildStartReusesStorage(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="child" type="xs:string"/>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`)
	var s session
	if err := initializeSessionForTest(&s, rt, Options{}); err != nil {
		t.Fatal(err)
	}
	childEnd := xmlstream.EndElement{Name: xml.Name{Local: "child"}}
	rootEnd := xmlstream.EndElement{Name: xml.Name{Local: "root"}}
	run := func() {
		if err := startForTest(t, &s, 1, 1, testXMLStart(xml.Name{Local: "root"})); err != nil {
			panic(err)
		}
		if err := startForTest(t, &s, 1, 7, testXMLStart(xml.Name{Local: "child"})); err != nil {
			panic(err)
		}
		if err := endForTest(t, &s, 1, 14, childEnd); err != nil {
			panic(err)
		}
		if err := endForTest(t, &s, 1, 22, rootEnd); err != nil {
			panic(err)
		}
		s.reset()
		sessionXMLState(&s).ready = false
	}
	run()
	if allocs := testing.AllocsPerRun(100, run); allocs != 0 {
		t.Fatalf("child start allocations = %v, want 0 after warmup", allocs)
	}
}
