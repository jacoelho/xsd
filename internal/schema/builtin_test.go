package schema

import (
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
)

func TestValidateBuiltinDeclarationCounts(t *testing.T) {
	t.Parallel()

	valid := builtinDeclarationCounts{
		SimpleTypes:      int(builtinSchemaSimpleTypeCount),
		Attributes:       4,
		ComplexTypes:     builtinComplexTypeDeclarationCount,
		Wildcards:        1,
		AttributeUseSets: 1,
		Models:           1,
	}
	if err := validateBuiltinDeclarationCounts(valid); err != nil {
		t.Fatalf("ValidateBuiltinDeclarationCounts(valid) error = %v", err)
	}
	for name, mutate := range map[string]func(*builtinDeclarationCounts){
		"simple types":   func(c *builtinDeclarationCounts) { c.SimpleTypes-- },
		"attributes":     func(c *builtinDeclarationCounts) { c.Attributes-- },
		"complex types":  func(c *builtinDeclarationCounts) { c.ComplexTypes-- },
		"wildcards":      func(c *builtinDeclarationCounts) { c.Wildcards = 0 },
		"attribute sets": func(c *builtinDeclarationCounts) { c.AttributeUseSets = 0 },
		"models":         func(c *builtinDeclarationCounts) { c.Models = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			counts := valid
			mutate(&counts)
			if err := validateBuiltinDeclarationCounts(counts); err == nil {
				t.Fatal("ValidateBuiltinDeclarationCounts() unexpectedly succeeded")
			}
		})
	}
}

func TestBuiltinTypeHierarchy(t *testing.T) {
	t.Parallel()
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := newCompiler(limits)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.rt.GlobalTypes) != 46 {
		t.Fatalf("got %d global types, want 46", len(c.rt.GlobalTypes))
	}
	lookup := func(name string) TypeID {
		t.Helper()
		q, ok := c.rt.Names.LookupQName(vocab.XSDNamespaceURI, name)
		if !ok {
			t.Fatalf("missing xs:%s", name)
		}
		id, ok := c.rt.GlobalTypes[q]
		if !ok {
			t.Fatalf("xs:%s is not global", name)
		}
		return id
	}
	if lookup("anyType") != complexRef(c.rt.AnyType) {
		t.Fatal("xs:anyType must name the complex root")
	}
	simple := func(name string) SimpleTypeID {
		t.Helper()
		id, ok := lookup(name).simpleID()
		if !ok {
			t.Fatalf("xs:%s must be simple", name)
		}
		return id
	}
	check := func(name string, base, item SimpleTypeID, variety value.Variety) {
		t.Helper()
		view, ok := c.rt.valueBuilder.TypeView(simple(name))
		if !ok || view.Base != base || view.ListItem != item || view.Variety != variety {
			t.Errorf("xs:%s = %+v, present %v, want base %d, item %d, variety %d", name, view, ok, base, item, variety)
		}
	}
	check("anySimpleType", value.NoType, value.NoType, value.Atomic)
	for base, children := range map[string][]string{
		"anySimpleType": {"string", "boolean", "decimal", "float", "double", "duration", "dateTime", "time", "date",
			"gYearMonth", "gYear", "gMonthDay", "gDay", "gMonth", "hexBinary", "base64Binary", "anyURI", "QName", "NOTATION"},
		"string":             {"normalizedString"},
		"normalizedString":   {"token"},
		"token":              {"language", "Name", "NMTOKEN"},
		"Name":               {"NCName"},
		"NCName":             {"ID", "IDREF", "ENTITY"},
		"decimal":            {"integer"},
		"integer":            {"nonPositiveInteger", "long", "nonNegativeInteger"},
		"nonPositiveInteger": {"negativeInteger"},
		"long":               {"int"},
		"int":                {"short"},
		"short":              {"byte"},
		"nonNegativeInteger": {"positiveInteger", "unsignedLong"},
		"unsignedLong":       {"unsignedInt"},
		"unsignedInt":        {"unsignedShort"},
		"unsignedShort":      {"unsignedByte"},
	} {
		for _, child := range children {
			check(child, simple(base), value.NoType, value.Atomic)
		}
	}
	for list, item := range map[string]string{"NMTOKENS": "NMTOKEN", "IDREFS": "IDREF", "ENTITIES": "ENTITY"} {
		check(list, simple("anySimpleType"), simple(item), value.List)
	}
}

func TestBuiltinXSIAttributeDeclarations(t *testing.T) {
	t.Parallel()
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := newCompiler(limits)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		local string
		typ   SimpleTypeID
	}{
		{"type", value.BuiltinQName},
		{"nil", value.BuiltinBoolean},
		{"noNamespaceSchemaLocation", value.BuiltinAnyURI},
	} {
		q, ok := c.rt.Names.LookupQName(vocab.XSINamespaceURI, tt.local)
		if !ok {
			t.Fatalf("missing xsi:%s name", tt.local)
		}
		id, ok := c.rt.GlobalAttributes[q]
		if !ok || c.rt.Attributes[id].Type != tt.typ {
			t.Errorf("xsi:%s declaration does not use type %d", tt.local, tt.typ)
		}
	}
	q, ok := c.rt.Names.LookupQName(vocab.XSINamespaceURI, "schemaLocation")
	if !ok {
		t.Fatal("missing xsi:schemaLocation name")
	}
	id, ok := c.rt.GlobalAttributes[q]
	if !ok {
		t.Fatal("missing xsi:schemaLocation declaration")
	}
	list := c.rt.SimpleTypes[c.rt.Attributes[id].Type]
	if list.Scope != declarationScopeNonGlobal {
		t.Fatal("schemaLocation list must be anonymous")
	}
	view, ok := c.rt.valueBuilder.TypeView(c.rt.Attributes[id].Type)
	if !ok || view.Variety != value.List || view.Base != value.AnySimpleTypeID ||
		view.ListItem != value.BuiltinAnyURI || view.Whitespace != value.WhitespaceCollapse {
		t.Fatalf("schemaLocation type = %+v, want collapsed list of anyURI", view)
	}
}

func TestPublicationRejectsIntrinsicXSIAttributeDrift(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*testing.T, *schemaBuild, QName, AttributeID){
		"missing binding": func(_ *testing.T, b *schemaBuild, q QName, _ AttributeID) { delete(b.GlobalAttributes, q) },
		"wrong type": func(_ *testing.T, b *schemaBuild, _ QName, id AttributeID) {
			b.Attributes[id].Type = value.BuiltinString
		},
		"consistent rename": func(t *testing.T, b *schemaBuild, q QName, id AttributeID) {
			t.Helper()
			renamed, err := b.internQName(vocab.XSINamespaceURI, "other")
			if err != nil {
				t.Fatal(err)
			}
			delete(b.GlobalAttributes, q)
			b.Attributes[id].Name = renamed
			b.GlobalAttributes[renamed] = id
		},
		"list final": func(_ *testing.T, b *schemaBuild, _ QName, _ AttributeID) {
			b.SimpleTypes[builtinSchemaLocationTypeID].Final = DerivationRestriction
		},
		"list scope": func(_ *testing.T, b *schemaBuild, _ QName, _ AttributeID) {
			b.SimpleTypes[builtinSchemaLocationTypeID].Scope = declarationScopeGlobal
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, _ := newEmptyComplexTypePublicationCompiler(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType/></xs:element></xs:schema>`)
			q, _ := c.rt.Names.LookupQName(vocab.XSINamespaceURI, "nil")
			mutate(t, &c.rt, q, c.rt.GlobalAttributes[q])
			if err := c.compileReachedContentModelsForTest(); err != nil {
				t.Fatal(err)
			}
			if published, err := c.publishSchema(); err == nil || published != nil {
				t.Fatalf("publishSchema() = %v, %v, want rejection", published, err)
			}
		})
	}
}

func TestIntrinsicTypesDoNotConsumeSourceNodeAllowance(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		limit    int
		document string
	}{
		{1, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`},
		{3, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:simpleType name="T"><xs:restriction base="xs:string"/></xs:simpleType></xs:schema>`},
	} {
		if _, err := Compile(Options{MaxSchemaInstantiatedNodes: tt.limit}, []source.Source{source.Bytes("schema.xsd", []byte(tt.document))}); err != nil {
			t.Fatalf("Compile(MaxSchemaInstantiatedNodes=%d) error = %v", tt.limit, err)
		}
	}
}
