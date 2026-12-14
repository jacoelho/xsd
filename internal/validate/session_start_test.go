package validate

import (
	"strings"
	"testing"
)

func TestSessionStartAndEndReuseStorage(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)
	var s session
	if err := initializeSessionForTest(&s, rt, Options{}); err != nil {
		t.Fatal(err)
	}
	var input strings.Reader
	run := func() {
		input.Reset("<root></root>")
		if err := s.validate(&input); err != nil {
			panic(err)
		}
		s.reset()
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
	if err := s.reader.Reset(strings.NewReader("<root><a><a/></a></root>"), s.limits.readerConfig()); err != nil {
		t.Fatal(err)
	}
	defer s.reader.Detach()
	for range 3 {
		tok, err := s.reader.Next()
		if err != nil {
			t.Fatal(err)
		}
		if err := s.validateToken(tok); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.doc.retainedPaths.nodes) != 0 {
		t.Fatalf("selector starts retained %d document path nodes", len(s.doc.retainedPaths.nodes))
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
	var input strings.Reader
	run := func() {
		input.Reset("<root><child></child></root>")
		if err := s.validate(&input); err != nil {
			panic(err)
		}
		s.reset()
	}
	run()
	if allocs := testing.AllocsPerRun(100, run); allocs != 0 {
		t.Fatalf("child start allocations = %v, want 0 after warmup", allocs)
	}
}
