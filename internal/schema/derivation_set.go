package schema

import (
	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// DerivationMask is a set of derivation methods: a block or final set, or the
// methods a type derivation passes through.
type DerivationMask uint8

const (
	// DerivationExtension blocks or records derivation by extension.
	DerivationExtension DerivationMask = 1 << iota
	// DerivationRestriction blocks or records derivation by restriction.
	DerivationRestriction
)

const (
	// derivationSubstitution blocks element substitution.
	derivationSubstitution DerivationMask = DerivationRestriction << (iota + 1)
	// derivationList is the list method of a final set or a simple-type
	// derivation; no block set holds it.
	derivationList
	// derivationUnion is the union method of a final set or a simple-type
	// derivation; no block set holds it.
	derivationUnion
)

const (
	// derivationComplexMask is the derivation set allowed for complex-type
	// block and final and for element final.
	derivationComplexMask = DerivationExtension | DerivationRestriction
	// derivationBlockDefaultMask is the derivation set allowed for schema
	// blockDefault and element block.
	derivationBlockDefaultMask = DerivationExtension | DerivationRestriction | derivationSubstitution
	// derivationFinalDefaultMask is the derivation set allowed for schema finalDefault.
	derivationFinalDefaultMask = DerivationExtension | DerivationRestriction | derivationList | derivationUnion
	// derivationSimpleFinalMask is the derivation set allowed for simple-type final.
	derivationSimpleFinalMask = DerivationRestriction | derivationList | derivationUnion
)

// validElementBlockMask reports whether mask is valid for an element block.
func validElementBlockMask(mask DerivationMask) bool {
	return mask&^elementBlockDerivation().Allowed == 0
}

// validElementFinalMask reports whether mask is valid for an element final.
func validElementFinalMask(mask DerivationMask) bool {
	return mask&^elementFinalDerivation().Allowed == 0
}

// validComplexBlockMask reports whether mask is valid for a complex-type block.
func validComplexBlockMask(mask DerivationMask) bool {
	return mask&^complexTypeBlockDerivation().Allowed == 0
}

// validComplexFinalMask reports whether mask is valid for a complex-type final.
func validComplexFinalMask(mask DerivationMask) bool {
	return mask&^complexTypeFinalDerivation().Allowed == 0
}

// validSimpleFinalMask reports whether mask is valid for a simple-type final.
func validSimpleFinalMask(mask DerivationMask) bool {
	return mask&^simpleTypeFinalDerivation().Allowed == 0
}

const derivationAll = "#all"

// parseDerivationSet admits the value of a block or final attribute at its
// start tag. It returns the derivations the value names, or allowed for
// #all, and a schema.invalid_attribute diagnostic for a token that names no
// derivation, a derivation allowed excludes, or #all beside another token.
func parseDerivationSet(value, label string, allowed DerivationMask) (DerivationMask, error) {
	parser := derivationSetParser{label: label, allowed: allowed}
	for token := range lex.XMLFieldsSeq(value) {
		if err := parser.add(token); err != nil {
			return 0, err
		}
	}
	if parser.seenAll {
		return allowed, nil
	}
	return parser.mask, nil
}

type derivationSetParser struct {
	label   string
	allowed DerivationMask
	mask    DerivationMask
	seenAll bool
}

func (p *derivationSetParser) add(token string) error {
	if token == derivationAll {
		return p.addAll()
	}
	if p.seenAll {
		return p.combinationError()
	}
	bit, ok := compileDerivationToken(token)
	if !ok {
		return xsderrors.New(xsderrors.CodeSchemaInvalidAttribute, "invalid "+p.label+" value "+diagnostictext.Quote(token), nil)
	}
	if p.allowed&bit == 0 {
		return xsderrors.New(xsderrors.CodeSchemaInvalidAttribute, p.label+" cannot contain "+diagnostictext.Quote(token), nil)
	}
	p.mask |= bit
	return nil
}

func (p *derivationSetParser) addAll() error {
	if p.seenAll || p.mask != 0 {
		return p.combinationError()
	}
	p.seenAll = true
	return nil
}

func (p *derivationSetParser) combinationError() error {
	return xsderrors.New(xsderrors.CodeSchemaInvalidAttribute, p.label+" cannot combine #all with other values", nil)
}

func compileDerivationToken(token string) (DerivationMask, bool) {
	switch token {
	case vocab.XSDElemExtension:
		return DerivationExtension, true
	case vocab.XSDElemRestriction:
		return DerivationRestriction, true
	case "substitution":
		return derivationSubstitution, true
	case vocab.XSDElemList:
		return derivationList, true
	case vocab.XSDElemUnion:
		return derivationUnion, true
	default:
		return 0, false
	}
}

// derivationAttrRule is the diagnostic label and the allowed mask of one XSD
// derivation-set attribute.
type derivationAttrRule struct {
	Label   string
	Allowed DerivationMask
}

const (
	schemaBlockDefaultLabel = "schema blockDefault"
	schemaFinalDefaultLabel = "schema finalDefault"

	complexTypeBlockLabel = "complexType block"
	complexTypeFinalLabel = "complexType final"
	simpleTypeFinalLabel  = "simpleType final"
	elementBlockLabel     = "element block"
	elementFinalLabel     = "element final"
)

func schemaBlockDefaultDerivation() derivationAttrRule {
	return derivationAttrRule{Label: schemaBlockDefaultLabel, Allowed: derivationBlockDefaultMask}
}

func schemaFinalDefaultDerivation() derivationAttrRule {
	return derivationAttrRule{Label: schemaFinalDefaultLabel, Allowed: derivationFinalDefaultMask}
}

func complexTypeBlockDerivation() derivationAttrRule {
	return derivationAttrRule{Label: complexTypeBlockLabel, Allowed: derivationComplexMask}
}

func complexTypeFinalDerivation() derivationAttrRule {
	return derivationAttrRule{Label: complexTypeFinalLabel, Allowed: derivationComplexMask}
}

func simpleTypeFinalDerivation() derivationAttrRule {
	return derivationAttrRule{Label: simpleTypeFinalLabel, Allowed: derivationSimpleFinalMask}
}

func elementBlockDerivation() derivationAttrRule {
	return derivationAttrRule{Label: elementBlockLabel, Allowed: derivationBlockDefaultMask}
}

func elementFinalDerivation() derivationAttrRule {
	return derivationAttrRule{Label: elementFinalLabel, Allowed: derivationComplexMask}
}

// derivationAttrRuleOf returns the rule of attr, a derivation-set attribute of
// the XSD element named element, and reports whether attr is one.
func derivationAttrRuleOf(element, attr string) (derivationAttrRule, bool) {
	switch element {
	case vocab.XSDElemSchema:
		switch attr {
		case vocab.XSDAttrBlockDefault:
			return schemaBlockDefaultDerivation(), true
		case vocab.XSDAttrFinalDefault:
			return schemaFinalDefaultDerivation(), true
		}
	case vocab.XSDElemElement:
		switch attr {
		case vocab.XSDAttrBlock:
			return elementBlockDerivation(), true
		case vocab.XSDAttrFinal:
			return elementFinalDerivation(), true
		}
	case vocab.XSDElemComplexType:
		switch attr {
		case vocab.XSDAttrBlock:
			return complexTypeBlockDerivation(), true
		case vocab.XSDAttrFinal:
			return complexTypeFinalDerivation(), true
		}
	case vocab.XSDElemSimpleType:
		if attr == vocab.XSDAttrFinal {
			return simpleTypeFinalDerivation(), true
		}
	}
	return derivationAttrRule{}, false
}
