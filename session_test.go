package xsd_test

import (
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestNilReadersReturnStructuredErrors(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}

	err = engine.Validate(nil)
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationRead)

	err = engine.ValidateWithOptions(nil, xsd.ValidateOptions{})
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationRead)

	session, err := engine.NewSession(xsd.ValidateOptions{})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	err = session.Validate(nil)
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationRead)
	err = session.Validate(strings.NewReader(`<root/>`))
	if err != nil {
		t.Fatalf("Session.Validate() after nil reader error = %v", err)
	}

	_, err = xsd.Compile(xsd.Open("schema.xsd", func() (io.ReadCloser, error) {
		return nil, errors.New("schema open failed")
	}))
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaRead)
	if !strings.Contains(err.Error(), "schema open failed") {
		t.Fatalf("Compile() error = %v, want open error", err)
	}

	_, err = xsd.Compile(xsd.Open("schema.xsd", func() (io.ReadCloser, error) {
		return nil, nil //nolint:nilnil // The opener contract rejects a nil reader without an error.
	}))
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaRead)
	if !strings.Contains(err.Error(), "schema opener returned a nil reader") {
		t.Fatalf("Compile() error = %v, want nil reader rejection", err)
	}
}

func TestNewSessionRejectsInvalidOptions(t *testing.T) {
	t.Parallel()

	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}

	session, err := engine.NewSession(xsd.ValidateOptions{MaxErrors: -1})
	if session != nil {
		t.Fatal("NewSession() session is non-nil for invalid options")
	}
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationOption)
}

func TestNewSessionRejectsMissingEngineState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		engine *xsd.Engine
	}{
		{name: "nil engine"},
		{name: "zero engine", engine: new(xsd.Engine)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			session, err := test.engine.NewSession(xsd.ValidateOptions{})
			if session != nil {
				t.Fatal("NewSession() returned a session without compiled engine state")
			}
			expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationSession)
		})
	}
}

type blockingReader struct {
	data    *strings.Reader
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (r *blockingReader) Read(p []byte) (int, error) {
	r.once.Do(func() {
		close(r.started)
		<-r.release
	})
	return r.data.Read(p)
}

func TestCopiedSessionRejectsOverlappingValidationBeforeReading(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)))
	if err != nil {
		t.Fatal(err)
	}
	session, err := engine.NewSession(xsd.ValidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	copySession := *session
	activeReader := &blockingReader{
		data:    strings.NewReader(`<root/>`),
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	activeErr := make(chan error, 1)
	go func() { activeErr <- session.Validate(activeReader) }()
	<-activeReader.started

	losingReads := 0
	err = copySession.Validate(countingReader{read: func([]byte) (int, error) {
		losingReads++
		return 0, io.EOF
	}})

	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationSession)
	if losingReads != 0 {
		t.Fatalf("overlapping Validate() consumed losing reader %d times", losingReads)
	}

	close(activeReader.release)
	if err := <-activeErr; err != nil {
		t.Fatalf("active Validate() error = %v", err)
	}
	if err := copySession.Validate(strings.NewReader(`<root/>`)); err != nil {
		t.Fatalf("Validate() after overlap error = %v", err)
	}
}

func TestCopiedEngineSharesPublishedSchema(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:int"/></xs:schema>`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	engineCopy := *engine

	var wg sync.WaitGroup
	for _, e := range []*xsd.Engine{engine, &engineCopy} {
		wg.Add(1)
		go func(e *xsd.Engine) {
			defer wg.Done()
			if err := e.Validate(strings.NewReader(`<root>7</root>`)); err != nil {
				t.Errorf("Validate() error = %v", err)
			}
		}(e)
	}
	wg.Wait()
}

// TestEngineConcurrentValidation is the executable form of the runtime schema
// sharing contract: sessions only read the schema published to an Engine. The
// schema routes workers through identity key/keyref tables, attribute default
// and fixed values, a variable-length pattern facet, a wide DFA row index, a
// substitution group, and xs:ID/xs:IDREF tracking.
func TestEngineConcurrentValidation(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="head" type="xs:string" abstract="true"/>
  <xs:element name="sub" type="xs:string" substitutionGroup="head"/>
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="item" maxOccurs="unbounded">
          <xs:complexType>
            <xs:choice>
              <xs:element name="c1" type="xs:string"/>
              <xs:element name="c2" type="xs:string"/>
              <xs:element name="c3" type="xs:string"/>
              <xs:element name="c4" type="xs:string"/>
              <xs:element name="c5" type="xs:string"/>
              <xs:element name="c6" type="xs:string"/>
              <xs:element name="c7" type="xs:string"/>
              <xs:element name="c8" type="xs:string"/>
              <xs:element ref="head"/>
            </xs:choice>
            <xs:attribute name="id" type="xs:ID" use="required"/>
            <xs:attribute name="mode" type="xs:string" default="std"/>
            <xs:attribute name="kind" type="xs:string" fixed="leaf"/>
            <xs:attribute name="code">
              <xs:simpleType>
                <xs:restriction base="xs:string">
                  <xs:pattern value="[a-z]+[0-9]*"/>
                </xs:restriction>
              </xs:simpleType>
            </xs:attribute>
          </xs:complexType>
        </xs:element>
        <xs:element name="link" minOccurs="0" maxOccurs="unbounded">
          <xs:complexType>
            <xs:attribute name="ref" type="xs:IDREF" use="required"/>
          </xs:complexType>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
    <xs:key name="itemKey">
      <xs:selector xpath="item"/>
      <xs:field xpath="@id"/>
    </xs:key>
    <xs:keyref name="linkRef" refer="itemKey">
      <xs:selector xpath="link"/>
      <xs:field xpath="@ref"/>
    </xs:keyref>
  </xs:element>
</xs:schema>`)))

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	docs := []struct {
		xml   string
		valid bool
	}{
		{`<root><item id="a1" code="abc12"><c5>x</c5></item><item id="a2" kind="leaf"><sub>y</sub></item><link ref="a1"/></root>`, true},
		{`<root><item id="b1"><c1>x</c1></item><link ref="missing"/></root>`, false},
		{`<root><item id="b2" code="123"><c8>x</c8></item></root>`, false},
		{`<root><item id="b3" kind="other"><c2>x</c2></item></root>`, false},
	}
	check := func(name string, validate func(io.Reader) error) {
		for i, doc := range docs {
			err := validate(strings.NewReader(doc.xml))
			if doc.valid && err != nil {
				t.Errorf("%s doc %d: Validate() error = %v", name, i, err)
				return
			}
			if !doc.valid && err == nil {
				t.Errorf("%s doc %d: Validate() succeeded, want error", name, i)
				return
			}
		}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 25 {
				check("engine", func(r io.Reader) error { return engine.Validate(r) })
			}
		})
		wg.Go(func() {
			session, err := engine.NewSession(xsd.ValidateOptions{})
			if err != nil {
				t.Errorf("NewSession() error = %v", err)
				return
			}
			for range 25 {
				check("session", func(r io.Reader) error { return session.Validate(r) })
			}
		})
	}
	wg.Wait()
}

func TestCopiedSessionResolvesQNameValuesWithCopyState(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:QName"/>
</xs:schema>`)))

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	session, err := engine.NewSession(xsd.ValidateOptions{})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	copySession := *session
	if err := copySession.Validate(strings.NewReader(`<root xmlns:p="urn:test">p:item</root>`)); err != nil {
		t.Fatalf("copied Session.Validate() error = %v", err)
	}
}

func TestNilEngineNormalizesOptionsBeforeSchemaCheck(t *testing.T) {
	var engine *xsd.Engine
	err := engine.ValidateWithOptions(strings.NewReader(`<root/>`), xsd.ValidateOptions{MaxErrors: -1})
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationOption)
	err = engine.Validate(strings.NewReader(`<root/>`))
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationSession)
	session, err := engine.NewSession(xsd.ValidateOptions{MaxErrors: -1})
	if session != nil {
		t.Fatal("NewSession() on a nil engine returned a session")
	}
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationOption)
}

func TestUncreatedValidationReceiversReportCallerMisuse(t *testing.T) {
	var zeroEngine xsd.Engine
	var zeroSession xsd.Session
	var nilEngine *xsd.Engine
	var nilSession *xsd.Session
	tests := []struct {
		name     string
		validate func(io.Reader) error
	}{
		{name: "zero engine", validate: zeroEngine.Validate},
		{name: "nil engine", validate: nilEngine.Validate},
		{name: "zero session", validate: zeroSession.Validate},
		{name: "nil session", validate: nilSession.Validate},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			read := false
			err := test.validate(readerFunc(func([]byte) (int, error) {
				read = true
				return 0, io.EOF
			}))
			expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationSession)
			assertPublicErrorTree(t, err)
			if xsderrors.IsConclusiveValidation(err) {
				t.Fatalf("receiver misuse %v is a conclusive validation result", err)
			}
			if read {
				t.Fatal("receiver misuse read the document")
			}
		})
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }
