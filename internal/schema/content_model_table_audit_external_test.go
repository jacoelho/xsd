package schema_test

import (
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"testing"
)

// contentModelTableChecks prove a property of the content-model table. The
// publication audit runs them once over the whole table. A rule decider that
// called one would prove the table again for each rule it decides, charge the
// walk to that rule's budget, and choose its own answer for a corrupt table.
var contentModelTableChecks = []string{
	"validateContentModelTable",
	"validateContentModelKindShape",
	"validateParticleShape",
	"validateParticleRuntimeReference",
}

func TestOnlyThePublicationAuditCallsContentModelTableChecks(t *testing.T) {
	t.Parallel()
	fset, files := schemaFilesByName(t)
	audit := map[*ast.FuncDecl]bool{}
	for _, fn := range publicationAudit.functions(files) {
		audit[fn] = true
	}
	declared := map[string]bool{}
	for _, file := range files {
		for _, fn := range functionBodies(file) {
			declared[fn.Name.Name] = true
			if audit[fn] {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok && slices.Contains(contentModelTableChecks, calleeName(call.Fun)) {
					t.Errorf("%s: %s calls the table check %s; the publication audit proves the table, deciders read it",
						fset.Position(call.Pos()), fn.Name.Name, calleeName(call.Fun))
				}
				return true
			})
		}
	}
	for _, name := range contentModelTableChecks {
		if !declared[name] {
			t.Errorf("internal/schema declares no table check %s", name)
		}
	}
}

// tableLookupMissAnswers are the functions of internal/schema, keyed by
// receiver type and name, that may answer a missing content model or wildcard
// with something other than a build defect or an internal invariant, each with
// the reason its answer is not a rule verdict over a corrupt table.
var tableLookupMissAnswers = map[string]string{
	"contentModelAnalysis.cachedParticleAccepts": "reads only a pair Overlap resolved; Overlap returns the defect for a pair it cannot resolve",
	"upaParticleText":                    "renders a violation whose wildcards checkUPAViolation resolved",
	"upaOverlapSuffix":                   "renders a violation whose wildcards checkUPAViolation resolved",
	"builtinAnyTypeContentParticleShape": "a shape predicate: a particle whose wildcard is missing is not the xs:anyType particle, so its model compiles as any other",
}

// TestTableLookupsReportAMissingRecordAsADefect does not see a lookup through
// another function than the three isTableLookup names, or an unknown kind that
// falls out of a switch.
func TestTableLookupsReportAMissingRecordAsADefect(t *testing.T) {
	t.Parallel()
	fset, files := schemaFilesByName(t)
	audit := map[*ast.FuncDecl]bool{}
	for _, fn := range publicationAudit.functions(files) {
		audit[fn] = true
	}
	lenient := map[string]bool{}
	for _, file := range files {
		for _, fn := range functionBodies(file) {
			if audit[fn] {
				continue
			}
			for _, miss := range unreportedLookupMisses(fn.Body) {
				lenient[funcKey(fn)] = true
				if _, ok := tableLookupMissAnswers[funcKey(fn)]; !ok {
					t.Errorf("%s: %s answers a missing content model or wildcard without a build defect or an internal invariant",
						fset.Position(miss), funcKey(fn))
				}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(tableLookupMissAnswers)) {
		if !lenient[name] {
			t.Errorf("allowed function %s does not exist or reports every missing record", name)
		}
	}
}

// isTableLookup reports whether call resolves a wildcard or a content model by
// ID. The analysis lookup takes the ID alone; the compiler's contentModel takes
// a message too and returns an error itself.
func isTableLookup(call *ast.CallExpr) bool {
	name := calleeName(call.Fun)
	return name == "wildcardByID" || name == "contentModelByID" || (name == "contentModel" && len(call.Args) == 1)
}

// unreportedLookupMisses returns the table lookups in body whose not-found
// branch does not report a defect. A lookup reports one when it is assigned
// with its found flag, as a statement or an if initializer, and the next if
// statement of its block tests the negated flag and ends by returning
// newBuildDefect or xsderrors.InternalInvariant as its last result. Only other
// lookups may stand between the two.
func unreportedLookupMisses(body *ast.BlockStmt) []token.Pos {
	reported := map[*ast.CallExpr]bool{}
	var lookups []*ast.CallExpr
	ast.Inspect(body, func(n ast.Node) bool {
		var block []ast.Stmt
		switch n := n.(type) {
		case *ast.CallExpr:
			if isTableLookup(n) {
				lookups = append(lookups, n)
			}
		case *ast.BlockStmt:
			block = n.List
		case *ast.CaseClause:
			block = n.Body
		case *ast.IfStmt:
			block = []ast.Stmt{n.Init, n}
		}
		for i, stmt := range block {
			call, flag := lookupAssignment(stmt)
			for _, next := range block[i+1:] {
				if branch, ok := next.(*ast.IfStmt); ok && call != nil {
					reported[call] = reportsMiss(branch, flag)
					break
				}
				if other, _ := lookupAssignment(next); other == nil {
					break
				}
			}
		}
		return true
	})
	var misses []token.Pos
	for _, call := range lookups {
		if !reported[call] {
			misses = append(misses, call.Pos())
		}
	}
	return misses
}

func lookupAssignment(stmt ast.Stmt) (lookup *ast.CallExpr, flag string) {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != 2 || len(assign.Rhs) != 1 {
		return nil, ""
	}
	call, isCall := assign.Rhs[0].(*ast.CallExpr)
	found, isName := assign.Lhs[1].(*ast.Ident)
	if !isCall || !isName || !isTableLookup(call) {
		return nil, ""
	}
	return call, found.Name
}

func reportsMiss(branch *ast.IfStmt, flag string) bool {
	if !testsNegated(branch.Cond, flag) || len(branch.Body.List) == 0 {
		return false
	}
	ret, ok := branch.Body.List[len(branch.Body.List)-1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) == 0 {
		return false
	}
	call, ok := ret.Results[len(ret.Results)-1].(*ast.CallExpr)
	return ok && slices.Contains([]string{"newBuildDefect", "xsderrors.InternalInvariant"}, calleeName(call.Fun))
}

func testsNegated(cond ast.Expr, flag string) bool {
	switch cond := cond.(type) {
	case *ast.BinaryExpr:
		return cond.Op == token.LOR && (testsNegated(cond.X, flag) || testsNegated(cond.Y, flag))
	case *ast.UnaryExpr:
		return cond.Op == token.NOT && isIdent(cond.X, flag)
	default:
		return false
	}
}
