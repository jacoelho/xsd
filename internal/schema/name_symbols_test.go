package schema

import (
	"strconv"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/xmlstream"
)

func TestResolveSymbolsReturnsWhatResolveNameReturns(t *testing.T) {
	rt, err := Compile(Options{}, []source.Source{source.Bytes("names.xsd", []byte(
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
			if _, known := want.LookupQName(); known != test.known {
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

func TestNamesWithTheLargestAllocatedIDsResolveBySymbol(t *testing.T) {
	if strconv.IntSize <= 32 {
		t.Skip("the largest name IDs need a 64-bit int")
	}
	rt := &Schema{program: schemaProgram{Names: nameReadView{
		nsIndex:    map[string]namespaceID{"urn:last": largestNameID(t, nextNamespaceID)},
		localIndex: map[string]localNameID{"last": largestNameID(t, nextLocalNameID)},
	}}}
	want := rt.ResolveName("urn:last", "last")
	if _, known := want.LookupQName(); !known {
		t.Fatal("ResolveName does not know the name")
	}
	var symbols xmlstream.NameSymbols = rt
	got := rt.ResolveSymbols(symbols.NamespaceSymbol("urn:last"), symbols.LocalSymbol("last"), "urn:last", "last")
	if got != want {
		t.Errorf("ResolveSymbols = %+v, want what ResolveName returns, %+v", got, want)
	}
}

func largestNameID[ID ~uint32](t *testing.T, next func(int) (ID, error)) ID {
	t.Helper()
	for n := uint64(invalidID); n > uint64(invalidID)-8; n-- {
		if id, err := next(int(n)); err == nil {
			return id
		}
	}
	t.Fatal("no name ID is allocated in the last eight of the ID domain")
	return 0
}
