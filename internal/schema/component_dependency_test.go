package schema

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestComponentDependencyWorkBoundsAcyclicChains(t *testing.T) {
	t.Parallel()

	for _, kind := range []string{"simple", "union", "complex", "model-group", "attribute-group"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			schema := componentChainSchema(kind, 32)
			if _, err := Compile(Options{}, []source.Source{source.Bytes(kind+".xsd", []byte(schema))}); err != nil {
				t.Fatalf("Compile(default) error = %v", err)
			}
			_, err := Compile(
				Options{MaxSchemaDependencySteps: 8},
				[]source.Source{source.Bytes(kind+".xsd", []byte(schema))},
			)
			expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
		})
	}
}

// documentedComponentDependencyDepth and componentDependencyDepthMessage are
// the fixed bound and its diagnostic as docs/RESOURCE_LIMITS.md states them.
const (
	documentedComponentDependencyDepth = 1024
	componentDependencyDepthMessage    = "schema component dependency depth exceeds the fixed limit of 1024"
)

func TestComponentDependencyDepthRejectsDeepAcyclicChains(t *testing.T) {
	t.Parallel()

	orders := []struct {
		name  string
		order dependencyChainOrder
	}{
		{name: "referrer names sort first", order: referrerNamesSortFirst},
		{name: "base names sort first", order: baseNamesSortFirst},
	}
	for _, kind := range []string{"restriction", "list", "restriction of list", "union", "complex type", "model group", "attribute group"} {
		for _, order := range orders {
			t.Run(kind+"/"+order.name, func(t *testing.T) {
				t.Parallel()
				expectComponentDependencyDepthBound(t, func(components int) string {
					return dependencyChainSchema(kind, components, order.order)
				})
			})
		}
	}
}

func TestComponentDependencyDepthCountsChainsAcrossComponentKinds(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		schema func(components int) string
	}{
		{
			name: "attribute group, attribute declaration, simple types",
			schema: func(components int) string {
				return schemaOf(func(b *strings.Builder) {
					typ := writeSimpleChain(b, components-2)
					fmt.Fprintf(b, `<xs:attribute name="a" type="%s"/>`, typ)
					b.WriteString(`<xs:attributeGroup name="G"><xs:attribute ref="a"/></xs:attributeGroup>`)
				})
			},
		},
		{
			name: "complex type, model group, local element, simple types",
			schema: func(components int) string {
				return schemaOf(func(b *strings.Builder) {
					typ := writeSimpleChain(b, components-3)
					fmt.Fprintf(b, `<xs:complexType name="C"><xs:sequence><xs:element name="e" type="%s"/></xs:sequence></xs:complexType>`, typ)
				})
			},
		},
		{
			name: "nested model groups, element declaration a shallower group compiled first, simple types",
			schema: func(components int) string {
				return schemaOf(func(b *strings.Builder) {
					writeGroupsSharingElement(b, components-3, "A", "B")
				})
			},
		},
		{
			name: "nested model groups, element declaration a shallower group compiles later, simple types",
			schema: func(components int) string {
				return schemaOf(func(b *strings.Builder) {
					writeGroupsSharingElement(b, components-3, "B", "A")
				})
			},
		},
		{
			name: "local complex type, attribute groups",
			schema: func(components int) string {
				return schemaOf(func(b *strings.Builder) {
					b.WriteString(dependencyChainComponents("attribute group", components-1, referrerNamesSortFirst))
					b.WriteString(`<xs:element name="root"><xs:complexType><xs:attributeGroup ref="N0000"/></xs:complexType></xs:element>`)
				})
			},
		},
		{
			name: "local complex type, model groups",
			schema: func(components int) string {
				return schemaOf(func(b *strings.Builder) {
					b.WriteString(dependencyChainComponents("model group", components-1, referrerNamesSortFirst))
					b.WriteString(`<xs:element name="root"><xs:complexType><xs:group ref="N0000"/></xs:complexType></xs:element>`)
				})
			},
		},
		{
			name: "complex type restriction, base complex type, model groups of the base",
			schema: func(components int) string {
				return schemaOf(func(b *strings.Builder) {
					writeModelGroupChain(b, "B", components-2)
					writeModelGroupChain(b, "D", 1)
					writeRestrictionOfGroupContent(b)
				})
			},
		},
		{
			name: "complex type restriction, model groups of the restriction",
			schema: func(components int) string {
				return schemaOf(func(b *strings.Builder) {
					writeModelGroupChain(b, "B", 1)
					writeModelGroupChain(b, "D", components-1)
					writeRestrictionOfGroupContent(b)
				})
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			expectComponentDependencyDepthBound(t, test.schema)
		})
	}
}

func TestValueDependencyDepthLimitReportsTheComponentDepthDiagnostic(t *testing.T) {
	t.Parallel()

	err := schemaValueError(compileLimits{}, xsderrors.CodeSchemaFacet, "simple type", value.ErrDepthLimit)
	expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	if diagnostic, _ := errors.AsType[*xsderrors.Error](err); diagnostic.Message() != componentDependencyDepthMessage {
		t.Fatalf("message = %q, want %q", diagnostic.Message(), componentDependencyDepthMessage)
	}
}

// expectComponentDependencyDepthBound compiles schema with a dependency chain
// of the documented bound and of one component more.
func expectComponentDependencyDepthBound(t *testing.T, schema func(components int) string) {
	t.Helper()
	atLimit := source.Bytes("limit.xsd", []byte(schema(documentedComponentDependencyDepth)))
	if _, err := Compile(Options{}, []source.Source{atLimit}); err != nil {
		t.Fatalf("Compile() of a chain of %d components = %v, want nil", documentedComponentDependencyDepth, err)
	}
	over := source.Bytes("over.xsd", []byte(schema(documentedComponentDependencyDepth+1)))
	_, err := Compile(Options{}, []source.Source{over})
	expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	diagnostic, _ := errors.AsType[*xsderrors.Error](err)
	if diagnostic.Message() != componentDependencyDepthMessage {
		t.Fatalf("Compile() of a chain of %d components: message = %q, want %q", documentedComponentDependencyDepth+1, diagnostic.Message(), componentDependencyDepthMessage)
	}
	if diagnostic.Line() == 0 {
		t.Fatalf("Compile() of a chain of %d components = %v, want a source location", documentedComponentDependencyDepth+1, err)
	}
}

func schemaOf(write func(*strings.Builder)) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	write(&b)
	b.WriteString(`</xs:schema>`)
	return b.String()
}

// dependencyChainOrder is which end of a dependency chain N0000 names. Global
// components compile in name order.
type dependencyChainOrder int

const (
	referrerNamesSortFirst dependencyChainOrder = iota
	baseNamesSortFirst
)

// dependencyChainSchema declares count components of kind, each depending on
// the next and the last on nothing but a builtin, so the chain holds exactly
// count components.
func dependencyChainSchema(kind string, count int, order dependencyChainOrder) string {
	return schemaOf(func(b *strings.Builder) {
		b.WriteString(dependencyChainComponents(kind, count, order))
	})
}

func dependencyChainComponents(kind string, count int, order dependencyChainOrder) string {
	name := func(link int) string {
		if order == baseNamesSortFirst {
			link = count - 1 - link
		}
		return fmt.Sprintf("N%04d", link)
	}
	var b strings.Builder
	for link := range count {
		last := link+1 == count
		simpleBase := name(link + 1)
		if last {
			simpleBase = "xs:string"
		}
		switch kind {
		case "restriction":
			fmt.Fprintf(&b, `<xs:simpleType name="%s"><xs:restriction base="%s"/></xs:simpleType>`, name(link), simpleBase)
		case "list":
			if link == 0 {
				fmt.Fprintf(&b, `<xs:simpleType name="%s"><xs:list itemType="%s"/></xs:simpleType>`, name(link), simpleBase)
				continue
			}
			fmt.Fprintf(&b, `<xs:simpleType name="%s"><xs:restriction base="%s"/></xs:simpleType>`, name(link), simpleBase)
		case "restriction of list":
			if last {
				fmt.Fprintf(&b, `<xs:simpleType name="%s"><xs:list itemType="xs:string"/></xs:simpleType>`, name(link))
				continue
			}
			fmt.Fprintf(&b, `<xs:simpleType name="%s"><xs:restriction base="%s"/></xs:simpleType>`, name(link), simpleBase)
		case "union":
			fmt.Fprintf(&b, `<xs:simpleType name="%s"><xs:union memberTypes="%s"/></xs:simpleType>`, name(link), simpleBase)
		case "complex type":
			if last {
				fmt.Fprintf(&b, `<xs:complexType name="%s"/>`, name(link))
				continue
			}
			fmt.Fprintf(&b, `<xs:complexType name="%s"><xs:complexContent><xs:extension base="%s"/></xs:complexContent></xs:complexType>`, name(link), name(link+1))
		case "model group":
			if last {
				fmt.Fprintf(&b, `<xs:group name="%s"><xs:sequence/></xs:group>`, name(link))
				continue
			}
			fmt.Fprintf(&b, `<xs:group name="%s"><xs:sequence><xs:group ref="%s"/></xs:sequence></xs:group>`, name(link), name(link+1))
		case "attribute group":
			if last {
				fmt.Fprintf(&b, `<xs:attributeGroup name="%s"/>`, name(link))
				continue
			}
			fmt.Fprintf(&b, `<xs:attributeGroup name="%s"><xs:attributeGroup ref="%s"/></xs:attributeGroup>`, name(link), name(link+1))
		default:
			panic("unknown dependency chain kind")
		}
	}
	return b.String()
}

// writeSimpleChain declares a restriction chain of count simple types and
// returns the name of its first referrer, or xs:string for an empty chain.
func writeSimpleChain(b *strings.Builder, count int) string {
	if count == 0 {
		return "xs:string"
	}
	b.WriteString(dependencyChainComponents("restriction", count, referrerNamesSortFirst))
	return "N0000"
}

// writeModelGroupChain declares count model groups named prefix0000 onwards,
// each a sequence holding a reference to the next and the last an empty
// sequence.
func writeModelGroupChain(b *strings.Builder, prefix string, count int) {
	for link := range count {
		if link+1 == count {
			fmt.Fprintf(b, `<xs:group name="%s%04d"><xs:sequence/></xs:group>`, prefix, link)
			continue
		}
		fmt.Fprintf(b, `<xs:group name="%s%04d"><xs:sequence><xs:group ref="%s%04d"/></xs:sequence></xs:group>`, prefix, link, prefix, link+1)
	}
}

// writeRestrictionOfGroupContent declares a complex type whose content is the
// model group B0000 and a restriction of it whose content is the model group
// D0000, so restriction checking reads both groups to their last link.
func writeRestrictionOfGroupContent(b *strings.Builder) {
	b.WriteString(`<xs:complexType name="Base"><xs:group ref="B0000"/></xs:complexType>`)
	b.WriteString(`<xs:complexType name="Derived"><xs:complexContent><xs:restriction base="Base"><xs:group ref="D0000"/></xs:restriction></xs:complexContent></xs:complexType>`)
}

// writeGroupsSharingElement declares an element whose type heads a chain of
// simpleTypes simple types, the group shallow holding a reference to it in one
// sequence, and the group deep holding one in a sequence nested in another, so
// the longest chain is deep's: two model groups, the element declaration and
// the simple types.
func writeGroupsSharingElement(b *strings.Builder, simpleTypes int, shallow, deep string) {
	fmt.Fprintf(b, `<xs:element name="e" type="%s"/>`, writeSimpleChain(b, simpleTypes))
	fmt.Fprintf(b, `<xs:group name="%s"><xs:sequence><xs:element ref="e"/></xs:sequence></xs:group>`, shallow)
	fmt.Fprintf(b, `<xs:group name="%s"><xs:sequence><xs:sequence><xs:element ref="e"/></xs:sequence></xs:sequence></xs:group>`, deep)
}

func TestComponentCyclePrecedesDependencyLimit(t *testing.T) {
	t.Parallel()

	schema := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="T0"><xs:restriction base="T1"/></xs:simpleType>
  <xs:simpleType name="T1"><xs:restriction base="T0"/></xs:simpleType>
</xs:schema>`
	_, err := Compile(
		Options{MaxSchemaDependencySteps: 16},
		[]source.Source{source.Bytes("cycle.xsd", []byte(schema))},
	)
	expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaReference)
}

func TestSchemaGraphAndComponentsShareDependencyBudget(t *testing.T) {
	t.Parallel()

	child := []byte(componentChainSchema("simple", 3))
	budget := 1
	for ; budget <= 64; budget++ {
		if _, err := Compile(
			Options{MaxSchemaDependencySteps: budget},
			[]source.Source{source.Bytes("child.xsd", child)},
		); err == nil {
			break
		}
	}
	if budget > 64 {
		t.Fatal("component-only schema did not compile within calibration bound")
	}
	root := source.Bytes("root.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/></xs:schema>`)).WithResolver(
		source.Resolver(func(_, location string) (source.Source, error) {
			if location != "child.xsd" {
				return source.Source{}, xsderrors.ErrSchemaNotFound
			}
			return source.Bytes("child.xsd", child), nil
		}),
	)
	_, err := Compile(Options{MaxSchemaDependencySteps: budget}, []source.Source{root})
	expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
}

func componentChainSchema(kind string, count int) string {
	var schema strings.Builder
	schema.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	for index := range count {
		name := fmt.Sprintf("%s%04d", componentPrefix(kind), index)
		next := fmt.Sprintf("%s%04d", componentPrefix(kind), index+1)
		switch kind {
		case "simple":
			base := "xs:string"
			if index+1 < count {
				base = next
			}
			fmt.Fprintf(&schema, `<xs:simpleType name="%s"><xs:restriction base="%s"/></xs:simpleType>`, name, base)
		case "union":
			member := "xs:string"
			if index+1 < count {
				member = next
			}
			fmt.Fprintf(&schema, `<xs:simpleType name="%s"><xs:union memberTypes="%s"/></xs:simpleType>`, name, member)
		case "complex":
			if index+1 == count {
				fmt.Fprintf(&schema, `<xs:complexType name="%s"/>`, name)
				continue
			}
			fmt.Fprintf(&schema, `<xs:complexType name="%s"><xs:complexContent><xs:extension base="%s"/></xs:complexContent></xs:complexType>`, name, next)
		case "model-group":
			if index+1 == count {
				fmt.Fprintf(&schema, `<xs:group name="%s"><xs:sequence/></xs:group>`, name)
				continue
			}
			fmt.Fprintf(&schema, `<xs:group name="%s"><xs:sequence><xs:group ref="%s"/></xs:sequence></xs:group>`, name, next)
		case "attribute-group":
			if index+1 == count {
				fmt.Fprintf(&schema, `<xs:attributeGroup name="%s"><xs:attribute name="value" type="xs:string"/></xs:attributeGroup>`, name)
				continue
			}
			fmt.Fprintf(&schema, `<xs:attributeGroup name="%s"><xs:attributeGroup ref="%s"/></xs:attributeGroup>`, name, next)
		default:
			panic("unknown component chain kind")
		}
	}
	schema.WriteString(`</xs:schema>`)
	return schema.String()
}

func componentPrefix(kind string) string {
	switch kind {
	case "simple", "union":
		return "T"
	case "complex":
		return "C"
	case "model-group":
		return "G"
	case "attribute-group":
		return "A"
	default:
		panic("unknown component chain kind")
	}
}

func TestEachElementTypeReferenceCostsOneDependencyStep(t *testing.T) {
	t.Parallel()

	const elements = 16
	schema := func(typeAttribute string) string {
		var b strings.Builder
		b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="S"><xs:restriction base="xs:string"/></xs:simpleType>
  <xs:complexType name="C"/>`)
		for i := range elements {
			fmt.Fprintf(&b, `<xs:element name="e%d"%s/>`, i, typeAttribute)
		}
		b.WriteString(`</xs:schema>`)
		return b.String()
	}
	untyped := minimumDependencySteps(t, schema(""))
	for _, typeName := range []string{"xs:string", "S", "C"} {
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			typed := minimumDependencySteps(t, schema(` type="`+typeName+`"`))
			if typed-untyped != elements {
				t.Fatalf("minimum dependency steps for %d elements: untyped = %d, typed = %d, want typed = untyped + %d", elements, untyped, typed, elements)
			}
		})
	}
}

func minimumDependencySteps(t *testing.T, schema string) int {
	t.Helper()
	for budget := 1; budget <= 1024; budget++ {
		_, err := Compile(Options{MaxSchemaDependencySteps: budget}, []source.Source{source.Bytes("s.xsd", []byte(schema))})
		if err == nil {
			return budget
		}
		expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	}
	t.Fatal("schema did not compile within 1024 dependency steps")
	return 0
}
