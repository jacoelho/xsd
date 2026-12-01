package schema_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestPublishSchemaConsumesBuildOnSuccess(t *testing.T) {
	t.Parallel()

	build := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:string"/></xs:schema>`)
	published, err := publishSchema(build)
	if err != nil {
		t.Fatalf("PublishSchema() error = %v", err)
	}
	if published == nil {
		t.Fatal("PublishSchema() returned nil schema")
	}
	if !reflect.DeepEqual(*build, schema.SchemaBuild{}) {
		t.Fatalf("PublishSchema() retained consumed build state: %#v", *build)
	}
}

func TestPublishSchemaChargesContentModelAuditWork(t *testing.T) {
	t.Parallel()

	build := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="child"/></xs:sequence></xs:complexType></xs:element></xs:schema>`)
	want := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="child"/></xs:sequence></xs:complexType></xs:element></xs:schema>`)
	budgetExceeded := xsderrors.Schema(xsderrors.CodeSchemaLimit, "content work exceeded", nil)
	remaining := 1
	published, err := schema.PublishSchema(build, func(steps int) error {
		remaining -= steps
		if remaining < 0 {
			return budgetExceeded
		}
		return nil
	})
	if !errors.Is(err, budgetExceeded) {
		t.Fatalf("PublishSchema() error = %v, want budget error", err)
	}
	if published != nil {
		t.Fatal("PublishSchema() returned a schema after budget failure")
	}
	if !reflect.DeepEqual(*build, *want) {
		t.Fatal("PublishSchema() changed build after budget failure")
	}
}

func TestPublishSchemaRejectsMissingGlobalAttributeBindingAndAllowsRetry(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:attribute name="ga" type="xs:string"/></xs:schema>`
	build := mutableSchemaBuild(t, xsdText)
	q := mustQName(t, &build.Names, "ga")
	id := build.GlobalAttributes[q]
	delete(build.GlobalAttributes, q)
	expected := mutableSchemaBuild(t, xsdText)
	delete(expected.GlobalAttributes, mustQName(t, &expected.Names, "ga"))

	published, err := publishSchema(build)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	if published != nil {
		t.Fatal("PublishSchema() returned a schema for an incomplete global attribute registry")
	}
	if !reflect.DeepEqual(*build, *expected) {
		t.Fatal("PublishSchema() changed build after global attribute ownership audit failure")
	}
	build.GlobalAttributes[q] = id
	if _, err := publishSchema(build); err != nil {
		t.Fatalf("PublishSchema() retry error = %v", err)
	}
}

func TestPublishSchemaRejectsMissingGlobalElementAndTypeBindingsAndAllowsRetry(t *testing.T) {
	tests := []struct {
		name   string
		schema string
		remove func(t *testing.T, build *schema.SchemaBuild) func()
	}{
		{
			name:   "element",
			schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`,
			remove: func(t *testing.T, build *schema.SchemaBuild) func() {
				t.Helper()
				q := mustQName(t, &build.Names, "root")
				id := build.GlobalElements[q]
				delete(build.GlobalElements, q)
				return func() { build.GlobalElements[q] = id }
			},
		},
		{
			name:   "simple type",
			schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:simpleType name="T"><xs:restriction base="xs:string"/></xs:simpleType></xs:schema>`,
			remove: func(t *testing.T, build *schema.SchemaBuild) func() {
				t.Helper()
				q := mustQName(t, &build.Names, "T")
				id := build.GlobalTypes[q]
				delete(build.GlobalTypes, q)
				return func() { build.GlobalTypes[q] = id }
			},
		},
		{
			name:   "complex type",
			schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="T"/></xs:schema>`,
			remove: func(t *testing.T, build *schema.SchemaBuild) func() {
				t.Helper()
				q := mustQName(t, &build.Names, "T")
				id := build.GlobalTypes[q]
				delete(build.GlobalTypes, q)
				return func() { build.GlobalTypes[q] = id }
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			build := mutableSchemaBuild(t, test.schema)
			restore := test.remove(t, build)
			expected := mutableSchemaBuild(t, test.schema)
			test.remove(t, expected)

			published, err := publishSchema(build)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if published != nil {
				t.Fatal("PublishSchema() returned a schema for an incomplete global registry")
			}
			if !reflect.DeepEqual(*build, *expected) {
				t.Fatal("PublishSchema() changed build after global ownership audit failure")
			}
			restore()
			if _, err := publishSchema(build); err != nil {
				t.Fatalf("PublishSchema() retry error = %v", err)
			}
		})
	}
}

func TestPublishSchemaRejectsMissingGlobalIdentityBindingAndAllowsRetry(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:key name="k"><xs:selector xpath="."/><xs:field xpath="."/></xs:key>
  </xs:element>
</xs:schema>`
	build := mutableSchemaBuild(t, xsdText)
	q := build.Identities[0].Name
	id, ok := build.GlobalIdentities[q]
	if !ok || id != schema.IdentityConstraintID(0) {
		t.Fatalf("global identity binding = %d, %t; want 0, true", id, ok)
	}
	delete(build.GlobalIdentities, q)
	expected := mutableSchemaBuild(t, xsdText)
	delete(expected.GlobalIdentities, expected.Identities[0].Name)

	published, err := publishSchema(build)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	if published != nil {
		t.Fatal("PublishSchema() returned a schema for an incomplete global identity registry")
	}
	if !reflect.DeepEqual(*build, *expected) {
		t.Fatal("PublishSchema() changed build after global identity ownership audit failure")
	}
	build.GlobalIdentities[q] = id
	if _, err := publishSchema(build); err != nil {
		t.Fatalf("PublishSchema() retry error = %v", err)
	}
}

func TestPublishSchemaRejectsInvalidDeclarationScopeAndAllowsRetry(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`
	build := mutableSchemaBuild(t, xsdText)
	id := build.GlobalElements[mustQName(t, &build.Names, "root")]
	build.Elements[id].Scope = schema.DeclarationScopeInvalid
	expected := mutableSchemaBuild(t, xsdText)
	expectedID := expected.GlobalElements[mustQName(t, &expected.Names, "root")]
	expected.Elements[expectedID].Scope = schema.DeclarationScopeInvalid

	published, err := publishSchema(build)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	if published != nil || !reflect.DeepEqual(*build, *expected) {
		t.Fatal("PublishSchema() consumed build after invalid declaration scope")
	}
	build.Elements[id].Scope = schema.DeclarationScopeGlobal
	if _, err := publishSchema(build); err != nil {
		t.Fatalf("PublishSchema() retry error = %v", err)
	}
}

func TestPublishSchemaAcceptsNonGlobalMissingSimpleTypeSentinel(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:m="urn:missing"><xs:import namespace="urn:missing"/><xs:element name="root" type="m:T"/></xs:schema>`
	build := mutableSchemaBuild(t, xsdText)
	found := false
	for _, typ := range build.SimpleTypes {
		if typ.Missing {
			found = true
			if typ.Scope != schema.DeclarationScopeNonGlobal {
				t.Fatalf("missing simple type scope = %v, want non-global", typ.Scope)
			}
		}
	}
	if !found {
		t.Fatal("compiler did not create missing simple type sentinel")
	}
	if _, err := publishSchema(build); err != nil {
		t.Fatalf("PublishSchema() error = %v", err)
	}
}

func TestPublishSchemaRejectsInvalidIdentityOwnershipAndAllowsRetry(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="other"/>
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element name="row" maxOccurs="unbounded"><xs:complexType><xs:attribute name="id" use="required"/></xs:complexType></xs:element></xs:sequence></xs:complexType>
    <xs:key name="k"><xs:selector xpath="row"/><xs:field xpath="@id"/></xs:key>
  </xs:element>
</xs:schema>`
	mutations := []struct {
		name   string
		mutate func(t *testing.T, build *schema.SchemaBuild)
	}{
		{name: "orphan", mutate: func(t *testing.T, build *schema.SchemaBuild) {
			t.Helper()
			root := build.GlobalElements[mustQName(t, &build.Names, "root")]
			build.Elements[root].Identity = nil
		}},
		{name: "detached but owned", mutate: func(t *testing.T, build *schema.SchemaBuild) {
			t.Helper()
			root := build.GlobalElements[mustQName(t, &build.Names, "root")]
			build.Identities[build.Elements[root].Identity[0]].Detached = true
		}},
		{name: "duplicate on owner", mutate: func(t *testing.T, build *schema.SchemaBuild) {
			t.Helper()
			root := build.GlobalElements[mustQName(t, &build.Names, "root")]
			build.Elements[root].Identity = append(build.Elements[root].Identity, build.Elements[root].Identity[0])
		}},
		{name: "shared by elements", mutate: func(t *testing.T, build *schema.SchemaBuild) {
			t.Helper()
			root := build.GlobalElements[mustQName(t, &build.Names, "root")]
			other := build.GlobalElements[mustQName(t, &build.Names, "other")]
			build.Elements[other].Identity = append(build.Elements[other].Identity, build.Elements[root].Identity[0])
		}},
		{name: "invalid id", mutate: func(t *testing.T, build *schema.SchemaBuild) {
			t.Helper()
			root := build.GlobalElements[mustQName(t, &build.Names, "root")]
			build.Elements[root].Identity[0] = schema.NoIdentityConstraint
		}},
	}
	for _, test := range mutations {
		t.Run(test.name, func(t *testing.T) {
			build := mutableSchemaBuild(t, xsdText)
			test.mutate(t, build)
			expected := mutableSchemaBuild(t, xsdText)
			test.mutate(t, expected)

			published, err := publishSchema(build)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if published != nil {
				t.Fatal("PublishSchema() returned a schema for invalid identity ownership")
			}
			if !reflect.DeepEqual(*build, *expected) {
				t.Fatal("PublishSchema() changed build after identity ownership audit failure")
			}
			*build = *mutableSchemaBuild(t, xsdText)
			if _, err := publishSchema(build); err != nil {
				t.Fatalf("PublishSchema() retry error = %v", err)
			}
		})
	}
}

func TestPublishSchemaAdmitsIdentityConstraintOfZeroCountElementWithoutOwner(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="absent" minOccurs="0" maxOccurs="0">
        <xs:complexType><xs:attribute name="id"/></xs:complexType>
        <xs:key name="k"><xs:selector xpath="."/><xs:field xpath="@id"/></xs:key>
      </xs:element>
    </xs:sequence></xs:complexType>
  </xs:element>
</xs:schema>`
	build := mutableSchemaBuild(t, xsdText)
	if len(build.Identities) != 1 || !build.Identities[0].Detached {
		t.Fatalf("identities = %+v, want one detached constraint", build.Identities)
	}
	for _, element := range build.Elements {
		if len(element.Identity) != 0 {
			t.Fatalf("element %v owns identity constraints %v, want none", element.Name, element.Identity)
		}
	}
	if _, err := publishSchema(build); err != nil {
		t.Fatalf("PublishSchema() error = %v", err)
	}
}

func TestPublishSchemaRejectsForgedMissingSimpleTypeWithoutConsumingBuild(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="User"><xs:restriction base="xs:string"/></xs:simpleType>
</xs:schema>`
	build := mutableSchemaBuild(t, xsdText)
	id := simpleBuildTypeIDByName(t, build, "User")
	build.SimpleTypes[id].Missing = true
	expected := mutableSchemaBuild(t, xsdText)
	expectedID := simpleBuildTypeIDByName(t, expected, "User")
	expected.SimpleTypes[expectedID].Missing = true

	published, err := publishSchema(build)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	if published != nil {
		t.Fatal("PublishSchema() returned a schema for a forged missing type")
	}
	if !reflect.DeepEqual(*build, *expected) {
		t.Fatal("PublishSchema() changed build after failed missing-sentinel audit")
	}
}

func TestPublishSchemaRejectsCompiledContentThatMisnamesItsSources(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="R"><xs:sequence><xs:element name="a"/></xs:sequence></xs:complexType>
  <xs:group name="unused"><xs:sequence><xs:element name="u"/></xs:sequence></xs:group>
  <xs:element name="root" type="R"/>
</xs:schema>`
	const (
		lengthMismatch = "schema compiled content-model table does not match its sources"
		unordered      = "schema compiled content-model sources are not ascending source models"
		rootMissing    = "schema compiled content-model table lacks a complex-type root"
	)
	root := func(build *schema.SchemaBuild) int {
		index, _ := slices.BinarySearch(build.CompiledContent.Sources, build.ComplexTypes[complexBuildTypeIDByName(t, build, "R")].Content)
		return index
	}
	for _, test := range []struct {
		name    string
		corrupt func(*schema.SchemaBuild)
		message string
	}{
		{name: "model missing", message: lengthMismatch, corrupt: func(build *schema.SchemaBuild) {
			build.CompiledContent.Models = build.CompiledContent.Models[:len(build.CompiledContent.Models)-1]
		}},
		{name: "run missing", message: lengthMismatch, corrupt: func(build *schema.SchemaBuild) {
			build.CompiledContent.Runs = build.CompiledContent.Runs[:len(build.CompiledContent.Runs)-1]
		}},
		{name: "source repeated", message: unordered, corrupt: func(build *schema.SchemaBuild) {
			build.CompiledContent.Sources = append(build.CompiledContent.Sources, build.CompiledContent.Sources[len(build.CompiledContent.Sources)-1])
			build.CompiledContent.Models = append(build.CompiledContent.Models, schema.CompiledModel{})
			build.CompiledContent.Runs = append(build.CompiledContent.Runs, nil)
		}},
		{name: "source outside the model table", message: unordered, corrupt: func(build *schema.SchemaBuild) {
			build.CompiledContent.Sources = append(build.CompiledContent.Sources, schema.NoContentModel)
			build.CompiledContent.Models = append(build.CompiledContent.Models, schema.CompiledModel{})
			build.CompiledContent.Runs = append(build.CompiledContent.Runs, nil)
		}},
		{name: "root missing", message: rootMissing, corrupt: func(build *schema.SchemaBuild) {
			i := root(build)
			build.CompiledContent.Sources = slices.Delete(build.CompiledContent.Sources, i, i+1)
			build.CompiledContent.Models = slices.Delete(build.CompiledContent.Models, i, i+1)
			build.CompiledContent.Runs = slices.Delete(build.CompiledContent.Runs, i, i+1)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			build := mutableSchemaBuild(t, xsdText)
			valid := build.CompiledContent
			build.CompiledContent.Sources = slices.Clone(valid.Sources)
			build.CompiledContent.Models = slices.Clone(valid.Models)
			build.CompiledContent.Runs = slices.Clone(valid.Runs)
			test.corrupt(build)
			expected := mutableSchemaBuild(t, xsdText)
			expected.CompiledContent.Sources = slices.Clone(expected.CompiledContent.Sources)
			expected.CompiledContent.Models = slices.Clone(expected.CompiledContent.Models)
			expected.CompiledContent.Runs = slices.Clone(expected.CompiledContent.Runs)
			test.corrupt(expected)

			published, err := publishSchema(build)
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if published != nil || !ok || diagnostic.Category() != xsderrors.CategoryInternal || diagnostic.Code() != xsderrors.CodeInternalInvariant || diagnostic.Message() != test.message {
				t.Fatalf("PublishSchema() published %t, error %v; want %q", published != nil, err, test.message)
			}
			if !reflect.DeepEqual(*build, *expected) {
				t.Fatal("PublishSchema() changed build after compiled-content audit failure")
			}
			build.CompiledContent = valid
			if _, err := publishSchema(build); err != nil {
				t.Fatalf("PublishSchema() retry error = %v", err)
			}
		})
	}
}

func TestPublishSchemaRejectsContentModelCyclesWithoutConsumingBuild(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
	one := schema.Occurrence{Min: 1, Max: 1}
	addCycle := func(build *schema.SchemaBuild, size int) {
		start := len(build.Models)
		for range size {
			build.Models = append(build.Models, schema.ContentModel{Kind: schema.ModelSequence, Occurs: one})
		}
		for i := range size {
			child := start + (i+1)%size
			childID := schema.ContentModelID(child) //nolint:gosec // the test model table is bounded to two added entries.
			build.Models[start+i].Particles = []schema.Particle{schema.ModelParticle(childID, one)}
		}
	}
	for _, size := range []int{1, 2} {
		t.Run(map[int]string{1: "self", 2: "multi-node"}[size], func(t *testing.T) {
			build := mutableSchemaBuild(t, xsdText)
			addCycle(build, size)
			expected := mutableSchemaBuild(t, xsdText)
			addCycle(expected, size)

			published, err := publishSchema(build)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if published != nil {
				t.Fatal("PublishSchema() returned a schema for cyclic content models")
			}
			if !reflect.DeepEqual(*build, *expected) {
				t.Fatal("PublishSchema() changed build after cyclic-model audit failure")
			}
		})
	}
}

func TestPublishSchemaRejectsComplexTypeCyclesWithoutConsumingBuild(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="A"/>
  <xs:complexType name="B"/>
</xs:schema>`
	addCycle := func(t *testing.T, build *schema.SchemaBuild, size int) {
		t.Helper()
		a := complexBuildTypeIDByName(t, build, "A")
		if size == 1 {
			build.ComplexTypes[a].Base = schema.ComplexRef(a)
			return
		}
		b := complexBuildTypeIDByName(t, build, "B")
		build.ComplexTypes[a].Base = schema.ComplexRef(b)
		build.ComplexTypes[b].Base = schema.ComplexRef(a)
	}
	for _, size := range []int{1, 2} {
		t.Run(map[int]string{1: "self", 2: "multi-node"}[size], func(t *testing.T) {
			build := mutableSchemaBuild(t, xsdText)
			addCycle(t, build, size)
			expected := mutableSchemaBuild(t, xsdText)
			addCycle(t, expected, size)

			published, err := publishSchema(build)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if published != nil {
				t.Fatal("PublishSchema() returned a schema for cyclic complex types")
			}
			if !reflect.DeepEqual(*build, *expected) {
				t.Fatal("PublishSchema() changed build after complex-type cycle audit failure")
			}
		})
	}
}

func mutableSchemaBuild(t *testing.T, xsdText string) *schema.SchemaBuild {
	t.Helper()
	return compiledCompilerRuntime(t, xsdText).RuntimeForTest()
}

func validateSchemaBuild(build *schema.SchemaBuild) error {
	return schema.ValidateBuildForTest(build)
}

func rootBuildContentModel(t *testing.T, build *schema.SchemaBuild) schema.ContentModelID {
	t.Helper()
	root := build.GlobalElements[mustQName(t, &build.Names, rootContentModelName)]
	typ, ok := build.Elements[root].Type.Complex()
	if !ok {
		t.Fatal("root type is not complex")
	}
	return build.ComplexTypes[typ].Content
}

func rootBuildAttributeUseSet(t *testing.T, build *schema.SchemaBuild) *schema.AttributeUseSet {
	t.Helper()
	root := build.GlobalElements[mustQName(t, &build.Names, "root")]
	typ, ok := build.Elements[root].Type.Complex()
	if !ok {
		t.Fatal("root type is not complex")
	}
	attrs := build.ComplexTypes[typ].Attrs
	if attrs == schema.NoAttributeUseSet {
		t.Fatal("root complex type has no attribute use set")
	}
	return &build.AttributeUseSets[attrs]
}

func complexBuildTypeIDByName(t *testing.T, build *schema.SchemaBuild, local string) schema.ComplexTypeID {
	t.Helper()
	typ, ok := build.GlobalTypes[mustQName(t, &build.Names, local)]
	if !ok {
		t.Fatalf("global type %q not found", local)
	}
	id, ok := typ.Complex()
	if !ok {
		t.Fatalf("global type %q is not complex", local)
	}
	return id
}

func simpleBuildTypeIDByName(t *testing.T, build *schema.SchemaBuild, local string) schema.SimpleTypeID {
	t.Helper()
	typ, ok := build.GlobalTypes[mustQName(t, &build.Names, local)]
	if !ok {
		t.Fatalf("global type %q not found", local)
	}
	id, ok := typ.Simple()
	if !ok {
		t.Fatalf("global type %q is not simple", local)
	}
	return id
}

func buildValueConstraint(t *testing.T, build *schema.SchemaBuild, id schema.SimpleTypeID, lexical string) *schema.ValueConstraint {
	t.Helper()
	resolver := value.Resolver{
		QName: func(lexical string) (value.ExpandedName, bool) {
			return value.ExpandedName{Local: lexical}, true
		},
		Notation: func(namespace, local string) bool {
			q, ok := build.Names.LookupQName(namespace, local)
			return ok && build.Notations[q]
		},
	}
	validated, err := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}).Validate(id, lexical, resolver, value.NeedCanonical|value.NeedIdentity)
	if err != nil {
		t.Fatalf("validate %q: %v", lexical, err)
	}
	return &schema.ValueConstraint{Lexical: lexical, Canonical: validated.CanonicalText(), Value: validated}
}

func TestPublishRejectsInvalidWildcards(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:any namespace="urn:b urn:a" processContents="lax" minOccurs="0"/>
      </xs:sequence>
      <xs:anyAttribute namespace="##other" processContents="skip"/>
    </xs:complexType>
  </xs:element>
</xs:schema>`
	wildcardByMode := func(t *testing.T, rt *schema.SchemaBuild, mode schema.WildcardMode) *schema.Wildcard {
		t.Helper()
		for i := range rt.Wildcards {
			if rt.Wildcards[i].Mode == mode {
				return &rt.Wildcards[i]
			}
		}
		t.Fatalf("wildcard mode %d not found", mode)
		return nil
	}
	mutations := []struct {
		name   string
		mutate func(t *testing.T, rt *schema.SchemaBuild)
	}{
		{
			name: "invalid process",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				wildcardByMode(t, rt, schema.WildcardList).Process = schema.ProcessContents(99)
			},
		},
		{
			name: "invalid mode",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				wildcardByMode(t, rt, schema.WildcardList).Mode = schema.WildcardMode(99)
			},
		},
		{
			name: "stale other field",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				ns, ok := rt.Names.LookupNamespace("urn:a")
				if !ok {
					t.Fatal("urn:a namespace not interned")
				}
				wildcardByMode(t, rt, schema.WildcardList).OtherThan = ns
			},
		},
		{
			name: "unnormalized namespace list",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				w := wildcardByMode(t, rt, schema.WildcardList)
				if len(w.Namespaces) < 2 {
					t.Fatalf("wildcard namespace list length = %d, want >= 2", len(w.Namespaces))
				}
				w.Namespaces[0], w.Namespaces[1] = w.Namespaces[1], w.Namespaces[0]
			},
		},
		{
			name: "invalid namespace id",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				wildcardByMode(t, rt, schema.WildcardOther).OtherThan = schema.NamespaceID(1 << 30)
			},
		},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			rt := mutableSchemaBuild(t, xsdText)
			if err := validateSchemaBuild(rt); err != nil {
				t.Fatalf("ValidateSchema() before mutation error = %v", err)
			}
			tc.mutate(t, rt)
			err := validateSchemaBuild(rt)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestPublishRejectsInconsistentValueConstraints(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:string" default="abc"/></xs:schema>`
	for _, mismatch := range []string{"canonical", "owner type"} {
		t.Run(mismatch, func(t *testing.T) {
			build := mutableSchemaBuild(t, xsdText)
			root := build.GlobalElements[mustQName(t, &build.Names, "root")]
			vc := build.Elements[root].ValueConstraint
			if mismatch == "canonical" {
				vc.Canonical = "other"
			} else {
				validated, err := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}).Validate(value.BuiltinType(value.PrimitiveBoolean), "true", value.Resolver{}, value.NeedCanonical|value.NeedIdentity)
				if err != nil {
					t.Fatal(err)
				}
				vc.Lexical, vc.Canonical, vc.Value = "true", "true", validated
			}
			expectCategoryCode(t, validateSchemaBuild(build), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestPublishRejectsValueConstraintThatNoLongerSatisfiesFacets(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Code">
    <xs:restriction base="xs:string">
      <xs:enumeration value="A"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:element name="root" type="Code" default="A"/>
</xs:schema>`
	rt := mutableSchemaBuild(t, xsdText)
	if err := validateSchemaBuild(rt); err != nil {
		t.Fatalf("ValidateSchema() before mutation error = %v", err)
	}
	rootID := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
	defaultValue := rt.Elements[rootID].ValueConstraint
	defaultValue.Lexical = "B"
	defaultValue.Canonical = "B"
	err := validateSchemaBuild(rt)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func TestPublishRejectsInvalidResolvedQNameReplay(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:t="urn:test">
  <xs:element name="root" type="xs:QName" default="t:item"/>
</xs:schema>`
	rt := mutableSchemaBuild(t, xsdText)
	if err := validateSchemaBuild(rt); err != nil {
		t.Fatalf("ValidateSchema() before mutation error = %v", err)
	}
	rootID := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
	defaultValue := rt.Elements[rootID].ValueConstraint
	defaultValue.Lexical = "bad::item"
	defaultValue.Canonical = schema.FormatExpandedName("urn:test", "item")
	defaultValue.ResolvedNames = []schema.ResolvedValueName{{Lexical: defaultValue.Lexical, NS: "urn:test", Local: "item"}}
	err := validateSchemaBuild(rt)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func TestPublishRejectsUnusedResolvedNameProof(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:t="urn:test">
  <xs:element name="root" type="xs:QName" default="t:item"/>
</xs:schema>`
	rt := mutableSchemaBuild(t, xsdText)
	if err := validateSchemaBuild(rt); err != nil {
		t.Fatalf("ValidateSchema() before mutation error = %v", err)
	}
	rootID := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
	defaultValue := rt.Elements[rootID].ValueConstraint
	defaultValue.ResolvedNames = append(defaultValue.ResolvedNames, schema.ResolvedValueName{Lexical: "t:other", NS: "urn:test", Local: "other"})
	err := validateSchemaBuild(rt)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

// A union can record one field twice: the first member resolves the QName and
// then fails its enumeration, and the second member resolves it again. The
// structural proof rule checks membership, not counts, so this valid build must
// pass; if the compiler records no duplicate, the test is a positive control.
func TestPublishAcceptsDuplicateUnionResolvedNameProof(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:t="urn:test">
  <xs:simpleType name="Other">
    <xs:restriction base="xs:QName"><xs:enumeration value="t:other"/></xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="Item">
    <xs:restriction base="xs:QName"><xs:enumeration value="t:item"/></xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="U"><xs:union memberTypes="Other Item"/></xs:simpleType>
  <xs:element name="root" type="U" default="t:item"/>
</xs:schema>`
	rt := mutableSchemaBuild(t, xsdText)
	if err := validateSchemaBuild(rt); err != nil {
		t.Fatalf("ValidateSchema() error = %v", err)
	}
	rootID := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
	t.Logf("recorded proof entries = %d", len(rt.Elements[rootID].ValueConstraint.ResolvedNames))
}

func TestPublishRejectsNondeterministicResolvedNameProof(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:p="urn:a">
  <xs:simpleType name="QNames">
    <xs:list itemType="xs:QName"/>
  </xs:simpleType>
  <xs:element name="root" type="QNames" default="p:x p:x"/>
</xs:schema>`
	rt := mutableSchemaBuild(t, xsdText)
	if err := validateSchemaBuild(rt); err != nil {
		t.Fatalf("ValidateSchema() before mutation error = %v", err)
	}
	rootID := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
	defaultValue := rt.Elements[rootID].ValueConstraint
	if len(defaultValue.ResolvedNames) != 2 {
		t.Fatalf("resolved names = %d, want 2", len(defaultValue.ResolvedNames))
	}
	canonical := schema.FormatExpandedName("urn:a", "x") + " " + schema.FormatExpandedName("urn:b", "x")
	defaultValue.ResolvedNames[1].NS = "urn:b"
	defaultValue.Canonical = canonical
	err := validateSchemaBuild(rt)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func TestPublishRejectsMixedValueConstraintIdentityPayload(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" default="text">
    <xs:complexType mixed="true"/>
  </xs:element>
</xs:schema>`
	rt := mutableSchemaBuild(t, xsdText)
	if err := validateSchemaBuild(rt); err != nil {
		t.Fatalf("ValidateSchema() before mutation error = %v", err)
	}
	rootID := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
	rt.Elements[rootID].ValueConstraint.Value = buildValueConstraint(t, rt, builtinSimpleValueIDForTest(t, "string"), "text").Value
	err := validateSchemaBuild(rt)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func TestPublishRejectsMixedValueConstraintResolvedNameProof(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" default="text">
    <xs:complexType mixed="true"/>
  </xs:element>
</xs:schema>`
	rt := mutableSchemaBuild(t, xsdText)
	if err := validateSchemaBuild(rt); err != nil {
		t.Fatalf("ValidateSchema() before mutation error = %v", err)
	}
	rootID := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
	rt.Elements[rootID].ValueConstraint.ResolvedNames = []schema.ResolvedValueName{{Lexical: "p:x", NS: "urn:test", Local: "x"}}
	err := validateSchemaBuild(rt)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func TestPublishRejectsInconsistentNameTable(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:string"/>
</xs:schema>`
	rt := mutableSchemaBuild(t, xsdText)
	if err := validateSchemaBuild(rt); err != nil {
		t.Fatalf("ValidateSchema() before mutation error = %v", err)
	}
	rt.Names = schema.NameTable{}
	err := validateSchemaBuild(rt)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func TestPublishRejectsGlobalNameMismatch(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="a" type="xs:string"/>
  <xs:element name="b" type="xs:string"/>
  <xs:attribute name="ga" type="xs:string"/>
  <xs:attribute name="gb" type="xs:string"/>
  <xs:simpleType name="t1">
    <xs:restriction base="xs:string"/>
  </xs:simpleType>
  <xs:simpleType name="t2">
    <xs:restriction base="xs:string"/>
  </xs:simpleType>
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="item" maxOccurs="unbounded">
          <xs:complexType>
            <xs:attribute name="id" type="xs:string"/>
            <xs:attribute name="id2" type="xs:string"/>
          </xs:complexType>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
    <xs:key name="k1">
      <xs:selector xpath="item"/>
      <xs:field xpath="@id"/>
    </xs:key>
    <xs:key name="k2">
      <xs:selector xpath="item"/>
      <xs:field xpath="@id2"/>
    </xs:key>
  </xs:element>
</xs:schema>`
	mutations := []struct {
		name   string
		mutate func(t *testing.T, rt *schema.SchemaBuild)
	}{
		{
			name: "global element points at other declaration",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.GlobalElements[mustQName(t, &rt.Names, "a")] = rt.GlobalElements[mustQName(t, &rt.Names, "b")]
			},
		},
		{
			name: "global attribute points at other declaration",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.GlobalAttributes[mustQName(t, &rt.Names, "ga")] = rt.GlobalAttributes[mustQName(t, &rt.Names, "gb")]
			},
		},
		{
			name: "global type points at other type",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.GlobalTypes[mustQName(t, &rt.Names, "t1")] = rt.GlobalTypes[mustQName(t, &rt.Names, "t2")]
			},
		},
		{
			name: "global identity points at other constraint",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.GlobalIdentities[mustQName(t, &rt.Names, "k1")] = rt.GlobalIdentities[mustQName(t, &rt.Names, "k2")]
			},
		},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			rt := mutableSchemaBuild(t, xsdText)
			if err := validateSchemaBuild(rt); err != nil {
				t.Fatalf("ValidateSchema() before mutation error = %v", err)
			}
			tc.mutate(t, rt)
			err := validateSchemaBuild(rt)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestPublishRejectsIdentityKindReferMismatch(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="item" maxOccurs="unbounded">
          <xs:complexType>
            <xs:attribute name="id" type="xs:string"/>
          </xs:complexType>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
    <xs:key name="k">
      <xs:selector xpath="item"/>
      <xs:field xpath="@id"/>
    </xs:key>
    <xs:keyref name="kr1" refer="k">
      <xs:selector xpath="item"/>
      <xs:field xpath="@id"/>
    </xs:keyref>
    <xs:keyref name="kr2" refer="k">
      <xs:selector xpath="item"/>
      <xs:field xpath="@id"/>
    </xs:keyref>
  </xs:element>
</xs:schema>`
	mutations := []struct {
		name   string
		mutate func(t *testing.T, rt *schema.SchemaBuild)
	}{
		{
			name: "key stores refer",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.Identities[rt.GlobalIdentities[mustQName(t, &rt.Names, "k")]].Refer = rt.GlobalIdentities[mustQName(t, &rt.Names, "kr1")]
			},
		},
		{
			name: "keyref missing refer",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.Identities[rt.GlobalIdentities[mustQName(t, &rt.Names, "kr1")]].Refer = schema.NoIdentityConstraint
			},
		},
		{
			name: "keyref references keyref",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.Identities[rt.GlobalIdentities[mustQName(t, &rt.Names, "kr1")]].Refer = rt.GlobalIdentities[mustQName(t, &rt.Names, "kr2")]
			},
		},
		{
			name: "keyref field count drift",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				kr := &rt.Identities[rt.GlobalIdentities[mustQName(t, &rt.Names, "kr1")]]
				kr.Fields = append(kr.Fields, schema.IdentityField{})
			},
		},
		{
			name: "missing selector",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.Identities[rt.GlobalIdentities[mustQName(t, &rt.Names, "k")]].Selector = nil
			},
		},
		{
			name: "missing fields",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				ic := &rt.Identities[rt.GlobalIdentities[mustQName(t, &rt.Names, "k")]]
				ic.Fields = nil
			},
		},
		{
			name: "field without paths",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				ic := &rt.Identities[rt.GlobalIdentities[mustQName(t, &rt.Names, "k")]]
				ic.Fields[0].Paths = nil
			},
		},
		{
			name: "selector wildcard stores ignored name",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				ic := &rt.Identities[rt.GlobalIdentities[mustQName(t, &rt.Names, "k")]]
				ic.Selector[0].Steps[0].Wildcard = true
				ic.Selector[0].Steps[0].Name = schema.QName{}
			},
		},
		{
			name: "self field stores ignored attribute",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				ic := &rt.Identities[rt.GlobalIdentities[mustQName(t, &rt.Names, "k")]]
				ic.Fields[0].Paths[0] = schema.IdentityFieldPath{
					Attribute: schema.IdentityStep{Name: mustQName(t, &rt.Names, "id")},
				}
			},
		},
		{
			name: "element field stores ignored attribute",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				ic := &rt.Identities[rt.GlobalIdentities[mustQName(t, &rt.Names, "k")]]
				ic.Fields[0].Paths[0] = schema.IdentityFieldPath{
					Steps: []schema.IdentityStep{{
						Name: mustQName(t, &rt.Names, "item"),
					}},
					Attribute: schema.IdentityStep{},
				}
			},
		},
		{
			name: "attribute wildcard stores ignored name",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				ic := &rt.Identities[rt.GlobalIdentities[mustQName(t, &rt.Names, "k")]]
				ic.Fields[0].Paths[0].Attribute = schema.IdentityStep{Name: mustQName(t, &rt.Names, "id"), Wildcard: true}
			},
		},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			rt := mutableSchemaBuild(t, xsdText)
			if err := validateSchemaBuild(rt); err != nil {
				t.Fatalf("ValidateSchema() before mutation error = %v", err)
			}
			tc.mutate(t, rt)
			err := validateSchemaBuild(rt)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestPublishRejectsAttributeUseSetIndexDrift(t *testing.T) {
	t.Run("stale index on empty uses", func(t *testing.T) {
		const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:anyAttribute processContents="lax"/>
    </xs:complexType>
  </xs:element>
</xs:schema>`
		rt := mutableSchemaBuild(t, xsdText)
		if err := validateSchemaBuild(rt); err != nil {
			t.Fatalf("ValidateSchema() before mutation error = %v", err)
		}
		set := rootBuildAttributeUseSet(t, rt)
		if len(set.Uses) != 0 {
			t.Fatalf("expected empty attribute uses, got %d", len(set.Uses))
		}
		set.Index = map[schema.QName]uint32{mustQName(t, &rt.Names, "root"): 5}
		err := validateSchemaBuild(rt)
		expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	})
	t.Run("missing index entry", func(t *testing.T) {
		const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:attribute name="a" type="xs:string"/>
      <xs:attribute name="b" type="xs:string"/>
    </xs:complexType>
  </xs:element>
</xs:schema>`
		rt := mutableSchemaBuild(t, schema)
		if err := validateSchemaBuild(rt); err != nil {
			t.Fatalf("ValidateSchema() before mutation error = %v", err)
		}
		set := rootBuildAttributeUseSet(t, rt)
		if len(set.Uses) != 2 {
			t.Fatalf("expected two attribute uses, got %d", len(set.Uses))
		}
		delete(set.Index, set.Uses[0].Name)
		err := validateSchemaBuild(rt)
		expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	})
}

func TestPublishedAttributeSlotsFollowCanonicalUses(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:attribute name="inherited" type="xs:string" fixed="fixed"/>
  <xs:element name="root">
    <xs:complexType>
      <xs:attribute name="plain" type="xs:string"/>
      <xs:attribute name="required" type="xs:string" use="required"/>
      <xs:attribute name="defaulted" type="xs:string" default=""/>
      <xs:attribute ref="inherited" use="required"/>
    </xs:complexType>
    <xs:key name="defaultKey"><xs:selector xpath="."/><xs:field xpath="@defaulted"/></xs:key>
  </xs:element>
</xs:schema>`
	build := mutableSchemaBuild(t, xsdText)
	uses := rootBuildAttributeUseSet(t, build).Uses
	rootID := build.GlobalElements[mustQName(t, &build.Names, "root")]
	typ := build.Elements[rootID].Type
	published, err := publishSchema(build)
	if err != nil {
		t.Fatal(err)
	}
	read, present, valid := published.AttributeUseSetForType(typ)
	if !present || !valid {
		t.Fatal("published attribute set missing")
	}
	checkSlots := func(t *testing.T) {
		t.Helper()
		for _, test := range []struct {
			name string
			got  schema.AttributeUseSlots
			want []uint32
		}{{"required", read.RequiredSlots(), []uint32{1, 3}}, {"constraints", read.ValueConstraintSlots(), []uint32{2, 3}}} {
			if test.got.Len() != len(test.want) {
				t.Fatalf("%s slots length = %d, want %d", test.name, test.got.Len(), len(test.want))
			}
			for i, want := range test.want {
				if got, ok := test.got.At(i); !ok || got != want {
					t.Fatalf("%s slot %d = %d, %v; want %d", test.name, i, got, ok, want)
				}
			}
		}
	}
	checkSlots(t)
	uses[1].Required = false
	uses[2].ValueConstraint.Canonical = "poison"
	uses[2].ValueConstraint = nil
	uses[3].Required = false
	uses[3].ValueConstraint.Canonical = "poison"
	uses[3].ValueConstraint = nil
	checkSlots(t)
	def, ok := read.UseAt(2)
	if !ok {
		t.Fatal("default use missing")
	}
	if constraint, present := def.AbsentValueConstraint(); !present || constraint.ApplicationText() != "" {
		t.Fatalf("empty default = %+v, %v", constraint, present)
	}
	if constraint, present := read.FixedValue(3); !present || constraint.ApplicationText() != "fixed" {
		t.Fatalf("fixed constraint = %+v, %v", constraint, present)
	}
	engine := validationRuntimeForTest(t, published)
	mustValidate(t, engine, `<root required="r" inherited="fixed"/>`)
	mustNotValidate(t, engine, `<root inherited="fixed"/>`, xsderrors.CodeValidationAttribute)
	mustNotValidate(t, engine, `<root required="r"/>`, xsderrors.CodeValidationAttribute)
	mustNotValidate(t, engine, `<root required="r" inherited="poison"/>`, xsderrors.CodeValidationAttribute)
	mustValidate(t, engine, `<root required="r" inherited="fixed"/>`)
}

func TestPublishRejectsIDAttributeSchemaInvariantDrift(t *testing.T) {
	t.Run("attribute declaration value constraint", func(t *testing.T) {
		rt := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:attribute name="a" type="xs:string"/>
</xs:schema>`)
		if err := validateSchemaBuild(rt); err != nil {
			t.Fatalf("ValidateSchema() before mutation error = %v", err)
		}
		attr := rt.GlobalAttributes[mustQName(t, &rt.Names, "a")]
		rt.Attributes[attr].Type = builtinSimpleValueIDForTest(t, "ID")
		rt.Attributes[attr].ValueConstraint = buildValueConstraint(t, rt, builtinSimpleValueIDForTest(t, "ID"), "abc")
		err := validateSchemaBuild(rt)
		expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	})
	t.Run("element declaration value constraint", func(t *testing.T) {
		rt := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:string"/>
</xs:schema>`)
		if err := validateSchemaBuild(rt); err != nil {
			t.Fatalf("ValidateSchema() before mutation error = %v", err)
		}
		root := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
		rt.Elements[root].Type = schema.SimpleRef(builtinSimpleValueIDForTest(t, "ID"))
		rt.Elements[root].ValueConstraint = buildValueConstraint(t, rt, builtinSimpleValueIDForTest(t, "ID"), "abc")
		err := validateSchemaBuild(rt)
		expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	})
	t.Run("attribute use value constraint", func(t *testing.T) {
		rt := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:attribute name="a" type="xs:string"/></xs:complexType>
  </xs:element>
</xs:schema>`)
		if err := validateSchemaBuild(rt); err != nil {
			t.Fatalf("ValidateSchema() before mutation error = %v", err)
		}
		set := rootBuildAttributeUseSet(t, rt)
		set.Uses[0].Type = builtinSimpleValueIDForTest(t, "ID")
		set.Uses[0].ValueConstraint = buildValueConstraint(t, rt, builtinSimpleValueIDForTest(t, "ID"), "abc")
		err := validateSchemaBuild(rt)
		expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	})
	t.Run("multiple ID attribute uses", func(t *testing.T) {
		rt := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:attribute name="a" type="xs:ID"/>
      <xs:attribute name="b" type="xs:string"/>
    </xs:complexType>
  </xs:element>
</xs:schema>`)
		if err := validateSchemaBuild(rt); err != nil {
			t.Fatalf("ValidateSchema() before mutation error = %v", err)
		}
		set := rootBuildAttributeUseSet(t, rt)
		set.Uses[1].Type = builtinSimpleValueIDForTest(t, "ID")
		err := validateSchemaBuild(rt)
		expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	})
}

func TestPublishRejectsBareNotationElementValueConstraint(t *testing.T) {
	rt := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:notation name="gif" public="image/gif"/>
  <xs:simpleType name="N"><xs:restriction base="xs:NOTATION"><xs:enumeration value="gif"/></xs:restriction></xs:simpleType>
  <xs:element name="root" type="N"/>
</xs:schema>`)
	if err := validateSchemaBuild(rt); err != nil {
		t.Fatalf("ValidateSchema() before mutation error = %v", err)
	}
	root := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
	notationQName, ok := rt.Names.LookupQName(vocab.XSDNamespaceURI, "NOTATION")
	if !ok {
		t.Fatal("missing NOTATION builtin QName")
	}
	notationID, ok := rt.GlobalTypes[notationQName].Simple()
	if !ok {
		t.Fatal("NOTATION builtin is not a simple type")
	}
	rt.Elements[root].Type = schema.SimpleRef(notationID)
	rt.Elements[root].ValueConstraint = buildValueConstraint(t, rt, notationID, "gif")
	err := validateSchemaBuild(rt)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func TestPublishRejectsZeroTypeID(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="CT"><xs:sequence/></xs:complexType>
  <xs:element name="root" type="CT"/>
</xs:schema>`
	mutations := []struct {
		name   string
		mutate func(t *testing.T, rt *schema.SchemaBuild)
	}{
		{
			name: "element type",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rootID := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
				rt.Elements[rootID].Type = schema.TypeID{}
			},
		},
		{
			name: "complex type base",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				ctID, ok := rt.GlobalTypes[mustQName(t, &rt.Names, "CT")].Complex()
				if !ok {
					t.Fatal("CT is not a complex type")
				}
				rt.ComplexTypes[ctID].Base = schema.TypeID{}
			},
		},
		{
			name: "global type",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.GlobalTypes[mustQName(t, &rt.Names, "CT")] = schema.TypeID{}
			},
		},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			rt := mutableSchemaBuild(t, xsdText)
			if err := validateSchemaBuild(rt); err != nil {
				t.Fatalf("ValidateSchema() before mutation error = %v", err)
			}
			tc.mutate(t, rt)
			err := validateSchemaBuild(rt)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestPublishRejectsInvalidSimpleFinalMask(t *testing.T) {
	build := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Plain"><xs:restriction base="xs:string"/></xs:simpleType>
</xs:schema>`)
	build.SimpleTypes[simpleBuildTypeIDByName(t, build, "Plain")].Final = schema.DerivationExtension
	_, err := publishSchema(build)
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func TestPublishRejectsBuiltinHandleDrift(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
	mutations := []struct {
		name   string
		mutate func(t *testing.T, rt *schema.SchemaBuild)
	}{
		{
			name: "builtin simple declaration has wrong name",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.SimpleTypes[builtinSimpleValueIDForTest(t, "string")].Name = rt.SimpleTypes[builtinSimpleValueIDForTest(t, "boolean")].Name
			},
		},
		{
			name: "global type binding drift",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				q, ok := rt.Names.LookupQName(vocab.XSDNamespaceURI, "string")
				if !ok {
					t.Fatal("xs:string name not found")
				}
				rt.GlobalTypes[q] = schema.SimpleRef(builtinSimpleValueIDForTest(t, "boolean"))
			},
		},
		{
			name: "missing builtin declaration table",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.Wildcards = nil
			},
		},
		{
			name: "anyType shape drift",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.ComplexTypes[rt.AnyType].ContentKind = schema.ContentElementOnly
			},
		},
		{
			name: "anyType wildcard drift",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				attrs := rt.ComplexTypes[rt.AnyType].Attrs
				rt.AttributeUseSets[attrs].Wildcard = schema.NoWildcard
			},
		},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			rt := mutableSchemaBuild(t, xsdText)
			if err := validateSchemaBuild(rt); err != nil {
				t.Fatalf("ValidateSchema() before mutation error = %v", err)
			}
			tc.mutate(t, rt)
			err := validateSchemaBuild(rt)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestPublishRejectsInvalidContentModelShape(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="r">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="a" type="xs:string"/>
        <xs:element name="b" type="xs:string" maxOccurs="unbounded"/>
      </xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`
	mutations := []struct {
		name   string
		mutate func(t *testing.T, rt *schema.SchemaBuild)
	}{
		{
			name: "invalid kind",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.Models[rootBuildContentModel(t, rt)].Kind = schema.ModelKind(255)
			},
		},
		{
			name: "invalid occurrence range",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				model := &rt.Models[rootBuildContentModel(t, rt)]
				model.Occurs = schema.Occurrence{Min: 2, Max: 1}
			},
		},
		{
			name: "any model is not the canonical anyType content",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				model := &rt.Models[rt.ComplexTypes[rt.AnyType].Content]
				model.Occurs = schema.Occurrence{Min: 0, Max: 1}
			},
		},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			rt := mutableSchemaBuild(t, xsdText)
			if err := validateSchemaBuild(rt); err != nil {
				t.Fatalf("ValidateSchema() before mutation error = %v", err)
			}
			tc.mutate(t, rt)
			err := validateSchemaBuild(rt)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestPublishRejectsInvalidComplexTypeShape(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence><xs:element name="child" type="xs:string"/></xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`
	mutations := []struct {
		name   string
		mutate func(t *testing.T, rt *schema.SchemaBuild, ct *schema.ComplexType)
	}{
		{
			name: "missing content",
			mutate: func(t *testing.T, rt *schema.SchemaBuild, ct *schema.ComplexType) {
				t.Helper()
				ct.Content = schema.NoContentModel
			},
		},
		{
			name: "missing attrs",
			mutate: func(t *testing.T, rt *schema.SchemaBuild, ct *schema.ComplexType) {
				t.Helper()
				ct.Attrs = schema.NoAttributeUseSet
			},
		},
		{
			name: "invalid content kind",
			mutate: func(t *testing.T, rt *schema.SchemaBuild, ct *schema.ComplexType) {
				t.Helper()
				ct.ContentKind = schema.ContentKind(255)
			},
		},
		{
			name: "invalid derivation",
			mutate: func(t *testing.T, rt *schema.SchemaBuild, ct *schema.ComplexType) {
				t.Helper()
				ct.Derivation = schema.DerivationKind(255)
			},
		},
		{
			name: "invalid block mask",
			mutate: func(t *testing.T, rt *schema.SchemaBuild, ct *schema.ComplexType) {
				t.Helper()
				ct.Block = schema.DerivationSubstitution
			},
		},
		{
			name: "invalid final mask",
			mutate: func(t *testing.T, rt *schema.SchemaBuild, ct *schema.ComplexType) {
				t.Helper()
				ct.Final = schema.DerivationSubstitution
			},
		},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			rt := mutableSchemaBuild(t, xsdText)
			if err := validateSchemaBuild(rt); err != nil {
				t.Fatalf("ValidateSchema() before mutation error = %v", err)
			}
			root := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
			ctID, ok := rt.Elements[root].Type.Complex()
			if !ok {
				t.Fatal("root type is not complex")
			}
			tc.mutate(t, rt, &rt.ComplexTypes[ctID])
			err := validateSchemaBuild(rt)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestPublishRejectsWildcardAndModelIDsOutsideTheirTables(t *testing.T) {
	t.Run("invalid base wildcard", func(t *testing.T) {
		rt := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base"><xs:anyAttribute namespace="##other" processContents="skip"/></xs:complexType>
  <xs:complexType name="Derived"><xs:complexContent><xs:restriction base="Base"/></xs:complexContent></xs:complexType>
</xs:schema>`)
		if err := validateSchemaBuild(rt); err != nil {
			t.Fatalf("ValidateSchema() before mutation error = %v", err)
		}
		base := complexBuildTypeIDByName(t, rt, "Base")
		set := &rt.AttributeUseSets[rt.ComplexTypes[base].Attrs]
		bad := schema.WildcardID(1 << 30)
		set.Wildcard = bad
		err := validateSchemaBuild(rt)
		expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	})
	t.Run("invalid model particle", func(t *testing.T) {
		rt := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base"><xs:sequence><xs:element name="a" type="xs:string"/></xs:sequence></xs:complexType>
  <xs:complexType name="Derived">
    <xs:complexContent><xs:restriction base="Base"><xs:sequence><xs:element name="a" type="xs:string"/></xs:sequence></xs:restriction></xs:complexContent>
  </xs:complexType>
</xs:schema>`)
		if err := validateSchemaBuild(rt); err != nil {
			t.Fatalf("ValidateSchema() before mutation error = %v", err)
		}
		base := complexBuildTypeIDByName(t, rt, "Base")
		model := &rt.Models[rt.ComplexTypes[base].Content]
		model.Particles[0] = schema.ModelParticle(schema.ContentModelID(1<<30), schema.Occurrence{Min: 1, Max: 1})
		err := validateSchemaBuild(rt)
		expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	})
}

func TestPublishRejectsInvalidElementMasks(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:string"/>
</xs:schema>`
	mutations := []struct {
		name   string
		mutate func(decl *schema.ElementDecl)
	}{
		{
			name: "invalid block",
			mutate: func(decl *schema.ElementDecl) {
				decl.Block = schema.DerivationList
			},
		},
		{
			name: "invalid final",
			mutate: func(decl *schema.ElementDecl) {
				decl.Final = schema.DerivationSubstitution
			},
		},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			rt := mutableSchemaBuild(t, xsdText)
			if err := validateSchemaBuild(rt); err != nil {
				t.Fatalf("ValidateSchema() before mutation error = %v", err)
			}
			root := rt.GlobalElements[mustQName(t, &rt.Names, "root")]
			tc.mutate(&rt.Elements[root])
			err := validateSchemaBuild(rt)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestPublishRejectsParticleWithStaleInactiveFields(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence><xs:element name="child" type="xs:string"/></xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`
	mutations := []struct {
		name   string
		mutate func(t *testing.T, rt *schema.SchemaBuild)
	}{
		{
			name: "model particle",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				for i := range rt.Models {
					for j := range rt.Models[i].Particles {
						p := &rt.Models[i].Particles[j]
						if p.Kind == schema.ParticleElement {
							p.Wildcard = 0
							return
						}
					}
				}
				t.Fatal("no element particle found")
			},
		},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			rt := mutableSchemaBuild(t, xsdText)
			if err := validateSchemaBuild(rt); err != nil {
				t.Fatalf("ValidateSchema() before mutation error = %v", err)
			}
			tc.mutate(t, rt)
			err := validateSchemaBuild(rt)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestPublishRejectsInconsistentComplexContent(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="S">
    <xs:simpleContent><xs:extension base="xs:string"/></xs:simpleContent>
  </xs:complexType>
  <xs:complexType name="E">
    <xs:sequence><xs:element name="child"/></xs:sequence>
  </xs:complexType>
  <xs:element name="s" type="S"/>
  <xs:element name="e" type="E"/>
</xs:schema>`
	complexID := func(t *testing.T, rt *schema.SchemaBuild, local string) schema.ComplexTypeID {
		t.Helper()
		typ := rt.GlobalTypes[mustQName(t, &rt.Names, local)]
		id, ok := typ.Complex()
		if !ok {
			t.Fatalf("%s is not a complex type", local)
		}
		return id
	}
	mutations := []struct {
		name   string
		mutate func(t *testing.T, rt *schema.SchemaBuild)
	}{
		{
			name: "text type without simple content",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.ComplexTypes[complexID(t, rt, "E")].TextType = builtinSimpleValueIDForTest(t, "string")
			},
		},
		{
			name: "simple content with particles",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				elementOnly := rt.ComplexTypes[complexID(t, rt, "E")]
				rt.ComplexTypes[complexID(t, rt, "S")].Content = elementOnly.Content
			},
		},
		{
			name: "simple content with invalid text type",
			mutate: func(t *testing.T, rt *schema.SchemaBuild) {
				t.Helper()
				rt.ComplexTypes[complexID(t, rt, "S")].TextType = schema.SimpleTypeID(1 << 30)
			},
		},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			rt := mutableSchemaBuild(t, xsdText)
			if err := validateSchemaBuild(rt); err != nil {
				t.Fatalf("ValidateSchema() before mutation error = %v", err)
			}
			tc.mutate(t, rt)
			err := validateSchemaBuild(rt)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestPublishedElementValueConstraints(t *testing.T) {
	build := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:fixed" xmlns:q="urn:default">
  <xs:complexType name="SimpleContent"><xs:simpleContent><xs:extension base="xs:string"/></xs:simpleContent></xs:complexType>
  <xs:complexType name="Mixed" mixed="true"/>
  <xs:element name="plain0" type="xs:string"/>
  <xs:element name="fixed" type="xs:decimal" fixed="5" abstract="true" nillable="true" block="restriction"/>
  <xs:element name="gap1" type="xs:string"/>
  <xs:element name="default" type="xs:string" default="shared"/>
  <xs:element name="gap2" type="xs:string"/>
  <xs:element name="fixedSharedA" type="xs:decimal" fixed="5"/>
  <xs:element name="gap3" type="xs:string"/>
  <xs:element name="fixedSharedB" type="xs:decimal" fixed="5"/>
  <xs:element name="simpleContent" type="SimpleContent" default="sc"/>
  <xs:element name="gap4" type="xs:string"/>
  <xs:element name="defaultShared" type="xs:string" default="shared"/>
  <xs:element name="emptyDefault" type="xs:string" default=""/>
  <xs:element name="mixed" type="Mixed" default="mixed"/>
  <xs:element name="fixedQName" type="xs:QName" fixed="p:item"/>
  <xs:element name="defaultQName" type="xs:QName" default="q:item"/>
</xs:schema>`)
	stringID, decimalID := builtinSimpleValueIDForTest(t, "string"), builtinSimpleValueIDForTest(t, "decimal")
	qnameID := value.BuiltinType(value.PrimitiveQName)
	simpleContent := schema.ComplexRef(complexBuildTypeIDByName(t, build, "SimpleContent"))
	mixed := schema.ComplexRef(complexBuildTypeIDByName(t, build, "Mixed"))
	tests := []struct {
		name, lexical, canonical       string
		owner                          schema.TypeID
		valueType                      schema.SimpleTypeID
		fixed, def, abstract, nillable bool
		block                          schema.DerivationMask
	}{
		{name: "plain0", owner: schema.SimpleRef(stringID)},
		{name: "fixed", owner: schema.SimpleRef(decimalID), valueType: decimalID, lexical: "5.0", canonical: "5.0", fixed: true, abstract: true, nillable: true, block: schema.DerivationRestriction},
		{name: "gap1", owner: schema.SimpleRef(stringID)},
		{name: "default", owner: schema.SimpleRef(stringID), valueType: stringID, lexical: "shared", canonical: "shared", def: true},
		{name: "gap2", owner: schema.SimpleRef(stringID)},
		{name: "fixedSharedA", owner: schema.SimpleRef(decimalID), valueType: decimalID, lexical: "5.0", canonical: "5.0", fixed: true},
		{name: "gap3", owner: schema.SimpleRef(stringID)},
		{name: "fixedSharedB", owner: schema.SimpleRef(decimalID), valueType: decimalID, lexical: "5.0", canonical: "5.0", fixed: true},
		{name: "simpleContent", owner: simpleContent, valueType: stringID, lexical: "sc", canonical: "sc", def: true},
		{name: "gap4", owner: schema.SimpleRef(stringID)},
		{name: "defaultShared", owner: schema.SimpleRef(stringID), valueType: stringID, lexical: "shared", canonical: "shared", def: true},
		{name: "emptyDefault", owner: schema.SimpleRef(stringID), valueType: stringID, def: true},
		{name: "mixed", owner: mixed, valueType: schema.NoSimpleType, lexical: "mixed", canonical: "mixed", def: true},
		{name: "fixedQName", owner: schema.SimpleRef(qnameID), valueType: qnameID, lexical: "p:item", canonical: "{urn:fixed}item", fixed: true},
		{name: "defaultQName", owner: schema.SimpleRef(qnameID), valueType: qnameID, lexical: "q:item", canonical: "{urn:default}item", def: true},
	}
	ids := make(map[string]schema.ElementID, len(tests))
	for _, test := range tests {
		q := mustQName(t, &build.Names, test.name)
		id, ok := build.GlobalElements[q]
		if !ok {
			t.Fatalf("element %q is missing from compiled fixture", test.name)
		}
		ids[test.name] = id
	}
	count := schema.ElementID(len(build.Elements)) //nolint:gosec // The fixed fixture contains fifteen element declarations.
	fixedAlias := build.Elements[ids["fixed"]].ValueConstraint
	defaultAlias := build.Elements[ids["default"]].ValueConstraint
	build.Elements[ids["fixedSharedA"]].ValueConstraint = fixedAlias
	build.Elements[ids["fixedSharedB"]].ValueConstraint = fixedAlias
	build.Elements[ids["defaultShared"]].ValueConstraint = defaultAlias
	published, err := publishSchema(build)
	if err != nil {
		t.Fatalf("PublishSchema() error = %v", err)
	}
	for phase, label := range []string{"published", "after source alias mutation"} {
		if phase == 1 {
			fixedAlias.Lexical, fixedAlias.Canonical, fixedAlias.Value = "poison", "poison", value.Value{}
			defaultAlias.Lexical, defaultAlias.Canonical, defaultAlias.Value = "poison", "poison", value.Value{}
		}
		for _, test := range tests {
			t.Run(label+"/"+test.name, func(t *testing.T) {
				id := ids[test.name]
				constraints, present, valid := published.ElementValueConstraints(id)
				if !present || !valid || constraints.OwnerType() != test.owner {
					t.Fatalf("ElementValueConstraints(%d) = %+v, %v, %v; want owner %v, present/valid", id, constraints, present, valid, test.owner)
				}
				fixed, hasFixed := constraints.FixedValue()
				def, hasDefault := constraints.DefaultValueConstraint()
				if hasFixed != test.fixed || hasDefault != test.def {
					t.Fatalf("fixed/default presence = %v/%v, want %v/%v", hasFixed, hasDefault, test.fixed, test.def)
				}
				value := def
				if test.fixed {
					value = fixed
				}
				if test.fixed || test.def {
					if value.ApplicationText() != test.lexical || value.CanonicalText() != test.canonical || value.Value().CanonicalText() != test.canonical || value.Value().Type() != test.valueType {
						t.Fatalf("constraint = lexical %q, canonical %q, value %+v; want %q, %q, type %d", value.ApplicationText(), value.CanonicalText(), value.Value(), test.lexical, test.canonical, test.valueType)
					}
				}
				if (!test.fixed && fixed != (schema.ValueConstraintRead{})) || (!test.def && def != (schema.ValueConstraintRead{})) {
					t.Fatalf("absent constraint retained value: fixed %+v, default %+v", fixed, def)
				}
				var typeStart, wantTypeStart schema.TypeStart
				if ok := published.TypeStart(test.owner, id, &wantTypeStart); !ok {
					t.Fatalf("TypeStart(%+v, %d) reported no start", test.owner, id)
				}
				start, ok := published.ElementStart(id, &typeStart)
				if !ok || start.Block != test.block || start.Abstract != test.abstract || start.Nillable != test.nillable || start.Fixed != test.fixed {
					t.Fatalf("ElementStart(%d) = %+v, %v; want block %v, abstract %v, nillable %v, fixed %v", id, start, ok, test.block, test.abstract, test.nillable, test.fixed)
				}
				if typeStart != wantTypeStart {
					t.Fatalf("ElementStart(%d) starts %+v, want the start of its declared type %+v", id, typeStart, wantTypeStart)
				}
				if rootID, ok := published.GlobalElement(published.ResolveName("", test.name)); !ok || rootID != id {
					t.Fatalf("GlobalElement(%q) = %d, %v; want %d", test.name, rootID, ok, id)
				}
			})
		}
	}
	for _, id := range []schema.ElementID{schema.NoElement, count, count + 1} {
		constraints, present, valid := published.ElementValueConstraints(id)
		if constraints != (schema.ElementValueConstraints{}) || present || valid != (id == schema.NoElement) {
			t.Fatalf("ElementValueConstraints(%d) = %+v, %v, %v; want zero, absent, validity %v", id, constraints, present, valid, id == schema.NoElement)
		}
		fixed, hasFixed := constraints.FixedValue()
		def, hasDefault := constraints.DefaultValueConstraint()
		if hasFixed || hasDefault || fixed != (schema.ValueConstraintRead{}) || def != (schema.ValueConstraintRead{}) {
			t.Fatalf("absent element retained constraints: fixed %+v/%v, default %+v/%v", fixed, hasFixed, def, hasDefault)
		}
	}
}

func builtinSimpleValueIDForTest(t *testing.T, local string) value.TypeID {
	t.Helper()
	id, ok := builtinTypeID(local)
	if !ok {
		t.Fatalf("builtin simple type %q not found", local)
	}
	return id
}

const exactConstraintOwnerSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
 <xs:simpleType name="U"><xs:union memberTypes="xs:string xs:integer"/></xs:simpleType>
 <xs:attribute name="ga" type="U" default="owner-value"/>
 <xs:element name="value" type="U" default="owner-value"/>
 <xs:element name="root"><xs:complexType><xs:attribute name="la" type="U" default="owner-value"/></xs:complexType></xs:element>
</xs:schema>`

func TestPublishRejectsMemberTypedConstraintCacheAndRetries(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		context    string
		constraint func(*testing.T, *schema.SchemaBuild) *schema.ValueConstraint
	}{
		{name: "element", context: "element declaration default", constraint: func(t *testing.T, build *schema.SchemaBuild) *schema.ValueConstraint {
			t.Helper()
			id := build.GlobalElements[mustQName(t, &build.Names, "value")]
			return build.Elements[id].ValueConstraint
		}},
		{name: "attribute declaration", context: "attribute declaration default", constraint: func(t *testing.T, build *schema.SchemaBuild) *schema.ValueConstraint {
			t.Helper()
			id := build.GlobalAttributes[mustQName(t, &build.Names, "ga")]
			return build.Attributes[id].ValueConstraint
		}},
		{name: "attribute use", context: "attribute use default", constraint: func(t *testing.T, build *schema.SchemaBuild) *schema.ValueConstraint {
			t.Helper()
			return rootBuildAttributeUseSet(t, build).Uses[0].ValueConstraint
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			build := mutableSchemaBuild(t, exactConstraintOwnerSchema)
			constraint := tc.constraint(t, build)
			original := constraint.Value
			// An independently valid member payload preserves application text.
			// Only the cached Value changes; lexical/canonical fields stay intact.
			member := buildValueConstraint(t, build, builtinSimpleValueIDForTest(t, "string"), "owner-value").Value
			constraint.Value = member
			published, err := publishSchema(build)
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if published != nil || !ok || diagnostic.Category() != xsderrors.CategoryInternal || diagnostic.Code() != xsderrors.CodeInternalInvariant || diagnostic.Message() != tc.context || diagnostic.Cause() == nil || diagnostic.Cause().Error() != "value type does not match owner type" {
				t.Fatalf("member-typed cache publication = %v,%v; want contextual owner invariant", published, err)
			}
			if constraint.Value.Type() != member.Type() || constraint.Lexical != "owner-value" || constraint.Canonical != "owner-value" {
				t.Fatal("failed publication mutated constraint cache")
			}
			constraint.Value = original
			published, err = publishSchema(build)
			if err != nil || published == nil {
				t.Fatalf("same-build repaired publication = %v,%v", published, err)
			}
		})
	}
}

func TestBuiltinDeclarationIdentityRejectsConsistentRenameAndRetries(t *testing.T) {
	t.Parallel()
	build := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	stringID, stringOK := builtinTypeID("string")
	booleanID, booleanOK := builtinTypeID("boolean")
	if !stringOK || !booleanOK {
		t.Fatal("canonical value IDs missing")
	}
	stringName, booleanName := build.SimpleTypes[stringID].Name, build.SimpleTypes[booleanID].Name
	anyTypeName, nameOK := build.Names.LookupQName(vocab.XSDNamespaceURI, "anyType")
	anyType, typeOK := build.GlobalTypes[anyTypeName]
	if !nameOK || !typeOK {
		t.Fatal("xs:anyType binding missing")
	}
	build.SimpleTypes[stringID].Name, build.SimpleTypes[booleanID].Name = booleanName, stringName
	build.GlobalTypes[stringName], build.GlobalTypes[booleanName] = schema.SimpleRef(booleanID), schema.SimpleRef(stringID)
	published, err := publishSchema(build)
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if published != nil || !ok || diagnostic.Category() != xsderrors.CategoryInternal || diagnostic.Code() != xsderrors.CodeInternalInvariant {
		t.Fatalf("renamed builtin publication: schema=%v err=%v", published, err)
	}
	if build.SimpleTypes[stringID].Name != booleanName || build.SimpleTypes[booleanID].Name != stringName || build.GlobalTypes[stringName] != schema.SimpleRef(booleanID) || build.GlobalTypes[booleanName] != schema.SimpleRef(stringID) || build.GlobalTypes[anyTypeName] != anyType {
		t.Fatal("failed publication changed declarations or bindings")
	}
	build.SimpleTypes[stringID].Name, build.SimpleTypes[booleanID].Name = stringName, booleanName
	build.GlobalTypes[stringName], build.GlobalTypes[booleanName] = schema.SimpleRef(stringID), schema.SimpleRef(booleanID)
	published, err = publishSchema(build)
	if err != nil || published == nil {
		t.Fatalf("same-build publication retry: schema=%v err=%v", published, err)
	}
	if !reflect.DeepEqual(*build, schema.SchemaBuild{}) {
		t.Fatal("successful retry did not consume the build")
	}
}

func TestAllocatedAnyTypeBindingRejectsConsistentRenameAndRetries(t *testing.T) {
	t.Parallel()
	build := mutableSchemaBuild(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="Other"/></xs:schema>`)
	anyName, anyNameOK := build.Names.LookupQName(vocab.XSDNamespaceURI, "anyType")
	otherName, otherNameOK := build.Names.LookupQName("", "Other")
	anyRef, anyRefOK := build.GlobalTypes[anyName]
	otherRef, otherRefOK := build.GlobalTypes[otherName]
	anyID, anyComplex := anyRef.Complex()
	otherID, otherComplex := otherRef.Complex()
	if !anyNameOK || !otherNameOK || !anyRefOK || !otherRefOK || !anyComplex || !otherComplex {
		t.Fatal("complex declaration bindings missing")
	}
	build.ComplexTypes[anyID].Name, build.ComplexTypes[otherID].Name = otherName, anyName
	build.GlobalTypes[anyName], build.GlobalTypes[otherName] = otherRef, anyRef
	published, err := publishSchema(build)
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if published != nil || !ok || diagnostic.Category() != xsderrors.CategoryInternal || diagnostic.Code() != xsderrors.CodeInternalInvariant {
		t.Fatalf("renamed allocated builtin publication: schema=%v err=%v", published, err)
	}
	if build.ComplexTypes[anyID].Name != otherName || build.ComplexTypes[otherID].Name != anyName || build.GlobalTypes[anyName] != otherRef || build.GlobalTypes[otherName] != anyRef {
		t.Fatal("failed publication changed complex declarations or bindings")
	}
	build.ComplexTypes[anyID].Name, build.ComplexTypes[otherID].Name = anyName, otherName
	build.GlobalTypes[anyName], build.GlobalTypes[otherName] = anyRef, otherRef
	published, err = publishSchema(build)
	if err != nil || published == nil {
		t.Fatalf("same-build allocated builtin retry: schema=%v err=%v", published, err)
	}
	if !reflect.DeepEqual(*build, schema.SchemaBuild{}) {
		t.Fatal("successful retry did not consume the build")
	}
}

func TestPublishSchemaRejectsSimpleTypeAvailabilityThatDiffersFromSimpleTypes(t *testing.T) {
	t.Parallel()

	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:simpleType><xs:restriction base="xs:string"><xs:maxLength value="3"/></xs:restriction></xs:simpleType></xs:element></xs:schema>`
	for _, tc := range []struct {
		name  string
		delta int
	}{
		{name: "missing entry", delta: -1},
		{name: "entry without simple type", delta: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			build := mutableSchemaBuild(t, xsdText)
			schema.ResizeSimpleTypeAvailabilityForTest(build, tc.delta)
			published, err := publishSchema(build)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if published != nil {
				t.Fatal("PublishSchema() returned a schema whose availability table differs from its simple types")
			}
		})
	}
}

func TestPublishSchemaRejectsANamedAnonymousType(t *testing.T) {
	t.Parallel()
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="complex"><xs:complexType/></xs:element>
  <xs:element name="simple"><xs:simpleType><xs:restriction base="xs:string"/></xs:simpleType></xs:element>
</xs:schema>`
	if published, err := publishSchema(mutableSchemaBuild(t, xsdText)); err != nil || published == nil {
		t.Fatalf("PublishSchema() of unaltered anonymous types = %v, %v", published, err)
	}
	for _, element := range []string{"complex", "simple"} {
		t.Run(element, func(t *testing.T) {
			t.Parallel()
			build := mutableSchemaBuild(t, xsdText)
			name := mustQName(t, &build.Names, element)
			typ := build.Elements[build.GlobalElements[name]].Type
			if id, ok := typ.Complex(); ok {
				build.ComplexTypes[id].Name = name
			} else {
				id, _ := typ.Simple()
				build.SimpleTypes[id].Name = name
			}
			published, err := publishSchema(build)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if published != nil || !strings.Contains(err.Error(), "non-global "+element+" type has a name") {
				t.Fatalf("PublishSchema() = %v, %v; want the named non-global %s type rejected", published, err, element)
			}
		})
	}
}

func TestPublishSchemaRejectsAGlobalTypeWithAnUninternedName(t *testing.T) {
	t.Parallel()
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="complex"/>
  <xs:simpleType name="simple"><xs:restriction base="xs:string"/></xs:simpleType>
</xs:schema>`
	const widerXSDText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="complex"/>
  <xs:simpleType name="simple"><xs:restriction base="xs:string"/></xs:simpleType>
  <xs:complexType name="foreign"/>
</xs:schema>`
	for _, kind := range []string{"complex", "simple"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			build := mutableSchemaBuild(t, xsdText)
			typ := build.GlobalTypes[mustQName(t, &build.Names, kind)]
			uninterned := mustQName(t, &mutableSchemaBuild(t, widerXSDText).Names, "foreign")
			if id, ok := typ.Complex(); ok {
				build.ComplexTypes[id].Name = uninterned
			} else {
				id, _ := typ.Simple()
				build.SimpleTypes[id].Name = uninterned
			}
			published, err := publishSchema(build)
			expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if published != nil || !strings.Contains(err.Error(), "global "+kind+" type is missing its exact name binding") {
				t.Fatalf("PublishSchema() = %v, %v; want the global %s type with an uninterned name rejected", published, err, kind)
			}
		})
	}
}

func builtinTypeID(local string) (value.TypeID, bool) {
	for id := range value.BuiltinTypeCount {
		if name, _ := value.BuiltinTypeName(id); name == local {
			return id, true
		}
	}
	return value.NoType, false
}
