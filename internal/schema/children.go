package schema

import (
	"slices"
	"strconv"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

const (
	attributeOutOfOrderSuffix                     = " attribute is out of order"
	modelGroupOutOfOrderSuffix                    = " model group is out of order"
	oneAnyAttributeSuffix                         = " can contain at most one anyAttribute"
	complexTypeModelGroupOutOfOrder               = "complexType" + modelGroupOutOfOrderSuffix
	simpleContentSimpleTypeOutOfOrder             = "simpleContent simpleType is out of order"
	simpleContentFacetOutOfOrder                  = "simpleContent facet is out of order"
	simpleContentExtensionCannotContainSimpleType = "simpleContent extension cannot contain simpleType"
	topLevelGroupModelGroupCount                  = "top-level group must contain exactly one model group"
	identityConstraintOneSelector                 = "identity constraint can contain at most one selector"
)

// childRule classifies one child element kind inside a schema component.
// Children of one rule may repeat unless MaxOne is set; a child whose rule
// has a lower Level than an earlier child's is out of order. PrecedingMsg
// reports a child that no child of a lower level precedes. A rule with a
// MissingMsg requires a child: a parent that ends without one is reported
// with MissingCode, unless Supplied reports that the parent's attributes
// supply what the child would. A rule with a ConflictMsg forbids its child,
// reported with ConflictCode, when Supplied holds: the parent's attributes and
// the child would both supply it.
type childRule struct {
	Match        func(local string) bool
	Supplied     func(parent *schemaNode) (bool, error)
	ForbiddenMsg string
	OrderMsg     string
	DupMsg       string
	PrecedingMsg string
	MissingMsg   string
	ConflictMsg  string
	MissingCode  xsderrors.Code
	ConflictCode xsderrors.Code
	Level        int
	MaxOne       bool
	Terminal     bool
}

// childOrder is the XSD 1.0 content model of one schema element in one
// placement, after its leading annotation, whose placement
// childContentViolation owns: ordered sections of rules. childContentFor
// selects it when the element starts, and childOrderState admits each child as it
// starts, so a misplaced, repeated or unknown child is the violation at its
// own start tag. A missing required child is the violation at the parent's
// end tag, the earliest point it is known; see childOrderState.rejectMissingChild.
type childOrder struct {
	// Label names the parent in the diagnostic of a child no rule matches.
	Label string
	Rules []childRule
}

// maxChildRules bounds the rules of one childOrder: childOrderState records
// the rules it has seen as bits of one uint64.
const maxChildRules = 64

// checkedChildOrder returns order, and panics when it holds more rules than
// childOrderState can record. Every childOrder is built at package
// initialisation, so an oversized order fails every test run and never reaches
// a schema.
func checkedChildOrder(order childOrder) childOrder {
	if len(order.Rules) > maxChildRules {
		panic("schema child order " + order.Label + " has more than " + strconv.Itoa(maxChildRules) + " rules")
	}
	return order
}

var simpleTypeChildOrder = checkedChildOrder(childOrder{
	Rules: []childRule{
		{
			Match:       matchChildLocal(vocab.XSDElemRestriction, vocab.XSDElemList, vocab.XSDElemUnion),
			MaxOne:      true,
			DupMsg:      "simpleType can contain one restriction, list, or union",
			MissingMsg:  "simpleType must contain one restriction, list, or union",
			MissingCode: xsderrors.CodeSchemaContentModel,
		},
	},
	Label: "simpleType",
})

type simpleDerivationKind uint8

const (
	simpleDerivationRestriction simpleDerivationKind = iota
	simpleDerivationList
	simpleDerivationUnion
)

// Union derivations may hold several member simpleType children; restriction
// and list derivations hold at most one. Only restriction admits facet
// children: list content is (annotation?, simpleType?) and union content is
// (annotation?, simpleType*).
var simpleRestrictionChildOrder = simpleDerivationOrder(simpleDerivationRestriction)
var simpleListChildOrder = simpleDerivationOrder(simpleDerivationList)
var simpleUnionChildOrder = simpleDerivationOrder(simpleDerivationUnion)

var complexTypeChildOrder = checkedChildOrder(childOrder{
	Rules: []childRule{
		{
			Match:    matchChildLocal(vocab.XSDElemSimpleContent, vocab.XSDElemComplexContent),
			Level:    0,
			Terminal: true,
			OrderMsg: "complexType content model is out of order",
		},
		{
			Match:    matchChildLocal(vocab.XSDElemSequence, vocab.XSDElemChoice, vocab.XSDElemAll, vocab.XSDElemGroup),
			Level:    1,
			MaxOne:   true,
			OrderMsg: complexTypeModelGroupOutOfOrder,
			DupMsg:   complexTypeModelGroupOutOfOrder,
		},
		{
			Match:    matchChildLocal(vocab.XSDElemAttribute, vocab.XSDElemAttributeGroup),
			Level:    2,
			OrderMsg: "complexType" + attributeOutOfOrderSuffix,
		},
		{
			Match:  matchChildLocal(vocab.XSDElemAnyAttribute),
			Level:  3,
			MaxOne: true,
			DupMsg: "complexType" + oneAnyAttributeSuffix,
		},
	},
	Label: "complexType",
})

var complexContentChildOrder = derivationContainerOrder(vocab.XSDElemComplexContent)
var simpleContentChildOrder = derivationContainerOrder(vocab.XSDElemSimpleContent)
var simpleContentRestrictionChildOrder = simpleContentDerivationOrder(vocab.XSDElemRestriction)
var simpleContentExtensionChildOrder = simpleContentDerivationOrder(vocab.XSDElemExtension)
var complexContentRestrictionChildOrder = complexContentDerivationOrder(vocab.XSDElemRestriction)
var complexContentExtensionChildOrder = complexContentDerivationOrder(vocab.XSDElemExtension)
var attributeGroupDeclarationChildOrder = checkedChildOrder(childOrder{
	Rules: []childRule{
		{
			Match:    matchChildLocal(vocab.XSDElemAttribute, vocab.XSDElemAttributeGroup),
			Level:    0,
			OrderMsg: "attributeGroup attribute is out of order",
		},
		{
			Match:  matchChildLocal(vocab.XSDElemAnyAttribute),
			Level:  1,
			MaxOne: true,
			DupMsg: "attributeGroup can contain at most one anyAttribute",
		},
	},
	Label: vocab.XSDElemAttributeGroup,
})
var attributeDeclarationChildOrder = checkedChildOrder(childOrder{
	Rules: []childRule{
		{
			Match:        matchChildLocal(vocab.XSDElemSimpleType),
			MaxOne:       true,
			DupMsg:       "attribute can contain at most one simpleType",
			Supplied:     attributeTypeSupplied,
			ConflictMsg:  "attribute cannot have both type and simpleType",
			ConflictCode: xsderrors.CodeSchemaInvalidAttribute,
		},
	},
	Label: "attribute",
})
var elementDeclarationChildOrder = checkedChildOrder(childOrder{
	Rules: []childRule{
		{
			Match:        matchChildLocal(vocab.XSDElemSimpleType, vocab.XSDElemComplexType),
			Level:        0,
			MaxOne:       true,
			OrderMsg:     "element anonymous type must precede identity constraints",
			DupMsg:       "element can contain at most one anonymous type",
			Supplied:     elementTypeSupplied,
			ConflictMsg:  "element cannot have both type and anonymous type",
			ConflictCode: xsderrors.CodeSchemaInvalidAttribute,
		},
		{
			Match: matchChildLocal(vocab.XSDElemUnique, vocab.XSDElemKey, vocab.XSDElemKeyref),
			Level: 1,
		},
	},
	Label: "element",
})

// nestedModelGroupChildOrder is the content of xs:sequence and xs:choice,
// whose particles are nestedParticle in the schema for schemas: no xs:all.
// allModelGroupChildOrder is the content of xs:all, whose particles are
// element declarations only. A model group reference that resolves to xs:all
// is checked when the content model compiles (admitModelGroupRef).
var (
	nestedModelGroupChildOrder = checkedChildOrder(childOrder{
		Rules: []childRule{
			{Match: matchChildLocal(vocab.XSDElemElement, vocab.XSDElemSequence, vocab.XSDElemChoice, vocab.XSDElemGroup, vocab.XSDElemAny)},
			{Match: matchChildLocal(vocab.XSDElemAll), ForbiddenMsg: allNestedInModelGroupMessage},
		},
		Label: schemaComponentModelGroupLabel,
	})
	allModelGroupChildOrder = checkedChildOrder(childOrder{
		Rules: []childRule{
			{Match: matchChildLocal(vocab.XSDElemElement)},
			{Match: matchChildLocal(vocab.XSDElemSequence, vocab.XSDElemChoice, vocab.XSDElemAll, vocab.XSDElemGroup, vocab.XSDElemAny), ForbiddenMsg: "xs:all can contain only element particles"},
		},
		Label: schemaComponentModelGroupLabel,
	})
)

// allNestedInModelGroupMessage reports an xs:all inside a model group, written
// there or reached through a group reference (admitModelGroupRef).
const allNestedInModelGroupMessage = "xs:all cannot be nested in model groups"

var topLevelGroupChildOrder = checkedChildOrder(childOrder{
	Rules: []childRule{
		{
			Match:       matchChildLocal(vocab.XSDElemSequence, vocab.XSDElemChoice, vocab.XSDElemAll),
			MaxOne:      true,
			DupMsg:      topLevelGroupModelGroupCount,
			MissingMsg:  topLevelGroupModelGroupCount,
			MissingCode: xsderrors.CodeSchemaContentModel,
		},
		{
			Match:        matchChildLocal(vocab.XSDElemGroup),
			ForbiddenMsg: "top-level group cannot contain group ref",
		},
	},
	Label: "top-level group",
})

var identityConstraintChildOrder = checkedChildOrder(childOrder{
	Rules: []childRule{
		{
			Match:       matchChildLocal(vocab.XSDElemSelector),
			Level:       0,
			MaxOne:      true,
			OrderMsg:    identityConstraintOneSelector,
			DupMsg:      identityConstraintOneSelector,
			MissingMsg:  "identity constraint missing selector",
			MissingCode: xsderrors.CodeSchemaIdentity,
		},
		{
			Match:        matchChildLocal(vocab.XSDElemField),
			Level:        1,
			PrecedingMsg: "identity constraint field requires selector",
			MissingMsg:   "identity constraint missing fields",
			MissingCode:  xsderrors.CodeSchemaIdentity,
		},
	},
	Label: "identity constraint",
})

// schemaChildOrder is the content of xs:schema, whose xs:annotation children
// may appear anywhere.
var schemaChildOrder = checkedChildOrder(childOrder{
	Rules: []childRule{
		{
			Match:    matchChildLocal(vocab.XSDElemInclude),
			Level:    0,
			OrderMsg: `xs:"include" must precede global declarations`,
		},
		{
			Match:    matchChildLocal(vocab.XSDElemImport),
			Level:    0,
			OrderMsg: `xs:"import" must precede global declarations`,
		},
		{
			Match: matchChildLocal(vocab.XSDElemSimpleType, vocab.XSDElemComplexType, vocab.XSDElemGroup, vocab.XSDElemAttributeGroup, vocab.XSDElemElement, vocab.XSDElemAttribute, vocab.XSDElemNotation),
			Level: 1,
		},
		{
			Match:        matchChildLocal(vocab.XSDElemUnique, vocab.XSDElemKey, vocab.XSDElemKeyref, vocab.XSDElemSelector, vocab.XSDElemField),
			ForbiddenMsg: "identity constraint must be inside element",
		},
	},
	Label: "top-level schema",
})

// childOrderFor returns the content model of the XSD element named local in
// placement, other than xs:schema, or nil when the element admits only
// xs:annotation or is never admitted as a parent; childContentFor selects the
// content model of xs:schema. An element whose parent's content model does not
// admit it never starts, so the placement here is one its parent admits.
func childOrderFor(local string, placement schemaElementPlacement) *childOrder {
	switch local {
	case vocab.XSDElemSimpleType:
		return &simpleTypeChildOrder
	case vocab.XSDElemRestriction:
		if placement == schemaPlacementSimpleContentDerivation {
			return &simpleContentRestrictionChildOrder
		}
		if placement == schemaPlacementComplexContentDerivation {
			return &complexContentRestrictionChildOrder
		}
		return &simpleRestrictionChildOrder
	case vocab.XSDElemExtension:
		if placement == schemaPlacementSimpleContentDerivation {
			return &simpleContentExtensionChildOrder
		}
		return &complexContentExtensionChildOrder
	case vocab.XSDElemList:
		return &simpleListChildOrder
	case vocab.XSDElemUnion:
		return &simpleUnionChildOrder
	case vocab.XSDElemComplexType:
		return &complexTypeChildOrder
	case vocab.XSDElemSimpleContent:
		return &simpleContentChildOrder
	case vocab.XSDElemComplexContent:
		return &complexContentChildOrder
	case vocab.XSDElemSequence, vocab.XSDElemChoice:
		return &nestedModelGroupChildOrder
	case vocab.XSDElemAll:
		return &allModelGroupChildOrder
	case vocab.XSDElemGroup:
		return &topLevelGroupChildOrder
	case vocab.XSDElemAttributeGroup:
		return &attributeGroupDeclarationChildOrder
	case vocab.XSDElemAttribute:
		return &attributeDeclarationChildOrder
	case vocab.XSDElemElement:
		return &elementDeclarationChildOrder
	case vocab.XSDElemUnique, vocab.XSDElemKey, vocab.XSDElemKeyref:
		return &identityConstraintChildOrder
	}
	return nil
}

// childOrderState is the progress of one parent through its childOrder. Its
// zero value has seen no child.
type childOrderState struct {
	seen      uint64
	levelSeen int
	// facets records the facets a restriction has specified, so a second one
	// of a kind is rejected at its own start tag (src-single-facet-value).
	facets       value.FacetMask
	terminalSeen bool
}

// accept admits n, the next XSD-namespace child of parent, into order, or
// returns why order forbids it there. The diagnostic is built only on
// rejection. Annotation placement is childContentViolation's.
func (s *childOrderState) accept(n *schemaSyntaxNode, order *childOrder, parent *schemaNode) error {
	child := n.Name.Local
	if s.terminalSeen {
		return schemaCompileAt(n, xsderrors.CodeSchemaContentModel, "invalid "+order.Label+" child "+diagnostictext.Quote(child))
	}
	if child == vocab.XSDElemAnnotation {
		return nil
	}
	ruleIndex := childRuleIndex(child, order.Rules)
	if ruleIndex < 0 {
		return schemaCompileAt(n, xsderrors.CodeSchemaContentModel, "invalid "+order.Label+" child "+diagnostictext.Quote(child))
	}
	rule := &order.Rules[ruleIndex]
	switch {
	case rule.ForbiddenMsg != "":
		return schemaCompileAt(n, xsderrors.CodeSchemaContentModel, rule.ForbiddenMsg)
	case s.levelSeen > rule.Level:
		return schemaCompileAt(n, xsderrors.CodeSchemaContentModel, rule.OrderMsg)
	case rule.PrecedingMsg != "" && !s.seenBelow(rule.Level, order.Rules):
		return schemaCompileAt(n, xsderrors.CodeSchemaContentModel, rule.PrecedingMsg)
	}
	bit := uint64(1) << ruleIndex
	if s.seen&bit != 0 && rule.MaxOne {
		return schemaCompileAt(n, xsderrors.CodeSchemaContentModel, rule.DupMsg)
	}
	if err := rule.rejectConflict(n, parent); err != nil {
		return err
	}
	if err := s.acceptFacet(n); err != nil {
		return err
	}
	s.seen |= bit
	s.levelSeen = max(s.levelSeen, rule.Level)
	s.terminalSeen = rule.Terminal
	return nil
}

// acceptFacet records n when it is a facet and rejects a facet the parent
// already specifies. A restriction step specifies each facet at most once,
// except pattern and enumeration, whose repetitions form one facet value
// (src-single-facet-value), and never both the inclusive and the exclusive
// bound of one side (the Schema Component Constraints minInclusive and
// minExclusive, maxInclusive and maxExclusive).
func (s *childOrderState) acceptFacet(n *schemaSyntaxNode) error {
	mask, ok := facetMaskForLocal(n.Name.Local)
	if !ok || mask == value.FacetPattern || mask == value.FacetEnumeration {
		return nil
	}
	if s.facets&mask != 0 {
		return schemaCompileAt(n, xsderrors.CodeSchemaFacet, "duplicate "+facetLabel(n.Name.Local)+" facet")
	}
	s.facets |= mask
	both := func(a, b value.FacetMask) bool { return s.facets&(a|b) == a|b }
	if both(value.FacetMinInclusive, value.FacetMinExclusive) {
		return schemaCompileAt(n, xsderrors.CodeSchemaFacet, "minInclusive and minExclusive cannot both be specified")
	}
	if both(value.FacetMaxInclusive, value.FacetMaxExclusive) {
		return schemaCompileAt(n, xsderrors.CodeSchemaFacet, "maxInclusive and maxExclusive cannot both be specified")
	}
	return nil
}

// rejectMissingChild reports the first missing required child in rule order, so
// the diagnostic does not depend on which children parent has.
func (s *childOrderState) rejectMissingChild(order *childOrder, parent *schemaNode) error {
	for i := range order.Rules {
		rule := &order.Rules[i]
		if rule.MissingMsg == "" || s.seen&(uint64(1)<<i) != 0 {
			continue
		}
		supplied, err := rule.supplied(parent)
		if err != nil {
			return err
		}
		if !supplied {
			return schemaCompileAt(parent, rule.MissingCode, rule.MissingMsg)
		}
	}
	return nil
}

func (r *childRule) supplied(parent *schemaNode) (bool, error) {
	if r.Supplied == nil {
		return false, nil
	}
	return r.Supplied(parent)
}

func (r *childRule) rejectConflict(n *schemaSyntaxNode, parent *schemaNode) error {
	if r.ConflictMsg == "" {
		return nil
	}
	supplied, err := r.supplied(parent)
	if err != nil || !supplied {
		return err
	}
	return schemaCompileAt(n, r.ConflictCode, r.ConflictMsg)
}

func (s *childOrderState) seenBelow(level int, rules []childRule) bool {
	for i := range rules {
		if rules[i].Level < level && s.seen&(uint64(1)<<i) != 0 {
			return true
		}
	}
	return false
}

func childRuleIndex(child string, rules []childRule) int {
	for i, rule := range rules {
		if rule.Match(child) {
			return i
		}
	}
	return -1
}

func simpleDerivationOrder(kind simpleDerivationKind) childOrder {
	var derivation string
	var singleChild bool
	var allowFacets bool
	var supplied func(*schemaNode) (bool, error)
	var missing, conflict string
	switch kind {
	case simpleDerivationRestriction:
		derivation = vocab.XSDElemRestriction
		singleChild = true
		allowFacets = true
		supplied = restrictionBaseSupplied
		missing = "simple restriction missing base"
		conflict = "restriction cannot have both base and simpleType"
	case simpleDerivationList:
		derivation = vocab.XSDElemList
		singleChild = true
		supplied = listItemTypeSupplied
		missing = "list missing item type"
		conflict = "list cannot have both itemType and simpleType"
	case simpleDerivationUnion:
		derivation = vocab.XSDElemUnion
		supplied = unionMemberTypesSupplied
		missing = "union missing member types"
	default:
		panic("unknown simple derivation kind")
	}
	rules := []childRule{
		{
			Match:        matchChildLocal(vocab.XSDElemSimpleType),
			Level:        0,
			MaxOne:       singleChild,
			OrderMsg:     derivation + " simpleType must precede facets",
			DupMsg:       derivation + " can contain one simpleType",
			Supplied:     supplied,
			MissingMsg:   missing,
			MissingCode:  xsderrors.CodeSchemaReference,
			ConflictMsg:  conflict,
			ConflictCode: xsderrors.CodeSchemaContentModel,
		},
	}
	if allowFacets {
		rules = append(rules, childRule{
			Match: isFacetLocal,
			Level: 1,
		})
	}
	return checkedChildOrder(childOrder{
		Rules: rules,
		Label: derivation,
	})
}

// elementTypeSupplied reports whether n, an element declaration, names its
// type in type (src-element.3).
func elementTypeSupplied(n *schemaNode) (bool, error) {
	source, err := requiredSemanticSource[*schemaElementSource](n)
	return err == nil && source.Type.Lexical.Present, err
}

// attributeTypeSupplied reports whether n, an attribute declaration, names
// its type in type (src-attribute.4).
func attributeTypeSupplied(n *schemaNode) (bool, error) {
	source, err := requiredSemanticSource[*schemaAttributeSource](n)
	return err == nil && source.Type.Lexical.Present, err
}

// restrictionBaseSupplied reports whether n, a simple xs:restriction, names
// its base type in base (src-simple-type.2).
func restrictionBaseSupplied(n *schemaNode) (bool, error) {
	source, err := requiredSemanticSource[*schemaBaseDerivationSource](n)
	return err == nil && source.Base.Lexical.Present, err
}

// listItemTypeSupplied reports whether n, an xs:list, names its item type in
// itemType (src-simple-type.3).
func listItemTypeSupplied(n *schemaNode) (bool, error) {
	source, err := requiredSemanticSource[*schemaListDerivationSource](n)
	return err == nil && source.ItemType.Lexical.Present, err
}

// unionMemberTypesSupplied reports whether n, an xs:union, names at least one
// member type in memberTypes (src-simple-type.4).
func unionMemberTypesSupplied(n *schemaNode) (bool, error) {
	source, err := requiredSemanticSource[*schemaUnionDerivationSource](n)
	return err == nil && len(source.MemberTypes.Names) != 0, err
}

func derivationContainerOrder(label string) childOrder {
	return checkedChildOrder(childOrder{
		Rules: []childRule{
			{
				Match:       matchChildLocal(vocab.XSDElemExtension, vocab.XSDElemRestriction),
				MaxOne:      true,
				DupMsg:      label + " can contain one derivation",
				MissingMsg:  label + " missing extension or restriction",
				MissingCode: xsderrors.CodeSchemaContentModel,
			},
		},
		Label: label,
	})
}

func simpleContentDerivationOrder(derivation string) childOrder {
	rules := []childRule{
		{
			Match:    matchChildLocal(vocab.XSDElemSimpleType),
			Level:    0,
			MaxOne:   true,
			OrderMsg: simpleContentSimpleTypeOutOfOrder,
			DupMsg:   simpleContentSimpleTypeOutOfOrder,
		},
		{
			Match:    matchChildLocal(vocab.XSDElemAttribute, vocab.XSDElemAttributeGroup),
			Level:    2,
			OrderMsg: "simpleContent" + attributeOutOfOrderSuffix,
		},
		{
			Match:  matchChildLocal(vocab.XSDElemAnyAttribute),
			Level:  3,
			MaxOne: true,
			DupMsg: "simpleContent" + oneAnyAttributeSuffix,
		},
	}
	if derivation == vocab.XSDElemRestriction {
		rules = append(rules, childRule{
			Match:    isFacetLocal,
			Level:    1,
			OrderMsg: simpleContentFacetOutOfOrder,
		})
	} else {
		rules[0].ForbiddenMsg = simpleContentExtensionCannotContainSimpleType
	}
	return checkedChildOrder(childOrder{
		Rules: rules,
		Label: "simpleContent " + derivation,
	})
}

func complexContentDerivationOrder(derivation string) childOrder {
	return checkedChildOrder(childOrder{
		Rules: []childRule{
			{
				Match:    matchChildLocal(vocab.XSDElemSequence, vocab.XSDElemChoice, vocab.XSDElemAll, vocab.XSDElemGroup),
				Level:    0,
				MaxOne:   true,
				OrderMsg: derivation + modelGroupOutOfOrderSuffix,
				DupMsg:   derivation + modelGroupOutOfOrderSuffix,
			},
			{
				Match:    matchChildLocal(vocab.XSDElemAttribute, vocab.XSDElemAttributeGroup),
				Level:    1,
				OrderMsg: derivation + attributeOutOfOrderSuffix,
			},
			{
				Match:  matchChildLocal(vocab.XSDElemAnyAttribute),
				Level:  2,
				MaxOne: true,
				DupMsg: derivation + oneAnyAttributeSuffix,
			},
		},
		Label: vocab.XSDElemComplexContent + " " + derivation,
	})
}

func matchChildLocal(locals ...string) func(string) bool {
	return func(local string) bool {
		return slices.Contains(locals, local)
	}
}

type contentDerivationSource struct {
	node *schemaNode
	kind derivationKind
}

// contentDerivationOf selects the extension or restriction child of n, an
// xs:simpleContent or xs:complexContent whose child order admitted exactly
// one.
func contentDerivationOf(n *schemaNode) (contentDerivationSource, error) {
	for child := range n.xsdChildren() {
		switch child.local {
		case vocab.XSDElemExtension:
			return contentDerivationSource{node: child, kind: derivationKindExtension}, nil
		case vocab.XSDElemRestriction:
			return contentDerivationSource{node: child, kind: derivationKindRestriction}, nil
		}
	}
	return contentDerivationSource{}, withSchemaCompileLocation(n, xsderrors.InternalInvariant(n.local+" child order admitted no derivation", nil))
}

// topLevelGroupModel selects the model group of n, a top-level xs:group,
// whose child order admitted exactly one.
func topLevelGroupModel(n *schemaNode) (*schemaNode, error) {
	for child := range n.xsdChildren() {
		switch child.local {
		case vocab.XSDElemSequence, vocab.XSDElemChoice, vocab.XSDElemAll:
			return child, nil
		}
	}
	return nil, withSchemaCompileLocation(n, xsderrors.InternalInvariant("top-level group child order admitted no model group", nil))
}

// identityConstraintChildren selects the selector and fields of n, an
// identity constraint whose child order admitted one selector and at least one
// field.
func identityConstraintChildren(n *schemaNode) (identityConstraintSyntax, error) {
	var syntax identityConstraintSyntax
	for child := range n.xsdChildren() {
		switch child.local {
		case vocab.XSDElemSelector:
			syntax.selector = child
		case vocab.XSDElemField:
			syntax.fields = append(syntax.fields, child)
		}
	}
	if syntax.selector == nil || len(syntax.fields) == 0 {
		return identityConstraintSyntax{}, withSchemaCompileLocation(n, xsderrors.InternalInvariant("identity constraint child order admitted no selector or field", nil))
	}
	return syntax, nil
}
