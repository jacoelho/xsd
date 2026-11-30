package tests_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// auditFiles hold the publication audit. A file with listed functions holds
// only those and the methods of the listed types; the rest of it is shared with
// compilation.
var auditFiles = map[string][]string{
	"schema_validate.go": nil,
	"schema_publish.go":  nil,
	"content_model.go":   {"validateContentModelTable", "contentModelTableAudit"},
	"notation_use.go":    {"validateNotationTypeUse", "validateNotationConstructorUses", "validateNotationConstructorEdge", "sourceConstructorUses"},
	"reachability.go":    {"validatePublishedSimpleTypes"},
}

// auditOutsideFunctions are functions in auditFiles that are not part of the
// audit: they build the published program, and sealSchemaProgram translates
// their failures with auditError.
var auditOutsideFunctions = map[string]bool{
	"publishSchema":            true,
	"newSchemaProgram":         true,
	"newPublishedElementReads": true,
}

// auditTypedCallees return only diagnostics, so the audit may return their
// failures as they are.
var auditTypedCallees = map[string]bool{
	"auditError":                true,
	"spendTypeDerivationWork":   true,
	"spendContentModelWork":     true,
	"spendContentModelWorkN":    true,
	"chargedParticles":          true,
	"withSchemaCompileLocation": true,
}

// auditError alone decides that a schema.limit diagnostic passes and anything
// else is an internal invariant, so the audit must not build an invariant around
// a cause or return a callee's error that auditError has not seen.
func TestPublicationAuditTranslatesCalleeFailuresThroughAuditError(t *testing.T) {
	fset, files := schemaProductionFiles(t)
	for _, problem := range publicationAudit.untranslatedFailures(fset, files) {
		t.Error(problem)
	}
}

// auditRuleDeciders decide schema rules, and compilation is their only
// caller. A rule the audit decided again would be charged twice, and a second
// implementation of it could reject a schema compilation admitted.
var auditRuleDeciders = map[string]bool{
	"newContentModelAnalysis":                 true,
	"newElementDeclarationConsistencyChecker": true,
	"validateContentRestriction":              true,
	"newContentModelUPACheck":                 true,
	"deriveTypeMask":                          true,
	"validateAttributeUseRestriction":         true,
	"unionWildcard":                           true,
	"intersectWildcard":                       true,
	"wildcardNamespaceSubset":                 true,
}

func TestPublicationAuditCallsNoRuleDecider(t *testing.T) {
	fset, files := schemaProductionFiles(t)
	for _, problem := range publicationAudit.ruleDeciderCalls(fset, files) {
		t.Error(problem)
	}
}

func TestPublicationAuditListsOnlyDeclaredNames(t *testing.T) {
	_, files := schemaProductionFiles(t)
	for _, problem := range publicationAudit.staleEntries(files) {
		t.Error(problem)
	}
}

// auditGuard is the lists that select the audit functions of a package and
// the callees they may and may not reach.
type auditGuard struct {
	files        map[string][]string
	outside      map[string]bool
	typedCallees map[string]bool
	ruleDeciders map[string]bool
}

var publicationAudit = auditGuard{
	files:        auditFiles,
	outside:      auditOutsideFunctions,
	typedCallees: auditTypedCallees,
	ruleDeciders: auditRuleDeciders,
}

// schemaProductionFiles parses the non-test files of internal/schema, keyed by
// base name.
func schemaProductionFiles(t *testing.T) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	files := make(map[string]*ast.File)
	for _, path := range productionGoFiles(t, filepath.Join(repoRoot(t), "internal", "schema")) {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(path)] = file
	}
	return fset, files
}

func (g auditGuard) functions(files map[string]*ast.File) []*ast.FuncDecl {
	var audit []*ast.FuncDecl
	for _, name := range slices.Sorted(maps.Keys(g.files)) {
		for _, fn := range functionBodies(files[name]) {
			if g.audits(name, fn) {
				audit = append(audit, fn)
			}
		}
	}
	return audit
}

func (g auditGuard) audits(file string, fn *ast.FuncDecl) bool {
	if g.outside[fn.Name.Name] {
		return false
	}
	only := g.files[file]
	return only == nil || slices.Contains(only, fn.Name.Name) || slices.Contains(only, receiverName(fn))
}

func functionBodies(file *ast.File) []*ast.FuncDecl {
	if file == nil {
		return nil
	}
	var functions []*ast.FuncDecl
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			functions = append(functions, fn)
		}
	}
	return functions
}

// untranslatedFailures reports each audit function that builds an internal
// invariant around a cause, or returns the failure of a callee that is neither
// an audit function nor a typed callee.
func (g auditGuard) untranslatedFailures(fset *token.FileSet, files map[string]*ast.File) []string {
	audit := g.functions(files)
	names := map[string]bool{}
	for _, fn := range audit {
		names[fn.Name.Name] = true
	}
	var problems []string
	for _, fn := range audit {
		problems = append(problems, auditFunctionProblems(fset, fn, func(callee string) bool {
			return names[callee] || g.typedCallees[callee]
		})...)
	}
	return problems
}

func (g auditGuard) ruleDeciderCalls(fset *token.FileSet, files map[string]*ast.File) []string {
	var problems []string
	for _, fn := range g.functions(files) {
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && g.ruleDeciders[calleeName(call.Fun)] {
				problems = append(problems, fmt.Sprintf("%s: %s calls the rule decider %s; compilation decides schema rules, the audit checks records",
					fset.Position(call.Pos()), fn.Name.Name, calleeName(call.Fun)))
			}
			return true
		})
	}
	return problems
}

// staleEntries reports each list entry that selects nothing: an audit file
// that does not exist or holds no audit function, a name listed for a file
// that is neither a function nor a method receiver there, an outside function
// no audit file declares, and a typed callee or rule decider the package does
// not declare. files holds every file of the package.
func (g auditGuard) staleEntries(files map[string]*ast.File) []string {
	declared := map[string]bool{}
	for _, file := range files {
		for _, fn := range functionBodies(file) {
			declared[fn.Name.Name] = true
		}
	}
	var stale []string
	inAuditFiles := map[string]bool{}
	for name, only := range g.files {
		if files[name] == nil {
			stale = append(stale, "audit file "+name+" does not exist")
			continue
		}
		selectable := map[string]bool{}
		audits := false
		for _, fn := range functionBodies(files[name]) {
			inAuditFiles[fn.Name.Name] = true
			selectable[fn.Name.Name] = true
			selectable[receiverName(fn)] = true
			audits = audits || g.audits(name, fn)
		}
		if !audits {
			stale = append(stale, "audit file "+name+" holds no audit function")
		}
		for _, entry := range only {
			if !selectable[entry] {
				stale = append(stale, name+" declares no function or method receiver "+entry)
			}
		}
	}
	for name := range g.outside {
		if !inAuditFiles[name] {
			stale = append(stale, "no audit file declares the outside function "+name)
		}
	}
	for name := range g.typedCallees {
		if !declared[name] {
			stale = append(stale, "the package declares no typed callee "+name)
		}
	}
	for name := range g.ruleDeciders {
		if !declared[name] {
			stale = append(stale, "the package declares no rule decider "+name)
		}
	}
	slices.Sort(stale)
	return stale
}

const auditGuardFixture = `package schema

func auditRecords() error {
	if err := auditTable(); err != nil {
		return err
	}
	if err := spendWork(); err != nil {
		return err
	}
	if err := compileRule(); err != nil {
		return auditError(err)
	}
	return xsderrors.InternalInvariant("corrupt record", nil)
}

func auditTable() error {
	return compileRule()
}

func auditAssigned() error {
	_, err := compileRule()
	return err
}

func auditCause(err error) error {
	return xsderrors.InternalInvariant("corrupt record", err)
}

func auditDecides() {
	decideRule()
}

func publish() error {
	decideRule()
	return compileRule()
}
`

const auditGuardSharedFixture = `package schema

func auditShared() error {
	return compileRule()
}

func (tableAudit) check() error {
	return spendWork()
}

func (tableAudit) decide() {
	decideRule()
}

func compileRule() error {
	decideRule()
	return spendWork()
}

func decideRule() {}

func spendWork() error { return nil }

func auditError(err error) error { return err }
`

func auditGuardFixtureFiles(t *testing.T) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	files := make(map[string]*ast.File)
	for name, source := range map[string]string{"audit.go": auditGuardFixture, "shared.go": auditGuardSharedFixture} {
		file, err := parser.ParseFile(fset, name, source, 0)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = file
	}
	return fset, files
}

func fixtureAuditGuard() auditGuard {
	return auditGuard{
		files:        map[string][]string{"audit.go": nil, "shared.go": {"auditShared", "tableAudit"}},
		outside:      map[string]bool{"publish": true},
		typedCallees: map[string]bool{"auditError": true, "spendWork": true},
		ruleDeciders: map[string]bool{"decideRule": true},
	}
}

func TestAuditGuardReportsUntranslatedFailuresAndRuleDeciderCalls(t *testing.T) {
	t.Parallel()
	fset, files := auditGuardFixtureFiles(t)
	guard := fixtureAuditGuard()

	untranslated := guard.untranslatedFailures(fset, files)
	slices.Sort(untranslated)
	wantUntranslated := []string{
		"audit.go:17:2: auditTable returns the failure of compileRule untranslated; use auditError",
		"audit.go:22:2: auditAssigned returns the failure of compileRule untranslated; use auditError",
		"audit.go:26:9: auditCause builds an internal invariant around a cause; use auditError",
		"shared.go:4:2: auditShared returns the failure of compileRule untranslated; use auditError",
	}
	if !slices.Equal(untranslated, wantUntranslated) {
		t.Errorf("untranslated failures = %q, want %q", untranslated, wantUntranslated)
	}

	deciders := guard.ruleDeciderCalls(fset, files)
	slices.Sort(deciders)
	wantDeciders := []string{
		"audit.go:30:2: auditDecides calls the rule decider decideRule; compilation decides schema rules, the audit checks records",
		"shared.go:12:2: decide calls the rule decider decideRule; compilation decides schema rules, the audit checks records",
	}
	if !slices.Equal(deciders, wantDeciders) {
		t.Errorf("rule decider calls = %q, want %q", deciders, wantDeciders)
	}
	if stale := guard.staleEntries(files); len(stale) != 0 {
		t.Errorf("stale entries = %q, want none", stale)
	}
}

func TestAuditGuardReportsEntriesThatSelectNothing(t *testing.T) {
	t.Parallel()
	_, files := auditGuardFixtureFiles(t)
	guard := auditGuard{
		files: map[string][]string{
			"audit.go":   nil,
			"shared.go":  {"auditShared", "renamedAudit"},
			"removed.go": nil,
		},
		outside:      map[string]bool{"publish": true, "renamedPublish": true},
		typedCallees: map[string]bool{"auditError": true, "renamedSpend": true},
		ruleDeciders: map[string]bool{"decideRule": true, "renamedDecider": true},
	}
	want := []string{
		"audit file removed.go does not exist",
		"no audit file declares the outside function renamedPublish",
		"shared.go declares no function or method receiver renamedAudit",
		"the package declares no rule decider renamedDecider",
		"the package declares no typed callee renamedSpend",
	}
	if got := guard.staleEntries(files); !slices.Equal(got, want) {
		t.Errorf("stale entries = %q, want %q", got, want)
	}

	guard = auditGuard{files: map[string][]string{"audit.go": {}}}
	want = []string{"audit file audit.go holds no audit function"}
	if got := guard.staleEntries(files); !slices.Equal(got, want) {
		t.Errorf("stale entries = %q, want %q", got, want)
	}
}

func receiverName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	expr := fn.Recv.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

func auditFunctionProblems(fset *token.FileSet, fn *ast.FuncDecl, translated func(callee string) bool) []string {
	var problems []string
	origins := map[string]string{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if isSelector(n.Fun, "xsderrors", "InternalInvariant") && (len(n.Args) != 2 || !isIdent(n.Args[1], "nil")) {
				problems = append(problems, fmt.Sprintf("%s: %s builds an internal invariant around a cause; use auditError", fset.Position(n.Pos()), fn.Name.Name))
			}
		case *ast.AssignStmt:
			recordErrorOrigin(origins, n)
		case *ast.ReturnStmt:
			if len(n.Results) == 0 {
				return true
			}
			last := n.Results[len(n.Results)-1]
			var callee string
			switch last := last.(type) {
			case *ast.Ident:
				callee = origins[last.Name]
			case *ast.CallExpr:
				callee = calleeName(last.Fun)
				if strings.HasPrefix(callee, "xsderrors.") {
					return true
				}
			default:
				return true
			}
			if callee != "" && !translated(callee) {
				problems = append(problems, fmt.Sprintf("%s: %s returns the failure of %s untranslated; use auditError", fset.Position(n.Pos()), fn.Name.Name, callee))
			}
		}
		return true
	})
	return problems
}

func recordErrorOrigin(origins map[string]string, assign *ast.AssignStmt) {
	if len(assign.Rhs) != 1 {
		return
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok {
		return
	}
	callee := calleeName(call.Fun)
	for _, lhs := range assign.Lhs {
		if ident, ok := lhs.(*ast.Ident); ok && ident.Name != "_" {
			origins[ident.Name] = callee
		}
	}
}

func calleeName(fun ast.Expr) string {
	switch fun := fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		if isIdent(fun.X, "xsderrors") {
			return "xsderrors." + fun.Sel.Name
		}
		return fun.Sel.Name
	case *ast.IndexExpr:
		return calleeName(fun.X)
	case *ast.IndexListExpr:
		return calleeName(fun.X)
	default:
		return ""
	}
}

func isSelector(expr ast.Expr, pkg, name string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == name && isIdent(sel.X, pkg)
}

func isIdent(expr ast.Expr, name string) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == name
}
