package schema_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestElementDeclarationsConsistentAllowsNamesOfAnEarlierWideContentModel(t *testing.T) {
	t.Parallel()

	anonymousChild := func(name, attribute string) string {
		return `<xs:element name="` + name + `"><xs:complexType><xs:attribute name="` + attribute + `"/></xs:complexType></xs:element>`
	}
	element := func(name, model string) string {
		return `<xs:element name="` + name + `"><xs:complexType>` + model + `</xs:complexType></xs:element>`
	}
	var wide strings.Builder
	for i := range 300 {
		wide.WriteString(anonymousChild(fmt.Sprintf("x%d", i), "wide"))
	}
	mustCompile(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`+
		element("a", `<xs:sequence>`+wide.String()+`</xs:sequence>`)+
		element("b", `<xs:sequence>`+anonymousChild("x0", "q")+anonymousChild("x299", "q")+`</xs:sequence>`)+
		`</xs:schema>`)
}
