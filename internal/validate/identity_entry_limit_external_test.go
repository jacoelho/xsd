package validate_test

import (
	"io"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

type oneByteCountingReader struct {
	data string
	off  int
}

func (r *oneByteCountingReader) Read(p []byte) (int, error) {
	if r.off == len(r.data) {
		return 0, io.EOF
	}
	p[0] = r.data[r.off]
	r.off++
	return 1, nil
}

func TestMaxIdentityEntriesRejectsPendingSelectionBeforeItsEnd(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="A"><xs:sequence><xs:element ref="a" minOccurs="0"/></xs:sequence><xs:attribute name="id" use="required"/></xs:complexType>
  <xs:element name="a" type="A"/>
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element ref="a" minOccurs="0"/></xs:sequence></xs:complexType>
    <xs:key name="ids"><xs:selector xpath=".//a"/><xs:field xpath="@id"/></xs:key>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	session, err := pool.NewSession(validate.Options{MaxIdentityEntries: 1})
	if err != nil {
		t.Fatal(err)
	}
	doc := `<root><a id="one"><a id="two"></a></a></root>`
	reader := &oneByteCountingReader{data: doc}
	err = session.Validate(reader)
	expectValidationCode(t, err, xsderrors.CodeValidationLimit)
	if firstClose := strings.Index(doc, `</a>`); reader.off > firstClose {
		t.Fatalf("validation consumed %d bytes, want at most %d before the first selected element end", reader.off, firstClose)
	}
	if err := session.Validate(strings.NewReader(`<root><a id="one"/></root>`)); err != nil {
		t.Fatalf("session reuse after pending identity limit: %v", err)
	}
}

func TestMaxIdentityEntriesBoundsPendingFieldValues(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="A"><xs:sequence><xs:element ref="a" minOccurs="0"/></xs:sequence></xs:complexType>
  <xs:element name="a" type="A"/>
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element ref="a" minOccurs="0"/></xs:sequence></xs:complexType>
    <xs:unique name="values"><xs:selector xpath=".//a"/><xs:field xpath="@left"/><xs:field xpath="@right"/></xs:unique>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	doc := `<root><a><a/></a></root>`
	err := pool.Validate(strings.NewReader(doc), validate.Options{MaxIdentityEntries: 4})
	if err != nil {
		t.Fatalf("exact pending field-value limit: %v", err)
	}

	session, err := pool.NewSession(validate.Options{MaxIdentityEntries: 3})
	if err != nil {
		t.Fatal(err)
	}
	reader := &oneByteCountingReader{data: doc}
	err = session.Validate(reader)
	expectValidationCode(t, err, xsderrors.CodeValidationLimit)
	if firstClose := strings.Index(doc, `</a>`); reader.off > firstClose {
		t.Fatalf("validation consumed %d bytes, want at most %d before the first selected element end", reader.off, firstClose)
	}
	if err := session.Validate(strings.NewReader(`<root><a/></root>`)); err != nil {
		t.Fatalf("session reuse after pending field-value limit: %v", err)
	}
}

func TestResolvedReferencesStillCountAgainstMaxIdentityEntries(t *testing.T) {
	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="row" maxOccurs="unbounded"><xs:complexType>
      <xs:attribute name="id" type="xs:ID"/>
      <xs:attribute name="ref" type="xs:IDREF"/>
    </xs:complexType></xs:element>
  </xs:sequence></xs:complexType>
    <xs:unique name="ids"><xs:selector xpath="row"/><xs:field xpath="@id"/></xs:unique>
    <xs:keyref name="refs" refer="ids"><xs:selector xpath="row"/><xs:field xpath="@ref"/></xs:keyref>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, schema))
	const doc = `<root><row id="a"/><row ref="a"/><row ref="a"/></root>`
	for _, limit := range []int{4, 5} {
		err := pool.Validate(strings.NewReader(doc), validate.Options{MaxIdentityEntries: limit})
		expectValidationCode(t, err, xsderrors.CodeValidationLimit)
	}
	if err := pool.Validate(strings.NewReader(doc), validate.Options{MaxIdentityEntries: 6}); err != nil {
		t.Fatalf("exact limit after reuse: %v", err)
	}
}
