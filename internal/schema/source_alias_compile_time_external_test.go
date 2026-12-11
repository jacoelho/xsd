package schema_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/timeratio"
)

func TestCompileTimeDoesNotGrowWithTheAliasesOfOneDocument(t *testing.T) {
	const includes = 4096
	types := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="T"/></xs:schema>`)
	including := func(location func(i int) string, resolve source.Resolver) func() {
		var root strings.Builder
		root.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
		for i := range includes {
			root.WriteString(`<xs:include schemaLocation="` + location(i) + `"/>`)
		}
		root.WriteString(`</xs:schema>`)
		sources := []source.Source{source.Bytes("root.xsd", []byte(root.String())).WithResolver(resolve)}
		return func() {
			if _, err := schema.Compile(schema.Options{}, sources); err != nil {
				t.Fatal(err)
			}
		}
	}
	byLocation := func(_, location string) (source.Source, error) { return source.Bytes(location, types), nil }
	oneName := func(_, _ string) (source.Source, error) { return source.Bytes("types.xsd", types), nil }
	// The work names the one document by a different spelling for each
	// include; the control names it alike each time. Comparing each spelling
	// with every earlier one makes the work over ten times the control.
	timeratio.WithinControls(t,
		including(func(i int) string { return "d" + strconv.Itoa(i) + "/../types.xsd" }, byLocation),
		including(func(int) string { return "types.xsd" }, oneName))
}
