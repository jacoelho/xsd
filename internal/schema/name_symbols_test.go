package schema

import (
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/xmlstream"
)

func TestResolveSymbolsReturnsWhatResolveNameReturns(t *testing.T) {
	rt, err := compileSources(Options{}, []source.Source{source.Bytes("names.xsd", []byte(
		`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a" elementFormDefault="qualified">
<xs:element name="root"><xs:complexType><xs:sequence>
<xs:element name="child" type="xs:string"/>
</xs:sequence><xs:attribute name="flag" type="xs:string"/></xs:complexType></xs:element>
</xs:schema>`))})
	if err != nil {
		t.Fatal(err)
	}
	var symbols xmlstream.NameSymbols = rt

	tests := []struct {
		name      string
		namespace string
		local     string
		known     bool
	}{
		{name: "declared element", namespace: "urn:a", local: "root", known: true},
		{name: "declared local element", namespace: "urn:a", local: "child", known: true},
		{name: "declared attribute in no namespace", namespace: "", local: "flag", known: true},
		{name: "known names the schema never pairs", namespace: "", local: "root", known: true},
		{name: "unknown local name", namespace: "urn:a", local: "absent", known: false},
		{name: "unknown namespace", namespace: "urn:absent", local: "root", known: false},
		{name: "unknown namespace and local name", namespace: "urn:absent", local: "absent", known: false},
		{name: "unknown local name in no namespace", namespace: "", local: "absent", known: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			want := rt.ResolveName(test.namespace, test.local)
			if _, known := want.QName(); known != test.known {
				t.Fatalf("ResolveName(%q, %q) known = %v, want %v", test.namespace, test.local, known, test.known)
			}
			namespace, local := symbols.NamespaceSymbol(test.namespace), symbols.LocalSymbol(test.local)
			if namespace == 0 || local == 0 {
				t.Fatalf("symbols = (%d, %d), want neither zero", namespace, local)
			}
			for _, pair := range [][2]uint32{{namespace, local}, {0, local}, {namespace, 0}, {0, 0}} {
				if got := rt.ResolveSymbols(pair[0], pair[1], test.namespace, test.local); got != want {
					t.Errorf("ResolveSymbols(%d, %d, %q, %q) = %+v, want %+v", pair[0], pair[1], test.namespace, test.local, got, want)
				}
			}
		})
	}
}
