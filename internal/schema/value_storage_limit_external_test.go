package schema_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

// patternChain declares depth restrictions of xs:string, each adding a
// pattern to the step before it.
func patternChain(depth int) []byte {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	base := "xs:string"
	for i := range depth {
		name := fmt.Sprintf("t%d", i)
		fmt.Fprintf(&b, `<xs:simpleType name="%s"><xs:restriction base="%s"><xs:pattern value="a"/></xs:restriction></xs:simpleType>`, name, base)
		base = name
	}
	b.WriteString(`</xs:schema>`)
	return []byte(b.String())
}

// booleanListEnumeration declares a list of xs:boolean restricted to one
// enumeration literal of the given number of items, each `0`. The type keeps
// `false` for each, more than the two bytes the value budget allows for each
// schema byte.
func booleanListEnumeration(items int) []byte {
	return []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">` +
		`<xs:simpleType name="flags"><xs:list itemType="xs:boolean"/></xs:simpleType>` +
		`<xs:simpleType name="zeros"><xs:restriction base="flags"><xs:enumeration value="` +
		strings.TrimSuffix(strings.Repeat("0 ", items), " ") +
		`"/></xs:restriction></xs:simpleType></xs:schema>`)
}

func TestCompilePatternChainStorageIsLinearInDepth(t *testing.T) {
	t.Parallel()

	const depth = 700
	reduced := schema.Options{MaxSchemaTotalBytes: 128 << 10, MaxSchemaInstantiatedNodes: 4000}
	if _, err := schema.Compile(reduced, []source.Source{source.Bytes("chain.xsd", patternChain(depth))}); err != nil {
		t.Fatalf("%d-deep pattern chain under reduced options = %v", depth, err)
	}
}

func TestCompileUnionRestrictionChainStorageIsLinearInDepth(t *testing.T) {
	t.Parallel()

	const (
		members = 20000
		depth   = 1000
	)
	// The value budget of the reduced options is 53 MB. The union holds 80 kB
	// of member IDs, and a copy for each restriction would hold 80 MB.
	reduced := schema.Options{MaxSchemaTotalBytes: 2 << 20, MaxSchemaInstantiatedNodes: 48000}
	for _, facets := range []string{"", `<xs:pattern value="1"/>`} {
		document := unionRestrictionChain(members, depth, facets)
		if _, err := schema.Compile(reduced, []source.Source{source.Bytes("chain.xsd", []byte(document))}); err != nil {
			t.Errorf("%d-deep chain of restrictions holding %q over a union of %d members under reduced options = %v", depth, facets, members, err)
		}
	}
}

func TestCompileValueStorageLimitNamesOptions(t *testing.T) {
	t.Parallel()

	const items = 60000
	reduced := schema.Options{MaxSchemaTotalBytes: 128 << 10, MaxSchemaInstantiatedNodes: 16}
	_, err := schema.Compile(reduced, []source.Source{source.Bytes("list.xsd", booleanListEnumeration(items))})
	var xerr *xsderrors.Error
	if !errors.As(err, &xerr) || xerr.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("%d-item literal under reduced options = %v, want schema.limit", items, err)
	}
	if !strings.Contains(err.Error(), "MaxSchemaTotalBytes") || !strings.Contains(err.Error(), "MaxSchemaInstantiatedNodes") {
		t.Fatalf("error %q does not name the options sizing the value budget", err)
	}
	if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("list.xsd", booleanListEnumeration(items))}); err != nil {
		t.Fatalf("%d-item literal under default options = %v", items, err)
	}
	if _, err := schema.Compile(reduced, []source.Source{source.Bytes("list.xsd", booleanListEnumeration(1000))}); err != nil {
		t.Fatalf("1000-item literal under reduced options = %v", err)
	}
}
