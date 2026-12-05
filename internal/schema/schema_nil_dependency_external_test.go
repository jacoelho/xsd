package schema_test

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"testing"
)

const (
	absentValueConstraint = "a declaration or use without a value constraint holds nil"
	rootParseFrame        = "the root element has no parent frame"
	absentModelGroup      = "a complex type definition may have no model group child"
)

// nilDependencies are the parameters and receivers of internal/schema's
// non-test files that their function may compare with nil, named
// function(parameter), each with the reason a caller passes nil. The guard
// covers a parameter or receiver whose type is a pointer to a struct type the
// package declares and that the function never assigns. Every caller of an
// unlisted one passes a value it holds, so a nil arm there states a contract
// no caller uses.
//
// The guard does not see a nil comparison of a field, a local variable, a
// result, a parameter the function assigns, or a parameter of a function
// literal.
var nilDependencies = map[string]string{
	"nodeKey(ctx)":                         "identityPaths keys the paths of a constraint without a document context",
	"schemaNode.schemaLocation(n)":         "withSchemaCompileLocation reaches it through schemaLocated, whose nil test does not see a nil *schemaNode, and a caller may hold the node of a component the schema does not declare",
	"compiler.spendComponentDependency(n)": "a reference is charged before the lookup reports that the schema declares no such component",
	"compiler.addModel(source)":            "the model table holds a nil source for a builtin model; canonicalComplexContentModel passes a source it reads from that table",

	"typedParentName(parent)":                       rootParseFrame,
	"typedStartOpaque(parent)":                      rootParseFrame,
	"typedOpaqueDescendant(parent)":                 rootParseFrame,
	"typedSchemaParseState.attachTypedNode(parent)": rootParseFrame,
	"admitStart(parent)":                            rootParseFrame,

	"explicitContentEmpty(modelNode)":            absentModelGroup,
	"compiler.compileExplicitContent(modelNode)": absentModelGroup,

	"compiler.validateAttributeValueConstraint(constraint)": absentValueConstraint,
	"compiler.addPendingElementConstraint(constraint)":      absentValueConstraint,
	"validateValueConstraintIdentity(vc)":                   absentValueConstraint,
	"validateValueConstraintRuntime(vc)":                    absentValueConstraint,
	"valueConstraint.kind(vc)":                              absentValueConstraint,
	"valueConstraint.fixedConstraint(vc)":                   absentValueConstraint,
	"newValueConstraintReadFromConstraint(vc)":              absentValueConstraint,
	"fixedValueConstraintEqual(base)":                       absentValueConstraint,
	"fixedValueConstraintEqual(derived)":                    absentValueConstraint,
	"validateAttributeUseFixedValueAtNode(fixed)":           absentValueConstraint,
	"validateAttributeUseFixedValueAtNode(refFixed)":        absentValueConstraint,
}

func TestSchemaFunctionsCompareOnlyListedDependenciesWithNil(t *testing.T) {
	t.Parallel()
	schema := loadSchemaPackage(t)
	guard := nilDependencyGuard{pkg: schema.pkg, info: schema.info, allowed: nilDependencies}
	for _, problem := range guard.problems(schema.fset, schema.files) {
		t.Error(problem)
	}
}

// nilDependencyGuard finds the nil comparisons nilDependencies describes in
// the files of pkg.
type nilDependencyGuard struct {
	pkg     *types.Package
	info    *types.Info
	allowed map[string]string
}

// problems reports each comparison of a dependency that is not allowed and
// each allowed dependency that no function compares with nil.
func (g nilDependencyGuard) problems(fset *token.FileSet, files []*ast.File) []string {
	var problems []string
	compared := map[string]bool{}
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			for _, comparison := range g.comparisons(fn) {
				key := funcKey(fn) + "(" + comparison.Name + ")"
				compared[key] = true
				if _, allowed := g.allowed[key]; !allowed {
					problems = append(problems, fmt.Sprintf("%s: %s compares its dependency with nil; delete the arm or list it with the reason a caller passes nil",
						fset.Position(comparison.Pos()), key))
				}
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(g.allowed)) {
		if !compared[key] {
			problems = append(problems, "no function compares the listed dependency "+key+" with nil")
		}
	}
	return problems
}

// comparisons returns the operands of fn's nil comparisons that are its
// dependencies.
func (g nilDependencyGuard) comparisons(fn *ast.FuncDecl) []*ast.Ident {
	dependencies := g.dependencies(fn)
	if len(dependencies) == 0 {
		return nil
	}
	var found []*ast.Ident
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range n.Lhs {
				if ident, ok := ast.Unparen(lhs).(*ast.Ident); ok {
					delete(dependencies, g.info.Uses[ident])
				}
			}
		case *ast.BinaryExpr:
			if n.Op != token.EQL && n.Op != token.NEQ {
				return true
			}
			for _, pair := range [][2]ast.Expr{{n.X, n.Y}, {n.Y, n.X}} {
				ident, ok := ast.Unparen(pair[0]).(*ast.Ident)
				if ok && g.info.Types[pair[1]].IsNil() {
					found = append(found, ident)
				}
			}
		}
		return true
	})
	return slices.DeleteFunc(found, func(ident *ast.Ident) bool { return !dependencies[g.info.Uses[ident]] })
}

// dependencies returns the parameters and receiver of fn whose type is a
// pointer to a struct type of the package.
func (g nilDependencyGuard) dependencies(fn *ast.FuncDecl) map[types.Object]bool {
	dependencies := map[types.Object]bool{}
	for _, fields := range []*ast.FieldList{fn.Recv, fn.Type.Params} {
		if fields == nil {
			continue
		}
		for _, field := range fields.List {
			for _, name := range field.Names {
				if object := g.info.Defs[name]; object != nil && g.packageStructPointer(object.Type()) {
					dependencies[object] = true
				}
			}
		}
	}
	return dependencies
}

func (g nilDependencyGuard) packageStructPointer(typ types.Type) bool {
	pointer, ok := typ.(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := pointer.Elem().(*types.Named)
	if !ok || named.Obj().Pkg() != g.pkg {
		return false
	}
	_, ok = named.Underlying().(*types.Struct)
	return ok
}

const nilDependencyFixture = `package fixture

import "strings"

type record struct{ next *record }

type table []int

type reader interface{ read() }

func guarded(r *record) bool {
	if r == nil {
		return false
	}
	return true
}

func (r *record) method() bool { return nil != r }

func listed(r *record) bool { return r == nil }

func walks(r *record) int {
	depth := 0
	for r != nil {
		r = r.next
		depth++
	}
	return depth
}

func local(r *record) bool {
	next := r.next
	return next == nil
}

func field(r *record) bool { return r.next == nil }

func others(t *table, i reader, b *strings.Builder, values []int) bool {
	return t == nil || i == nil || b == nil || values == nil
}

func unlisted(r *record) bool { return r.next.next.method() }
`

func TestNilDependencyGuardReportsDependenciesComparedWithNilAndStaleEntries(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", nilDependencyFixture, 0)
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := checkPackage(fset, importer.Default(), "fixture", []*ast.File{file})
	if err != nil {
		t.Fatal(err)
	}
	guard := nilDependencyGuard{pkg: fixture.pkg, info: fixture.info, allowed: map[string]string{
		"listed(r)":   "a caller passes nil",
		"unlisted(r)": "compares nothing",
		"guarded(q)":  "names another parameter",
	}}
	want := []string{
		"fixture.go:12:5: guarded(r) compares its dependency with nil; delete the arm or list it with the reason a caller passes nil",
		"fixture.go:18:48: record.method(r) compares its dependency with nil; delete the arm or list it with the reason a caller passes nil",
		"no function compares the listed dependency guarded(q) with nil",
		"no function compares the listed dependency unlisted(r) with nil",
	}
	if got := guard.problems(fset, fixture.files); !slices.Equal(got, want) {
		t.Errorf("problems = %q, want %q", got, want)
	}
}
