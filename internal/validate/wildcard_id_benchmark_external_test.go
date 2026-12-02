package validate_test

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkSessionValidateKnownAttributeWildcard(b *testing.B) {
	for _, fixture := range []struct {
		name       string
		wildType   string
		declaredID bool
		presentID  bool
	}{
		{name: "WildcardID", wildType: "xs:ID"},
		{name: "AbsentDeclaredID", wildType: "xs:int", declaredID: true},
		{name: "PresentDeclaredID", wildType: "xs:int", declaredID: true, presentID: true},
	} {
		b.Run(fixture.name, func(b *testing.B) {
			declared := ""
			if fixture.declaredID {
				declared = `<xs:attribute name="id" type="xs:ID"/>`
			}
			xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
<xs:attribute name="extra" type="` + fixture.wildType + `"/>
<xs:element name="root"><xs:complexType><xs:sequence>
<xs:element name="item" maxOccurs="unbounded"><xs:complexType>` + declared + `
<xs:anyAttribute processContents="strict"/>
</xs:complexType></xs:element></xs:sequence></xs:complexType></xs:element></xs:schema>`
			var document strings.Builder
			document.WriteString(`<root>`)
			for i := range 100 {
				document.WriteString(`<item`)
				if fixture.presentID {
					fmt.Fprintf(&document, ` id="id%d"`, i)
				}
				if fixture.wildType == "xs:ID" {
					fmt.Fprintf(&document, ` extra="id%d"`, i)
				} else {
					fmt.Fprintf(&document, ` extra="%d"`, i)
				}
				document.WriteString(`/>`)
			}
			document.WriteString(`</root>`)
			benchmarkSessionDocument(b, xsdText, document.String())
		})
	}
}

func BenchmarkSessionValidateNamespaceListWildcard(b *testing.B) {
	for _, width := range []int{2, 8, 32} {
		b.Run(fmt.Sprintf("Namespaces%d", width), func(b *testing.B) {
			namespaces := make([]string, width)
			for i := range namespaces {
				namespaces[i] = fmt.Sprintf("urn:ns%02d", i)
			}
			xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
<xs:element name="root"><xs:complexType><xs:sequence>
<xs:any namespace="` + strings.Join(namespaces, " ") + `" processContents="skip" maxOccurs="unbounded"/>
</xs:sequence><xs:anyAttribute namespace="` + strings.Join(namespaces, " ") + `" processContents="skip"/>
</xs:complexType></xs:element></xs:schema>`
			var document strings.Builder
			document.WriteString(`<root>`)
			for i := range 100 {
				ns := namespaces[i%width]
				fmt.Fprintf(&document, `<w:item xmlns:w="%s" w:extra="%d"/>`, ns, i)
			}
			document.WriteString(`</root>`)
			benchmarkSessionDocument(b, xsdText, document.String())
		})
	}
}
