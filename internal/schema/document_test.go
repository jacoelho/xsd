package schema

import (
	"encoding/xml"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestSchemaParseStateDiscardsSchemaTextAfterAdmission(t *testing.T) {
	t.Parallel()

	node := &schemaNode{}
	state := typedSchemaParseState{stack: []typedSchemaParseFrame{{node: node}}}
	for i, chunk := range [][]byte{[]byte(" "), []byte("first"), []byte(" "), []byte("second")} {
		textNode := state.firstTextNode(chunk)
		if wantFirst := i == 1; (textNode == node) != wantFirst {
			t.Fatalf("chunk %d: firstTextNode() = %p, want first text %t", i, textNode, wantFirst)
		}
		if textNode != nil {
			textNode.text = schemaTextPosition{line: 1, column: 1}
		}
	}
	if !node.HasNonWhitespaceText() {
		t.Fatal("schema text was not recorded for admission")
	}
}

func TestNormalizeSchemaAttributeKeepsOnlyAttributesSchemaAdmissionReads(t *testing.T) {
	t.Parallel()

	element := xml.Name{Space: vocab.XSDNamespaceURI, Local: vocab.XSDElemSchema}
	tests := []struct {
		name xml.Name
		kept bool
	}{
		{name: xml.Name{Local: vocab.XSDAttrID}, kept: true},
		{name: xml.Name{Space: vocab.XMLNamespaceURI, Local: vocab.XMLAttrLang}, kept: true},
		{name: xml.Name{Space: vocab.XSDNamespaceURI, Local: vocab.XSDAttrID}, kept: true},
		{name: xml.Name{Space: vocab.XMLNSNamespaceURI, Local: "p"}},
		{name: xml.Name{Space: vocab.XMLNSPrefix, Local: "p"}},
		{name: xml.Name{Space: "urn:vendor", Local: "p"}},
	}
	for _, tt := range tests {
		got, ok := normalizeSchemaAttribute(element, tt.name, "value")
		want := schemaAttribute{}
		if tt.kept {
			want = schemaAttribute{Name: tt.name, Value: "value"}
		}
		if ok != tt.kept || got != want {
			t.Errorf("normalizeSchemaAttribute(%v) = (%+v, %v), want (%+v, %v)", tt.name, got, ok, want, tt.kept)
		}
	}
}

func TestNormalizeSchemaAttributeCollapsesAFacetValueOnlyWhenItsTypeCollapses(t *testing.T) {
	t.Parallel()

	const lexical = " \t+07\n "
	tests := []struct {
		facet string
		want  string
	}{
		{facet: vocab.XSDFacetLength, want: "+07"},
		{facet: vocab.XSDFacetMinLength, want: "+07"},
		{facet: vocab.XSDFacetMaxLength, want: "+07"},
		{facet: vocab.XSDFacetTotalDigits, want: "+07"},
		{facet: vocab.XSDFacetFractionDigits, want: "+07"},
		{facet: vocab.XSDFacetWhiteSpace, want: "+07"},
		{facet: vocab.XSDFacetPattern, want: lexical},
		{facet: vocab.XSDFacetEnumeration, want: lexical},
		{facet: vocab.XSDFacetMinInclusive, want: lexical},
		{facet: vocab.XSDFacetMaxExclusive, want: lexical},
	}
	for _, tt := range tests {
		element := xml.Name{Space: vocab.XSDNamespaceURI, Local: tt.facet}
		got, ok := normalizeSchemaAttribute(element, xml.Name{Local: vocab.XSDAttrValue}, lexical)
		if !ok || got.Value != tt.want {
			t.Errorf("normalizeSchemaAttribute(%s value) = (%q, %v), want (%q, true)", tt.facet, got.Value, ok, tt.want)
		}
	}
}

func TestSchemaNodeResolvesADeferredQNameInItsRetainedScope(t *testing.T) {
	t.Parallel()

	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns="urn:default" xmlns:p="urn:prefixed"><xs:element name="root" default="item p:item missing:item"/></xs:schema>`
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parseSchemaDocument("schema.xsd", "schema.xsd", strings.NewReader(schema), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
	if err != nil {
		t.Fatalf("parseSchemaDocument() error = %v", err)
	}
	node := doc.root.children[0]
	tests := []struct {
		name    string
		lexical string
		want    xml.Name
		unbound bool
	}{
		{name: "default namespace", lexical: "item", want: xml.Name{Space: "urn:default", Local: "item"}},
		{name: "prefixed namespace", lexical: "p:item", want: xml.Name{Space: "urn:prefixed", Local: "item"}},
		{name: "unbound prefix", lexical: "missing:item", unbound: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := resolveValueName(node, tt.lexical)
			if ok == tt.unbound || got != tt.want {
				t.Fatalf("resolveQName(%q) = %+v, %t; want %+v, %t", tt.lexical, got, ok, tt.want, !tt.unbound)
			}
		})
	}
}

func TestSchemaParserReuseRetainsEarlierNamespaceContext(t *testing.T) {
	t.Parallel()
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	parser := new(xmlstream.Reader)
	first, err := parseSchemaDocument("first.xsd", "first.xsd", strings.NewReader(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:first"><xs:element name="first" default="p:value"/></xs:schema>`), limits, parser, testSchemaPatterns(limits))
	if err != nil {
		t.Fatalf("parse first schema: %v", err)
	}
	second, err := parseSchemaDocument("second.xsd", "second.xsd", strings.NewReader(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:second"><xs:element name="second" default="p:value"/></xs:schema>`), limits, parser, testSchemaPatterns(limits))
	if err != nil {
		t.Fatalf("parse second schema: %v", err)
	}
	firstElement := first.root.children[0]
	secondElement := second.root.children[0]
	for name, tc := range map[string]struct {
		node *schemaNode
		want string
	}{
		"first":  {node: firstElement, want: "urn:first"},
		"second": {node: secondElement, want: "urn:second"},
	} {
		got, ok := resolveValueName(tc.node, testSemanticSource[*schemaElementSource](t, &tc.node.semantic).Default.Value)
		if !ok || got.Space != tc.want || got.Local != "value" {
			t.Fatalf("resolve %s default = %+v, %t; want {%s}value", name, got, ok, tc.want)
		}
	}
}

func TestSchemaSourceDocumentNormalizesAttributesOnceAndAssignsStableIDs(t *testing.T) {
	t.Parallel()
	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:p" targetNamespace=" urn:test ">
  <xs:simpleType name="value"><xs:restriction base=" xs:string "><xs:enumeration value=" a  b "/></xs:restriction></xs:simpleType>
  <xs:element name="root" type="p:value"/>
</xs:schema>`
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parseSchemaDocument("schema.xsd", "schema.xsd", strings.NewReader(schema), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
	if err != nil {
		t.Fatal(err)
	}
	globals := schemaGlobalNodesForTest(doc)
	if retained := retainedNodeCount(doc.root); retained != 5 || len(globals) != 2 {
		t.Fatalf("semantic source counts = nodes %d globals %d, want 5 and 2", retained, len(globals))
	}
	if doc.defaults.TargetNamespace != "urn:test" {
		t.Fatalf("target namespace = %q, want normalized value", doc.defaults.TargetNamespace)
	}
	rootChild := doc.root.children[0]
	restriction := rootChild.children[0]
	derivation, ok := semanticSource[*schemaBaseDerivationSource](&restriction.semantic)
	var base schemaQNameAttribute
	if ok {
		base = derivation.Base
	}
	if !ok || !base.Lexical.Present || base.Lexical.Value != "xs:string" {
		t.Fatalf("restriction base = %+v, %v; QName lexical whitespace must be normalized", base.Lexical, ok)
	}
	enumeration := restriction.children[0]
	if got := testSemanticSource[*schemaFacetSource](t, &enumeration.semantic).Value; !got.Present || got.Value != " a  b " {
		t.Fatalf("enumeration value = %+v; value whitespace must remain lexical", got)
	}
}

func TestSchemaSemanticSourceResolvesQNameAttributes(t *testing.T) {
	t.Parallel()
	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:test" targetNamespace="urn:test">
  <xs:simpleType name="value"><xs:restriction base="xs:string"/></xs:simpleType>
  <xs:element name="head" type="t:value"/>
  <xs:element name="member" type="t:value" substitutionGroup="t:head"/>
  <xs:complexType name="container"><xs:sequence><xs:element ref="t:member" minOccurs="0"/><xs:any namespace="##other" processContents="lax"/></xs:sequence></xs:complexType>
</xs:schema>`
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parseSchemaDocument("schema.xsd", "schema.xsd", strings.NewReader(schema), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
	if err != nil {
		t.Fatal(err)
	}
	var head, member, container *schemaNode
	for _, child := range schemaGlobalNodesForTest(doc) {
		name, _ := schemaGlobalName(&child.semantic)
		switch name.Value {
		case "head":
			head = child
		case "member":
			member = child
		case "container":
			container = child
		}
	}
	if head == nil || member == nil || container == nil {
		t.Fatal("expected named declarations")
	}
	if got := testSemanticSource[*schemaElementSource](t, &head.semantic).Type.Name; got.Space != "urn:test" || got.Local != "value" {
		t.Fatalf("head type = %#v, want urn:test:value", got)
	}
	if got := testSemanticSource[*schemaElementSource](t, &member.semantic).SubstitutionGroup.Name; got.Space != "urn:test" || got.Local != "head" {
		t.Fatalf("member substitution group = %#v, want urn:test:head", got)
	}
	sequence := container.firstXS(vocab.XSDElemSequence)
	sequenceChildren := slices.Collect(sequence.xsdChildren())
	if sequence == nil || sequence.semantic.particle() == nil || len(sequenceChildren) != 2 {
		t.Fatal("expected typed sequence particle")
	}
	if got := testSemanticSource[*schemaElementSource](t, &sequenceChildren[0].semantic).Ref.Name; got.Space != "urn:test" || got.Local != "member" {
		t.Fatalf("particle ref = %#v, want urn:test:member", got)
	}
	if got := testSemanticSource[*schemaWildcardSource](t, &sequenceChildren[1].semantic).ProcessContents; got != ProcessLax {
		t.Fatalf("wildcard processContents = %d, want lax", got)
	}
	qnameAttributes := []struct {
		name    string
		body    string
		path    []string
		read    func(testing.TB, *schemaNode) schemaQNameAttribute
		lexical string
		want    xml.Name
	}{
		{name: "simple restriction base", body: `<xs:simpleType name="value"><xs:restriction base=" xs:string "/></xs:simpleType>`, path: []string{"simpleType", "restriction"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaBaseDerivationSource](tb, &n.semantic).Base
		}, lexical: "xs:string", want: xml.Name{Space: "http://www.w3.org/2001/XMLSchema", Local: "string"}},
		{name: "complex content base", body: `<xs:complexType name="derived"><xs:complexContent><xs:extension base=" t:base "/></xs:complexContent></xs:complexType>`, path: []string{"complexType", "complexContent", "extension"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaBaseDerivationSource](tb, &n.semantic).Base
		}, lexical: "t:base", want: xml.Name{Space: "urn:test", Local: "base"}},
		{name: "simple content base", body: `<xs:complexType name="derived"><xs:simpleContent><xs:restriction base=" t:base "/></xs:simpleContent></xs:complexType>`, path: []string{"complexType", "simpleContent", "restriction"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaBaseDerivationSource](tb, &n.semantic).Base
		}, lexical: "t:base", want: xml.Name{Space: "urn:test", Local: "base"}},
		{name: "list itemType", body: `<xs:simpleType name="list"><xs:list itemType=" t:value "/></xs:simpleType>`, path: []string{"simpleType", "list"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaListDerivationSource](tb, &n.semantic).ItemType
		}, lexical: "t:value", want: xml.Name{Space: "urn:test", Local: "value"}},
		{name: "element type", body: `<xs:element name="head" type=" t:value "/>`, path: []string{"element"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaElementSource](tb, &n.semantic).Type
		}, lexical: "t:value", want: xml.Name{Space: "urn:test", Local: "value"}},
		{name: "attribute type", body: `<xs:attribute name="code" type=" t:value "/>`, path: []string{"attribute"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaAttributeSource](tb, &n.semantic).Type
		}, lexical: "t:value", want: xml.Name{Space: "urn:test", Local: "value"}},
		{name: "element ref", body: `<xs:complexType name="container"><xs:sequence><xs:element ref=" t:member "/></xs:sequence></xs:complexType>`, path: []string{"complexType", "sequence", "element"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaElementSource](tb, &n.semantic).Ref
		}, lexical: "t:member", want: xml.Name{Space: "urn:test", Local: "member"}},
		{name: "attribute ref", body: `<xs:complexType name="container"><xs:attribute ref=" t:code "/></xs:complexType>`, path: []string{"complexType", "attribute"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaAttributeSource](tb, &n.semantic).Ref
		}, lexical: "t:code", want: xml.Name{Space: "urn:test", Local: "code"}},
		{name: "group ref", body: `<xs:complexType name="container"><xs:sequence><xs:group ref=" t:members "/></xs:sequence></xs:complexType>`, path: []string{"complexType", "sequence", "group"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaGroupSource](tb, &n.semantic).Ref
		}, lexical: "t:members", want: xml.Name{Space: "urn:test", Local: "members"}},
		{name: "attributeGroup ref", body: `<xs:complexType name="container"><xs:attributeGroup ref=" t:codes "/></xs:complexType>`, path: []string{"complexType", "attributeGroup"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaAttributeGroupSource](tb, &n.semantic).Ref
		}, lexical: "t:codes", want: xml.Name{Space: "urn:test", Local: "codes"}},
		{name: "identity refer", body: `<xs:element name="root"><xs:keyref name="reference" refer=" t:key "><xs:selector xpath="."/><xs:field xpath="@id"/></xs:keyref></xs:element>`, path: []string{"element", "keyref"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaIdentitySource](tb, &n.semantic).Refer
		}, lexical: "t:key", want: xml.Name{Space: "urn:test", Local: "key"}},
		{name: "substitutionGroup", body: `<xs:element name="member" substitutionGroup=" t:head "/>`, path: []string{"element"}, read: func(tb testing.TB, n *schemaNode) schemaQNameAttribute {
			tb.Helper()
			return testSemanticSource[*schemaElementSource](tb, &n.semantic).SubstitutionGroup
		}, lexical: "t:head", want: xml.Name{Space: "urn:test", Local: "head"}},
	}
	for _, test := range qnameAttributes {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			input := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:test">` + test.body + `</xs:schema>`
			parsed, parseErr := parseSchemaDocument("schema.xsd", "schema.xsd", strings.NewReader(input), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			node := parsed.root
			for _, local := range test.path {
				node = node.firstXS(local)
				if node == nil {
					t.Fatalf("missing %s in admitted source", local)
				}
			}
			got := test.read(t, node)
			if !got.Lexical.Present || got.Lexical.Value != test.lexical || got.Name != test.want {
				t.Fatalf("admitted QName = %+v, want present %q and %+v", got, test.lexical, test.want)
			}
		})
	}
	t.Run("union memberTypes", func(t *testing.T) {
		t.Parallel()
		const input = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:test"><xs:simpleType name="union"><xs:union memberTypes=" xs:string   t:value "/></xs:simpleType></xs:schema>`
		parsed, parseErr := parseSchemaDocument("schema.xsd", "schema.xsd", strings.NewReader(input), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		union := parsed.root.firstXS("simpleType").firstXS("union")
		source, present := semanticSource[*schemaUnionDerivationSource](&union.semantic)
		var got schemaQNameListAttribute
		if present {
			got = source.MemberTypes
		}
		want := []xml.Name{{Space: "http://www.w3.org/2001/XMLSchema", Local: "string"}, {Space: "urn:test", Local: "value"}}
		if !present || !got.Lexical.Present || got.Lexical.Value != "xs:string t:value" || !slices.Equal(got.Names, want) {
			t.Fatalf("admitted members = %+v, %v, want present xs:string t:value and %+v", got, present, want)
		}
	})
}

func TestSchemaSemanticSourceTypesAllModelDispatch(t *testing.T) {
	t.Parallel()

	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:all minOccurs="0">
        <xs:element name="first"/>
        <xs:element name="second" minOccurs="0"/>
      </xs:all>
    </xs:complexType>
  </xs:element>
</xs:schema>`
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parseSchemaDocument("schema.xsd", "schema.xsd", strings.NewReader(schema), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
	if err != nil {
		t.Fatalf("parseSchemaDocument() error = %v", err)
	}
	rootElement := doc.root.children[0]
	complexType := rootElement.children[0]
	all := complexType.children[0]
	model, ok := schemaModelKind(all)
	if !ok || model != modelAll {
		t.Fatalf("all model kind = %v, %v; want ModelAll, true", model, ok)
	}
	if _, ok := semanticSource[*schemaModelSource](&all.semantic); !ok {
		t.Fatal("all has no typed model source")
	}
	children := slices.Collect(all.xsdChildren())
	if len(children) != 2 || children[0].local != vocab.XSDElemElement || children[1].local != vocab.XSDElemElement ||
		testSemanticSource[*schemaElementSource](t, &children[0].semantic).Global.Name.Value != "first" || testSemanticSource[*schemaElementSource](t, &children[1].semantic).Global.Name.Value != "second" {
		t.Fatalf("all model child dispatch = %#v; want two element particles", children)
	}
}

func TestSchemaSemanticQNameNamesRetainNodeBindings(t *testing.T) {
	t.Parallel()
	const input = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns="urn:default" xmlns:p="urn:root">
  <xs:element name="first" xmlns:p="urn:first" type=" p:T "/>
  <xs:element name="second" xmlns:p="urn:second" type=" p:T "/>
  <xs:element name="default" type=" T "/>
  <xs:element name="cleared" xmlns="" type=" T "/>
</xs:schema>`
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseSchemaDocument("schema.xsd", "schema.xsd", strings.NewReader(input), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		lexical string
		name    xml.Name
	}{
		{lexical: "p:T", name: xml.Name{Space: "urn:first", Local: "T"}},
		{lexical: "p:T", name: xml.Name{Space: "urn:second", Local: "T"}},
		{lexical: "T", name: xml.Name{Space: "urn:default", Local: "T"}},
		{lexical: "T", name: xml.Name{Space: "", Local: "T"}},
	}
	globals := schemaGlobalNodesForTest(parsed)
	if len(globals) != len(want) {
		t.Fatalf("global declarations = %d, want %d", len(globals), len(want))
	}
	for i, node := range globals {
		got := testSemanticSource[*schemaElementSource](t, &node.semantic).Type
		if !got.Lexical.Present || got.Lexical.Value != want[i].lexical || got.Name != want[i].name {
			t.Fatalf("declaration %d QName = %+v, want present %q and %+v", i, got, want[i].lexical, want[i].name)
		}
	}
	const noDefault = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="absent" type=" T "/></xs:schema>`
	absent, err := parseSchemaDocument("absent.xsd", "absent.xsd", strings.NewReader(noDefault), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
	if err != nil {
		t.Fatal(err)
	}
	if got := testSemanticSource[*schemaElementSource](t, &schemaGlobalNodesForTest(absent)[0].semantic).Type; !got.Lexical.Present || got.Lexical.Value != "T" || got.Name != (xml.Name{Space: "", Local: "T"}) {
		t.Fatalf("QName without default namespace = %+v, want present T in empty namespace", got)
	}
}

func schemaGlobalNodesForTest(doc *schemaDocument) []*schemaNode {
	var globals []*schemaNode
	for child := range doc.root.xsdChildren() {
		if _, global := schemaGlobalName(&child.semantic); global {
			globals = append(globals, child)
		}
	}
	return globals
}

func TestSchemaQNameAdmissionRejectsInvalidReferences(t *testing.T) {
	t.Parallel()
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	categories := []struct {
		name   string
		before string
		node   string
		after  string
	}{
		{name: "base", before: `<xs:simpleType name="value">`, node: `<xs:restriction base="VALUE"/>`, after: `</xs:simpleType>`},
		{name: "itemType", before: `<xs:simpleType name="value">`, node: `<xs:list itemType="VALUE"/>`, after: `</xs:simpleType>`},
		{name: "ref", before: `<xs:complexType name="value"><xs:sequence>`, node: `<xs:element ref="VALUE"/>`, after: `</xs:sequence></xs:complexType>`},
		{name: "refer", before: `<xs:element name="value">`, node: `<xs:keyref name="reference" refer="VALUE"><xs:selector xpath="."/><xs:field xpath="@id"/></xs:keyref>`, after: `</xs:element>`},
		{name: "substitutionGroup", node: `<xs:element name="value" substitutionGroup="VALUE"/>`},
		{name: "type", node: `<xs:element name="value" type="VALUE"/>`},
		{name: "memberTypes", before: `<xs:simpleType name="value">`, node: `<xs:union memberTypes="xs:string VALUE"/>`, after: `</xs:simpleType>`},
	}
	for _, category := range categories {
		for _, failure := range []struct {
			name    string
			lexical string
			message string
		}{
			{name: "malformed", lexical: "p:bad:name", message: `invalid QName "p:bad:name"`},
			{name: "unbound", lexical: "missing:T", message: `unbound QName prefix "missing"`},
		} {
			t.Run(category.name+"/"+failure.name, func(t *testing.T) {
				t.Parallel()
				input := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">` + category.before + "\n  " + strings.ReplaceAll(category.node, "VALUE", failure.lexical) + category.after + `</xs:schema>`
				parsed, parseErr := parseSchemaDocument("admission.xsd", "admission.xsd", strings.NewReader(input), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
				if parsed != nil {
					t.Fatal("failed QName admission published a document")
				}
				diagnostic, ok := errors.AsType[*xsderrors.Error](parseErr)
				if !ok || diagnostic.Category() != xsderrors.CategorySchema || diagnostic.Code() != xsderrors.CodeSchemaReference || diagnostic.Message() != failure.message || diagnostic.Path() != "admission.xsd" || diagnostic.Line() != 2 || diagnostic.Column() != 3 {
					t.Fatalf("QName admission error = %v, want schema/schema.reference %q at admission.xsd:2:3", parseErr, failure.message)
				}
			})
		}
	}
}

func TestSchemaUnreachableReaderStatesKeepTheReaderError(t *testing.T) {
	t.Parallel()

	cause := errors.New("reader error")
	for name, err := range map[string]error{
		"unknown unsupported feature": unsupportedSchemaFeature(xmlstream.UnsupportedFeature(255), cause),
		"input limit":                 schemaReaderLimitError(xmlstream.LimitInputBytes, 1, 1, cause, compileLimits{}),
	} {
		diagnostic, ok := errors.AsType[*xsderrors.Error](err)
		if !ok || diagnostic.Code() != xsderrors.CodeInternalInvariant || !errors.Is(err, cause) {
			t.Errorf("%s: error = %v, want an internal invariant wrapping the reader error", name, err)
		}
	}
}

func testSemanticSource[T schemaSemanticKind](tb testing.TB, s *schemaSemanticSource) T {
	tb.Helper()
	source, ok := semanticSource[T](s)
	if !ok {
		tb.Fatalf("semantic source is %T, want %T", s.kind, source)
	}
	return source
}
