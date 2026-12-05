package schema

import (
	"strconv"

	"github.com/jacoelho/xsd/xsderrors"
)

// workBudget bounds algorithms whose intermediate work can grow faster than
// their admitted input or output collections.
type workBudget struct {
	limit     int
	remaining int
	kind      workBudgetKind
}

// workBudgetKind names the three public budgets. Dependency work is shared by
// source loading, effective-context planning, registration and component
// resolution; content-model work is shared by element-declaration consistency,
// restriction, the walk to the models complex types reach, UPA, compilation and
// sealing. Dependency work also covers
// records appended to or retained by compiled components: content-model
// particles and models, compiled content-model tables, attribute-use sets and
// wildcard namespaces, and each lookup of a namespace name (nameInterner).
// fixedValueConstraintEqual charges the comparison of two
// fixed values to the budget of the rule that compares them: dependency work
// for attribute uses, content-model work for element declarations.
// Pattern-analysis work is the steps xsdregex spends
// determinising each distinct pattern text. Spent work is never refunded,
// including when publication fails.
type workBudgetKind uint8

const (
	dependencyWorkBudget workBudgetKind = iota
	contentModelWorkBudget
	patternAnalysisWorkBudget
)

func newWorkBudget(kind workBudgetKind, limit int) workBudget {
	return workBudget{kind: kind, limit: limit, remaining: limit}
}

func (b *workBudget) spend(steps int) error {
	if steps < 0 {
		return xsderrors.InternalInvariant("negative compiler work charge", nil)
	}
	if steps > b.remaining {
		return b.exceeded()
	}
	b.remaining -= steps
	return nil
}

func (b *workBudget) spendProduct(left, right int) error {
	if left < 0 || right < 0 {
		return xsderrors.InternalInvariant("negative compiler work charge", nil)
	}
	if left != 0 && right > b.remaining/left {
		return b.exceeded()
	}
	return b.spend(left * right)
}

func (b *workBudget) exceeded() error {
	option := optionMaxSchemaDependencySteps
	switch b.kind {
	case contentModelWorkBudget:
		option = optionMaxContentModelAnalysisSteps
	case patternAnalysisWorkBudget:
		option = optionMaxSchemaPatternAnalysisSteps
	case dependencyWorkBudget:
	}
	return xsderrors.New(
		xsderrors.CodeSchemaLimit,
		"compiler work exceeds "+option+" (limit "+strconv.Itoa(b.limit)+")",
		nil,
	)
}

// contentModelWork charges bounded content-model analysis work.
type contentModelWork func(steps int) error
