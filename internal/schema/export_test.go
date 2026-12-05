package schema

import (
	"bytes"
	"slices"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/xmlstream"
)

type Compiler = compiler

type ComplexTypeID = complexTypeID

func (t TypeID) Complex() (ComplexTypeID, bool) { return t.complexID() }

func (t TypeID) Simple() (SimpleTypeID, bool) { return t.simpleID() }

type SchemaBuild = schemaBuild

var PublishSchema = publishSchema

var NormalizeOptionsForTest = normalizeOptions

// BuiltinNameCountForTest returns the names a compiler interns for the
// built-in components, the least positive MaxSchemaNames it admits.
func BuiltinNameCountForTest() (int, error) {
	limits, err := normalizeOptions(Options{})
	if err != nil {
		return 0, err
	}
	c, err := newCompiler(limits)
	if err != nil {
		return 0, err
	}
	return c.rt.Names.NameCount(), nil
}

const (
	DerivationSubstitutionForTest = derivationSubstitution
	DerivationListForTest         = derivationList
)

// newTestSchemaBuild returns an empty build over names with an unlimited
// dependency budget and a value builder at the default limits.
func newTestSchemaBuild(names nameTable) schemaBuild {
	limits, err := normalizeOptions(Options{})
	if err != nil {
		panic(err)
	}
	return newSchemaBuild(names, testDependencyWork(), newSchemaValueBuilder(limits))
}

// ValidateBuildForTest checks construction invariants without consuming the
// value builder, so fault-injection tests can validate then mutate a fixture.
func ValidateBuildForTest(build *schemaBuild) error {
	return validateSchema(&publicationAudit{build: build, contentModelWork: unlimitedContentModelWork})
}

// SchemaNode exposes parsed semantic nodes to package-boundary white-box tests.
type SchemaNode = schemaNode

// NewCompilerForTest creates a compiler for package-boundary regression tests.
func NewCompilerForTest(limits compileLimits) (*Compiler, error) {
	return newCompiler(limits)
}

// LoadForTest loads schema sources into the compiler for white-box tests.
func (c *compiler) LoadForTest(sources []source.Source) error {
	return c.loadOwned(slices.Clone(sources))
}

// IndexForTest indexes loaded schema documents for white-box tests.
func (c *compiler) IndexForTest() error {
	return c.index()
}

// CompileGlobalsForTest compiles indexed global declarations for white-box tests.
func (c *compiler) CompileGlobalsForTest() error {
	return c.compileGlobals()
}

// compileReachedContentModelsForTest compiles the content models complex types
// reach, as finalization does, for white-box tests.
func (c *compiler) compileReachedContentModelsForTest() error {
	reached, err := c.complexTypeReachableModels()
	if err != nil {
		return err
	}
	if err := c.detachUnreachableComponents(); err != nil {
		return err
	}
	return c.compileContentModels(reached)
}

// RuntimeForTest returns the compiler-owned mutable runtime for white-box tests.
func (c *compiler) RuntimeForTest() *schemaBuild {
	return &c.rt
}

// NameInternerIsZeroForTest reports whether the compiler name interner was cleared.
func (c *compiler) NameInternerIsZeroForTest() bool {
	return c.rt.Names.NameCount() == 0
}

// DocumentNamesForTest returns loaded schema document names in compiler order.
func (c *compiler) DocumentNamesForTest() []string {
	names := make([]string, 0, len(c.plan.documents))
	for _, document := range c.plan.documents {
		names = append(names, document.doc.name)
	}
	return names
}

// ParseSchemaRootForTest parses a schema document and returns its root node.
func ParseSchemaRootForTest(data []byte, limits compileLimits) (*SchemaNode, error) {
	doc, err := parseSchemaDocument("test.xsd", "test.xsd", bytes.NewReader(data), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
	if err != nil {
		return nil, err
	}
	return doc.root, nil
}

func retainedNodeCount(n *schemaNode) int {
	count := 1
	for _, child := range n.children {
		count += retainedNodeCount(child)
	}
	return count
}

// ChildForTest returns a semantic child by document order for package-boundary
// parser tests.
func (n *schemaNode) ChildForTest(index int) *schemaNode {
	if n == nil || index < 0 || index >= len(n.children) {
		return nil
	}
	return n.children[index]
}

// ChildrenForTest returns semantic children in document order for parser
// tests. The returned slice is a read-only snapshot.
func (n *schemaNode) ChildrenForTest() []*schemaNode {
	if n == nil {
		return nil
	}
	return slices.Clone(n.children)
}

// NamespaceLookupForTest exposes one retained namespace lookup for parser
// isolation tests. Nodes without deferred QName interpretation intentionally
// return no bindings.
func (n *schemaNode) NamespaceLookupForTest(prefix string) (string, bool) {
	if n == nil || n.valueNamespaces == 0 {
		return "", false
	}
	binding, ok := n.lookupValuePrefix(prefix)
	return binding.uri, ok
}

// PublishCompilerRuntimeForTest publishes a compiler runtime for white-box tests.
func PublishCompilerRuntimeForTest(c *Compiler) (*Schema, error) {
	return c.publishSchema()
}

// StepNamesForTest returns the names of the path's element steps in order.
func (p IdentityPathProgramRead) StepNamesForTest() []QName {
	names := make([]QName, len(p.steps))
	for i, step := range p.steps {
		names[i] = step.Name
	}
	return names
}

// DescendantForTest reports whether the path matches below its base at any
// depth.
func (p IdentityPathProgramRead) DescendantForTest() bool {
	return p.descendant
}

// PublishedContentModelCountForTest reports how many content models
// publication retained.
func (rt *Schema) PublishedContentModelCountForTest() int {
	return len(rt.program.CompiledModels)
}

// Aliases expose unexported identifiers to the external schema_test package.
const (
	CompiledModelAll          = compiledModelAll
	ContentElementOnly        = contentElementOnly
	ContentMixed              = contentMixed
	DeclarationScopeGlobal    = declarationScopeGlobal
	DeclarationScopeInvalid   = declarationScopeInvalid
	DeclarationScopeNonGlobal = declarationScopeNonGlobal
	ModelChoice               = modelChoice
	ModelSequence             = modelSequence
	NoAttributeUseSet         = noAttributeUseSet
	NoContentModel            = noContentModel
	NoIdentityConstraint      = noIdentityConstraint
	ParticleElement           = particleElement
	WildcardList              = wildcardList
	WildcardOther             = wildcardOther
)

type (
	AttributeUseSet   = attributeUseSet
	CompiledModel     = compiledModelRead
	ComplexType       = complexTypeMetadata
	ContentKind       = complexContentVariety
	ContentModel      = contentModelNode
	ContentModelID    = contentModelID
	DerivationKind    = derivationKind
	ElementDecl       = elementDecl
	IdentityField     = identityField
	IdentityFieldPath = identityFieldPath
	IdentityStep      = identityStep
	ModelKind         = modelKind
	NameTable         = nameTable
	NamespaceID       = namespaceID
	Occurrence        = occurrence
	Particle          = contentParticle
	SimpleType        = simpleType
	ValueConstraint   = valueConstraint
	Wildcard          = wildcardComponent
	WildcardMode      = wildcardMode
)

var (
	ComplexRef    = complexRef
	SimpleRef     = simpleRef
	ModelParticle = modelParticle
)

// ResizeSimpleTypeAvailabilityForTest shortens or extends the simple type
// availability table by delta entries so publication tests can corrupt it.
func ResizeSimpleTypeAvailabilityForTest(build *schemaBuild, delta int) {
	if delta < 0 {
		build.simpleTypeUnavailable = build.simpleTypeUnavailable[:len(build.simpleTypeUnavailable)+delta]
		return
	}
	build.simpleTypeUnavailable = append(build.simpleTypeUnavailable, make([]bool, delta)...)
}

// FormatExpandedName formats a namespace URI and local name as an expanded XML name.
func FormatExpandedName(ns, local string) string {
	if ns == "" {
		return local
	}
	return "{" + ns + "}" + local
}
