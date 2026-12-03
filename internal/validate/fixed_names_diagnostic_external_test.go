package validate_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestFixedValueDiagnosticsWriteEveryNameInFull(t *testing.T) {
	t.Parallel()
	const schemaText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:n" xmlns:q="urn:m">
  <xs:simpleType name="names"><xs:list itemType="xs:QName"/></xs:simpleType>
  <xs:element name="list" type="names" fixed="p:a p:b q:c p:d e"/>
  <xs:element name="name" type="xs:QName" fixed="p:a"/>
  <xs:element name="attributes"><xs:complexType>
    <xs:attribute name="list" type="names" fixed="p:a p:b"/>
    <xs:attribute name="name" type="xs:QName" fixed="p:a"/>
  </xs:complexType></xs:element>
</xs:schema>`
	for _, tt := range []struct {
		name string
		doc  string
		want []string
	}{
		{
			name: "element list",
			doc:  `<list xmlns:n="urn:n" xmlns:m="urn:m">n:a n:b m:c n:x e</list>`,
			want: []string{`element value "{urn:n}a {urn:n}b {urn:m}c {urn:n}x e" does not match fixed value "{urn:n}a {urn:n}b {urn:m}c {urn:n}d e"`},
		},
		{
			name: "element name",
			doc:  `<name xmlns:n="urn:n">n:b</name>`,
			want: []string{`element value "{urn:n}b" does not match fixed value "{urn:n}a"`},
		},
		{
			name: "attributes",
			doc:  `<attributes xmlns:n="urn:n" list="n:a n:c" name="n:b"/>`,
			want: []string{
				`has value "n:a n:c"; expected fixed value "{urn:n}a {urn:n}b"`,
				`has value "n:b"; expected fixed value "{urn:n}a"`,
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pool := validate.NewSessionPool(compileSchema(t, schemaText))
			err := pool.Validate(strings.NewReader(tt.doc), validate.Options{MaxErrors: 10})
			leaves := xsderrors.Flatten(err)
			if len(leaves) != len(tt.want) {
				t.Fatalf("got %d diagnostics, want %d: %v", len(leaves), len(tt.want), err)
			}
			for i, want := range tt.want {
				if msg := leaves[i].Error(); !strings.Contains(msg, want) {
					t.Errorf("diagnostic %d = %q, want it to hold %s", i, msg, want)
				}
			}
		})
	}
}

func allocatedBytes(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestFixedValueDiagnosticReadsABoundedPartOfAListOfNames(t *testing.T) {
	const items = 2_000
	namespace := "urn:" + strings.Repeat("n", 60_000)
	fixed := strings.TrimSuffix(strings.Repeat("p:a ", items), " ")
	schemaText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="` + namespace + `">
  <xs:simpleType name="names"><xs:list itemType="xs:QName"/></xs:simpleType>
  <xs:element name="list" type="names" fixed="` + fixed + `"/>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, schemaText))
	doc := `<list xmlns:p="` + namespace + `">` + fixed + ` p:a</list>`
	var err error
	allocated := allocatedBytes(func() {
		err = pool.Validate(strings.NewReader(doc), validate.Options{MaxErrors: 10})
	})
	if err == nil || !strings.Contains(err.Error(), "does not match fixed value") {
		t.Fatalf("Validate() = %v, want a fixed value mismatch", err)
	}
	if limit := uint64(8 * len(doc)); allocated > limit {
		t.Errorf("validation allocated %d bytes, want at most %d", allocated, limit)
	}
}
