package schema

import (
	"slices"

	"github.com/jacoelho/xsd/xsderrors"
)

// checkCompiledElementDeclarationsConsistent checks Element Declarations
// Consistent on every model of the table, whether or not a complex type
// reaches it, unlike Unique Particle Attribution and automaton construction
// (complexTypeReachableModels).
func (c *compiler) checkCompiledElementDeclarationsConsistent() error {
	checker := newElementDeclarationConsistencyChecker(&c.rt, c.contentWork.spend)
	for id := range c.rt.Models {
		if err := c.checkModelElementDeclarationsConsistent(checker, contentModelID(id)); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) checkModelElementDeclarationsConsistent(checker *elementDeclarationConsistencyChecker, id contentModelID) (err error) {
	scope, err := c.enterContentModel(id)
	if err != nil {
		return err
	}
	defer scope.leave(&err)
	return checker.checkModel(id)
}

// elementDeclarationConsistencyChecker is the one charged, model-cached EDC
// check. Distinct same-named element
// declarations, including effective transitive substitution members, must
// share one named global type, which an anonymous type, being non-global, never
// is. One declaration reached through several particles,
// groups or substitution heads counts once (I-026 in
// docs/spec/INTERPRETATIONS.md). A single particle is visited once regardless
// of its occurrence range. Declarations are collected and merged in particle
// order, so work charging and the reported conflict do not depend on map
// iteration.
type elementDeclarationConsistencyChecker struct {
	rt   *schemaBuild
	work contentModelWork
	// models holds the collection state of each content model of rt, indexed
	// by contentModelID.
	models []collectedContentModel
	// scratch holds one empty name index per content model on the collection
	// stack, and depth counts the ones in use. A model empties its index by
	// deleting the names it added, so reusing an index costs a model its own
	// size, however many names an earlier model at that depth had.
	scratch []map[QName]ElementID
	depth   int
}

// namedElementDeclaration is the first element declaration EDC saw for a name
// in one content model.
type namedElementDeclaration struct {
	name    QName
	element ElementID
}

// elementDeclarationSet collects the first declaration EDC saw for each name
// in one content model: ordered lists them in particle order and first indexes
// them by name.
//
// ordered has room only for counts already charged. collectParticles charges,
// before it makes ordered, the model's particles and one merge of each nested
// list collected before the model: pending counts the element particles not
// yet collected and prepaid the merge steps not yet spent. A nested list
// collected later gets its room after its merge is charged, and any other
// declaration is appended after its own step. A model that references one
// group many times is therefore charged every merge and holds the group's
// declarations once.
type elementDeclarationSet struct {
	first   map[QName]ElementID
	ordered []namedElementDeclaration
	pending int
	prepaid int
}

// collectedContentModel is the EDC collection state of one content model and,
// once visited, its declarations. counted is set only while countParticles
// scans one particle list.
type collectedContentModel struct {
	declarations []namedElementDeclaration
	state        contentModelVisitState
	counted      bool
}

type contentModelVisitState uint8

const (
	contentModelVisiting contentModelVisitState = iota + 1
	contentModelVisited
)

func newElementDeclarationConsistencyChecker(
	rt *schemaBuild,
	work contentModelWork,
) *elementDeclarationConsistencyChecker {
	return &elementDeclarationConsistencyChecker{
		rt:     rt,
		work:   work,
		models: make([]collectedContentModel, len(rt.Models)),
	}
}

func (c *elementDeclarationConsistencyChecker) checkModel(id contentModelID) error {
	_, err := c.collectModel(id)
	return err
}

func (c *elementDeclarationConsistencyChecker) collectModel(
	id contentModelID,
) ([]namedElementDeclaration, error) {
	if err := c.work(1); err != nil {
		return nil, err
	}
	if !validContentModelID(id, len(c.models)) {
		return nil, xsderrors.InternalInvariant("element declaration consistency check references missing content model", nil)
	}
	collected := &c.models[id]
	switch collected.state {
	case contentModelVisiting:
		return nil, xsderrors.InternalInvariant("element declaration consistency check references cyclic content model", nil)
	case contentModelVisited:
		return collected.declarations, nil
	}
	collected.state = contentModelVisiting
	declarations, err := c.collectParticles(c.rt.Models[id].Particles)
	if err != nil {
		collected.state = 0
		return nil, err
	}
	*collected = collectedContentModel{state: contentModelVisited, declarations: declarations}
	return declarations, nil
}

func (c *elementDeclarationConsistencyChecker) collectParticles(
	particles []contentParticle,
) ([]namedElementDeclaration, error) {
	if err := c.work(len(particles)); err != nil {
		return nil, err
	}
	elements, collected := c.countParticles(particles)
	if err := c.work(collected); err != nil {
		return nil, err
	}
	if c.depth == len(c.scratch) {
		c.scratch = append(c.scratch, make(map[QName]ElementID, elements+collected))
	}
	declarations := elementDeclarationSet{
		first:   c.scratch[c.depth],
		ordered: make([]namedElementDeclaration, 0, elements+collected),
		pending: elements,
		prepaid: collected,
	}
	c.depth++
	defer func() {
		c.depth--
		for _, declaration := range declarations.ordered {
			delete(declarations.first, declaration.name)
		}
	}()
	for _, p := range particles {
		if err := c.collectParticle(&declarations, p); err != nil {
			return nil, err
		}
	}
	return declarations.ordered, nil
}

// countParticles returns the number of element particles and the summed
// lengths of the distinct nested lists already collected.
func (c *elementDeclarationConsistencyChecker) countParticles(particles []contentParticle) (elements, collected int) {
	for _, p := range particles {
		if p.Kind == particleElement {
			elements++
		} else if model := c.nestedModel(p); model != nil && !model.counted && len(model.declarations) != 0 {
			model.counted = true
			collected += len(model.declarations)
		}
	}
	if collected == 0 {
		return elements, 0
	}
	for _, p := range particles {
		if model := c.nestedModel(p); model != nil {
			model.counted = false
		}
	}
	return elements, collected
}

// nestedModel returns the collection state of the model a model particle
// names, and nil for any other particle and for a name collectModel rejects.
func (c *elementDeclarationConsistencyChecker) nestedModel(p contentParticle) *collectedContentModel {
	if p.Kind != particleModel || !validContentModelID(p.Model, len(c.models)) {
		return nil
	}
	return &c.models[p.Model]
}

func (c *elementDeclarationConsistencyChecker) collectParticle(declarations *elementDeclarationSet, particle contentParticle) error {
	switch particle.Kind {
	case particleElement:
		return c.collectElementParticle(declarations, particle.Element)
	case particleModel:
		return c.collectModelParticle(declarations, particle.Model)
	case particleWildcard:
		return nil
	default:
		return xsderrors.InternalInvariant("content model particle has unknown kind", nil)
	}
}

// collectElementParticle collects element and the members of its actual
// substitution group in expanded-name order (substitutionTable.forEachEntryByName),
// so the first conflict found, and the work spent before it, do not depend on
// the order names were interned.
func (c *elementDeclarationConsistencyChecker) collectElementParticle(declarations *elementDeclarationSet, element ElementID) error {
	declarations.pending--
	if err := c.collectElementDeclaration(declarations, element); err != nil {
		return err
	}
	var err error
	c.rt.Substitutions.forEachEntryByName(element, func(entry rawSubstitutionEntry) bool {
		err = c.collectSubstitutionMember(declarations, entry)
		return err == nil
	})
	return err
}

func (c *elementDeclarationConsistencyChecker) collectSubstitutionMember(declarations *elementDeclarationSet, entry rawSubstitutionEntry) error {
	// EDC includes the actual substitution group, but every raw member scan
	// consumes work even when abstractness or blocking excludes that member.
	if err := c.work(1); err != nil {
		return err
	}
	if !entry.effective {
		return nil
	}
	return c.collectElementDeclaration(declarations, entry.member)
}

func (c *elementDeclarationConsistencyChecker) collectElementDeclaration(declarations *elementDeclarationSet, element ElementID) error {
	name, ok := c.rt.ElementName(element)
	if !ok {
		return xsderrors.InternalInvariant("element declaration consistency check references missing element name", nil)
	}
	return c.addElementDeclaration(declarations, namedElementDeclaration{name: name, element: element})
}

func (c *elementDeclarationConsistencyChecker) collectModelParticle(declarations *elementDeclarationSet, model contentModelID) error {
	nested, err := c.collectModel(model)
	if err != nil {
		return err
	}
	paid := min(declarations.prepaid, len(nested))
	declarations.prepaid -= paid
	if err := c.work(len(nested) - paid); err != nil {
		return err
	}
	if paid < len(nested) {
		// A list whose first declaration the set holds is most often one
		// merged before, which adds nothing.
		if _, held := declarations.first[nested[0].name]; !held {
			declarations.ordered = slices.Grow(declarations.ordered, len(nested)+declarations.pending+declarations.prepaid)
		}
	}
	for _, declaration := range nested {
		if err := c.addElementDeclaration(declarations, declaration); err != nil {
			return err
		}
	}
	return nil
}

func (c *elementDeclarationConsistencyChecker) addElementDeclaration(
	declarations *elementDeclarationSet,
	declaration namedElementDeclaration,
) error {
	previous, ok := declarations.first[declaration.name]
	if !ok {
		declarations.first[declaration.name] = declaration.element
		declarations.ordered = append(declarations.ordered, declaration)
		return nil
	}
	if previous == declaration.element {
		return nil
	}
	previousType, previousOK := elementTypeByID(c.rt.Elements, previous)
	typ, ok := elementTypeByID(c.rt.Elements, declaration.element)
	if !previousOK || !ok {
		return xsderrors.InternalInvariant("element declaration consistency check references missing element type", nil)
	}
	if previousType != typ {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "element declarations with the same name must have the same type: "+c.rt.Names.Format(declaration.name), nil)
	}
	named, err := c.hasNamedType(typ)
	if err != nil {
		return err
	}
	if !named {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "element declarations with the same name must use a named top-level type: "+c.rt.Names.Format(declaration.name), nil)
	}
	return nil
}

func (c *elementDeclarationConsistencyChecker) hasNamedType(typ TypeID) (bool, error) {
	name, valid := typeNameByID(c.rt.SimpleTypes, c.rt.ComplexTypes, typ)
	if !valid {
		return false, xsderrors.InternalInvariant("element declaration consistency references invalid type", nil)
	}
	var scope declarationScope
	if id, simple := typ.simpleID(); simple {
		st := c.rt.SimpleTypes[id]
		if st.Missing {
			return true, nil
		}
		scope = st.Scope
	} else {
		id, _ := typ.complexID()
		scope = c.rt.ComplexTypes[id].Scope
	}
	bound, ok := c.rt.GlobalTypes[name]
	return scope == declarationScopeGlobal && ok && bound == typ, nil
}
