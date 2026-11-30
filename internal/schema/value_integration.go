package schema

import (
	"errors"
	"strconv"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

// newSchemaValueBuilder creates the one mutable value owner used while a
// schema is being compiled. The schema graph limits are the admission bounds
// for value types and construction storage; the value package still owns the
// detailed type and facet checks.
func newSchemaValueBuilder(limits Limits) *value.Builder {
	// Schema component admission bounds the number of value records. The
	// intrinsic types, including the anonymous XSI list, do not consume that
	// source-node allowance.
	maxTypes := uint64(builtinSchemaSimpleTypeCount)
	maxTypes = addBounded(maxTypes, nonNegativeLimit(limits.MaxSchemaInstantiatedNodes))
	maxTypes = min(maxTypes, uint64(^uint32(0)))

	// A value dependency chain is bounded by the compiler's component-depth
	// contract, independently of XML nesting depth. One value can revisit a
	// bounded type graph through list items and union members, so evaluation
	// work is the bounded token payload multiplied by the admitted type graph.
	maxDepth := maxComponentDependencyDepth
	maxStorage := valueStorageBound(limits)
	maxWork := valueEvalWorkBound(limits)
	return value.NewBuilder(value.BuilderOptions{
		MaxDepth:            uint16(maxDepth),
		MaxTypes:            uint32(maxTypes),
		MaxStorageBytes:     maxStorage,
		MaxConstructionWork: maxWork,
		MaxPatternWork:      limits.MaxSchemaPatternWork,
		MaxTotalPatternWork: limits.MaxSchemaTotalPatternWork,
	})
}

func valueEvalWorkBound(limits Limits) uint64 {
	input := uint64(max(0, limits.MaxSchemaTokenBytes)) + 1
	types := addBounded(uint64(builtinSchemaSimpleTypeCount), nonNegativeLimit(limits.MaxSchemaInstantiatedNodes))
	return multiplyBounded(input, types)
}

func addBounded(a, b uint64) uint64 {
	if a > ^uint64(0)-b {
		return ^uint64(0)
	}
	return a + b
}

func valueStorageBound(limits Limits) uint64 {
	// typeSpecStorage charges a fixed record estimate plus copied lexical and
	// pattern bytes, and Complete also charges inherited facet entries.
	// Source bytes cover the lexical and pattern bytes; a fixed per admitted node
	// term covers the record and slice metadata. Checked arithmetic keeps the
	// bound itself from becoming an accidental overflow.
	const perNode = uint64(1024)
	nodes := nonNegativeLimit(limits.MaxSchemaInstantiatedNodes)
	sourceBytes := uint64(max(0, limits.MaxSchemaTotalBytes))
	bound := addBounded(multiplyBounded(sourceBytes, 2), multiplyBounded(nodes, perNode))
	if bound < uint64(builtinSchemaSimpleTypeCount)+1 {
		return uint64(builtinSchemaSimpleTypeCount) + 1
	}
	return bound
}

func nonNegativeLimit(limit int) uint64 {
	if limit < 0 {
		return 0
	}
	// NormalizeOptions rejects negative limits before this helper is reached.
	return uint64(limit)
}

func multiplyBounded(a, b uint64) uint64 {
	if a != 0 && b > ^uint64(0)/a {
		return ^uint64(0)
	}
	return a * b
}

// schemaValueError is the single translation of value-owned evaluation
// failures into compile diagnostics. Precedence follows the validate-side
// model: metadata, then limits (aggregate pattern work, per-literal pattern
// work, any other limit), then compileRuleError. Unclassified failures keep
// their reason under code, so no raw error escapes compilation.
func schemaValueError(limits Limits, code xsderrors.Code, subject string, err error) error {
	switch {
	case err == nil:
		return nil
	case isBuildDefect(err):
		return xsderrors.InternalInvariant(subject, err)
	case errors.Is(err, value.ErrPatternTotalLimit):
		return xsderrors.Schema(xsderrors.CodeSchemaLimit, subject+": MaxSchemaTotalPatternWork="+strconv.FormatUint(limits.MaxSchemaTotalPatternWork, 10)+" exceeded", nil)
	case errors.Is(err, value.ErrPatternLimit):
		return xsderrors.Schema(xsderrors.CodeSchemaLimit, subject+": MaxSchemaPatternWork="+strconv.FormatUint(limits.MaxSchemaPatternWork, 10)+" exceeded", nil)
	case errors.Is(err, value.ErrStorageLimit):
		return xsderrors.Schema(xsderrors.CodeSchemaLimit, subject+": value storage budget from MaxSchemaTotalBytes="+strconv.FormatInt(limits.MaxSchemaTotalBytes, 10)+" and MaxSchemaInstantiatedNodes="+strconv.FormatInt(int64(limits.MaxSchemaInstantiatedNodes), 10)+" exceeded", nil)
	case errors.Is(err, value.ErrLimit):
		return xsderrors.Schema(xsderrors.CodeSchemaLimit, subject+": "+err.Error(), nil)
	}
	return compileRuleError(code, subject, err)
}

func (c *compiler) completeValueType(id SimpleTypeID, spec value.TypeSpec) error {
	if id < value.BuiltinTypeCount {
		return nil
	}
	if err := c.rt.valueBuilder.Complete(id, spec); err != nil {
		return schemaValueError(c.limits, xsderrors.CodeSchemaFacet, "simple type", err)
	}
	if _, ok := c.rt.valueBuilder.TypeView(id); !ok {
		return xsderrors.InternalInvariant("completed simple type has no value definition", nil)
	}
	return nil
}

func (c *compiler) validateValue(id SimpleTypeID, lexical string, resolve value.QNameResolver, needs value.Needs) (value.Value, []resolvedValueName, error) {
	recorder := valueConstraintResolver{resolve: resolve}
	var recorded value.QNameResolver
	if resolve != nil {
		recorded = recorder.resolveQName
	}
	validated, err := c.rt.valueBuilder.Validate(id, lexical, c.valueResolver(recorded), needs)
	return validated, recorder.names, err
}

// valueResolver is the name context of a schema literal: resolve reads the
// namespace scope of the literal, and a notation is one the schema declares.
func (c *compiler) valueResolver(resolve value.QNameResolver) value.Resolver {
	return value.Resolver{QName: resolve, Notation: func(namespace, local string) bool {
		q, ok := c.rt.lookupQName(namespace, local)
		return ok && c.rt.notationDeclared(q)
	}}
}

// ValueProgram returns the immutable value program used by validation.
func (rt *Schema) ValueProgram() *value.Program {
	return rt.program.Value
}

// NotationDeclared reports whether one expanded name is a schema notation.
func (rt *Schema) NotationDeclared(namespace, local string) bool {
	return rt.program.Notations[ExpandedName{Namespace: namespace, Local: local}]
}
