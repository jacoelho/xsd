package schema

import (
	"errors"
	"math"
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
	// typeSpecStorage charges a fixed record estimate plus literal and
	// pattern text, and Complete also charges inherited facet entries.
	// Source bytes cover the text; a fixed per admitted node term covers the
	// record and slice metadata. Checked arithmetic keeps the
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
// work, storage, dependency depth, any other limit), then compileRuleError.
// Unclassified failures keep their reason under code, so no raw error escapes
// compilation.
func schemaValueError(limits Limits, code xsderrors.Code, subject string, err error) error {
	switch {
	case err == nil:
		return nil
	case isBuildDefect(err):
		return xsderrors.InternalInvariant(subject, err)
	case errors.Is(err, value.ErrPatternTotalLimit):
		return xsderrors.New(xsderrors.CodeSchemaLimit, subject+": "+optionMaxSchemaTotalPatternWork+"="+strconv.FormatUint(limits.MaxSchemaTotalPatternWork, 10)+" exceeded", nil)
	case errors.Is(err, value.ErrPatternLimit):
		return xsderrors.New(xsderrors.CodeSchemaLimit, subject+": "+optionMaxSchemaPatternWork+"="+strconv.FormatUint(limits.MaxSchemaPatternWork, 10)+" exceeded", nil)
	case errors.Is(err, value.ErrStorageLimit):
		budget := optionMaxSchemaTotalBytes + "=" + strconv.FormatInt(limits.MaxSchemaTotalBytes, 10) + " and " + optionMaxSchemaInstantiatedNodes + "=" + strconv.FormatInt(int64(limits.MaxSchemaInstantiatedNodes), 10)
		return xsderrors.New(xsderrors.CodeSchemaLimit, subject+": value storage budget from "+budget+" exceeded", nil)
	case errors.Is(err, value.ErrDepthLimit):
		return errComponentDependencyDepth
	case errors.Is(err, value.ErrLimit):
		return xsderrors.New(xsderrors.CodeSchemaLimit, subject+": "+err.Error(), nil)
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
	return nil
}

// valueResolver is the name context of a schema literal: resolve reads the
// namespace scope of the literal, and a notation is one the schema declares.
func (c *compiler) valueResolver(resolve value.QNameResolver) value.Resolver {
	return value.Resolver{QName: resolve, Notation: func(name value.ExpandedName) bool {
		q, ok := c.rt.lookupQName(name.Namespace, name.Local)
		return ok && c.rt.notationDeclared(q)
	}}
}

// ValueProgram returns the immutable value program used by validation.
func (rt *Schema) ValueProgram() *value.Program {
	return rt.program.Value
}

// NotationDeclared reports whether name is a schema notation.
func (rt *Schema) NotationDeclared(name value.ExpandedName) bool {
	if len(rt.program.Notations) == 0 {
		return false
	}
	q, known := rt.LookupValueName(name)
	if !known {
		return false
	}
	_, declared := rt.program.Notations[q]
	return declared
}

// LookupValueName returns the runtime QName of a name a QName resolver
// returned. A namespace the resolver identified (NamespaceSymbol,
// ScopedNamespaceID) is found by its ID, and its name is not read.
func (rt *Schema) LookupValueName(name value.ExpandedName) (QName, bool) {
	names := &rt.program.Names
	local, ok := names.localIndex[name.Local]
	if !ok {
		return QName{}, false
	}
	switch id := name.NamespaceID; {
	case name.Namespace == "":
		return QName{namespace: emptyNamespaceID, local: local}, true
	case id == 0:
		namespace, interned := names.nsIndex[name.Namespace]
		return QName{namespace: namespace, local: local}, interned
	case uint64(id) > uint64(len(names.namespaces)):
		return QName{}, false
	default:
		return QName{namespace: namespaceID(id - 1), local: local}, true
	}
}

// NamespaceInterned reports whether symbol, which a reader holds for a
// namespace (NamespaceSymbol), is not that of a name the name table lacks.
// It is true of a zero symbol, which stands for one the reader does not hold.
func NamespaceInterned(symbol uint32) bool { return symbol != unknownNameSymbol }

// ScopedNamespaceID returns the value.ExpandedName NamespaceID of a
// namespace the name table does not intern. scoped tells the namespace from
// the others in scope and is zero when nothing does, as is then the ID. The
// ID of a namespace the table interns is its symbol, which no ID returned
// here equals.
func (rt *Schema) ScopedNamespaceID(scoped uint32) uint32 {
	//nolint:gosec // nextNamespaceID keeps the count below nameIDLimit.
	interned := uint32(len(rt.program.Names.namespaces))
	if scoped == 0 || scoped > math.MaxUint32-interned {
		return 0
	}
	return interned + scoped
}
