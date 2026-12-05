package schema

import (
	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"

	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// DerivationMask stores XSD block/final derivation set bits.
type DerivationMask uint8

const (
	// DerivationExtension blocks or records derivation by extension.
	DerivationExtension DerivationMask = 1 << iota
	// DerivationRestriction blocks or records derivation by restriction.
	DerivationRestriction
	// DerivationSubstitution blocks element substitution.
	DerivationSubstitution
	// DerivationList blocks derivation by list.
	DerivationList
	// DerivationUnion blocks derivation by union.
	DerivationUnion
)

const (
	// derivationComplexMask is the derivation set allowed for complex-type block/final.
	derivationComplexMask = DerivationExtension | DerivationRestriction
	// derivationBlockDefaultMask is the derivation set allowed for schema blockDefault.
	derivationBlockDefaultMask = DerivationExtension | DerivationRestriction | DerivationSubstitution
	// derivationFinalDefaultMask is the derivation set allowed for schema finalDefault.
	derivationFinalDefaultMask = DerivationExtension | DerivationRestriction | DerivationList | DerivationUnion
	// derivationSimpleFinalMask is the derivation set allowed for simple-type final.
	derivationSimpleFinalMask = DerivationRestriction | DerivationList | DerivationUnion
)

// validElementBlockMask reports whether mask is valid for an element block.
func validElementBlockMask(mask DerivationMask) bool {
	return mask&^derivationBlockDefaultMask == 0
}

// validElementFinalMask reports whether mask is valid for an element final.
func validElementFinalMask(mask DerivationMask) bool {
	return mask&^derivationComplexMask == 0
}

// validComplexBlockMask reports whether mask is valid for a complex-type block.
func validComplexBlockMask(mask DerivationMask) bool {
	return mask&^derivationComplexMask == 0
}

// validComplexFinalMask reports whether mask is valid for a complex-type final.
func validComplexFinalMask(mask DerivationMask) bool {
	return mask&^derivationComplexMask == 0
}

// validSimpleFinalMask reports whether mask is valid for a simple-type final.
func validSimpleFinalMask(mask DerivationMask) bool {
	return mask&^derivationSimpleFinalMask == 0
}

const derivationAll = "#all"

// parseDerivationSet parses an XSD block/final derivation set and returns
// compile diagnostics for invalid lexical values.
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
		return DerivationSubstitution, true
	case vocab.XSDElemList:
		return DerivationList, true
	case vocab.XSDElemUnion:
		return DerivationUnion, true
	default:
		return 0, false
	}
}

// derivationAttrRule identifies one XSD derivation-set attribute and the mask
// allowed for that attribute.
type derivationAttrRule struct {
	Name    string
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
	return derivationAttrRule{Name: vocab.XSDAttrBlockDefault, Label: schemaBlockDefaultLabel, Allowed: derivationBlockDefaultMask}
}

func schemaFinalDefaultDerivation() derivationAttrRule {
	return derivationAttrRule{Name: vocab.XSDAttrFinalDefault, Label: schemaFinalDefaultLabel, Allowed: derivationFinalDefaultMask}
}

func complexTypeBlockDerivation() derivationAttrRule {
	return derivationAttrRule{Name: vocab.XSDAttrBlock, Label: complexTypeBlockLabel, Allowed: derivationComplexMask}
}

func complexTypeFinalDerivation() derivationAttrRule {
	return derivationAttrRule{Name: vocab.XSDAttrFinal, Label: complexTypeFinalLabel, Allowed: derivationComplexMask}
}

func simpleTypeFinalDerivation() derivationAttrRule {
	return derivationAttrRule{Name: vocab.XSDAttrFinal, Label: simpleTypeFinalLabel, Allowed: derivationSimpleFinalMask}
}

func elementBlockDerivation() derivationAttrRule {
	return derivationAttrRule{Name: vocab.XSDAttrBlock, Label: elementBlockLabel, Allowed: derivationBlockDefaultMask}
}

func elementFinalDerivation() derivationAttrRule {
	return derivationAttrRule{Name: vocab.XSDAttrFinal, Label: elementFinalLabel, Allowed: derivationComplexMask}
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
