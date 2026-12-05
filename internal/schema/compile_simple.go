package schema

import (
	"encoding/xml"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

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
		return NoSimpleType, schemaComponentMissingError(schemaComponentSimpleType, c.rt.Names.Format(q))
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
	err := schemaComponentCycleError(schemaComponentSimpleTypeLabel + " " + c.rt.Names.Format(q))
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

func simpleFinalMaskWithDefaultChecked(n *schemaNode, def DerivationMask) (DerivationMask, error) {
	typedSource, err := requiredSemanticSource[*schemaSimpleTypeSource](n)
	if err != nil {
		return 0, err
	}
	return typedSource.Final.or(def, simpleTypeFinalDerivation().Allowed), nil
}

func (c *compiler) compileRestriction(ctx *schemaSetDocument, n *schemaNode, name QName) (simpleTypeDraft, error) {
	baseID, err := c.compileRestrictionBase(ctx, n)
	if err != nil {
		return simpleTypeDraft{}, err
	}
	return c.restrictSimpleType(n, n, baseID, name)
}

// restrictSimpleType derives a restriction step of baseID named name with the
// facet children of parent. Errors are located at the node at.
func (c *compiler) restrictSimpleType(parent, at *schemaNode, baseID SimpleTypeID, name QName) (simpleTypeDraft, error) {
	if err := checkSimpleRestrictionBase(baseID); err != nil {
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
		return withSchemaCompileLocation(n, xsderrors.New(xsderrors.CodeSchemaContentModel, "list item type cannot be a list type", nil))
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
		return NoSimpleType, withSchemaCompileLocation(n, schemaComponentMissingError(kind, c.rt.Names.Format(q)))
	}
	return c.missingSimpleType()
}

func (c *compiler) typeQNameMayBeUnavailable(q QName) bool {
	return c.rt.Names.Namespace(q.namespace) != vocab.XSDNamespaceURI
}

func (c *compiler) missingSimpleType() (SimpleTypeID, error) {
	if c.missingSimple != NoSimpleType {
		return c.missingSimple, nil
	}
	q, err := c.rt.internQName(vocab.EmptyNamespaceURI, missingSimpleTypeLocalName)
	if err != nil {
		return NoSimpleType, err
	}
	typ := missingSimpleType(q)
	id, err := c.addSimpleType(typ.decl)
	if err != nil {
		return NoSimpleType, err
	}
	if err := c.completeSimpleType(id, typ); err != nil {
		return NoSimpleType, err
	}
	c.missingSimple = id
	return id, nil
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

// checkSimpleRestrictionBase rejects direct restriction of xs:anySimpleType.
func checkSimpleRestrictionBase(baseID SimpleTypeID) error {
	if baseID == value.AnySimpleTypeID {
		return xsderrors.New(xsderrors.CodeSchemaReference, "simple type cannot restrict xs:anySimpleType", nil)
	}
	return nil
}

// checkSimpleTypeFinalAllows reports a simple type whose final blocks
// derivation: restriction of a base, use as a list item, or use as a union
// member.
func checkSimpleTypeFinalAllows(final, derivation DerivationMask) error {
	err := validateSimpleTypeFinalAllows(final, derivation)
	if err == nil || isBuildDefect(err) {
		return compileRuleError(xsderrors.CodeSchemaReference, "", err)
	}
	return xsderrors.New(xsderrors.CodeSchemaReference, simpleTypeFinalMessage(derivation), nil)
}

// simpleTypeFinalMessage returns the message of a final that blocks
// derivation, one of the single derivation bits validateSimpleTypeFinalAllows
// admits.
func simpleTypeFinalMessage(derivation DerivationMask) string {
	//exhaustive:ignore
	switch derivation {
	case DerivationRestriction:
		return "base simple type final blocks restriction"
	case DerivationList:
		return "item simple type final blocks list"
	case DerivationUnion:
		return "member simple type final blocks union"
	default:
		return "simple type final blocks derivation"
	}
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
		if err = rt.typeWork.spend(1); err != nil {
			return NoSimpleType, err
		}
		id, typ = typ.Base, base
	}
	return id, nil
}
