package validate

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestRegisteringAnIdentityScopeLeavesTheSelfHitsOfItsConstraints(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		selector string
		self     bool
	}{
		{selector: ".", self: true},
		{selector: "./.", self: true},
		{selector: ".//.", self: false},
		{selector: "root", self: false},
	} {
		t.Run(test.selector, func(t *testing.T) {
			t.Parallel()
			evaluation := startedIdentityEvaluationWithSelectorForTest(t, test.selector).evaluation
			constraints := evaluation.scopes[0].constraints
			constraint, _ := constraints.At(0)
			evaluation.scopes = append(evaluation.scopes, identityScope{depth: 2, constraints: constraints})
			if err := evaluation.registerIdentityScope(1); err != nil {
				t.Fatal(err)
			}
			var want []identitySelectorHit
			if test.self {
				want = []identitySelectorHit{{activity: evaluation.activityByConstraint[constraint], scope: 1, order: 0, constraint: constraint}}
			}
			if !slices.Equal(evaluation.selectorHits, want) {
				t.Fatalf("selector hits after registering a scope of selector %q = %+v, want %+v", test.selector, evaluation.selectorHits, want)
			}
		})
	}
}

func TestIdentityScopeDispatchIndexUnregistersNestedReuse(t *testing.T) {
	t.Parallel()

	// ".//." is dispatched through activityByConstraint and matches the scope
	// element and every descendant, so each registered scope on the path hits.
	fixture := startedIdentityEvaluationWithSelectorForTest(t, ".//.")
	evaluation := fixture.evaluation
	constraint := evaluation.selections[0].constraint
	constraints := evaluation.scopes[0].constraints
	rootName := fixture.elemName
	// Hits are sorted by scope, not deduplicated, so a leaked registration
	// shows as an extra hit. The raw append order is not contractual.
	requireHits := func(step string, depth int, scopes ...int) {
		t.Helper()
		hits := evaluation.appendIdentitySelectorHits(nil, evaluation.dispatch.SelectorAny(), depth)
		slices.SortFunc(hits, func(a, b identitySelectorHit) int { return cmp.Compare(a.scope, b.scope) })
		want := make([]identitySelectorHit, 0, len(scopes))
		for _, scope := range scopes {
			want = append(want, identitySelectorHit{activity: evaluation.activityByConstraint[constraint], scope: scope, constraint: constraint})
		}
		if !slices.Equal(hits, want) {
			t.Fatalf("%s: selector hits = %+v, want %+v", step, hits, want)
		}
	}
	// Dispatch skips entries for popped scope indexes, so a leaked entry is
	// visible only in the registration count.
	requireRegistrations := func(step string, want int) {
		t.Helper()
		if got := len(evaluation.activeConstraint(constraint).scopes); got != want {
			t.Fatalf("%s: registrations = %d, want %d", step, got, want)
		}
	}

	evaluation.scopes = append(evaluation.scopes, identityScope{depth: 2, constraints: constraints})
	if err := evaluation.registerIdentityScope(1); err != nil {
		t.Fatalf("register nested scope: %v", err)
	}
	evaluation.path = []schema.RuntimeName{rootName, rootName}
	requireHits("nested register", 2, 0, 1)
	if _, err := evaluation.closeScopes(2, identityTestPaths, failIdentityReport(t)); err != nil {
		t.Fatalf("close nested scope: %v", err)
	}
	evaluation.path = evaluation.path[:1]
	requireHits("after nested close", 1, 0)
	requireRegistrations("after nested close", 1)

	// The popped index is reused by the next nested scope; cleanup must remove
	// only that new membership and leave the parent entry live.
	evaluation.scopes = append(evaluation.scopes, identityScope{depth: 2, constraints: constraints})
	if err := evaluation.registerIdentityScope(1); err != nil {
		t.Fatalf("register reused nested scope: %v", err)
	}
	evaluation.path = []schema.RuntimeName{rootName, rootName}
	requireHits("reused nested register", 2, 0, 1)
	if _, err := evaluation.closeScopes(2, identityTestPaths, failIdentityReport(t)); err != nil {
		t.Fatalf("close reused nested scope: %v", err)
	}
	evaluation.path = evaluation.path[:1]
	requireHits("after reused close", 1, 0)
	requireRegistrations("after reused close", 1)

	// A failed keyref report leaves the scope registered and dispatchable. The
	// next close, after recovery accepts the report, removes that scope. The
	// root stands for a scope whose keyref refers to the constraint, so the
	// closed scope hands it its table.
	evaluation.activeConstraint(constraint).referringScopes++
	evaluation.entries++
	evaluation.scopes = append(evaluation.scopes, identityScope{
		depth:       2,
		constraints: constraints,
		refs: []identityTupleRef{{
			key:   "conflict",
			path:  explicitRetainedPath("/root/ref"),
			line:  1,
			col:   1,
			refer: constraint,
		}},
	})
	for index := range 2 {
		child := identityScope{depth: 3}
		selection := identitySelection{constraint: constraint, node: uint64(index + 10), depth: 4}
		if err := evaluation.publishIdentityKey(identityTestContext("/root/branch/row", 1, 1), emptySchemaForTest(), &child, selection, "conflict", testIdentityLimits); err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			selection.node = 20
			if err := evaluation.publishIdentityKey(identityTestContext("/root/branch/other", 1, 1), emptySchemaForTest(), &child, selection, "kept", testIdentityLimits); err != nil {
				t.Fatal(err)
			}
		}
		evaluation.mergeIdentityTables(&evaluation.scopes[1], &child)
	}
	const storedBeforeClose = 3
	if evaluation.entries != storedBeforeClose {
		t.Fatalf("entries = %d, want %d: the keyref row, the conflicting row and the kept row", evaluation.entries, storedBeforeClose)
	}
	if err := evaluation.registerIdentityScope(1); err != nil {
		t.Fatalf("register unresolved-ref scope: %v", err)
	}
	evaluation.path = []schema.RuntimeName{rootName, rootName}
	stop := errors.New("stop keyref recovery")
	if _, err := evaluation.closeScopes(2, identityTestPaths, func(error) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("close unresolved-ref scope = %v, want %v", err, stop)
	}
	refs := evaluation.scopes[1].refs
	if len(refs) != 1 || refs[0].key != "conflict" || identityTestPaths.retainedPathString(refs[0].path) != "/root/ref" || refs[0].line != 1 || refs[0].col != 1 {
		t.Fatalf("failed close changed pending reference: %+v", refs)
	}
	requireHits("after failed close", 2, 0, 1)
	entry, exists := evaluation.scopes[1].tables[constraint]["conflict"]
	if !exists || !entry.conflict {
		t.Fatal("failed close completed the still-open conflict")
	}
	if _, exists := evaluation.scopes[0].tables[constraint]["kept"]; exists {
		t.Fatal("failed close propagated child entries")
	}
	reported := 0
	if _, err := evaluation.closeScopes(2, identityTestPaths, func(err error) error {
		expectXSDLocation(t, err, "/root/ref", 1, 1)
		reported++
		return nil
	}); err != nil {
		t.Fatalf("close unresolved-ref scope after recovery: %v", err)
	}
	if reported != 1 || evaluation.entries != 1 {
		t.Fatalf("completed close reports = %d, entries = %d; want 1 and 1, the kept row", reported, evaluation.entries)
	}
	requireHits("after successful close", 2, 0)
	requireRegistrations("after successful close", 1)
	other := identityScope{depth: 2}
	if err := evaluation.publishIdentityKey(identityTestContext("/root/other/row", 1, 1), emptySchemaForTest(), &other, identitySelection{constraint: constraint, node: 30, depth: 3}, "conflict", testIdentityLimits); err != nil {
		t.Fatal(err)
	}
	evaluation.mergeIdentityTables(&evaluation.scopes[0], &other)
	parent := &evaluation.scopes[0]
	parent.refs = []identityTupleRef{{refer: constraint, key: "conflict"}, {refer: constraint, key: "kept"}}
	if err := validateIdentityScopeRefs(emptySchemaForTest(), parent, identityTestPaths, failIdentityReport(t)); err != nil {
		t.Fatalf("parent references after completed-child removal: %v", err)
	}
}

func TestIdentityScopeRemovalAndLimitsSurviveSessionReuse(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Tree"><xs:choice minOccurs="0" maxOccurs="unbounded">
    <xs:element ref="root"/><xs:element name="wrap" type="Tree"/>
    <xs:element name="row"><xs:complexType><xs:attribute name="v" type="xs:integer" use="required"/></xs:complexType></xs:element>
    <xs:element name="ref"><xs:complexType><xs:attribute name="v" type="xs:integer" use="required"/></xs:complexType></xs:element>
  </xs:choice></xs:complexType>
  <xs:element name="root" type="Tree">
    <xs:key name="K"><xs:selector xpath="row"/><xs:field xpath="@v"/></xs:key>
    <xs:keyref name="R" refer="K"><xs:selector xpath="ref"/><xs:field xpath="@v"/></xs:keyref>
  </xs:element>
</xs:schema>`)
	session, err := newSessionForTest(rt, Options{MaxIdentityScopes: 2})
	if err != nil {
		t.Fatal(err)
	}
	const good = `<root><wrap><root><row v="1"/></root><root><row v="+001"/></root></wrap><root><row v="1"/></root><ref v="1"/></root>`
	for _, tt := range []struct {
		name string
		doc  string
		code xsderrors.Code
	}{
		{"unresolved conflict", `<root><wrap><root><row v="1"/></root><root><row v="+001"/></root></wrap><ref v="1"/></root>`, xsderrors.CodeValidationIdentity},
		{"scope limit after inherited frame", `<root><wrap><root><row v="1"/></root><root><root/></root></wrap></root>`, xsderrors.CodeValidationLimit},
	} {
		t.Run(tt.name, func(t *testing.T) {
			requireCode(t, session.Validate(strings.NewReader(tt.doc)), tt.code)
			if err := session.Validate(strings.NewReader(good)); err != nil {
				t.Fatalf("valid table removal after failure: %v", err)
			}
		})
	}
}

func TestIdentityCompletedTablesExcludeConflictsAcrossMergeSizes(t *testing.T) {
	t.Parallel()
	const keyID schema.IdentityConstraintID = 1
	for _, shape := range []string{"larger parent", "larger child"} {
		t.Run(shape, func(t *testing.T) {
			t.Parallel()
			var evaluation identityEvaluation
			evaluation.scopes = []identityScope{{depth: 1}, {depth: 2}}
			for id := keyID; id < 5; id++ {
				evaluation.activities[evaluation.constraintActivity(id)].referringScopes++
			}
			publish := func(scope *identityScope, id schema.IdentityConstraintID, key string, node uint64) {
				t.Helper()
				if err := evaluation.publishIdentityKey(identityTestContext("/row", 1, 1), emptySchemaForTest(), scope, identitySelection{constraint: id, node: node}, key, testIdentityLimits); err != nil {
					t.Fatal(err)
				}
			}
			middle := &evaluation.scopes[1]
			if shape == "larger parent" {
				for id := schema.IdentityConstraintID(2); id < 5; id++ {
					publish(middle, id, "local", uint64(id))
				}
			}
			for node := uint64(10); node < 12; node++ {
				child := identityScope{depth: 3}
				publish(&child, keyID, "conflict", node)
				if node == 10 {
					publish(&child, keyID, "kept", 20)
				}
				evaluation.mergeIdentityTables(middle, &child)
			}
			child := identityScope{depth: 3}
			publish(&child, keyID, "other", 30)
			if shape == "larger child" {
				publish(&child, keyID, "other2", 31)
				publish(&child, keyID, "other3", 32)
				for id := schema.IdentityConstraintID(2); id < 5; id++ {
					publish(&child, id, "local", uint64(id))
				}
			}
			evaluation.mergeIdentityTables(middle, &child)
			stored := 0
			for _, table := range middle.tables {
				stored += len(table)
			}
			if evaluation.entries != stored {
				t.Fatalf("entries after merges = %d, want the %d stored rows", evaluation.entries, stored)
			}
			if _, err := evaluation.closeScopes(2, identityTestPaths, failIdentityReport(t)); err != nil {
				t.Fatal(err)
			}
			if evaluation.entries != stored-1 {
				t.Fatalf("entries after completion = %d, want %d: the conflicting row is excluded", evaluation.entries, stored-1)
			}
			fresh := identityScope{depth: 2}
			publish(&fresh, keyID, "conflict", 40)
			evaluation.mergeIdentityTables(&evaluation.scopes[0], &fresh)
			parent := &evaluation.scopes[0]
			parent.refs = []identityTupleRef{{refer: keyID, key: "conflict"}, {refer: keyID, key: "kept"}, {refer: keyID, key: "other"}}
			for id := schema.IdentityConstraintID(2); id < 5; id++ {
				parent.refs = append(parent.refs, identityTupleRef{refer: id, key: "local"})
			}
			if err := validateIdentityScopeRefs(emptySchemaForTest(), parent, identityTestPaths, failIdentityReport(t)); err != nil {
				t.Fatalf("completed table references: %v", err)
			}
		})
	}
}
