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
	// The builder charges a type its slot, its union member IDs, the record
	// and text of each enumeration literal and bound, and a record for its
	// pattern group with a reference for each pattern, whose text it does
	// not hold; Complete charges what the spec declares and nothing for what
	// the type inherits. Admitting an enumeration literal charges each
	// namespace name once. Source bytes cover the text; a fixed per admitted
	// node term covers the records and slice metadata. Checked arithmetic
	// keeps the bound itself from becoming an accidental overflow.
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

// literalNames is the name context of the schema literal a compiler is
// evaluating: a QName resolves in the namespace scope the node of the literal
// retained, and a notation is one the schema declares. It identifies every
// namespace it returns by the symbol of the name
// (value.ExpandedName.NamespaceID), which is the ID a validation's resolver
// returns for it, so value finds the namespace of a literal without reading
// its name. The name is interned when a literal first names its declaration,
// once for each declaration, and counts toward MaxSchemaNames.
//
// A compiler holds one and evaluates one literal at a time: of names the
// node of the literal, and failure reports what kept its names from being
// identified.
type literalNames struct {
	build *schemaBuild
	// symbols holds, for each document, the symbol of each namespace
	// declaration its deferred values can name, by the number of the
	// declaration less one (valueBinding); a symbol is zero until a literal
	// names the declaration.
	symbols map[*schemaDocument][]uint32
	node    *schemaNode
	err     error
}

// of returns the resolver of the literals n carries, which is valid until
// the next call.
func (l *literalNames) of(n *schemaNode) value.Resolver {
	l.node, l.err = n, nil
	return value.Resolver{QName: l.resolve, Notation: l.notation}
}

// failure returns the refusal of the name table to intern a namespace of the
// literal, which a value.QNameResolver cannot return. The literal then failed
// to resolve the name, so the failure comes before whatever value made of
// the literal.
func (l *literalNames) failure() error { return l.err }

func (l *literalNames) resolve(lexical string) (value.ExpandedName, bool) {
	namespace, local, ok := l.node.resolveQName(lexical)
	if !ok {
		return value.ExpandedName{}, false
	}
	if namespace.declaration == 0 {
		return value.ExpandedName{Local: local}, true
	}
	symbol := &l.declaredNamespaces(l.node.doc)[namespace.declaration-1]
	if *symbol == 0 {
		id, err := newNameInterner(&l.build.Names).InternNamespace(namespace.uri)
		if err != nil {
			l.err = err
			return value.ExpandedName{}, false
		}
		*symbol = namespaceSymbol(id)
	}
	return value.ExpandedName{Namespace: namespace.uri, Local: local, NamespaceID: *symbol}, true
}

func (l *literalNames) declaredNamespaces(doc *schemaDocument) []uint32 {
	declared, ok := l.symbols[doc]
	if !ok {
		if l.symbols == nil {
			l.symbols = make(map[*schemaDocument][]uint32)
		}
		declared = make([]uint32, doc.valueDeclarations)
		l.symbols[doc] = declared
	}
	return declared
}

// notation reports whether name, which resolve returned, is a notation the
// schema declares.
func (l *literalNames) notation(name value.ExpandedName) bool {
	local, ok := l.build.Names.LookupLocal(name.Local)
	if !ok {
		return false
	}
	namespace := emptyNamespaceID
	if name.Namespace != "" {
		namespace = namespaceOfSymbol(name.NamespaceID)
	}
	return l.build.notationDeclared(QName{namespace: namespace, local: local})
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
		return QName{namespace: namespaceOfSymbol(id), local: local}, true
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
