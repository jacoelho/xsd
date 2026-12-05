package value

import (
	"iter"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

// Pattern is the compiled XSD regular-expression implementation. Syntax and
// matching resource policy belong to internal/xsdregex; value owns only facet
// grouping and inheritance.
type Pattern = xsdregex.Pattern

// Scratch is caller-owned reusable matcher state. It may be reused
// sequentially, but not concurrently, across Validate calls. Every evaluation
// requires one; its zero value is ready to use.
type Scratch = xsdregex.Scratch

// patternGroup is one group of alternative patterns that a value must match
// and the group before it: a restriction adds its group to its base's by
// naming them, so every type derived from a base shares the base's groups. A
// type declares at most one group (FacetSpec.Patterns), so a type's groups
// number at most the user types on its base chain. A group is not written
// once a type holds it.
type patternGroup struct {
	inherited    *patternGroup
	alternatives []*Pattern
}

// restrictedBy returns the groups ending at g followed by the group of
// alternatives a restriction declares, or g when it declares none. The group
// holds a copy of alternatives without spare capacity.
func (g *patternGroup) restrictedBy(alternatives []*Pattern) *patternGroup {
	if len(alternatives) == 0 {
		return g
	}
	group := &patternGroup{inherited: g, alternatives: make([]*Pattern, len(alternatives))}
	copy(group.alternatives, alternatives)
	return group
}

// baseFirst yields the alternatives of each group ending at g in the order a
// value is matched against them: a base's groups before those a restriction
// adds.
func (g *patternGroup) baseFirst() iter.Seq[[]*Pattern] {
	return func(yield func([]*Pattern) bool) { g.yieldBaseFirst(yield) }
}

func (g *patternGroup) yieldBaseFirst(yield func([]*Pattern) bool) bool {
	return g == nil || g.inherited.yieldBaseFirst(yield) && yield(g.alternatives)
}

// applyPatternFacetsBytes is applyPatternFacets for borrowed text.
func applyPatternFacetsBytes(last *patternGroup, lexical []byte, scratch *Scratch, budget *evaluationBudget) error {
	if last == nil {
		return nil
	}
	if last.inherited != nil {
		if err := applyPatternFacetsBytes(last.inherited, lexical, scratch, budget); err != nil {
			return err
		}
	}
	matched, err := matchPatternGroupBytes(last.alternatives, lexical, scratch, budget)
	if err != nil {
		return err
	}
	if !matched {
		return errPatternFacet
	}
	return nil
}

func matchPatternGroupBytes(group []*Pattern, lexical []byte, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	for _, pattern := range group {
		matched, err := budget.matchBytes(pattern, lexical, scratch)
		if err != nil {
			return false, err
		}
		if matched {
			return true, nil
		}
	}
	return false, nil
}

// applyPatternFacets matches normalized against every group ending at last, a
// base's groups before those a restriction adds (patternGroup.baseFirst), and
// stops at the first group that fails or exhausts budget. It nests one call a
// group, and a type declares at most one, so BuilderOptions.MaxDepth bounds
// the nesting.
func applyPatternFacets(last *patternGroup, normalized string, scratch *Scratch, budget *evaluationBudget) error {
	if last == nil {
		return nil
	}
	if last.inherited != nil {
		if err := applyPatternFacets(last.inherited, normalized, scratch, budget); err != nil {
			return err
		}
	}
	matched, err := matchPatternGroupString(last.alternatives, normalized, scratch, budget)
	if err != nil {
		return err
	}
	if !matched {
		return errPatternFacet
	}
	return nil
}

func matchPatternGroupString(group []*Pattern, lexical string, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	for _, pattern := range group {
		matched, err := budget.matchString(pattern, lexical, scratch)
		if err != nil {
			return false, err
		}
		if matched {
			return true, nil
		}
	}
	return false, nil
}
