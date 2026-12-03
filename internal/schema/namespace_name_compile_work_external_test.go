package schema_test

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

// timeCompile returns how long one compilation of sources takes.
func timeCompile(t *testing.T, sources []source.Source) time.Duration {
	t.Helper()
	start := time.Now()
	_, err := schema.Compile(schema.Options{}, sources)
	took := time.Since(start)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return took
}

// compileTime returns the shortest of three compilations of the sources that
// build returns.
func compileTime(t *testing.T, build func() []source.Source) time.Duration {
	t.Helper()
	best := timeCompile(t, build())
	for range 2 {
		best = min(best, timeCompile(t, build()))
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

// requireCompileTimeWithinControl compiles the schema that build returns and
// the one that control returns, which spells the same names and makes the
// same reads of them that the compiler charges or bounds, and fails when
// build takes more than seven fifths of the time of control. The bound has
// no fixed part, so it holds on a machine of any speed. Each time is the
// shortest of its rounds and a round compiles both, so load on the machine
// reaches both alike. Load only lengthens a compilation, so a round over the
// bound is followed by another: build fails when it is over the bound after
// every round.
func requireCompileTimeWithinControl(t *testing.T, build, control func() []source.Source) {
	t.Helper()
	const (
		firstVerdict, rounds = 3, 12
		// build may take numerator/denominator of the time of control.
		numerator, denominator = 7, 5
	)
	took, controlTook := time.Duration(math.MaxInt64), time.Duration(math.MaxInt64)
	for round := 1; round <= rounds; round++ {
		took = min(took, timeCompile(t, build()))
		controlTook = min(controlTook, timeCompile(t, control()))
		if round >= firstVerdict && denominator*took <= numerator*controlTook {
			t.Logf("%v, control %v, after %d rounds", took, controlTook, round)
			return
		}
	}
	t.Fatalf("Compile took %v and its control %v, the shortest of %d rounds each, want at most %d/%d of the control",
		took, controlTook, rounds, numerator, denominator)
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

// alternatingEnumerations returns a simple type, with the given attributes,
// that restricts xs:QName to enumeration literals alternating first and
// second, pairs times, each written with the number of its pair.
func alternatingEnumerations(attributes string, pairs int, first, second string) string {
	var b strings.Builder
	b.WriteString(`<xs:simpleType` + attributes + `><xs:restriction base="xs:QName">`)
	for i := range pairs {
		fmt.Fprintf(&b, first, i)
		fmt.Fprintf(&b, second, i)
	}
	b.WriteString(`</xs:restriction></xs:simpleType>`)
	return b.String()
}

func TestCompilingNameLiteralsDoesNotReadTheirNamespaceNameForEachLiteral(t *testing.T) {
	const (
		pairs = 40_000
		long  = 2 << 20
	)
	for _, shape := range []struct {
		name string
		// schema returns the children of xs:schema and its namespace
		// declarations for the namespace under test.
		schema func(namespace string) (declarations, body string)
	}{
		{
			name: "QName enumerations in one namespace",
			schema: func(namespace string) (string, string) {
				return `xmlns:p="` + namespace + `"`,
					alternatingEnumerations(` name="t"`, pairs, `<xs:enumeration value="p:a%d"/>`, `<xs:enumeration value="p:b%d"/>`)
			},
		},
		{
			name: "a prefix that every second literal binds again",
			schema: func(namespace string) (string, string) {
				return `xmlns:p="` + namespace + `"`,
					alternatingEnumerations(` name="t"`, pairs, `<xs:enumeration value="p:a%d"/>`, `<xs:enumeration xmlns:p="x" value="p:b%d"/>`)
			},
		},
		{
			name: "a default namespace that every second literal undeclares",
			schema: func(namespace string) (string, string) {
				return `xmlns="` + namespace + `"`,
					alternatingEnumerations(` name="t"`, pairs, `<xs:enumeration value="a%d"/>`, `<xs:enumeration xmlns="" value="b%d"/>`)
			},
		},
		{
			name: "a prefix and a default namespace declared below the root that every second literal binds again",
			schema: func(namespace string) (string, string) {
				return "", `<xs:simpleType name="t" xmlns="` + namespace + `"><xs:union xmlns:p="` + namespace + `">` +
					alternatingEnumerations("", pairs/2, `<xs:enumeration value="p:a%d"/>`, `<xs:enumeration xmlns:p="x" value="p:b%d"/>`) +
					alternatingEnumerations("", pairs/2, `<xs:enumeration value="a%d"/>`, `<xs:enumeration xmlns="y" value="b%d"/>`) +
					`</xs:union></xs:simpleType>`
			},
		},
		{
			name: "a default value that lists QNames",
			schema: func(namespace string) (string, string) {
				return `xmlns:p="` + namespace + `"`,
					`<xs:simpleType name="names"><xs:list itemType="xs:QName"/></xs:simpleType><xs:attribute name="d" type="names" default="` +
						strings.Repeat("p:a p:b ", pairs) + `"/>`
			},
		},
	} {
		t.Run(shape.name, func(t *testing.T) {
			requireCompileTimeIndependentOfNamespaceLength(t, long, func(namespace string) []source.Source {
				declarations, body := shape.schema(namespace)
				return []source.Source{source.Bytes("schema.xsd", []byte(
					`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" `+declarations+`>`+body+`</xs:schema>`))}
			})
		})
	}
}

func TestDeclaringIdentityConstraintsChargesTheirNamespaceNameBeforeReadingIt(t *testing.T) {
	const (
		constraints       = 50_000
		short, long       = 16, 1 << 20
		factor, allowance = 3, 300 * time.Millisecond
	)
	for _, shape := range []struct {
		name       string
		constraint string
	}{
		{"unique constraints of one element", `<xs:unique name="u%d"><xs:selector xpath="a"/><xs:field xpath="@id"/></xs:unique>`},
		{"keyrefs of one element", `<xs:keyref name="r%d" refer="t:k"><xs:selector xpath="a"/><xs:field xpath="@id"/></xs:keyref>`},
	} {
		t.Run(shape.name, func(t *testing.T) {
			build := func(length int) []source.Source {
				namespace := "urn:" + strings.Repeat("n", length-4)
				var b strings.Builder
				b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="` + namespace + `" targetNamespace="` + namespace + `"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="a" maxOccurs="unbounded"><xs:complexType><xs:attribute name="id"/></xs:complexType></xs:element></xs:sequence></xs:complexType><xs:key name="k"><xs:selector xpath="a"/><xs:field xpath="@id"/></xs:key>`)
				for i := range constraints {
					fmt.Fprintf(&b, shape.constraint, i)
				}
				b.WriteString("</xs:element></xs:schema>")
				return []source.Source{source.Bytes("schema.xsd", []byte(b.String()))}
			}
			withShort := compileTime(t, func() []source.Source { return build(short) })
			sources := build(long)
			start := time.Now()
			_, err := schema.Compile(schema.Options{}, sources)
			withLong := time.Since(start)
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit || !strings.Contains(diagnostic.Message(), "MaxSchemaDependencySteps") {
				t.Fatalf("Compile of %d constraints in a %d-byte namespace: error = %v, want %s naming MaxSchemaDependencySteps", constraints, long, err, xsderrors.CodeSchemaLimit)
			}
			if withLong > factor*withShort+allowance {
				t.Fatalf("%d constraints in a %d-byte namespace were refused after %v, and compile in %v in a %d-byte one, want at most %d times as long plus %v",
					constraints, long, withLong, withShort, short, factor, allowance)
			}
			t.Logf("%d-byte name: %v, %d-byte name: %v", short, withShort, long, withLong)
		})
	}
}

// chameleonSources returns includers documents, each with a target namespace
// of its own that has the length of namespace and differs from the others in
// its last bytes, which all include the targetless document chameleon, with
// the further targetless documents it includes.
func chameleonSources(namespace string, includers int, chameleon string, included map[string]string) []source.Source {
	const xs = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"`
	target := func(i int) string { return namespace[:len(namespace)-3] + fmt.Sprintf("%03d", i) }
	var main strings.Builder
	main.WriteString(xs + ` targetNamespace="` + target(0) + `"><xs:include schemaLocation="chameleon.xsd"/>`)
	sources := []source.Source{source.Bytes("chameleon.xsd", []byte(chameleon))}
	for i := 1; i < includers; i++ {
		name := fmt.Sprintf("includer%d.xsd", i)
		main.WriteString(`<xs:import namespace="` + target(i) + `" schemaLocation="` + name + `"/>`)
		sources = append(sources, source.Bytes(name, []byte(xs+` targetNamespace="`+target(i)+`"><xs:include schemaLocation="chameleon.xsd"/></xs:schema>`)))
	}
	main.WriteString("</xs:schema>")
	for name, document := range included {
		sources = append(sources, source.Bytes(name, []byte(document)))
	}
	return append(sources, source.Bytes("main.xsd", []byte(main.String())))
}

func TestCompilingAChameleonDocumentDoesNotReadTheNamespacesItIsIncludedIn(t *testing.T) {
	const xs = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"`
	t.Run("local declarations of a document included in two namespaces", func(t *testing.T) {
		const locals = 1_500
		var chameleon strings.Builder
		chameleon.WriteString(xs + `><xs:complexType name="c"><xs:sequence>`)
		for i := range locals {
			fmt.Fprintf(&chameleon, `<xs:element name="e%d"><xs:complexType><xs:sequence><xs:element name="leaf" type="xs:string"/></xs:sequence></xs:complexType></xs:element>`, i)
		}
		chameleon.WriteString(`</xs:sequence></xs:complexType></xs:schema>`)
		requireCompileTimeIndependentOfNamespaceLength(t, 1<<20, func(namespace string) []source.Source {
			return chameleonSources(namespace, 2, chameleon.String(), nil)
		})
	})
	t.Run("includes that reach one document from thirty namespaces", func(t *testing.T) {
		const includes = 6_000
		chameleon := xs + ">" + strings.Repeat(`<xs:include schemaLocation="inner.xsd"/>`, includes) + "</xs:schema>"
		requireCompileTimeIndependentOfNamespaceLength(t, 256<<10, func(namespace string) []source.Source {
			return chameleonSources(namespace, 30, chameleon, map[string]string{"inner.xsd": xs + `><xs:attribute name="a" type="xs:string"/></xs:schema>`})
		})
	})
}

func TestRestrictingASubstitutionHeadDoesNotReadTheNamespacesOfItsMembers(t *testing.T) {
	const (
		members, restrictions = 150, 300
		xs                    = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" elementFormDefault="qualified"`
	)
	// The namespace of the head sorts after that of its members, so placing
	// the head among them by name compares it with every one.
	requireCompileTimeIndependentOfNamespaceLength(t, 1<<20, func(namespace string) []source.Source {
		headNamespace, memberNamespace := namespace[:len(namespace)-1]+"z", namespace[:len(namespace)-1]+"a"
		var head, member strings.Builder
		member.WriteString(xs + ` xmlns:h="` + headNamespace + `" targetNamespace="` + memberNamespace + `"><xs:import namespace="` + headNamespace + `" schemaLocation="head.xsd"/>`)
		for i := range members {
			fmt.Fprintf(&member, `<xs:element name="m%d" substitutionGroup="h:head"/>`, i)
		}
		member.WriteString("</xs:schema>")
		head.WriteString(xs + ` xmlns:h="` + headNamespace + `" targetNamespace="` + headNamespace + `"><xs:element name="head" type="xs:anyType"/>` +
			`<xs:complexType name="base"><xs:sequence><xs:element ref="h:head" minOccurs="0" maxOccurs="unbounded"/></xs:sequence></xs:complexType>`)
		for i := range restrictions {
			fmt.Fprintf(&head, `<xs:complexType name="d%d"><xs:complexContent><xs:restriction base="h:base"><xs:sequence><xs:element ref="h:head" minOccurs="0" maxOccurs="%d"/></xs:sequence></xs:restriction></xs:complexContent></xs:complexType>`, i, i+1)
		}
		head.WriteString("</xs:schema>")
		return []source.Source{source.Bytes("head.xsd", []byte(head.String())), source.Bytes("member.xsd", []byte(member.String()))}
	})
}

func TestRankingSubstitutionMembersDoesNotReadTheirNamespaceNamesForEachHead(t *testing.T) {
	const (
		heads = 3_600
		long  = 256 << 10
		xs    = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" elementFormDefault="qualified"`
	)
	// Every head has one member, in a namespace that sorts before its own
	// and differs from it in the last byte, so ordering the members and
	// placing each head among them by name reads both names to their end.
	// Each member looks its head up by the name of its namespace, which the
	// compiler charges, and the declarations of both namespaces are sorted
	// by name once. The control names every head from a content model
	// instead, so it makes those reads and builds no substitution table: an
	// order by rank takes the time of the control, and one by name about
	// 1.8 times that under the race detector and more without it.
	sources := func(member, references string) []source.Source {
		namespace := "urn:" + strings.Repeat("n", long-4)
		headNamespace, memberNamespace := namespace[:len(namespace)-1]+"z", namespace[:len(namespace)-1]+"a"
		var headDocument, memberDocument strings.Builder
		memberDocument.WriteString(xs + ` xmlns:h="` + headNamespace + `" targetNamespace="` + memberNamespace + `"><xs:import namespace="` + headNamespace + `" schemaLocation="head.xsd"/>`)
		headDocument.WriteString(xs + ` targetNamespace="` + headNamespace + `">`)
		for i := range heads {
			fmt.Fprintf(&headDocument, `<xs:element name="h%d"/>`, i)
			fmt.Fprintf(&memberDocument, member, i)
		}
		if references != "" {
			memberDocument.WriteString(`<xs:complexType name="references"><xs:sequence>`)
			for i := range heads {
				fmt.Fprintf(&memberDocument, references, i)
			}
			memberDocument.WriteString(`</xs:sequence></xs:complexType>`)
		}
		memberDocument.WriteString("</xs:schema>")
		headDocument.WriteString("</xs:schema>")
		return []source.Source{source.Bytes("head.xsd", []byte(headDocument.String())), source.Bytes("member.xsd", []byte(memberDocument.String()))}
	}
	requireCompileTimeWithinControl(t,
		func() []source.Source { return sources(`<xs:element name="m%[1]d" substitutionGroup="h:h%[1]d"/>`, "") },
		func() []source.Source { return sources(`<xs:element name="m%d"/>`, `<xs:element ref="h:h%d"/>`) },
	)
}
