package schema_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

const benchmarkSchema = `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="rows">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="row" maxOccurs="unbounded">
          <xs:complexType>
            <xs:sequence>
              <xs:element name="id" type="xs:int"/>
              <xs:element name="name" type="xs:string"/>
              <xs:element name="amount">
                <xs:simpleType>
                  <xs:restriction base="xs:decimal">
                    <xs:minInclusive value="0"/>
                    <xs:maxInclusive value="999999"/>
                  </xs:restriction>
                </xs:simpleType>
              </xs:element>
            </xs:sequence>
            <xs:attribute name="code" use="required">
              <xs:simpleType>
                <xs:restriction base="xs:string">
                  <xs:pattern value="[A-Z]{2}\d{4}"/>
                </xs:restriction>
              </xs:simpleType>
            </xs:attribute>
          </xs:complexType>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`

func BenchmarkCompileSmallSchema(b *testing.B) {
	for b.Loop() {
		if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(benchmarkSchema))}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileIncludeGraph(b *testing.B) {
	const (
		depth = 3
		width = 4
	)
	src, totalBytes := includeGraphSource(depth, width)
	b.SetBytes(totalBytes)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := schema.Compile(schema.Options{}, []source.Source{src}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileChameleonTargetFanout(b *testing.B) {
	for _, targetCount := range []int{1, 8, 32} {
		b.Run(fmt.Sprintf("targets_%d", targetCount), func(b *testing.B) {
			sources, totalBytes := chameleonTargetFanoutSources(targetCount)
			b.SetBytes(totalBytes)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := schema.Compile(schema.Options{}, slices.Clone(sources)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func chameleonTargetFanoutSources(targetCount int) ([]source.Source, int64) {
	const common = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf.xsd"/><xs:element name="common" type="xs:string"/></xs:schema>`
	const leaf = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="leaf" type="xs:string"/></xs:schema>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		switch location {
		case "common.xsd":
			return source.Bytes("common.xsd", []byte(common)), nil
		case "leaf.xsd":
			return source.Bytes("leaf.xsd", []byte(leaf)), nil
		default:
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}
	})
	sources := make([]source.Source, targetCount)
	totalBytes := int64(len(common) + len(leaf))
	for i := range sources {
		target := fmt.Sprintf("urn:target:%d", i)
		xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="` + target + `"><xs:include schemaLocation="common.xsd"/></xs:schema>`
		sources[i] = source.Bytes(fmt.Sprintf("root-%d.xsd", i), []byte(xsdText)).WithResolver(resolver)
		totalBytes += int64(len(xsdText))
	}
	return sources, totalBytes
}

func BenchmarkCompileSchemaText(b *testing.B) {
	xsdText := largeSchemaWithText(256 << 10)
	b.SetBytes(int64(len(xsdText)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))}); err != nil {
			b.Fatal(err)
		}
	}
}

func includeGraphSource(depth, width int) (source.Source, int64) {
	type graphNode struct {
		children []int
		level    int
	}
	nodes := []graphNode{{}}
	levelStart := 0
	levelEnd := 1
	for level := range depth {
		for i := levelStart; i < levelEnd; i++ {
			for range width {
				child := len(nodes)
				nodes[i].children = append(nodes[i].children, child)
				nodes = append(nodes, graphNode{level: level + 1})
			}
		}
		levelStart, levelEnd = levelEnd, len(nodes)
	}

	sources := make(map[string]source.Source, len(nodes))
	var totalBytes int64
	for i, node := range nodes {
		var xsdText strings.Builder
		xsdText.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
		for _, child := range node.children {
			fmt.Fprintf(&xsdText, `<xs:include schemaLocation="node-%d.xsd"/>`, child)
		}
		fmt.Fprintf(&xsdText, `<xs:simpleType name="T%d"><xs:restriction base="xs:string"/></xs:simpleType>`, i)
		if node.level == 0 {
			xsdText.WriteString(`<xs:element name="root" type="T0"/>`)
		}
		xsdText.WriteString(`</xs:schema>`)
		data := []byte(xsdText.String())
		totalBytes += int64(len(data))
		name := fmt.Sprintf("node-%d.xsd", i)
		sources[name] = source.Bytes(name, data)
	}
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		src, ok := sources[location]
		if !ok {
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}
		return src, nil
	})
	return sources["node-0.xsd"].WithResolver(resolver), totalBytes
}

func BenchmarkCompileCountedChoiceDFA(b *testing.B) {
	tests := []struct {
		name      string
		branches  int
		maxOccurs int
	}{
		{name: "small", branches: 4, maxOccurs: 4},
		{name: "medium", branches: 8, maxOccurs: 8},
		{name: "large", branches: 12, maxOccurs: 12},
	}
	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			xsdText := countedChoiceDFASchema(tt.branches, tt.maxOccurs)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkCompileSubstitutionGroups(b *testing.B) {
	const (
		headCount      = 20
		membersPerHead = 10
	)
	var xsdText strings.Builder
	xsdText.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	for head := range headCount {
		fmt.Fprintf(&xsdText, `<xs:element name="head%d" type="xs:string"/>`, head)
		for member := range membersPerHead {
			fmt.Fprintf(&xsdText, `<xs:element name="member%d_%d" substitutionGroup="head%d" type="xs:string"/>`, head, member, head)
		}
	}
	xsdText.WriteString(`</xs:schema>`)
	data := []byte(xsdText.String())
	b.ReportAllocs()
	for b.Loop() {
		if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", data)}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileAttributeGroupFanout(b *testing.B) {
	for _, refs := range []int{1, 10, 100, 1000} {
		b.Run(fmt.Sprintf("refs_%d", refs), func(b *testing.B) {
			xsdText := attributeGroupFanoutSchema(refs)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkCompileRegexCategoryEscapes(b *testing.B) {
	xsdText := regexCategoryEscapesSchema(100)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))}); err != nil {
			b.Fatal(err)
		}
	}
}

func largeSchemaWithText(n int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test"><xs:annotation><xs:documentation>`)
	b.WriteString(strings.Repeat("x", n))
	b.WriteString(`</xs:documentation></xs:annotation><xs:element name="root" type="xs:string"/></xs:schema>`)
	return b.String()
}

func identityFieldsBenchmarkSchema(fields int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="rows"><xs:complexType><xs:sequence><xs:element name="row" maxOccurs="unbounded"><xs:complexType>`)
	for i := range fields {
		fmt.Fprintf(&b, `<xs:attribute name="k%d" type="xs:string" use="required"/>`, i)
	}
	b.WriteString(`</xs:complexType></xs:element></xs:sequence></xs:complexType><xs:key name="rowKey"><xs:selector xpath="row"/>`)
	for i := range fields {
		fmt.Fprintf(&b, `<xs:field xpath="@k%d"/>`, i)
	}
	b.WriteString(`</xs:key></xs:element></xs:schema>`)
	return b.String()
}

func identityFieldsBenchmarkDoc(fields, rows int) string {
	var b strings.Builder
	b.WriteString("<rows>")
	for row := range rows {
		b.WriteString(`<row`)
		for field := range fields {
			fmt.Fprintf(&b, ` k%d="v%d-%d"`, field, row, field)
		}
		b.WriteString(`/>`)
	}
	b.WriteString("</rows>")
	return b.String()
}

func countedChoiceDFASchema(branches, maxOccurs int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:choice minOccurs="0" maxOccurs="%d">`, maxOccurs)
	for i := range branches {
		fmt.Fprintf(&b, `<xs:element name="e%d" type="xs:string"/>`, i)
	}
	b.WriteString(`</xs:choice></xs:complexType></xs:element></xs:schema>`)
	return b.String()
}

func attributeGroupFanoutSchema(refs int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	b.WriteString(`<xs:attributeGroup name="common"><xs:attribute name="code" type="xs:string"/></xs:attributeGroup>`)
	for i := range refs {
		fmt.Fprintf(&b, `<xs:complexType name="T%d"><xs:attributeGroup ref="common"/></xs:complexType>`, i)
		fmt.Fprintf(&b, `<xs:element name="e%d" type="T%d"/>`, i, i)
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

func regexCategoryEscapesSchema(types int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	for i := range types {
		fmt.Fprintf(&b, `<xs:simpleType name="T%d"><xs:restriction base="xs:string"><xs:pattern value="\p{Lu}"/></xs:restriction></xs:simpleType>`, i)
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

// BenchmarkCompileDeepSimpleTypeChain guards compile cost on long derivation
// chains: publication indexes must remain linear rather than flattening every
// type's complete ancestry.
func BenchmarkCompileDeepSimpleTypeChain(b *testing.B) {
	var sb strings.Builder
	sb.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	sb.WriteString(`<xs:simpleType name="t0"><xs:restriction base="xs:int"/></xs:simpleType>`)
	for i := 1; i < 1000; i++ {
		fmt.Fprintf(&sb, `<xs:simpleType name="t%d"><xs:restriction base="t%d"/></xs:simpleType>`, i, i-1)
	}
	sb.WriteString(`<xs:element name="root" type="t999"/></xs:schema>`)
	xsdText := []byte(sb.String())
	b.ReportAllocs()
	for b.Loop() {
		if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("chain.xsd", xsdText)}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileRepeatedNestedUnionMembers(b *testing.B) {
	const depth = 256
	var sb strings.Builder
	sb.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	sb.WriteString(`<xs:simpleType name="u0"><xs:union memberTypes="xs:int"/></xs:simpleType>`)
	for i := 1; i < depth; i++ {
		fmt.Fprintf(&sb, `<xs:simpleType name="u%d"><xs:union memberTypes="u%d u%d"/></xs:simpleType>`, i, i-1, i-1)
	}
	fmt.Fprintf(&sb, `<xs:element name="root" type="u%d"/></xs:schema>`, depth-1)
	xsdText := []byte(sb.String())
	b.ReportAllocs()
	for b.Loop() {
		if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("nested-unions.xsd", xsdText)}); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkCompileUnionMemberSets compiles 200 unions whose member sets are
// one set, one nested union and a builtin, 200 sets of members no other union
// names, 200 sets that overlap without being equal, one member that a union
// names 10,000 times, and a chain in which each union names the next, so
// every union is compiling when the last one starts.
func BenchmarkCompileUnionMemberSets(b *testing.B) {
	const unions, members = 200, 50
	memberTypes := func(first, count int) string {
		names := make([]string, count)
		for i := range names {
			names[i] = fmt.Sprintf("m%d", first+i)
		}
		return strings.Join(names, " ")
	}
	for _, shape := range []struct {
		name    string
		types   int
		prelude string
		union   func(i int) string
	}{
		{name: "identical", types: members, union: func(int) string { return memberTypes(0, members) }},
		{name: "nested", types: 1_000, prelude: `<xs:simpleType name="a"><xs:union memberTypes="` + memberTypes(0, 1_000) + `"/></xs:simpleType>`, union: func(int) string { return "a xs:int" }},
		{name: "disjoint", types: unions * members, union: func(i int) string { return memberTypes(i*members, members) }},
		{name: "overlapping", types: unions + members, union: func(i int) string { return memberTypes(i, members) }},
		{name: "repeated", types: 1, union: func(i int) string {
			if i != 0 {
				return "m0"
			}
			return strings.TrimSuffix(strings.Repeat("m0 ", 10_000), " ")
		}},
		{name: "chained", types: unions, union: func(i int) string {
			if i == unions-1 {
				return memberTypes(i, 1)
			}
			return fmt.Sprintf("m%d u%d", i, i+1)
		}},
	} {
		b.Run(shape.name, func(b *testing.B) {
			var sb strings.Builder
			sb.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
			for i := range shape.types {
				fmt.Fprintf(&sb, `<xs:simpleType name="m%d"><xs:restriction base="xs:string"/></xs:simpleType>`, i)
			}
			sb.WriteString(shape.prelude)
			for i := range unions {
				fmt.Fprintf(&sb, `<xs:simpleType name="u%d"><xs:union memberTypes="%s"/></xs:simpleType>`, i, shape.union(i))
			}
			sb.WriteString(`<xs:element name="root" type="u0"/></xs:schema>`)
			xsdText := []byte(sb.String())
			b.ReportAllocs()
			for b.Loop() {
				if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("union-member-sets.xsd", xsdText)}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkCompileOpaqueAnnotationPayload(b *testing.B) {
	var sb strings.Builder
	sb.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:annotation><xs:appinfo>`)
	for i := range 1_000 {
		fmt.Fprintf(&sb, `<meta index="%d"><nested>payload</nested></meta>`, i)
	}
	sb.WriteString(`</xs:appinfo></xs:annotation><xs:element name="root"/></xs:schema>`)
	xsdText := []byte(sb.String())
	b.ReportAllocs()
	for b.Loop() {
		if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("annotation.xsd", xsdText)}); err != nil {
			b.Fatal(err)
		}
	}
}

const slotSchemaHeader = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:slots" targetNamespace="urn:slots" elementFormDefault="qualified" attributeFormDefault="unqualified">`

const slotRootOpen = `<t:r xmlns:t="urn:slots"`

type slotOpponent struct{ name, document string }

type slotFixture struct {
	name, schema, document string
	accepted               []string
	opponents              []slotOpponent
}

type slotUseMode uint8

const (
	slotOptional slotUseMode = iota
	slotRequired
)

func slotAttributes(useMode slotUseMode) string {
	var out strings.Builder
	for i := range 128 {
		mode := ""
		if useMode == slotRequired {
			mode = ` use="required"`
		}
		fmt.Fprintf(&out, `<xs:attribute name="a%d" type="xs:string"%s/>`, i, mode)
	}
	return out.String()
}

func slotDocumentAttributes(omit int) string {
	var out strings.Builder
	for i := range 128 {
		if i != omit {
			fmt.Fprintf(&out, ` a%d="v%d"`, i, i)
		}
	}
	return out.String()
}

func attributeSlotFixtures() []slotFixture {
	wrap := func(content string) string { return slotSchemaHeader + content + `</xs:schema>` }
	element := func(attributes string) string {
		return wrap(`<xs:element name="r"><xs:complexType>` + attributes + `</xs:complexType></xs:element>`)
	}
	all := slotDocumentAttributes(-1)
	fixtures := []slotFixture{
		{name: "None", schema: element(""), document: slotRootOpen + `/>`, opponents: []slotOpponent{{"unknown", slotRootOpen + ` extra="x"/>`}}},
		{name: "OneRequired", schema: element(`<xs:attribute name="a0" type="xs:string" use="required"/>`), document: slotRootOpen + ` a0="v0"/>`, opponents: []slotOpponent{{"missing", slotRootOpen + `/>`}}},
		{name: "ManyOptional128", schema: element(slotAttributes(slotOptional)), document: slotRootOpen + all + `/>`, accepted: []string{slotRootOpen + `/>`}, opponents: []slotOpponent{{"unknown128", slotRootOpen + all + ` a128="extra"/>`}}},
		{name: "Required128", schema: element(slotAttributes(slotRequired)), document: slotRootOpen + all + `/>`, opponents: []slotOpponent{{"missing64", slotRootOpen + slotDocumentAttributes(64) + `/>`}, {"missing127", slotRootOpen + slotDocumentAttributes(127) + `/>`}}},
	}
	var constrained strings.Builder
	for i := range 128 {
		facet, literal := "default", fmt.Sprintf("d%d", i)
		if i%2 != 0 {
			facet, literal = "fixed", fmt.Sprintf("f%d", i)
		}
		if i == 0 {
			literal = ""
		}
		fmt.Fprintf(&constrained, `<xs:attribute name="a%d" type="xs:string" %s="%s"/>`, i, facet, literal)
	}
	constraintSchema := wrap(`<xs:element name="r"><xs:complexType><xs:sequence><xs:element name="row" maxOccurs="2"><xs:complexType>` + constrained.String() + `</xs:complexType></xs:element></xs:sequence></xs:complexType><xs:key name="defaultsAreValues"><xs:selector xpath="t:row"/><xs:field xpath="@a0"/></xs:key></xs:element>`)
	fixtures = append(fixtures, slotFixture{name: "Constraints128", schema: constraintSchema, document: slotRootOpen + `><t:row/></t:r>`, accepted: []string{slotRootOpen + `><t:row/><t:row a0="other"/></t:r>`}, opponents: []slotOpponent{{"duplicateDefault", slotRootOpen + `><t:row/><t:row/></t:r>`}, {"fixedMismatch", slotRootOpen + `><t:row a1="wrong"/></t:r>`}}})
	nested := wrap(`<xs:attributeGroup name="G0"><xs:attribute name="a0" type="xs:string" use="required"/><xs:attribute name="a1" type="xs:string" default="d1"/></xs:attributeGroup><xs:attributeGroup name="G1"><xs:attributeGroup ref="t:G0"/><xs:attribute name="a2" type="xs:string" use="required"/></xs:attributeGroup><xs:attributeGroup name="G2"><xs:attributeGroup ref="t:G1"/><xs:attribute name="a3" type="xs:string"/></xs:attributeGroup><xs:complexType name="B"><xs:attributeGroup ref="t:G2"/><xs:attribute name="gone" type="xs:string"/></xs:complexType><xs:complexType name="R"><xs:complexContent><xs:restriction base="t:B"><xs:attributeGroup ref="t:G2"/><xs:attribute name="gone" use="prohibited"/></xs:restriction></xs:complexContent></xs:complexType><xs:element name="r" type="t:R"/>`)
	fixtures = append(fixtures, slotFixture{name: "NestedRestriction", schema: nested, document: slotRootOpen + ` a0="v0" a2="v2"/>`, opponents: []slotOpponent{{"missing0", slotRootOpen + ` a2="v2"/>`}, {"missing2", slotRootOpen + ` a0="v0"/>`}, {"prohibited", slotRootOpen + ` a0="v0" a2="v2" gone="x"/>`}}})
	var reuse strings.Builder
	reuse.WriteString(`<xs:attributeGroup name="G">` + slotAttributes(slotRequired) + `</xs:attributeGroup>`)
	for i := range 32 {
		fmt.Fprintf(&reuse, `<xs:element name="e%d"><xs:complexType><xs:attributeGroup ref="t:G"/></xs:complexType></xs:element>`, i)
	}
	reuse.WriteString(`<xs:element name="r"><xs:complexType><xs:choice maxOccurs="unbounded">`)
	for i := range 32 {
		fmt.Fprintf(&reuse, `<xs:element ref="t:e%d"/>`, i)
	}
	reuse.WriteString(`</xs:choice></xs:complexType></xs:element>`)
	fixtures = append(fixtures, slotFixture{name: "SoleGroupReuse128", schema: wrap(reuse.String()), document: slotRootOpen + `><t:e0` + all + `/><t:e31` + all + `/></t:r>`, opponents: []slotOpponent{{"missing127", slotRootOpen + `><t:e31` + slotDocumentAttributes(127) + `/></t:r>`}}})
	return fixtures
}

func checkAttributeSlotFixture(tb testing.TB, fixture slotFixture) *validate.Session {
	tb.Helper()
	if len(fixture.schema) > 96<<10 || len(fixture.document) > 32<<10 {
		tb.Fatal("fixture byte bound")
	}
	rt, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("attribute-slots.xsd", []byte(fixture.schema))})
	if err != nil || rt == nil {
		tb.Fatalf("%s compile schema nil=%t error=%v", fixture.name, rt == nil, err)
	}
	session, sessionErr := validate.NewSessionPool(rt).NewSession(validate.Options{})
	if sessionErr != nil {
		tb.Fatal(sessionErr)
	}
	valid := append([]string{fixture.document}, fixture.accepted...)
	for _, document := range valid {
		if len(document) > 32<<10 {
			tb.Fatal("document byte bound")
		}
		if validationErr := session.Validate(strings.NewReader(document)); validationErr != nil {
			tb.Fatalf("%s accepted document: %v", fixture.name, validationErr)
		}
	}
	for _, opponent := range fixture.opponents {
		if len(opponent.document) > 32<<10 {
			tb.Fatal("opponent byte bound")
		}
		validationErr := session.Validate(strings.NewReader(opponent.document))
		if validationErr == nil || !xsderrors.IsConclusiveValidation(validationErr) {
			tb.Fatalf("%s/%s requires rejection: %v", fixture.name, opponent.name, validationErr)
		}
		failures := xsderrors.Flatten(validationErr)
		if len(failures) == 0 {
			tb.Fatal("missing structured diagnostics")
		}
		for _, failure := range failures {
			diagnostic, ok := errors.AsType[*xsderrors.Error](failure)
			if !ok || diagnostic.Category() != xsderrors.CategoryValidation || diagnostic.Code() == "" {
				tb.Fatalf("%s/%s diagnostic=%v", fixture.name, opponent.name, failure)
			}
			wantCode := xsderrors.CodeValidationAttribute
			if fixture.name == "Constraints128" && opponent.name == "duplicateDefault" {
				wantCode = xsderrors.CodeValidationIdentity
			}
			if diagnostic.Code() != wantCode {
				tb.Fatalf("%s/%s diagnostic code = %s, want %s", fixture.name, opponent.name, diagnostic.Code(), wantCode)
			}
		}
		if recoveryErr := session.Validate(strings.NewReader(fixture.document)); recoveryErr != nil {
			tb.Fatalf("same-session %s recovery: %v", fixture.name, recoveryErr)
		}
	}
	return session
}

func BenchmarkCompileAttributeSlots(b *testing.B) {
	for _, fixture := range attributeSlotFixtures() {
		b.Run(fixture.name, func(b *testing.B) {
			checkAttributeSlotFixture(b, fixture)
			src := []byte(fixture.schema)
			b.ReportAllocs()
			for b.Loop() {
				rt, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("attribute-slots.xsd", src)})
				if err != nil || rt == nil {
					b.Fatalf("compile schema nil=%t error=%v", rt == nil, err)
				}
			}
		})
	}
}

const simpleContentProjectionSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:p">
<xs:complexType name="Amount"><xs:simpleContent><xs:extension base="xs:decimal"><xs:attribute name="tag" type="xs:string" use="required"/></xs:extension></xs:simpleContent></xs:complexType>
<xs:complexType name="LimitedAmount"><xs:simpleContent><xs:restriction base="Amount"><xs:minInclusive value="0"/><xs:maxInclusive value="10"/><xs:attribute name="tag" type="xs:string" use="required"/></xs:restriction></xs:simpleContent></xs:complexType>
<xs:complexType name="QNameText"><xs:simpleContent><xs:extension base="xs:QName"><xs:attribute name="tag" type="xs:string"/></xs:extension></xs:simpleContent></xs:complexType>
<xs:element name="r"><xs:complexType><xs:sequence maxOccurs="128"><xs:element name="amount" type="Amount"/><xs:element name="limited" type="LimitedAmount"/><xs:element name="q" type="QNameText" fixed="p:Thing"/></xs:sequence></xs:complexType></xs:element>
</xs:schema>`
