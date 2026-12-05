package schema

import (
	"slices"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

// schemaBuild is compiler-owned mutable schema state. publishSchema is the
// only supported transition to an immutable validation Schema.
type schemaBuild struct {
	GlobalAttributes map[QName]AttributeID
	GlobalElements   map[QName]ElementID
	Notations        map[QName]struct{}
	GlobalIdentities map[QName]IdentityConstraintID
	GlobalTypes      map[QName]TypeID
	// typeWork charges derivation traversals to the compiler's dependency
	// budget while this mutable build is being compiled.
	typeWork *workBudget
	// valueBuilder owns canonical simple-type construction until publication.
	// It is private compiler state and never escapes as a mutable object.
	valueBuilder          *value.Builder
	Substitutions         compileSubstitutionTable
	Models                []contentModelNode
	AttributeUseSets      []attributeUseSet
	Wildcards             []wildcardComponent
	CompiledContent       compiledContent
	SimpleTypes           []simpleType
	simpleTypeUnavailable []bool
	Attributes            []attributeDecl
	Elements              []elementDecl
	Identities            []identityConstraintSpec
	ComplexTypes          []complexTypeMetadata
	// ReachableElements is parallel to Elements and reports whether an
	// instance element can be assessed against each declaration
	// (detachUnreachableComponents). Only reached declarations are published
	// (publishedElements).
	ReachableElements []bool
	// ReachableSimpleTypes is parallel to the user simple types, the
	// SimpleTypes from value.BuiltinTypeCount, and reports whether validation
	// can read each one's value definition: a published holder names it, or
	// it is the base, list item or union member of such a type
	// (detachUnreachableComponents). Publication seals the value program
	// keeping only these; builtins are always kept.
	ReachableSimpleTypes []bool
	Names                nameTable
	// droppedSimpleTypes counts the simple types dropSimpleTypesFrom removed.
	// newSchemaProgram charges one MaxContentModelAnalysisSteps step for each,
	// as for a simple type it publishes, so removing a type changes no limit
	// verdict.
	droppedSimpleTypes int
	AnyType            complexTypeID
}

// newSchemaBuild returns an empty build over names that charges derivation
// traversals to typeWork and constructs simple types in values.
func newSchemaBuild(names nameTable, typeWork *workBudget, values *value.Builder) schemaBuild {
	return schemaBuild{
		Names:            names,
		typeWork:         typeWork,
		valueBuilder:     values,
		GlobalElements:   make(map[QName]ElementID),
		GlobalAttributes: make(map[QName]AttributeID, len(builtinXSIAttributes)),
		GlobalTypes:      make(map[QName]TypeID, builtinGlobalTypeCount()),
		GlobalIdentities: make(map[QName]IdentityConstraintID),
		Notations:        make(map[QName]struct{}),
		SimpleTypes:      make([]simpleType, 0, int(builtinSchemaSimpleTypeCount)),
		Attributes:       make([]attributeDecl, 0, len(builtinXSIAttributes)),
		ComplexTypes:     make([]complexTypeMetadata, 0, builtinComplexTypeDeclarationCount),
		Wildcards:        make([]wildcardComponent, 0, 1),
		AttributeUseSets: make([]attributeUseSet, 0, 1),
		Models:           make([]contentModelNode, 0, 1),
	}
}

func (rt *schemaBuild) formatName(q QName) string {
	return rt.Names.Format(q)
}

func (rt *schemaBuild) complexType(id complexTypeID) complexTypeMetadata {
	return rt.ComplexTypes[id]
}

// ValueConstraintComplexType returns compiler-owned value-constraint metadata.
func (rt *schemaBuild) ValueConstraintComplexType(id complexTypeID) (valueConstraintComplexType, bool) {
	ct, ok := complexTypeByID(rt.ComplexTypes, id)
	if !ok {
		return valueConstraintComplexType{}, false
	}
	return newValueConstraintComplexTypeForComplexType(*ct), true
}

func (rt *schemaBuild) notationDeclared(q QName) bool {
	_, declared := rt.Notations[q]
	return declared
}

func sortedBuildQNames[T any](rt *schemaBuild, values map[QName]T) []QName {
	return sortedQNames(values, rt.Names)
}

// nameInterner returns the interner of the names of the schema's sources,
// which charges each lookup of a namespace name to the compiler's dependency
// work.
func (rt *schemaBuild) nameInterner() nameInterner {
	return nameInterner{table: &rt.Names, work: rt.typeWork}
}

func (rt *schemaBuild) internQName(ns, local string) (QName, error) {
	return rt.nameInterner().InternQName(ns, local)
}

func (rt *schemaBuild) simpleTypeFinalMask(id SimpleTypeID) DerivationMask {
	return rt.SimpleTypes[id].Final
}

// appendFlattenedUnionMember appends to dst the members the member type id
// gives a union, and returns how many it appended: those scratch.positions
// does not find in dst. A nested union with effective facets stays one member
// so evaluation cannot discard its constraints; see I-010 in
// docs/spec/INTERPRETATIONS.md. A union without facets gives the members of
// its member list, which the union that flattens reads once however many of
// its member types share that list: scratch.resolved holds, from index read,
// the owners of the lists it has read. The positions find a type in both
// lists because no type is in both: dst holds no union without facets.
func (rt *schemaBuild) appendFlattenedUnionMember(
	dst *[]SimpleTypeID,
	id SimpleTypeID,
	scratch *unionMemberScratch,
	read int,
) (int, error) {
	derivation, _, err := rt.SimpleTypeDerivation(id)
	if err != nil {
		return 0, err
	}
	members := unionMembers(derivation)
	if len(members) == 0 {
		if scratch.positions.add(dst, 0, id) {
			return 1, nil
		}
		return 0, nil
	}
	owner, err := rt.unionMemberListOwner(id, derivation)
	if err != nil || !scratch.positions.add(&scratch.resolved, read, owner) {
		return 0, err
	}
	added := 0
	for _, member := range members {
		if scratch.positions.add(dst, 0, member) {
			added++
		}
	}
	return added, nil
}

// unionMemberListOwner returns the union definition whose member list typ,
// the derivation of the union without facets id, has: id itself, or the
// union at the end of the restrictions id restricts (sharesUnionMembersOf).
// Each of those restrictions costs one step of derivation work.
func (rt *schemaBuild) unionMemberListOwner(id SimpleTypeID, typ simpleTypeDerivation) (SimpleTypeID, error) {
	for typ.Base != NoSimpleType {
		base, _, err := rt.SimpleTypeDerivation(typ.Base)
		if err != nil {
			return NoSimpleType, err
		}
		if !sharesUnionMembersOf(base) {
			break
		}
		if err = rt.spendTypeDerivationWork(1); err != nil {
			return NoSimpleType, err
		}
		id, typ = typ.Base, base
	}
	return id, nil
}

// derivedSimpleType starts a restriction step of the completed type id: its
// declaration facts from the build, and the value structure the restriction
// inherits, which the value builder derives again from the base.
func (rt *schemaBuild) derivedSimpleType(id SimpleTypeID, name QName) (simpleTypeDraft, error) {
	view, ok := rt.valueBuilder.TypeView(id)
	if !ok || !validSimpleTypeID(id, len(rt.SimpleTypes)) {
		return simpleTypeDraft{}, xsderrors.InternalInvariant("restriction base has no completed simple type", nil)
	}
	decl := rt.SimpleTypes[id]
	decl.Name = name
	decl.Final = 0
	return simpleTypeDraft{
		decl:       decl,
		restricted: view,
		spec:       value.TypeSpec{Base: id, ListItem: value.NoType},
	}, nil
}

func (rt *schemaBuild) attributeUse(id AttributeID) attributeUse {
	decl := rt.Attributes[id]
	return attributeUse{
		Name:            decl.Name,
		Type:            decl.Type,
		ValueConstraint: decl.ValueConstraint,
	}
}

// attributeUsesAndWildcardForCompilation copies only the use slice. Value
// constraints are immutable after admission, and compilation replaces whole
// attributeUse values when applying overrides, so cloning each pointed record
// here only adds work to the inherited-use path.
func (rt *schemaBuild) attributeUsesAndWildcardForCompilation(id attributeUseSetID) ([]attributeUse, WildcardID) {
	if id == noAttributeUseSet {
		return nil, NoWildcard
	}
	set := rt.AttributeUseSets[id]
	return slices.Clone(set.Uses), set.Wildcard
}

// simpleListItemReachesList reports whether the completed type id is a list
// or a union with a list among its flattened members.
func (c *compiler) simpleListItemReachesList(id SimpleTypeID) (bool, error) {
	view, ok := c.rt.valueBuilder.TypeView(id)
	if !ok || !validSimpleTypeID(id, len(c.rt.SimpleTypes)) {
		return false, xsderrors.InternalInvariant("list item or union member has no completed simple type", nil)
	}
	return view.Variety == value.List || c.rt.SimpleTypes[id].unionContainsList, nil
}

func (c *compiler) registerGlobalElement(q QName, decl elementDecl) (ElementID, error) {
	id, err := c.addElement(decl)
	if err != nil {
		return NoElement, err
	}
	c.rt.Elements[id].Scope = declarationScopeGlobal
	c.rt.GlobalElements[q] = id
	return id, nil
}

func (c *compiler) registerGlobalAttribute(q QName, decl attributeDecl) (AttributeID, error) {
	id, err := nextAttributeID(len(c.rt.Attributes))
	if err != nil {
		return 0, err
	}
	c.rt.Attributes = append(c.rt.Attributes, decl)
	c.rt.GlobalAttributes[q] = id
	return id, nil
}

func (c *compiler) registerGlobalComplexType(q QName, typ complexTypeMetadata) (complexTypeID, error) {
	id, err := c.addComplexType(typ)
	if err != nil {
		return noComplexType, err
	}
	c.rt.ComplexTypes[id].Scope = declarationScopeGlobal
	c.rt.GlobalTypes[q] = complexRef(id)
	return id, nil
}

func (c *compiler) registerGlobalSimpleType(q QName, typ simpleType) (SimpleTypeID, error) {
	id, err := c.addSimpleType(typ)
	if err != nil {
		return NoSimpleType, err
	}
	c.rt.SimpleTypes[id].Scope = declarationScopeGlobal
	c.rt.GlobalTypes[q] = simpleRef(id)
	return id, nil
}

// reserveIdentity admits the identity constraint named name and declared at
// source, whose node locates its compile checks. Its local name is interned
// later, by nameIdentityConstraint.
func (c *compiler) reserveIdentity(name declaredIdentityName, source *schemaNode) (IdentityConstraintID, error) {
	id, err := nextIdentityConstraintID(len(c.rt.Identities))
	if err != nil {
		return noIdentityConstraint, err
	}
	c.rt.Identities = append(c.rt.Identities, newDeclaredIdentityConstraint())
	c.identitySources = append(c.identitySources, source)
	c.identityDeclarations = append(c.identityDeclarations, name)
	if c.identityNames == nil {
		c.identityNames = make(map[declaredIdentityName]IdentityConstraintID)
	}
	c.identityNames[name] = id
	return id, nil
}

// nameIdentityConstraint interns the local name of the declared constraint
// id, if it is still unnamed, and registers it as a global identity
// constraint. It is the only code that interns a constraint's local name or
// registers one in GlobalIdentities, and a constraint is named once its Name
// is set.
func (c *compiler) nameIdentityConstraint(id IdentityConstraintID) error {
	if c.rt.Identities[id].Name != noQName() {
		return nil
	}
	name := c.identityDeclarations[id]
	q, err := c.rt.nameInterner().InternLocalName(name.namespace, name.local)
	if err != nil {
		return withSchemaCompileLocation(c.identitySources[id], err)
	}
	c.rt.Identities[id].Name = q
	c.rt.GlobalIdentities[q] = id
	return nil
}

func (c *compiler) addElement(decl elementDecl) (ElementID, error) {
	id, err := nextElementID(len(c.rt.Elements))
	if err != nil {
		return NoElement, err
	}
	decl.Scope = declarationScopeNonGlobal
	c.rt.Elements = append(c.rt.Elements, decl)
	return id, nil
}

func (c *compiler) completeElement(id ElementID, decl elementDecl) {
	decl.Scope = c.rt.Elements[id].Scope
	c.rt.Elements[id] = decl
}

func (c *compiler) addComplexType(typ complexTypeMetadata) (complexTypeID, error) {
	id, err := nextComplexTypeID(len(c.rt.ComplexTypes))
	if err != nil {
		return noComplexType, err
	}
	typ.Scope = declarationScopeNonGlobal
	c.rt.ComplexTypes = append(c.rt.ComplexTypes, typ)
	c.complexDefinitions = append(c.complexDefinitions, complexTypeDefinition{})
	return id, nil
}

func (c *compiler) completeComplexType(id complexTypeID, typ complexTypeMetadata) {
	typ.Scope = c.rt.ComplexTypes[id].Scope
	c.rt.ComplexTypes[id] = typ
}

// addSimpleType reserves the ID of a simple type and records its declaration;
// completeSimpleType completes it, except for builtins, which value owns.
func (c *compiler) addSimpleType(typ simpleType) (SimpleTypeID, error) {
	id, err := nextSimpleTypeID(len(c.rt.SimpleTypes))
	if err != nil {
		return NoSimpleType, err
	}
	if id >= value.BuiltinTypeCount {
		reserved, reserveErr := c.rt.valueBuilder.Reserve()
		if reserveErr != nil {
			return NoSimpleType, schemaValueError(c.limits, xsderrors.CodeSchemaFacet, "simple type", reserveErr)
		}
		if reserved != id {
			return NoSimpleType, xsderrors.InternalInvariant("schema and value type IDs diverged", nil)
		}
	}
	typ.Scope = declarationScopeNonGlobal
	c.rt.SimpleTypes = append(c.rt.SimpleTypes, typ)
	c.rt.simpleTypeUnavailable = append(c.rt.simpleTypeUnavailable, typ.Missing)
	return id, nil
}

func (c *compiler) completeSimpleType(id SimpleTypeID, draft simpleTypeDraft) error {
	decl := draft.decl
	decl.Scope = c.rt.SimpleTypes[id].Scope
	c.rt.SimpleTypes[id] = decl
	c.rt.simpleTypeUnavailable[id] = c.simpleTypeHasMissingDependency(draft)
	return c.completeValueType(id, draft.spec)
}

// compileUnheldSimpleType compiles and checks the inline simple type n of a
// source item that maps to no component, a zero-count element or a prohibited
// attribute, then drops it with the anonymous types nested in it, since no
// component holds them (dropSimpleTypesFrom). The one shared record compiling
// them can create is the missing-type placeholder, which a simple-type name
// outside the XSD namespace that resolves to no component names, the target
// namespace included. Later references reuse it, so it is kept, at the first
// dropped ID.
func (c *compiler) compileUnheldSimpleType(ctx *schemaSetDocument, n *schemaNode) error {
	holders := c.simpleTypeHolders()
	id, err := c.compileAnonymousSimple(ctx, n)
	if err != nil {
		return err
	}
	if c.simpleTypeHolders() != holders {
		return withSchemaCompileLocation(n, xsderrors.InternalInvariant("unheld inline simple type compile added a record that can name it", nil))
	}
	return withSchemaCompileLocation(n, c.dropSimpleTypesFrom(id))
}

// simpleTypeHolderCounts is the length of every build table and deferred
// compile list whose records can name a simple type ID. Compiling a simple
// type adds to none of them, which is what lets dropSimpleTypesFrom remove it.
type simpleTypeHolderCounts struct {
	globalTypes               int
	attributes                int
	elements                  int
	complexTypes              int
	attributeUseSets          int
	complexDefinitions        int
	pendingElementConstraints int
}

func (c *compiler) simpleTypeHolders() simpleTypeHolderCounts {
	return simpleTypeHolderCounts{
		globalTypes:               len(c.rt.GlobalTypes),
		attributes:                len(c.rt.Attributes),
		elements:                  len(c.rt.Elements),
		complexTypes:              len(c.rt.ComplexTypes),
		attributeUseSets:          len(c.rt.AttributeUseSets),
		complexDefinitions:        len(c.complexDefinitions),
		pendingElementConstraints: len(c.pendingElementConstraints),
	}
}

// dropSimpleTypesFrom removes the simple types whose ID is next or above
// from the build and the value builder, except the missing-type placeholder,
// which moves to ID next; the next added type takes the ID after the last
// remaining one. The value builder refuses the removal when a remaining simple
// type names a removed type or the placeholder's old ID; the caller guarantees
// that no other build record does. Their names stay interned and their
// charges stay spent, and publication still makes its per-type charge for
// them (schemaBuild.droppedSimpleTypes), so dropping changes no diagnostic or
// limit verdict.
func (c *compiler) dropSimpleTypesFrom(next SimpleTypeID) error {
	if next < value.BuiltinTypeCount || !validSimpleTypeID(next, len(c.rt.SimpleTypes)) {
		return xsderrors.InternalInvariant("dropped simple types start outside the user simple types", nil)
	}
	keep := NoSimpleType
	if c.missingSimple != NoSimpleType && c.missingSimple >= next {
		keep = c.missingSimple
	}
	if err := c.rt.valueBuilder.Truncate(next, keep); err != nil {
		return xsderrors.InternalInvariant("dropping simple types from the value builder", err)
	}
	last := next
	if keep != NoSimpleType {
		c.rt.SimpleTypes[next] = c.rt.SimpleTypes[keep]
		c.rt.simpleTypeUnavailable[next] = c.rt.simpleTypeUnavailable[keep]
		c.missingSimple = next
		last++
	}
	c.rt.droppedSimpleTypes += len(c.rt.SimpleTypes) - int(last)
	clear(c.rt.SimpleTypes[last:])
	c.rt.SimpleTypes = c.rt.SimpleTypes[:last]
	c.rt.simpleTypeUnavailable = c.rt.simpleTypeUnavailable[:last]
	return nil
}

func (c *compiler) simpleTypeHasMissingDependency(draft simpleTypeDraft) bool {
	if draft.decl.Missing {
		return true
	}
	spec := draft.spec
	unavailable := func(id SimpleTypeID) bool {
		return validSimpleTypeID(id, len(c.rt.simpleTypeUnavailable)) && c.rt.simpleTypeUnavailable[id]
	}
	if unavailable(spec.Base) || unavailable(spec.ListItem) {
		return true
	}
	return slices.ContainsFunc(spec.Union, unavailable)
}

// Admission charges MaxSchemaDependencySteps for every retained record: each
// particle appended to a content model costs one step, charged before the
// append by appendModelParticles; admitting a model record costs one step,
// an attribute-use set len(Uses) and a wildcard len(Namespaces). An admitted
// model or wildcard is immutable and reads share it; a wildcard's namespace
// list is stored clipped, so a reader's append copies it instead of writing
// past it. A new retained table must charge in its admission function.
// These functions return unlocated budget errors; componentScope.leave locates
// them at the component being compiled.
func (c *compiler) appendWildcard(wildcard wildcardComponent) (WildcardID, error) {
	id, err := nextWildcardID(len(c.rt.Wildcards))
	if err != nil {
		return NoWildcard, err
	}
	if err := c.dependencyWork.spend(len(wildcard.Namespaces)); err != nil {
		return NoWildcard, err
	}
	wildcard.Namespaces = slices.Clip(wildcard.Namespaces)
	c.rt.Wildcards = append(c.rt.Wildcards, wildcard)
	return id, nil
}

func (c *compiler) addAttributeUseSet(set attributeUseSet) (attributeUseSetID, error) {
	id, err := nextAttributeUseSetID(len(c.rt.AttributeUseSets))
	if err != nil {
		return noAttributeUseSet, err
	}
	if err := c.dependencyWork.spend(len(set.Uses)); err != nil {
		return noAttributeUseSet, err
	}
	c.rt.AttributeUseSets = append(c.rt.AttributeUseSets, set)
	return id, nil
}

// addModel admits a content model compiled from source, the node whose
// component owns it; the component scopes of the content model checks locate
// their diagnostics at it. definer is the complex type whose definition
// creates the model, or noComplexType for a model of a named group or of a
// zero-count particle.
func (c *compiler) addModel(model contentModelNode, source *schemaNode, definer complexTypeID) (contentModelID, error) {
	if source == nil {
		return noContentModel, xsderrors.InternalInvariant("content model has no source", nil)
	}
	return c.appendModel(model, source, definer)
}

// addBuiltinModel admits the content model of a builtin type. It has no
// source, so its checks are set-wide.
func (c *compiler) addBuiltinModel(model contentModelNode) (contentModelID, error) {
	return c.appendModel(model, nil, noComplexType)
}

func (c *compiler) appendModel(model contentModelNode, source *schemaNode, definer complexTypeID) (contentModelID, error) {
	id, err := nextContentModelID(len(c.rt.Models))
	if err != nil {
		return noContentModel, err
	}
	if err := c.dependencyWork.spend(1); err != nil {
		return noContentModel, err
	}
	model.Particles = slices.Clip(model.Particles)
	c.rt.Models = append(c.rt.Models, model)
	c.modelSources = append(c.modelSources, source)
	c.modelDefiners = append(c.modelDefiners, definer)
	return id, nil
}

// completeModel installs particles that appendModelParticles already charged;
// with appendModel it is the only writer of the model table.
func (c *compiler) completeModel(id contentModelID, model contentModelNode) {
	model.Particles = slices.Clip(model.Particles)
	c.rt.Models[id] = model
}

func (c *compiler) installFinalizedElements(elements []elementDecl, substitutions compileSubstitutionTable) {
	c.rt.Elements = elements
	c.rt.Substitutions = substitutions
}

func (c *compiler) indexGlobalAttribute(q QName, component schemaComponent) error {
	if err := validateAttributeDeclName(&c.rt.Names, q); err != nil {
		return invalidAttributeError(err)
	}
	return addSchemaComponent(&c.rt.Names, c.attributeComponents, q, component)
}

func (c *compiler) registerBuiltinAnyType(q QName, typ complexTypeMetadata) (complexTypeID, error) {
	id, err := c.registerGlobalComplexType(q, typ)
	if err != nil {
		return noComplexType, err
	}
	c.rt.AnyType = id
	c.complexDefinitions[id].state = complexTypeComplete
	return id, nil
}

func (c *compiler) publishSchema() (*Schema, error) {
	if len(c.deferredModelChildren) != 0 {
		return nil, xsderrors.InternalInvariant("omitted compositor descendants were not completed", nil)
	}
	for _, definition := range c.complexDefinitions {
		if definition.state != complexTypeComplete {
			return nil, xsderrors.InternalInvariant("complex type definitions were not completed", nil)
		}
	}
	if len(c.pendingElementConstraints) != 0 {
		return nil, xsderrors.InternalInvariant("element value constraints were not finalized", nil)
	}
	published, err := publishSchema(&c.rt, c.contentWork.spend)
	if err != nil {
		return nil, err
	}
	return published, nil
}

func (rt *schemaBuild) spendTypeDerivationWork(steps int) error {
	return rt.typeWork.spend(steps)
}

// SimpleTypeDerivation returns the derivation of the simple type id, and
// false for a missing type, which derives from nothing. An id outside the
// build, or a type the value builder has not completed, is a build defect.
func (rt *schemaBuild) SimpleTypeDerivation(id SimpleTypeID) (simpleTypeDerivation, bool, error) {
	st, ok := simpleTypeByID(rt.SimpleTypes, id)
	if !ok {
		return simpleTypeDerivation{}, false, errSimpleDerivationTypeInvalid
	}
	if st.Missing {
		return simpleTypeDerivation{}, false, nil
	}
	derivation, err := valueSimpleTypeDerivation(rt.valueBuilder, id)
	if err != nil {
		return simpleTypeDerivation{}, false, err
	}
	return derivation, true, nil
}

// ComplexTypeDerivation returns compiler-owned complex-type derivation metadata.
func (rt *schemaBuild) ComplexTypeDerivation(id complexTypeID) (complexTypeDerivation, bool) {
	ct, ok := complexTypeByID(rt.ComplexTypes, id)
	if !ok {
		return complexTypeDerivation{}, false
	}
	return newComplexTypeDerivationForComplexType(*ct), true
}

// ElementName returns a compiler-owned element name by ID.
func (rt *schemaBuild) ElementName(id ElementID) (QName, bool) {
	decl, ok := elementDeclByID(rt.Elements, id)
	if !ok {
		return QName{}, false
	}
	return decl.Name, true
}

// ElementRestriction returns compiler-owned particle-restriction metadata.
func (rt *schemaBuild) ElementRestriction(id ElementID) (particleRestrictionElement, bool) {
	if !validElementID(id, len(rt.Elements)) {
		return particleRestrictionElement{}, false
	}
	decl := rt.Elements[id]
	return particleRestrictionElement{
		Identities: borrowedIdentityConstraintIDs(decl.Identity),
		Type:       decl.Type,
		Block:      decl.Block,
		Fixed:      decl.ValueConstraint.fixedConstraint(),
		Scope:      decl.Scope,
		Nillable:   decl.Nillable,
	}, true
}

// elementTypeLabel names the type t of an element declaration in a
// diagnostic: a global type by its name, the unavailable-type sentinel as
// unavailable, and any other type, which has no name, by its kind.
func (rt *schemaBuild) elementTypeLabel(t TypeID) (string, error) {
	if !validTypeID(t, len(rt.SimpleTypes), len(rt.ComplexTypes)) {
		return "", xsderrors.InternalInvariant("element type label references an invalid type", nil)
	}
	if id, simple := t.simpleID(); simple {
		typ := rt.SimpleTypes[id]
		switch {
		case typ.Scope == declarationScopeGlobal:
			return "type " + rt.Names.Format(typ.Name), nil
		case typ.Missing:
			return "unavailable type", nil
		}
		return "local simple type", nil
	}
	id, _ := t.complexID()
	if typ := rt.ComplexTypes[id]; typ.Scope == declarationScopeGlobal {
		return "type " + rt.Names.Format(typ.Name), nil
	}
	return "local complex type", nil
}

// SimpleTypeCarriesID reports the value program's single ID-ness predicate
// (I-016) for a completed simple type.
func (rt *schemaBuild) SimpleTypeCarriesID(id SimpleTypeID) (carries, ok bool) {
	if _, found := simpleTypeByID(rt.SimpleTypes, id); !found {
		return false, false
	}
	requirements, ok := rt.valueBuilder.InputRequirements(id)
	return requirements.CarriesID, ok
}
