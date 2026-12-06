package schema_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

func TestExpectedChildDiagnosticSaysAnEmptyNamespaceListAdmitsNoElement(t *testing.T) {
	t.Parallel()

	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:choice>` +
		`<xs:any namespace="" processContents="skip"/><xs:element name="a"/>` +
		`</xs:choice></xs:complexType></xs:element></xs:schema>`
	rt, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	const want = `unexpected child element "zzz"; expected next child [no element, "a"]`
	err = validateWithRuntime(rt, `<root><zzz/></root>`)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Validate() error = %v, want it to contain %q", err, want)
	}
}
