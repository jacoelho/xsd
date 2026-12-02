package schema_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

// compileTime returns the shortest of three compilations of the sources that
// build returns.
func compileTime(t *testing.T, build func() []source.Source) time.Duration {
	t.Helper()
	best := time.Duration(-1)
	for range 3 {
		sources := build()
		start := time.Now()
		_, err := schema.Compile(schema.Options{}, sources)
		took := time.Since(start)
		if err != nil {
			t.Fatalf("Compile: %v", err)
		}
		if best < 0 || took < best {
			best = took
		}
	}
	return best
}

// requireCompileTimeIndependentOfNamespaceLength compiles the schema that
// build returns for a 16-byte namespace name and for a long one, and fails
// when the long name costs more than reading its declarations does.
func requireCompileTimeIndependentOfNamespaceLength(t *testing.T, long int, build func(namespace string) []source.Source) {
	t.Helper()
	const (
		short             = 16
		factor, allowance = 3, 300 * time.Millisecond
	)
	namespace := func(length int) string { return "urn:" + strings.Repeat("n", length-4) }
	withShort := compileTime(t, func() []source.Source { return build(namespace(short)) })
	withLong := compileTime(t, func() []source.Source { return build(namespace(long)) })
	if withLong > factor*withShort+allowance {
		t.Fatalf("Compile took %v with a %d-byte namespace name and %v with a %d-byte one, want at most %d times as long plus %v",
			withLong, long, withShort, short, factor, allowance)
	}
	t.Logf("%d-byte name: %v, %d-byte name: %v", short, withShort, long, withLong)
}

// inheritedDefaultsSchema declares uses attributes with a default in
// namespace, references them all from one type, and extends that type derived
// times with one more attribute, so each derived type holds its own copy of
// the uses. One xs:unique has a field of the given attribute name tests.
func inheritedDefaultsSchema(namespace string, uses, derived int, fieldTests []string) []source.Source {
	var attributes strings.Builder
	attributes.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="` + namespace + `">`)
	for i := range uses {
		fmt.Fprintf(&attributes, `<xs:attribute name="a%d" type="xs:string" default="x"/>`, i)
	}
	attributes.WriteString("</xs:schema>")
	var main strings.Builder
	main.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="` + namespace + `">`)
	main.WriteString(`<xs:import namespace="` + namespace + `"/><xs:complexType name="row">`)
	for i := range uses {
		fmt.Fprintf(&main, `<xs:attribute ref="p:a%d"/>`, i)
	}
	main.WriteString(`</xs:complexType><xs:element name="root"><xs:complexType><xs:sequence>`)
	main.WriteString(`<xs:element name="row" type="row" maxOccurs="unbounded"/></xs:sequence></xs:complexType>`)
	main.WriteString(`<xs:unique name="u"><xs:selector xpath="row"/>`)
	for i, test := range fieldTests {
		fmt.Fprintf(&main, `<xs:field xmlns:o%d="urn:o%d" xpath="%s"/>`, i, i, test)
	}
	main.WriteString(`</xs:unique></xs:element>`)
	for i := range derived {
		fmt.Fprintf(&main, `<xs:complexType name="d%d"><xs:complexContent><xs:extension base="row"><xs:attribute name="x%d"/></xs:extension></xs:complexContent></xs:complexType>`, i, i)
	}
	main.WriteString("</xs:schema>")
	return []source.Source{source.Bytes("main.xsd", []byte(main.String())), source.Bytes("attributes.xsd", []byte(attributes.String()))}
}

func TestPublishingAttributeUsesDoesNotReadTheirNamespaceNameForAFieldNameTest(t *testing.T) {
	const (
		uses, derived = 250, 1_000
		long          = 1 << 20
	)
	var namespaceTests []string
	for i := range 9 {
		namespaceTests = append(namespaceTests, fmt.Sprintf("@o%d:*", i))
	}
	for _, shape := range []struct {
		name  string
		tests []string
	}{
		{"nine namespace tests", namespaceTests},
		{"nine namespace tests and a test of any name", append(namespaceTests[:9:9], "@*")},
	} {
		t.Run(shape.name, func(t *testing.T) {
			requireCompileTimeIndependentOfNamespaceLength(t, long, func(namespace string) []source.Source {
				return inheritedDefaultsSchema(namespace, uses, derived, shape.tests)
			})
		})
	}
}
