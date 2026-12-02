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
// pattern to the step before it, so each retains a copy of the pattern groups
// it inherits.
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

func TestCompileValueStorageLimitNamesOptions(t *testing.T) {
	t.Parallel()

	reduced := schema.Options{MaxSchemaTotalBytes: 128 << 10, MaxSchemaInstantiatedNodes: 4000}
	_, err := schema.Compile(reduced, []source.Source{source.Bytes("chain.xsd", patternChain(700))})
	var xerr *xsderrors.Error
	if !errors.As(err, &xerr) || xerr.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("700-deep chain under reduced options = %v, want schema.limit", err)
	}
	if !strings.Contains(err.Error(), "MaxSchemaTotalBytes") || !strings.Contains(err.Error(), "MaxSchemaInstantiatedNodes") {
		t.Fatalf("error %q does not name the options sizing the value budget", err)
	}
	if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("chain.xsd", patternChain(700))}); err != nil {
		t.Fatalf("700-deep chain under default options = %v", err)
	}
	if _, err := schema.Compile(reduced, []source.Source{source.Bytes("chain.xsd", patternChain(50))}); err != nil {
		t.Fatalf("50-deep chain under reduced options = %v", err)
	}
}
