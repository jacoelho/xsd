package schema

import (
	"encoding/xml"
	"errors"
	"math"
	"slices"
	"strconv"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// maxComponentDependencyDepth is the most components one chain of component
// dependencies may hold, independently of XML nesting depth: a component, a
// component it derives from, references or declares inline, and so on down.
// It bounds the stack of component compilation, restriction normalization and
// the walks along value dependency chains; dependency work bounds total
// effort. componentScope counts a chain the same in whatever order its
// components compile.
const maxComponentDependencyDepth = 1024

// errComponentDependencyDepth is the one diagnostic of
// maxComponentDependencyDepth.
var errComponentDependencyDepth = xsderrors.New(xsderrors.CodeSchemaLimit, "schema component dependency depth exceeds the fixed limit of "+strconv.Itoa(maxComponentDependencyDepth), nil)

// Compile compiles the schema set rooted at sources under opts. It takes
// ownership of sources and reorders the slice.
func Compile(opts Options, sources []source.Source) (*Schema, error) {
	limits, err := NormalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, xsderrors.New(xsderrors.CodeSchemaNoSources, "at least one schema source is required", nil)
	}
	// Bounds the caller's explicit list; documents, explicit and
	// resolver-loaded, are counted when the loader registers them.
	if len(sources) > limits.MaxSchemaSources {
		return nil, xsderrors.New(xsderrors.CodeSchemaLimit, "schema source count exceeds "+optionMaxSchemaSources, nil)
	}
	c, err := newCompiler(limits)
	if err != nil {
		return nil, err
	}
	for _, src := range sources {
		if src.Name() == "" {
			return nil, xsderrors.New(xsderrors.CodeSchemaRead, "schema source name is required", nil)
		}
	}
	return c.compileSources(sources)
}

// compileSources indexes only after loading has planned every effective
// target namespace, because chameleon documents are indexed once per context.
func (c *compiler) compileSources(owned []source.Source) (*Schema, error) {
	if err := c.loadOwned(owned); err != nil {
		return nil, untypedFailure(err)
	}
	rt, err := c.compileLoaded()
	if err != nil {
		return nil, c.locateSetWideLimit(untypedFailure(err))
	}
	return rt, nil
}

func (c *compiler) compileLoaded() (*Schema, error) {
	if err := c.index(); err != nil {
		return nil, err
	}
	if err := c.reserveIndexedComponentStorage(); err != nil {
		return nil, err
	}
	if err := c.compileGlobals(); err != nil {
		return nil, err
	}
	return c.publishSchema()
}

// locateSetWideLimit locates a schema.limit failure that no component scope
// located. Name indexing, substitution closure, the checks of the builtin
// anyType content model and the publication audit work on the whole schema
// set, so locateSetWide places their limit failures.
// Other diagnostics are returned unchanged.
func (c *compiler) locateSetWideLimit(err error) error {
	if !isSchemaLimit(err) {
		return err
	}
	return locateSetWide(c.plan.documents, err)
}

// reserveIndexedComponentStorage avoids repeated growth while the indexed
// global declarations are converted into compiler-owned records. Anonymous
// components may still extend these slices during compilation.
func (c *compiler) reserveIndexedComponentStorage() error {
	c.rt.SimpleTypes = slices.Grow(c.rt.SimpleTypes, len(c.simpleComponents))
	c.rt.simpleTypeUnavailable = slices.Grow(c.rt.simpleTypeUnavailable, len(c.simpleComponents))
	// Value capacity counts total nonbuiltin slots, including existing intrinsics.
	valueTypes := len(c.rt.SimpleTypes) - int(value.BuiltinTypeCount) + len(c.simpleComponents)
	if err := c.rt.valueBuilder.ReserveCapacity(valueTypes); err != nil {
		return schemaValueError(c.limits, xsderrors.CodeSchemaFacet, "simple type", err)
	}
	return nil
}

// Compiler bindings borrow completed plan rows through deferred compilation.
type schemaComponent struct {
	ctx  *schemaSetDocument
	node *schemaNode
}

func (c schemaComponent) sourceNode() *schemaNode {
	return c.node
}

type compilerIndexState struct {
	simpleComponents         map[QName]schemaComponent
	complexComponents        map[QName]schemaComponent
	elementComponents        map[QName]schemaComponent
	attributeComponents      map[QName]schemaComponent
	groupComponents          map[QName]schemaComponent
	attributeGroupComponents map[QName]schemaComponent
	// builtinRedeclarations holds, by name, the type declarations of schema
	// documents that name a built-in type. The built-in keeps the name
	// (docs/spec/INTERPRETATIONS.md I-057), and each declaration is compiled
	// as a type nothing references, so its own rules still apply. The map is
	// nil until a document holds such a declaration.
	builtinRedeclarations map[QName]schemaComponent
}

type compilerBuildState struct {
	attrGroupDone    map[QName]compiledAttributeGroup
	localDone        map[schemaNodeKey]ElementID
	identityDeclared map[schemaNodeKey]IdentityConstraintID
	identitySources  []*schemaNode
	// identityPathsByNode holds the interned paths of each compiled identity
	// constraint node, keyed without a document context; see identityPaths.
	identityPathsByNode map[schemaNodeKey]identityConstraintPaths
	// identityDeclarations is the name of every identity constraint
	// declareAllIdentityConstraints declares, by ID, so a keyref refer
	// resolves before the referenced constraint's local name is interned
	// (nameIdentityConstraint). identityNames indexes it by name; reserveIdentity
	// writes both.
	identityDeclarations      []declaredIdentityName
	identityNames             map[declaredIdentityName]IdentityConstraintID
	complexDefinitions        []complexTypeDefinition
	pendingElementConstraints []pendingElementConstraint
	unionMembers              unionMemberScratch
	unionMemberEntries        int
	attributeUseCount         uint32
}

// declaredIdentityName is the name of a declared identity constraint: its
// namespace, interned, and its local name, which is not interned until the
// constraint is named. No index of constraints holds a namespace name.
type declaredIdentityName struct {
	local     string
	namespace namespaceID
}

type compilerCycleState struct {
	compilingSimple  map[QName]bool
	compilingAttrGrp map[QName]bool
	compilingModel   map[schemaNodeKey]bool
}

// modelDefiners holds, for each model, the complex type whose definition
// created it, or noComplexType for a model a named group, a zero-count
// particle or a builtin created.
type compilerModelState struct {
	modelDone             map[schemaNodeKey]compiledModelGroup
	modelSources          []*schemaNode
	modelDefiners         []complexTypeID
	deferredModelChildren []schemaComponent
}

type compiler struct {
	compilerBuildState
	compilerCycleState
	compilerIndexState
	compilerModelState

	contentAnalysis *contentModelAnalysis

	// patterns is lent to start-tag admission while the schema set loads;
	// see schemaPatterns.
	patterns schemaPatterns

	plan           schemaPlan
	literalNames   literalNames
	rt             schemaBuild
	contentWork    workBudget
	dependencyWork workBudget
	limits         Limits
	missingSimple  SimpleTypeID
	// componentDepth counts the open component scopes. componentReach is the
	// deepest position, counted like componentDepth, that the dependencies of
	// the innermost open component extend to. componentScope writes both.
	componentDepth uint16
	componentReach uint16
}

// spendComponentDependency charges one component reference. Callers spend
// before consulting their compiled-component cache, so a cache hit is still
// charged and repeated references cannot evade the dependency budget.
func (c *compiler) spendComponentDependency(n *schemaNode) error {
	if err := c.dependencyWork.spend(1); err != nil {
		if n != nil {
			return withSchemaCompileLocation(n, err)
		}
		return err
	}
	return nil
}

// componentScope is the open compile scope of one component, opened both to
// compile the component and for each check made on it after compilation:
// Element Declarations Consistent, the walk to the models complex types reach,
// Unique Particle Attribution and automaton construction at the source of the
// content model, restriction at the derived type's definition, and keyref
// references at the keyref.
// leave fills the missing path and line of a diagnostic leaving the component
// from its node, so a budget or admission failure raised anywhere inside the
// component names its document. A location attached deeper (an inner
// component or a reference node) is not overwritten, so the innermost
// enclosing component wins over the referring site. A scope with no node is
// set-wide work; locateSetWideLimit locates its limit failures.
//
// The scopes also enforce maxComponentDependencyDepth. A dependency that
// compiles inside the scope opens a scope of its own, and one that compiled
// earlier extends the scope by the depth it recorded then (reuseComponent),
// so a chain counts the same components whichever of them compiled first. A
// component a later reference can find compiled records dependencyDepth in
// the record that reference reads: its declaration, model or definition
// record, or its compiledAttributeGroup. The failure carries no location: the
// reference that reached for the dependency locates it, or else the component
// holding that reference.
type componentScope struct {
	compiler   *compiler
	node       *schemaNode
	outerReach uint16
}

// enterComponent opens the compile scope of the component at n. The caller
// defers leave with the address of its named error result in the same
// function, so the depth is restored when the component's work returns.
func (c *compiler) enterComponent(n *schemaNode) (componentScope, error) {
	if c.componentDepth >= maxComponentDependencyDepth {
		return componentScope{}, errComponentDependencyDepth
	}
	scope := componentScope{compiler: c, node: n, outerReach: c.componentReach}
	c.componentDepth++
	c.componentReach = c.componentDepth
	return scope, nil
}

// reuseComponent counts, in the open scope, a dependency on a component that
// compiled earlier with dependency depth depth.
func (c *compiler) reuseComponent(depth uint16) error {
	depth += c.componentDepth
	if depth > maxComponentDependencyDepth {
		return errComponentDependencyDepth
	}
	c.componentReach = max(c.componentReach, depth)
	return nil
}

// dependencyDepth returns the dependency depth of the scope's component. It
// is complete once the component's dependencies have compiled, and read from
// the scope itself, not from a scope opened inside it.
func (s componentScope) dependencyDepth() uint16 {
	return s.compiler.componentReach - s.compiler.componentDepth + 1
}

// leave closes the scope and locates *errp at the scope's node when *errp
// carries no location yet.
func (s componentScope) leave(errp *error) {
	c := s.compiler
	c.componentReach = max(c.componentReach, s.outerReach)
	c.componentDepth--
	if s.node != nil && *errp != nil {
		*errp = withSchemaCompileLocation(s.node, *errp)
	}
}

func newCompiler(limits Limits) (*compiler, error) {
	names, err := newRuntimeNameTable(limits.MaxSchemaNames)
	if err != nil {
		return nil, err
	}
	c := &compiler{
		simpleComponents:         make(map[QName]schemaComponent),
		complexComponents:        make(map[QName]schemaComponent),
		elementComponents:        make(map[QName]schemaComponent),
		attributeComponents:      make(map[QName]schemaComponent),
		groupComponents:          make(map[QName]schemaComponent),
		attributeGroupComponents: make(map[QName]schemaComponent),
		attrGroupDone:            make(map[QName]compiledAttributeGroup),
		localDone:                make(map[schemaNodeKey]ElementID),
		identityDeclared:         make(map[schemaNodeKey]IdentityConstraintID),
		compilingSimple:          make(map[QName]bool),
		compilingAttrGrp:         make(map[QName]bool),
		compilingModel:           make(map[schemaNodeKey]bool),
		modelDone:                make(map[schemaNodeKey]compiledModelGroup),
		missingSimple:            NoSimpleType,
		limits:                   limits,
		contentWork:              newWorkBudget(contentModelWorkBudget, limits.MaxContentModelAnalysisSteps),
		dependencyWork:           newWorkBudget(dependencyWorkBudget, math.MaxInt),
		patterns:                 newSchemaPatterns(limits),
	}
	c.rt = newSchemaBuild(names, &c.dependencyWork, newSchemaValueBuilder(limits))
	c.literalNames.build = &c.rt
	// The builtin components are a fixed set, not admitted from the caller's
	// sources, so seeding them spends no MaxSchemaDependencySteps work and a
	// limit failure always has a schema document to locate it.
	if err = c.addBuiltins(); err != nil {
		return nil, err
	}
	c.dependencyWork = newWorkBudget(dependencyWorkBudget, limits.MaxSchemaDependencySteps)
	c.contentAnalysis = newContentModelAnalysis(&c.rt, c.contentWork.spend)
	return c, nil
}

func (c *compiler) compileGlobals() error {
	if err := c.declareAllIdentityConstraints(); err != nil {
		return err
	}
	if err := c.compileGlobalTypes(); err != nil {
		return err
	}
	if err := c.compileGlobalAttributeAndModelGroups(); err != nil {
		return err
	}
	if err := c.compileGlobalElements(); err != nil {
		return err
	}
	return c.finalizeCompiledGlobals()
}

func (c *compiler) compileGlobalTypes() error {
	for _, q := range sortedBuildQNames(&c.rt, c.simpleComponents) {
		if _, err := c.compileSimpleByQName(q); err != nil {
			return err
		}
	}
	for _, q := range sortedBuildQNames(&c.rt, c.complexComponents) {
		if _, err := c.compileComplexByQName(q, nil); err != nil {
			return err
		}
	}
	if len(c.builtinRedeclarations) == 0 {
		return nil
	}
	for _, q := range sortedBuildQNames(&c.rt, c.builtinRedeclarations) {
		if err := c.compileBuiltinRedeclaration(q, c.builtinRedeclarations[q]); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) compileBuiltinRedeclaration(q QName, raw schemaComponent) error {
	n := raw.sourceNode()
	if n.local == vocab.XSDElemSimpleType {
		_, err := c.compileAnonymousSimple(raw.ctx, n)
		return err
	}
	id, err := c.reserveAnonymousComplexType(raw.ctx, n, namedComplexTypeLabel(q))
	if err != nil {
		return err
	}
	return c.completeComplexDefinition(id)
}

func (c *compiler) compileGlobalAttributeAndModelGroups() error {
	for _, q := range sortedBuildQNames(&c.rt, c.attributeComponents) {
		if _, err := c.compileAttributeByQName(q); err != nil {
			return err
		}
	}
	for _, q := range sortedBuildQNames(&c.rt, c.attributeGroupComponents) {
		if _, _, err := c.compileAttributeGroupByQName(q); err != nil {
			return err
		}
	}
	for _, q := range sortedBuildQNames(&c.rt, c.groupComponents) {
		if err := c.compileGlobalModelGroup(c.groupComponents[q]); err != nil {
			return err
		}
	}
	return c.nameAllIdentityConstraints()
}

func (c *compiler) compileGlobalElements() error {
	for _, q := range sortedBuildQNames(&c.rt, c.elementComponents) {
		if _, err := c.compileElementByQName(q); err != nil {
			return err
		}
	}
	return nil
}

// Both append-only work lists can discover definitions owned by the other.
// Each admitted source/context is completed once before semantic finalization.
func (c *compiler) completeComponentDefinitions() error {
	var complexNext, modelNext int
	for complexNext < len(c.complexDefinitions) || modelNext < len(c.deferredModelChildren) {
		if complexNext < len(c.complexDefinitions) {
			if err := c.completeComplexDefinition(complexTypeID(complexNext)); err != nil {
				return err
			}
			complexNext++
			continue
		}
		if err := c.compileDeferredModelChildren(c.deferredModelChildren[modelNext]); err != nil {
			return err
		}
		modelNext++
	}
	c.deferredModelChildren = nil
	return nil
}

// finalizeCompiledGlobals runs the checks and compilation that need every
// component. detachUnreachableComponents runs before Unique Particle
// Attribution and automaton construction, so that compiled tables can name
// element declarations by their published IDs.
func (c *compiler) finalizeCompiledGlobals() error {
	if err := c.completeComponentDefinitions(); err != nil {
		return err
	}
	if err := c.compileSubstitutions(); err != nil {
		return err
	}
	if err := c.validateComplexRestrictionModels(); err != nil {
		return err
	}
	if err := c.checkCompiledElementDeclarationsConsistent(); err != nil {
		return err
	}
	if err := c.validateIdentityReferences(); err != nil {
		return err
	}
	reached, err := c.complexTypeReachableModels()
	if err != nil {
		return err
	}
	if err := c.detachUnreachableComponents(); err != nil {
		return err
	}
	if err := c.checkCompiledModelsUPA(reached); err != nil {
		return err
	}
	return c.compileContentModels(reached)
}

func (c *compiler) compileGlobalModelGroup(raw schemaComponent) error {
	modelNode, err := topLevelGroupModel(raw.sourceNode())
	if err != nil {
		return err
	}
	_, err = c.compileGroupModel(raw.ctx, modelNode)
	return err
}

// validateComplexRestrictionModels checks each complex restriction against
// its base in the scope of the derived type's definition. The content models
// may be shared groups declared in other documents, so the derived type, not
// a model, names the violation.
func (c *compiler) validateComplexRestrictionModels() error {
	for id := range len(c.rt.ComplexTypes) {
		if err := c.validateComplexRestrictionModel(complexTypeID(id)); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) validateComplexRestrictionModel(id complexTypeID) (err error) {
	ct := c.rt.complexType(id)
	if ct.Derivation != derivationKindRestriction || baseIsUrType(&c.rt, ct) {
		return nil
	}
	baseID, ok := ct.Base.complexID()
	if !ok {
		return nil
	}
	n := c.complexDefinitions[id].source.sourceNode()
	if n == nil {
		return xsderrors.InternalInvariant("restricted complex type has no source", nil)
	}
	scope, err := c.enterComponent(n)
	if err != nil {
		return err
	}
	defer scope.leave(&err)
	base := c.rt.complexType(baseID)
	return contentRestrictionCompileError(validateContentRestriction(
		&c.rt,
		base.Content,
		ct.Content,
		c.contentWork.spend,
		c.contentAnalysis,
	))
}

func contentRestrictionCompileError(err error) error {
	var diagnostic *xsderrors.Error
	switch {
	case err == nil:
		return nil
	case isContentRestrictionMismatch(err):
		return xsderrors.New(xsderrors.CodeSchemaContentModel, err.Error(), nil)
	case errors.As(err, &diagnostic):
		return err
	default:
		return xsderrors.InternalInvariant("", err)
	}
}

func simpleFinalMaskWithDefaultChecked(n *schemaNode, def DerivationMask) (DerivationMask, error) {
	typedSource, err := requiredSemanticSource[*schemaSimpleTypeSource](n)
	if err != nil {
		return 0, err
	}
	return typedSource.Final.or(def, simpleTypeFinalDerivation().Allowed), nil
}

// referenceQName applies effective-context rules without changing the shared
// admitted name when a chameleon source serves multiple target namespaces.
//
// The import check and the interning each look the namespace name up, and
// each is charged for it (nameInterner).
func (c *compiler) referenceQName(ctx *schemaSetDocument, n *schemaNode, name xml.Name) (QName, error) {
	names := c.rt.nameInterner()
	if err := names.chargeNamespaceLookup(effectiveReferenceNamespace(ctx, name)); err != nil {
		return QName{}, withSchemaCompileLocation(n, err)
	}
	namespace, err := checkReferenceNamespace(ctx, n, name)
	if err != nil {
		return QName{}, err
	}
	return names.InternQName(namespace, name.Local)
}

func (c *compiler) validateAttributeDeclName(n *schemaNode, q QName) error {
	if err := validateAttributeDeclName(&c.rt.Names, q); err != nil {
		return withSchemaCompileLocation(n, invalidAttributeError(err))
	}
	return nil
}

func validateAttributeUseValueConstraintAtNode(n *schemaNode, hasDefault, refHasFixed bool) error {
	if err := validateAttributeUseValueConstraintAdmission(attributeUseValueConstraintAdmission{
		HasDefault:             hasDefault,
		ReferencedDeclHasFixed: refHasFixed,
	}); err != nil {
		return withSchemaCompileLocation(n, invalidAttributeError(err))
	}
	return nil
}

func validateAttributeUseFixedValueAtNode(
	n *schemaNode,
	fixed, refFixed *valueConstraint,
	spend func(steps int) error,
) error {
	if err := validateAttributeUseFixedValueAdmission(attributeUseFixedValueAdmission{
		Fixed:               fixed,
		ReferencedDeclFixed: refFixed,
	}, spend); err != nil {
		return withSchemaCompileLocation(n, invalidAttributeError(err))
	}
	return nil
}

func (c *compiler) validateAttributeUseSet(set attributeUseSet) error {
	if err := checkAttributeUseSetIdentity(&c.rt, set); err != nil {
		return invalidAttributeError(err)
	}
	return nil
}

func (c *compiler) compileSimpleByQName(q QName) (result SimpleTypeID, err error) {
	if err = c.rejectSimpleTypeCycle(q); err != nil {
		return NoSimpleType, err
	}
	raw, exists := c.simpleComponents[q]
	if err = c.spendComponentDependency(raw.sourceNode()); err != nil {
		return NoSimpleType, err
	}
	if id, ok := c.rt.GlobalTypes[q].simpleID(); ok {
		if err = c.reuseComponent(c.rt.SimpleTypes[id].dependencyDepth); err != nil {
			return NoSimpleType, err
		}
		return id, nil
	}
	if !exists {
		return NoSimpleType, schemaComponentMissingError(schemaComponentSimpleType, c.rt.formatName(q))
	}
	scope, err := c.enterComponent(raw.sourceNode())
	if err != nil {
		return NoSimpleType, err
	}
	defer scope.leave(&err)
	c.compilingSimple[q] = true
	defer delete(c.compilingSimple, q)
	id, err := c.registerGlobalSimpleType(q, simpleType{Name: q})
	if err != nil {
		return NoSimpleType, err
	}
	st, err := c.compileSimpleType(raw.ctx, raw.sourceNode(), q)
	if err != nil {
		return NoSimpleType, err
	}
	if err := c.completeGlobalSimpleType(raw, q, id, &st); err != nil {
		return NoSimpleType, err
	}
	c.rt.SimpleTypes[id].dependencyDepth = scope.dependencyDepth()
	return id, nil
}

func (c *compiler) rejectSimpleTypeCycle(q QName) error {
	if !c.compilingSimple[q] {
		return nil
	}
	err := schemaComponentCycleError(schemaComponentSimpleTypeLabel + " " + c.rt.formatName(q))
	if raw, ok := c.simpleComponents[q]; ok {
		return withSchemaCompileLocation(raw.sourceNode(), err)
	}
	return err
}

func (c *compiler) completeGlobalSimpleType(raw schemaComponent, q QName, id SimpleTypeID, st *simpleTypeDraft) error {
	st.decl.Name = q
	final, err := simpleFinalMaskWithDefaultChecked(raw.sourceNode(), raw.ctx.doc.defaults.FinalDefault)
	if err != nil {
		return err
	}
	st.decl.Final = final
	if err := c.completeSimpleType(id, *st); err != nil {
		return withSchemaCompileLocation(raw.sourceNode(), err)
	}
	return nil
}

func (c *compiler) compileAnonymousSimple(ctx *schemaSetDocument, n *schemaNode) (result SimpleTypeID, err error) {
	if err = c.spendComponentDependency(n); err != nil {
		return NoSimpleType, err
	}
	scope, err := c.enterComponent(n)
	if err != nil {
		return NoSimpleType, err
	}
	defer scope.leave(&err)
	id, err := c.addSimpleType(simpleType{Name: noQName()})
	if err != nil {
		return NoSimpleType, err
	}
	st, err := c.compileSimpleType(ctx, n, noQName())
	if err != nil {
		return NoSimpleType, err
	}
	final, err := simpleFinalMaskWithDefaultChecked(n, ctx.doc.defaults.FinalDefault)
	if err != nil {
		return NoSimpleType, err
	}
	st.decl.Final = final
	if err := c.completeSimpleType(id, st); err != nil {
		return NoSimpleType, withSchemaCompileLocation(n, err)
	}
	return id, nil
}

func (c *compiler) compileSimpleType(ctx *schemaSetDocument, n *schemaNode, name QName) (simpleTypeDraft, error) {
	child := simpleTypeDerivationChild(n)
	if child == nil {
		return simpleTypeDraft{}, withSchemaCompileLocation(n, xsderrors.InternalInvariant("simpleType child order admitted no derivation", nil))
	}
	switch child.local {
	case vocab.XSDElemRestriction:
		return c.compileRestriction(ctx, child, name)
	case vocab.XSDElemList:
		return c.compileList(ctx, child, name)
	case vocab.XSDElemUnion:
		return c.compileUnion(ctx, child, name)
	default:
		return simpleTypeDraft{}, xsderrors.InternalInvariant("simpleType child validator admitted "+child.local, nil)
	}
}

func simpleTypeDerivationChild(n *schemaNode) *schemaNode {
	for child := range n.xsdChildren() {
		if child.local == vocab.XSDElemAnnotation {
			continue
		}
		return child
	}
	return nil
}

func (c *compiler) compileRestriction(ctx *schemaSetDocument, n *schemaNode, name QName) (simpleTypeDraft, error) {
	baseID, err := c.compileRestrictionBase(ctx, n)
	if err != nil {
		return simpleTypeDraft{}, err
	}
	return c.restrictSimpleType(n, n, baseID, name)
}

// restrictSimpleType derives a restriction step of baseID named name with the
// facet children of parent. Errors are located at at.
func (c *compiler) restrictSimpleType(parent, at *schemaNode, baseID SimpleTypeID, name QName) (simpleTypeDraft, error) {
	if err := checkSimpleRestrictionBase(baseID, value.AnySimpleTypeID); err != nil {
		return simpleTypeDraft{}, withSchemaCompileLocation(at, err)
	}
	if err := checkSimpleTypeFinalAllows(c.rt.simpleTypeFinalMask(baseID), DerivationRestriction); err != nil {
		return simpleTypeDraft{}, withSchemaCompileLocation(at, err)
	}
	st, err := c.rt.derivedSimpleType(baseID, name)
	if err != nil {
		return simpleTypeDraft{}, withSchemaCompileLocation(at, err)
	}
	if err = c.compileFacetChildren(parent, &st, baseID); err != nil {
		return simpleTypeDraft{}, withSchemaCompileLocation(at, err)
	}
	return st, nil
}

func (c *compiler) compileRestrictionBase(ctx *schemaSetDocument, n *schemaNode) (SimpleTypeID, error) {
	children := schemaSimpleTypeChildren(n)
	if len(children) > 1 {
		return NoSimpleType, xsderrors.InternalInvariant("restriction child validator admitted multiple simpleType children", nil)
	}
	derivation, err := requiredSemanticSource[*schemaBaseDerivationSource](n)
	if err != nil {
		return NoSimpleType, err
	}
	baseSource := derivation.Base
	if baseSource.Lexical.Present {
		q, err := c.referenceQName(ctx, n, baseSource.Name)
		if err != nil {
			return NoSimpleType, err
		}
		id, err := c.compileSimpleByQName(q)
		return id, withSchemaCompileLocation(n, err)
	}
	if len(children) == 1 {
		return c.compileAnonymousSimple(ctx, children[0])
	}
	return NoSimpleType, withSchemaCompileLocation(n, xsderrors.InternalInvariant("restriction child order admitted no base type", nil))
}

func (c *compiler) compileList(ctx *schemaSetDocument, n *schemaNode, name QName) (simpleTypeDraft, error) {
	item := NoSimpleType
	simpleTypeChildren := schemaSimpleTypeChildren(n)
	list, err := requiredSemanticSource[*schemaListDerivationSource](n)
	if err != nil {
		return simpleTypeDraft{}, err
	}
	itemTypeSource := list.ItemType
	switch {
	case itemTypeSource.Lexical.Present:
		id, err := c.compileListItemType(ctx, n, itemTypeSource.Name)
		if err != nil {
			return simpleTypeDraft{}, err
		}
		item = id
	case len(simpleTypeChildren) == 1:
		id, err := c.compileAnonymousSimple(ctx, simpleTypeChildren[0])
		if err != nil {
			return simpleTypeDraft{}, err
		}
		item = id
	case len(simpleTypeChildren) > 1:
		return simpleTypeDraft{}, xsderrors.InternalInvariant("list child validator admitted multiple simpleType children", nil)
	}
	if item == NoSimpleType {
		return simpleTypeDraft{}, xsderrors.InternalInvariant("list source validator admitted missing item type", nil)
	}
	if err := c.admitListItemType(n, item); err != nil {
		return simpleTypeDraft{}, err
	}
	return simpleTypeDraft{
		decl: simpleType{Name: name},
		spec: value.TypeSpec{Base: value.NoType, ListItem: item},
	}, nil
}

func (c *compiler) admitListItemType(n *schemaNode, item SimpleTypeID) error {
	if err := checkSimpleTypeFinalAllows(c.rt.simpleTypeFinalMask(item), DerivationList); err != nil {
		return withSchemaCompileLocation(n, err)
	}
	reachesList, err := c.simpleListItemReachesList(item)
	if err != nil {
		return withSchemaCompileLocation(n, err)
	}
	if reachesList {
		return withSchemaCompileLocation(n, simpleListItemListReachError())
	}
	return c.admitNotationTypeUse(n, item)
}

func (c *compiler) compileListItemType(ctx *schemaSetDocument, n *schemaNode, itemType xml.Name) (SimpleTypeID, error) {
	q, err := c.referenceQName(ctx, n, itemType)
	if err != nil {
		return NoSimpleType, err
	}
	return c.compileSimpleTypeReference(n, q)
}

func (c *compiler) compileSimpleTypeReference(n *schemaNode, q QName) (SimpleTypeID, error) {
	if c.simpleTypeQNameKnown(q) {
		id, compileErr := c.compileSimpleByQName(q)
		return id, withSchemaCompileLocation(n, compileErr)
	}
	return c.unresolvedTypeReference(n, q, schemaComponentSimpleType)
}

// unresolvedTypeReference returns the type that a type, itemType or
// memberTypes attribute of n binds to when it names q, which resolves to no
// type of the kind the attribute requires: a reference error located at n
// when q names a type of another kind or is in the XML Schema namespace, and
// the missing simple type otherwise (I-023).
func (c *compiler) unresolvedTypeReference(n *schemaNode, q QName, kind schemaComponentKind) (SimpleTypeID, error) {
	if c.typeQNameKnown(q) || !c.typeQNameMayBeUnavailable(q) {
		return NoSimpleType, withSchemaCompileLocation(n, schemaComponentMissingError(kind, c.rt.formatName(q)))
	}
	return c.missingSimpleType()
}

func (c *compiler) compileUnion(ctx *schemaSetDocument, n *schemaNode, name QName) (simpleTypeDraft, error) {
	union, err := requiredSemanticSource[*schemaUnionDerivationSource](n)
	if err != nil {
		return simpleTypeDraft{}, err
	}
	compilation := simpleUnionCompilation{
		compiler: c,
		ctx:      ctx,
		node:     n,
		children: schemaSimpleTypeChildren(n),
		first:    len(c.unionMembers.resolved),
		typeDef: simpleTypeDraft{
			decl: simpleType{Name: name},
			spec: value.TypeSpec{Base: value.NoType, ListItem: value.NoType},
		},
	}
	err = compilation.resolveMembers(union.MemberTypes.Names)
	if err == nil {
		err = compilation.flattenMembers()
	}
	c.unionMembers.resolved = c.unionMembers.resolved[:compilation.first]
	if err != nil {
		return simpleTypeDraft{}, err
	}
	if len(compilation.typeDef.spec.Union) == 0 {
		return simpleTypeDraft{}, xsderrors.InternalInvariant("union source validator admitted missing member types", nil)
	}
	return compilation.typeDef, nil
}

// unionMemberScratch is the storage the union compilations of one compiler
// share, so a union allocates nothing to find a member it already has.
type unionMemberScratch struct {
	// resolved stacks the member types of each union that is compiling. A
	// union resolves every member it names before it flattens one, and
	// resolving a member can compile another union, which pushes and pops
	// above the members of the first. A union that flattens stacks above its
	// members the owners of the member lists it has read
	// (appendFlattenedUnionMember).
	resolved  []SimpleTypeID
	positions unionMemberPositions
}

// unionMemberPositions finds a simple type in a list of member types without
// searching the list: the word of a type is one more than the index at which
// a list holds it. A word counts only when the list holds the type there, so
// a word no list wrote, or one another list wrote, reads as absent. While
// one list alone writes words, every type it holds is found.
type unionMemberPositions []uint32

// covering returns positions with a word for each of count simple types. It
// carries no word over when it grows, which no list in use may depend on.
func (p unionMemberPositions) covering(count int) unionMemberPositions {
	if count <= len(p) {
		return p
	}
	return make(unionMemberPositions, max(count, 2*len(p)))
}

// add appends id to list unless p finds it at index from or later, and
// reports whether it appended.
func (p unionMemberPositions) add(list *[]SimpleTypeID, from int, id SimpleTypeID) bool {
	known := int(id) < len(p)
	if known {
		at := int(p[id])
		if at > from && at <= len(*list) && (*list)[at-1] == id {
			return false
		}
	}
	*list = append(*list, id)
	if known {
		p[id] = uint32(len(*list)) //nolint:gosec // A list holds each simple type once, and their IDs fit uint32.
	}
	return true
}

type simpleUnionCompilation struct {
	compiler *compiler
	ctx      *schemaSetDocument
	node     *schemaNode
	children []*schemaNode
	typeDef  simpleTypeDraft
	// first is the index of this union's first member in the resolved stack
	// of the compiler, and named counts the members there that memberTypes
	// names; a member that follows them is the child at the same offset.
	first, named int
}

// resolveMembers pushes the member types in declared order, compiling each
// that is not compiled yet. It drops a type the union names again where the
// positions still find it; flattenMembers drops the rest.
func (c *simpleUnionCompilation) resolveMembers(memberTypes []xml.Name) error {
	for _, member := range memberTypes {
		if err := c.resolveNamed(member); err != nil {
			return err
		}
	}
	c.named = len(c.compiler.unionMembers.resolved) - c.first
	for _, child := range c.children {
		id, err := c.compiler.compileAnonymousSimple(c.ctx, child)
		if err != nil {
			return err
		}
		if err = c.resolve(child, id); err != nil {
			return err
		}
	}
	return nil
}

func (c *simpleUnionCompilation) resolveNamed(member xml.Name) error {
	q, err := c.compiler.referenceQName(c.ctx, c.node, member)
	if err != nil {
		return err
	}
	id, err := c.compiler.compileSimpleTypeReference(c.node, q)
	if err != nil {
		return err
	}
	return c.resolve(c.node, id)
}

func (c *simpleUnionCompilation) resolve(node *schemaNode, id SimpleTypeID) error {
	if err := checkSimpleTypeFinalAllows(c.compiler.rt.simpleTypeFinalMask(id), DerivationUnion); err != nil {
		return withSchemaCompileLocation(node, err)
	}
	if err := c.compiler.admitNotationTypeUse(node, id); err != nil {
		return err
	}
	scratch := &c.compiler.unionMembers
	scratch.positions = scratch.positions.covering(len(c.compiler.rt.SimpleTypes))
	scratch.positions.add(&scratch.resolved, c.first, id)
	return nil
}

// flattenMembers compiles no type, so it alone writes positions until it
// returns and the union holds each member once.
func (c *simpleUnionCompilation) flattenMembers() error {
	scratch := &c.compiler.unionMembers
	scratch.positions = scratch.positions.covering(len(c.compiler.rt.SimpleTypes))
	read := len(scratch.resolved)
	for i, id := range scratch.resolved[c.first:read] {
		node := c.node
		if i >= c.named {
			node = c.children[i-c.named]
		}
		if err := c.flatten(node, id, read); err != nil {
			return err
		}
	}
	return nil
}

// flatten adds the members of the member type id to the union. read is the
// index in the resolved stack above the union's member types.
func (c *simpleUnionCompilation) flatten(node *schemaNode, id SimpleTypeID, read int) error {
	added, err := c.compiler.rt.appendFlattenedUnionMember(&c.typeDef.spec.Union, id, &c.compiler.unionMembers, read)
	if err != nil {
		if isBuildDefect(err) {
			err = xsderrors.InternalInvariant("union member type has no derivation", err)
		}
		return withSchemaCompileLocation(node, err)
	}
	if err = c.compiler.chargeSimpleUnionMemberEntries(node, added); err != nil {
		return err
	}
	reachesList, err := c.compiler.simpleListItemReachesList(id)
	if err != nil {
		return withSchemaCompileLocation(node, err)
	}
	c.typeDef.decl.unionContainsList = c.typeDef.decl.unionContainsList || reachesList
	return nil
}

func (c *compiler) chargeSimpleUnionMemberEntries(node *schemaNode, count int) error {
	if count > c.limits.MaxSimpleUnionMemberEntries-c.unionMemberEntries {
		return withSchemaCompileLocation(node, xsderrors.New(xsderrors.CodeSchemaLimit, "simple union members exceed "+optionMaxSimpleUnionMemberEntries, nil))
	}
	c.unionMemberEntries += count
	return nil
}
