package tests_test

import (
	"go/ast"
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
