package validate

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestSessionIdentityLimitsAreNotRecoverable(t *testing.T) {
	valueSchema, err := compileSources([]source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:IDREFS"/>
</xs:schema>`))})

	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		opts Options
		doc  string
		msg  string
	}{
		{
			name: "entry",
			opts: Options{MaxIdentityEntries: 1},
			doc:  "<root>a b c</root>",
			msg:  "identity entry limit exceeded",
		},
		{
			name: "tuple bytes",
			opts: Options{MaxIdentityTupleBytes: 3},
			doc:  "<root>longer</root>",
			msg:  "identity tuple byte limit exceeded",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testSession, sessionErr := newSessionForTest(valueSchema, tt.opts)
			if sessionErr != nil {
				t.Fatal(sessionErr)
			}
			assertSingleIdentityLimit(t, testSession.Validate(strings.NewReader(tt.doc)), tt.msg)
		})
	}

	scopeSchema, err := compileSources([]source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence><xs:element ref="root" minOccurs="0"/></xs:sequence>
    </xs:complexType>
    <xs:key name="unused">
      <xs:selector xpath="never"/>
      <xs:field xpath="@id"/>
    </xs:key>
  </xs:element>
</xs:schema>`))})

	if err != nil {
		t.Fatal(err)
	}
	session, err := newSessionForTest(scopeSchema, Options{MaxIdentityScopes: 1})
	if err != nil {
		t.Fatal(err)
	}
	assertSingleIdentityLimit(t, session.Validate(strings.NewReader("<root><root/></root>")), "identity scope limit exceeded")
}

func assertSingleIdentityLimit(t *testing.T, err error, message string) {
	t.Helper()
	requireCode(t, err, xsderrors.CodeValidationLimit)
	if !strings.Contains(err.Error(), message) {
		t.Fatalf("Validate() error = %v, want %q", err, message)
	}
	if multiple, ok := errors.AsType[*xsderrors.Errors](err); ok {
		t.Fatalf("Validate() returned recoverable error collection: %v", multiple)
	}
}

func TestSessionDoesNotResetCallerBufferedReader(t *testing.T) {
	rt, err := compileSources([]source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:anyType"/>
</xs:schema>`))})

	if err != nil {
		t.Fatal(err)
	}
	session, err := newSessionForTest(rt, Options{})
	if err != nil {
		t.Fatal(err)
	}

	var input bytes.Buffer
	input.WriteString("<root/>")
	callerReader := bufio.NewReaderSize(&input, 128*1024)
	if err = session.Validate(callerReader); err != nil {
		t.Fatal(err)
	}
	if err = session.Validate(strings.NewReader("<root/>")); err != nil {
		t.Fatal(err)
	}

	input.WriteString("sentinel")
	got, err := callerReader.ReadString('l')
	if err != nil {
		t.Fatalf("caller reader was reset by session reuse: %v", err)
	}
	if got != "sentinel" {
		t.Fatalf("caller reader returned %q, want sentinel", got)
	}
}

func TestSessionDetachesReaderAfterPreflightFailure(t *testing.T) {
	rt, err := compileSources([]source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:anyType"/>
</xs:schema>`))})

	if err != nil {
		t.Fatal(err)
	}
	session, err := newSessionForTest(rt, Options{})
	if err != nil {
		t.Fatal(err)
	}
	invalid := string([]byte{0xFE, 0xFF}) + strings.Repeat("x", 1024)
	if err := session.Validate(strings.NewReader(invalid)); err == nil {
		t.Fatal("Validate() accepted UTF-16 input")
	}
	if err := session.Validate(strings.NewReader("<root/>")); err != nil {
		t.Fatalf("Validate() after preflight failure: %v", err)
	}
}

func TestReusableSessionClearsDocumentStateBeforeReturning(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:simpleContent><xs:extension base="xs:string">
      <xs:attribute name="id" type="xs:ID" use="required"/>
    </xs:extension></xs:simpleContent></xs:complexType>
    <xs:key name="ids"><xs:selector xpath="."/><xs:field xpath="@id"/></xs:key>
  </xs:element>
</xs:schema>`)
	const start = `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:p="urn:payload" id="item" xsi:schemaLocation="urn:hint hint.xsd">payload`

	t.Run("success", func(t *testing.T) {
		s, err := newSessionForTest(rt, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Validate(strings.NewReader(start + `</root>`)); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
		assertReusableSessionReset(t, s)
		if cap(s.session.doc.text) == 0 || cap(s.session.doc.text) > maxRetainedBufferCap {
			t.Fatalf("retained text capacity = %d, want 1..%d", cap(s.session.doc.text), maxRetainedBufferCap)
		}
	})

	for _, test := range []struct {
		name string
		doc  string
	}{
		{name: "unclosed", doc: start},
		{name: "mismatched end", doc: start + `</other>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, err := newSessionForTest(rt, Options{})
			if err != nil {
				t.Fatal(err)
			}
			validationErr := s.Validate(strings.NewReader(test.doc))
			requireCode(t, validationErr, xsderrors.CodeValidationXML)
			assertReusableSessionReset(t, s)
		})
	}
}

func TestReusableSessionCleanupPreservesReturnedAggregateErrors(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="value" type="xs:int" maxOccurs="unbounded"/>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`)
	s, err := newSessionForTest(rt, Options{})
	if err != nil {
		t.Fatal(err)
	}

	validationErr := s.Validate(strings.NewReader(`<root><value>first</value><value>second</value></root>`))
	errs, ok := errors.AsType[*xsderrors.Errors](validationErr)
	if !ok || errs.Len() != 2 {
		t.Fatalf("Validate() error = %v, want two returned errors", validationErr)
	}
	for i, err := range xsderrors.Flatten(errs) {
		xerr, ok := errors.AsType[*xsderrors.Error](err)
		if !ok || xerr.Code() != xsderrors.CodeValidationFacet {
			t.Fatalf("Validate() error %d = %v, want validation facet error", i, err)
		}
	}
	want := validationErr.Error()
	assertReusableSessionReset(t, s)

	if err := s.Validate(strings.NewReader(`<root><value>1</value></root>`)); err != nil {
		t.Fatalf("Validate(valid) error = %v", err)
	}
	assertReusableSessionReset(t, s)
	if got := validationErr.Error(); got != want {
		t.Fatalf("returned aggregate changed after cleanup and reuse:\ngot:  %s\nwant: %s", got, want)
	}
}

func TestSessionResetDropsOversizedDocumentState(t *testing.T) {
	var s session
	s.doc.errors = make([]error, 1, maxRetainedSliceCap+1)
	s.doc.elements = make([]xmlDocumentElement[frame], 1, maxRetainedSliceCap+1)
	s.doc.elements[0].pathMode = xmlPathLexical
	s.doc.retainedPaths.nodes = make([]documentPathNode, 1, maxRetainedSliceCap+1)
	s.doc.retainedPaths.namespaces = make([]string, 1, maxRetainedSliceCap+1)
	s.doc.retainedPaths.expanded = make([]expandedSegment, 1, maxRetainedSliceCap+1)
	s.doc.text = make([]byte, 1, maxRetainedBufferCap+1)
	s.doc.identity.path = make([]schema.RuntimeName, 1, maxRetainedSliceCap+1)
	s.doc.allBits = make([]uint64, 1, maxRetainedSliceCap+1)
	s.doc.identity.ids = map[string]retainedPath{"stale": explicitRetainedPath("/stale")}
	s.doc.identity.entries = 1

	s.reset()

	if cap(s.doc.errors) != 0 ||
		cap(s.doc.elements) != 0 ||
		cap(s.doc.retainedPaths.nodes) != 0 ||
		cap(s.doc.retainedPaths.namespaces) != 0 ||
		cap(s.doc.retainedPaths.expanded) != 0 ||
		cap(s.doc.text) != 0 ||
		cap(s.doc.identity.path) != 0 ||
		cap(s.doc.allBits) != 0 {
		t.Fatalf("reset retained oversized state")
	}
	if err := s.doc.identity.checkIDRefs(&s.doc.xmlDocument, func(err error) error {
		t.Fatalf("identity state retained after reset: %v", err)
		return nil
	}); err != nil {
		t.Fatalf("check IDREFs after reset: %v", err)
	}
}

func TestSessionResetClearsActiveDocumentReferences(t *testing.T) {
	var s session
	s.doc.elements = make([]xmlDocumentElement[frame], 0, maxRetainedSliceCap)
	s.doc.commitExpandedStart(preparedXMLStart{name: xml.Name{Space: "urn:stale", Local: "stale"}}, 1)
	_ = s.doc.retainPathAtDepth(1)

	s.reset()

	if len(s.doc.retainedPaths.nodes) != 0 {
		t.Fatal("reset retained document path nodes")
	}
	if len(s.doc.retainedPaths.namespaces) != 0 {
		t.Fatal("reset retained document path namespaces")
	}
	if cap(s.doc.elements) == 0 {
		t.Fatal("path capacity was not retained")
	}
	if s.doc.elements[:cap(s.doc.elements)][0] != (xmlDocumentElement[frame]{}) {
		t.Fatal("reset retained stale path string")
	}
}

func TestSessionPathStringRendersCurrentPath(t *testing.T) {
	var s session
	s.doc.commitStart(preparedXMLStart{name: xml.Name{Local: "root"}})
	s.doc.commitStart(preparedXMLStart{name: xml.Name{Local: "row"}})

	if got := s.doc.pathString(); got != "/root/row" {
		t.Fatalf("pathString() = %q, want /root/row", got)
	}
}

func TestSessionPopPathReturnsParentPath(t *testing.T) {
	var s session
	s.doc.commitStart(preparedXMLStart{name: xml.Name{Local: "root"}})
	if got := s.doc.pathString(); got != "/root" {
		t.Fatalf("pathString() = %q, want /root", got)
	}
	s.doc.commitStart(preparedXMLStart{name: xml.Name{Local: "child"}})
	if got := s.doc.pathString(); got != "/root/child" {
		t.Fatalf("pathString() = %q, want /root/child", got)
	}

	if err := s.doc.commitEndState(); err != nil {
		t.Fatal(err)
	}

	if got := s.doc.pathString(); got != "/root" {
		t.Fatalf("pathString() after pop = %q, want /root", got)
	}
}

func TestSessionLifecycleZeroesReleasedReferences(t *testing.T) {
	rt, err := compileSources([]source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:anyType">
    <xs:key name="ids"><xs:selector xpath=".//never"/><xs:field xpath="@id"/></xs:key>
  </xs:element>
</xs:schema>`))})

	if err != nil {
		t.Fatal(err)
	}
	const depth = 128
	doc := nestedIdentityDocument(depth, nestedIdentityDocumentComplete)

	t.Run("completed document", func(t *testing.T) {
		session, err := newSessionForTest(rt, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Validate(strings.NewReader(doc)); err != nil {
			t.Fatal(err)
		}
		assertReusableSessionReset(t, session)
	})

	t.Run("aborted document", func(t *testing.T) {
		session, err := newSessionForTest(rt, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Validate(strings.NewReader(nestedIdentityDocument(depth, nestedIdentityDocumentUnclosed))); err == nil {
			t.Fatal("Validate() succeeded for unclosed document")
		}
		assertReusableSessionReset(t, session)
		if err := session.Validate(strings.NewReader(`<root/>`)); err != nil {
			t.Fatalf("Validate() after aborted document: %v", err)
		}
		assertReusableSessionReset(t, session)
	})
}

func TestSessionResetClearsRetainedIdentityPaths(t *testing.T) {
	root := strings.Repeat("r", 255)
	rt := compileRuntimeForTest(t, fmt.Sprintf(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="%s"><xs:complexType><xs:sequence>
    <xs:element name="row" maxOccurs="unbounded"><xs:complexType><xs:attribute name="id" type="xs:ID" use="required"/></xs:complexType></xs:element>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`, root))
	session, err := newSessionForTest(rt, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Validate(strings.NewReader(fmt.Sprintf(`<%s><row id="a"/><row id="b"/></%s>`, root, root))); err != nil {
		t.Fatal(err)
	}
	if cap(session.session.doc.retainedPaths.nodes) == 0 {
		t.Fatal("validation did not exercise retained identity paths")
	}
	assertReusableSessionReset(t, session)
	if err := session.Validate(strings.NewReader(fmt.Sprintf(`<%s><row id="c"/></%s>`, root, root))); err != nil {
		t.Fatalf("session reuse: %v", err)
	}
	assertReusableSessionReset(t, session)
}

type nestedIdentityDocumentState uint8

const (
	nestedIdentityDocumentUnclosed nestedIdentityDocumentState = iota
	nestedIdentityDocumentComplete
)

func nestedIdentityDocument(depth int, state nestedIdentityDocumentState) string {
	var b strings.Builder
	b.WriteString("<root>")
	for i := range depth {
		fmt.Fprintf(&b, `<a id="%d">`, i)
	}
	if state == nestedIdentityDocumentComplete {
		for range depth {
			b.WriteString("</a>")
		}
		b.WriteString("</root>")
	}
	return b.String()
}

func assertReusableSessionReset(t *testing.T, reusable *Session) {
	t.Helper()
	if reusable.inUse.Load() {
		t.Fatal("session remained in use after Validate returned")
	}
	assertSessionDocumentStateReset(t, &reusable.session)
}

func assertSessionDocumentStateReset(t *testing.T, s *session) {
	t.Helper()
	if s.doc.syntaxOnly {
		t.Fatalf("document scalars remain after reset: %+v", s.doc)
	}
	if len(s.doc.retainedPaths.nodes) != 0 {
		t.Fatalf("document retained-path nodes remain: %d", len(s.doc.retainedPaths.nodes))
	}
	if len(s.doc.retainedPaths.namespaces) != 0 {
		t.Fatalf("document retained-path namespaces remain: %d", len(s.doc.retainedPaths.namespaces))
	}
	for i, node := range s.doc.retainedPaths.nodes[:cap(s.doc.retainedPaths.nodes)] {
		if node != (documentPathNode{}) {
			t.Fatalf("retained-path node tail %d retains references: %+v", i, node)
		}
	}
	for i, namespace := range s.doc.retainedPaths.namespaces[:cap(s.doc.retainedPaths.namespaces)] {
		if namespace != "" {
			t.Fatalf("retained-path namespace tail %d retains %q", i, namespace)
		}
	}
	if len(s.doc.elements) != 0 || len(s.doc.identity.path) != 0 {
		t.Fatalf("active document state remains: elements=%d names=%d", len(s.doc.elements), len(s.doc.identity.path))
	}
	if len(s.doc.errors) != 0 || len(s.doc.text) != 0 || len(s.doc.allBits) != 0 {
		t.Fatalf("document buffers remain: errors=%d text=%d allBits=%d", len(s.doc.errors), len(s.doc.text), len(s.doc.allBits))
	}
	if _, ok := s.reader.Lookup("xsi"); ok {
		t.Fatal("namespace bindings remain after reset")
	}
	for i, err := range s.doc.errors[:cap(s.doc.errors)] {
		if err != nil {
			t.Fatalf("error tail %d retains %v", i, err)
		}
	}
	for i, element := range s.doc.elements[:cap(s.doc.elements)] {
		if element != (xmlDocumentElement[frame]{}) {
			t.Fatalf("element tail %d retains references: %+v", i, element)
		}
	}
	for i, name := range s.doc.identity.path[:cap(s.doc.identity.path)] {
		if name != (schema.RuntimeName{}) {
			t.Fatalf("name path tail %d retains references: %+v", i, name)
		}
	}
	identity := &s.doc.identity
	if len(identity.ids) != 0 || identity.idrefs.count() != 0 || len(identity.scopes) != 0 ||
		len(identity.selections) != 0 || len(identity.fieldValues) != 0 || len(identity.matches) != 0 ||
		identity.entries != 0 || identity.nextNodeID != 0 {
		t.Fatalf("identity state remains after reset: %+v", *identity)
	}
	for i, ref := range identity.idrefs.tail[:cap(identity.idrefs.tail)] {
		if ref != (identityRef{}) {
			t.Fatalf("identity reference tail %d retains references: %+v", i, ref)
		}
	}
	for i, scope := range identity.scopes[:cap(identity.scopes)] {
		if scope.tables != nil || scope.constraints.Len() != 0 || scope.refs.tail != nil || scope.refs.full != nil || scope.depth != 0 || scope.invalid {
			t.Fatalf("identity scope tail %d retains references: %+v", i, scope)
		}
	}
	for i, selection := range identity.selections[:cap(identity.selections)] {
		if selection != (identitySelection{}) {
			t.Fatalf("identity selection tail %d retains state: %+v", i, selection)
		}
	}
	for i, field := range identity.fieldValues[:cap(identity.fieldValues)] {
		if field != (identityFieldValue{}) {
			t.Fatalf("identity field tail %d retains state: %+v", i, field)
		}
	}
}

func TestFatalStartAfterRecordingAnIDLeavesNothingForTheNextDocument(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element name="child" maxOccurs="unbounded">
      <xs:complexType>
        <xs:attribute name="id" type="xs:ID"/>
        <xs:attribute name="ref" type="xs:IDREF"/>
      </xs:complexType>
    </xs:element></xs:sequence></xs:complexType>
  </xs:element>
</xs:schema>`)
	opts := Options{MaxIdentityEntries: 1}
	const failing = "<root>\n  <child id=\"one\" ref=\"one\"/>\n</root>"
	const reusing = `<root><child id="one"/></root>`
	session, err := newSessionForTest(rt, opts)
	if err != nil {
		t.Fatal(err)
	}
	pool := NewSessionPool(rt)
	for name, validate := range map[string]func(string) error{
		"session": func(doc string) error { return session.Validate(strings.NewReader(doc)) },
		"pool":    func(doc string) error { return pool.Validate(strings.NewReader(doc), opts) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := validate(failing)
			leaves := xsderrors.Flatten(err)
			if len(leaves) != 1 {
				t.Fatalf("diagnostics = %v, want one", leaves)
			}
			diagnostic, ok := errors.AsType[*xsderrors.Error](leaves[0])
			if !ok || diagnostic.Code() != xsderrors.CodeValidationLimit || diagnostic.Path() != "/root/child" || diagnostic.Line() != 2 || diagnostic.Column() != 3 {
				t.Fatalf("diagnostic = %v, want validation.limit at /root/child 2:3", err)
			}
			if err := validate(reusing); err != nil {
				t.Fatalf("document reusing the ID after the failed one: %v", err)
			}
		})
	}
}
