package validate

import (
	"errors"
	"io"
	"maps"
	"strconv"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
)

func noOpenKeyref(schema.IdentityConstraintID) bool { return false }

func TestIdentityTableReuseAdmissionAndCleanup(t *testing.T) {
	t.Parallel()
	const id schema.IdentityConstraintID = 1
	for _, size := range []int{4096, 4097} {
		table := make(map[string]identityTableEntry, size)
		for i := range size {
			table[strconv.Itoa(i)] = identityTableEntry{path: explicitRetainedPath("/old"), originDepth: 1}
		}
		for _, depth := range []int{1, 2} {
			state := identityState{entries: size}
			state.scopes = []identityScope{{depth: depth, tables: map[schema.IdentityConstraintID]map[string]identityTableEntry{id: maps.Clone(table)}}}
			state.closeScope(noOpenKeyref)
			if len(state.scopes) != 0 || state.entries != 0 {
				t.Fatalf("closing a scope at depth %d that no keyref reads left %d scopes and %d entries", depth, len(state.scopes), state.entries)
			}
			if retained := state.idleTable != nil; retained != (size <= 4096) {
				t.Fatalf("table of %d rows retained = %t", size, retained)
			}
		}
		if size > 4096 {
			continue
		}
		state := identityState{entries: size}
		state.scopes = []identityScope{{depth: 1, tables: map[schema.IdentityConstraintID]map[string]identityTableEntry{id: table}}}
		state.closeScope(noOpenKeyref)
		if state.idleTable == nil || len(table) != 0 {
			t.Fatal("released table did not clear and retain storage")
		}
		state.entries = 1
		scope := identityScope{depth: 1}
		selection := identitySelection{constraint: id, depth: 1}
		ctx := identityTestContext("/new", 2, 3)
		if err := state.publishIdentityKey(ctx, emptySchemaForTest(), &scope, selection, "new", identityLimits{entries: 1, tupleBytes: defaultMaxIdentityTupleBytes}); err == nil {
			t.Fatal("publication exceeded admission limit")
		}
		if state.idleTable == nil || scope.tables != nil {
			t.Fatal("rejected publication borrowed or created a table")
		}
		state.entries = 0
		if err := state.publishIdentityKey(ctx, emptySchemaForTest(), &scope, selection, "new", testIdentityLimits); err != nil {
			t.Fatal(err)
		}
		if state.idleTable != nil || table["new"].path != ctx.document.retainPathAtDepth(1) || len(table) != 1 {
			t.Fatal("idle table ownership was not transferred exclusively")
		}
		if err := state.publishIdentityKey(ctx, emptySchemaForTest(), &scope, selection, "new", testIdentityLimits); err == nil || state.entries != 1 || table["new"].path != ctx.document.retainPathAtDepth(1) {
			t.Fatal("duplicate local publication changed table or admission count")
		}
	}
}

func TestIdentityTableReuseRejectsMergedPrunedStorage(t *testing.T) {
	t.Parallel()
	const id schema.IdentityConstraintID = 1
	var state identityState
	root := identityScope{depth: 1}
	for range 2 {
		table := make(map[string]identityTableEntry, 4097)
		for i := range 4097 {
			table[strconv.Itoa(i)] = identityTableEntry{originDepth: 2}
		}
		child := identityScope{depth: 2, tables: map[schema.IdentityConstraintID]map[string]identityTableEntry{id: table}}
		state.entries += len(table)
		state.mergeIdentityTables(&root, &child)
	}
	root.tables[id]["kept"] = identityTableEntry{originDepth: 1}
	state.entries++
	state.completeTables(&root)
	if len(root.tables[id]) != 1 || state.entries != 1 {
		t.Fatalf("completed root cardinality = %d with %d entries, want 1 and 1", len(root.tables[id]), state.entries)
	}
	state.scopes = []identityScope{root}
	state.closeScope(noOpenKeyref)
	if state.entries != 0 {
		t.Fatalf("entries after the root closed = %d, want 0", state.entries)
	}
	if state.idleTable != nil {
		t.Fatal("merged table was retained after conflict pruning hid its growth")
	}
}

func TestIdentityTableReuseResetBoundsAndOwnership(t *testing.T) {
	t.Parallel()
	const id schema.IdentityConstraintID = 1
	rootTable := map[string]identityTableEntry{"root": {path: explicitRetainedPath("/root")}}
	childTable := map[string]identityTableEntry{"child": {path: explicitRetainedPath("/root/child")}}
	state := identityState{scopes: []identityScope{
		{depth: 1, tables: map[schema.IdentityConstraintID]map[string]identityTableEntry{id: rootTable}},
		{depth: 2, tables: map[schema.IdentityConstraintID]map[string]identityTableEntry{id: childTable}},
	}}
	state = state.recycled()
	if state.idleTable == nil || len(rootTable) != 0 || len(childTable) != 1 {
		t.Fatal("reset did not reclaim exactly one table")
	}
	state.idleTable = rootTable
	evaluation := identityEvaluation{rt: emptySchemaForTest(), identityState: state}
	evaluation.discard()
	if evaluation.idleTable != nil {
		t.Fatal("discard retained idle map")
	}
}

func TestIdentityTableReuseSkipsMultiplePopulatedTables(t *testing.T) {
	t.Parallel()
	one := map[string]identityTableEntry{"one": {}}
	three := map[string]identityTableEntry{"a": {}, "b": {}, "c": {}}
	state := identityState{entries: 4}
	state.scopes = []identityScope{{depth: 1, tables: map[schema.IdentityConstraintID]map[string]identityTableEntry{1: one, 2: three}}}
	state.closeScope(noOpenKeyref)
	if state.idleTable != nil || len(three) != 3 || len(one) != 1 || state.entries != 0 {
		t.Fatal("multiple populated tables were reclaimed by the single-table retention path")
	}
}

func TestIdentityClosedScopeHandsUpOnlyTablesAnOpenKeyrefReads(t *testing.T) {
	t.Parallel()
	read := map[string]identityTableEntry{"a": {originDepth: 3}, "b": {originDepth: 3}}
	unread := map[string]identityTableEntry{"a": {originDepth: 3}}
	state := identityState{entries: 5}
	state.scopes = []identityScope{
		{depth: 1},
		{depth: 3, tables: map[schema.IdentityConstraintID]map[string]identityTableEntry{1: read, 2: unread}},
	}
	state.scopes[1].refs.add(identityTupleRef{key: "a"})
	state.scopes[1].refs.add(identityTupleRef{key: "b"})
	state.closeScope(func(id schema.IdentityConstraintID) bool { return id == 1 })
	if len(state.scopes) != 2 || state.scopes[1].depth != 2 {
		t.Fatalf("scopes after close = %+v, want the root and an inherited frame at depth 2", state.scopes)
	}
	if tables := state.scopes[1].tables; len(tables) != 1 || len(tables[1]) != 2 {
		t.Fatalf("inherited tables = %v, want the two rows of the constraint a keyref reads", tables)
	}
	if state.entries != 2 {
		t.Fatalf("entries = %d, want 2: the rows handed up", state.entries)
	}
	state.closeScope(noOpenKeyref)
	if len(state.scopes) != 1 || state.entries != 0 {
		t.Fatalf("after the reader closed: %d scopes and %d entries, want the root and 0", len(state.scopes), state.entries)
	}
}

func TestIdentityTableFailedClosePreservesActiveOwnership(t *testing.T) {
	t.Parallel()
	evaluation := startedIdentityEvaluationForTest(t).evaluation
	id := evaluation.selections[0].constraint
	table := map[string]identityTableEntry{"kept": {originDepth: 1, path: explicitRetainedPath("/root/kept")}}
	evaluation.scopes[0].tables = map[schema.IdentityConstraintID]map[string]identityTableEntry{id: table}
	evaluation.scopes[0].refs.add(identityTupleRef{refer: id, key: "missing", path: explicitRetainedPath("/root/ref")})
	stop := errors.New("stop")
	if _, err := evaluation.closeScopes(1, identityTestPaths, func(error) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("failed close = %v", err)
	}
	if evaluation.idleTable != nil || len(evaluation.scopes) != 1 || table["kept"].originDepth != 1 {
		t.Fatal("failed close changed active root table ownership")
	}
	if _, err := evaluation.closeScopes(1, identityTestPaths, func(error) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(evaluation.scopes) != 0 || evaluation.idleTable == nil || len(table) != 0 {
		t.Fatal("consumed root table was not reclaimed after accepted reporting")
	}
}

// storedFactsReader hands a document over one byte at a time. Before each
// byte it compares the identity entry count of the session reading it with
// the IDs, IDREFs, table rows and keyref rows the session holds.
type storedFactsReader struct {
	t        *testing.T
	identity *identityEvaluation
	document string
	offset   int
	most     int
}

func (r *storedFactsReader) Read(p []byte) (int, error) {
	stored := len(r.identity.ids) + r.identity.idrefs.resolved
	for range r.identity.idrefs.deferred {
		stored++
	}
	for _, scope := range r.identity.scopes {
		stored += scope.refs.resolved
		for range scope.refs.deferred {
			stored++
		}
		for _, table := range scope.tables {
			stored += len(table)
		}
	}
	if r.identity.entries != stored {
		r.t.Fatalf("after %q: %d identity entries counted, %d stored", r.document[:r.offset], r.identity.entries, stored)
	}
	r.most = max(r.most, stored)
	if r.offset == len(r.document) {
		return 0, io.EOF
	}
	p[0] = r.document[r.offset]
	r.offset++
	return 1, nil
}

func TestIdentityEntriesCountTheFactsStoredAtOneTime(t *testing.T) {
	t.Parallel()
	const tree = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Tree"><xs:choice minOccurs="0" maxOccurs="unbounded">
    <xs:element ref="root"/><xs:element name="wrap" type="Tree"/>
    <xs:element name="row"><xs:complexType><xs:attribute name="v" type="xs:integer" use="required"/><xs:attribute name="id" type="xs:ID"/></xs:complexType></xs:element>
    <xs:element name="ref"><xs:complexType><xs:attribute name="v" type="xs:integer" use="required"/><xs:attribute name="to" type="xs:IDREF"/></xs:complexType></xs:element>
  </xs:choice></xs:complexType>
  <xs:element name="root" type="Tree">
    <xs:key name="K"><xs:selector xpath="row"/><xs:field xpath="@v"/></xs:key>
    <xs:keyref name="R" refer="K"><xs:selector xpath="ref"/><xs:field xpath="@v"/></xs:keyref>
  </xs:element>
</xs:schema>`
	const groups = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="g" maxOccurs="unbounded">
      <xs:complexType><xs:sequence>
        <xs:element name="row" maxOccurs="unbounded"><xs:complexType><xs:attribute name="v" type="xs:integer" use="required"/></xs:complexType></xs:element>
        <xs:element name="ref" minOccurs="0" maxOccurs="unbounded"><xs:complexType><xs:attribute name="v" type="xs:integer" use="required"/></xs:complexType></xs:element>
      </xs:sequence></xs:complexType>
      <xs:key name="K"><xs:selector xpath="row"/><xs:field xpath="@v"/></xs:key>
      <xs:unique name="U"><xs:selector xpath="row"/><xs:field xpath="@v"/></xs:unique>
      <xs:keyref name="R" refer="K"><xs:selector xpath="ref"/><xs:field xpath="@v"/></xs:keyref>
    </xs:element>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`
	tests := []struct {
		name     string
		schema   string
		document string
		most     int
		invalid  bool
	}{
		{name: "sibling scopes no keyref reads from above", schema: groups, most: 7,
			document: `<root><g><row v="1"/><row v="2"/><row v="3"/><ref v="1"/></g><g><row v="1"/><row v="2"/></g><g><row v="1"/><ref v="1"/></g></root>`},
		{name: "rows handed up to the keyref of an ancestor", schema: tree, most: 6,
			document: `<root><wrap><root><row v="1" id="a"/></root><root><row v="2"/></root></wrap><ref v="1" to="a"/><ref v="2"/></root>`},
		{name: "inherited match becomes ambiguous after the reference", schema: tree, most: 3, invalid: true,
			document: `<root><root><row v="1"/></root><ref v="1"/><root><row v="+001"/></root></root>`},
		{name: "local match survives later descendant conflicts", schema: tree, most: 5,
			document: `<root><row v="1" id="a"/><ref v="1" to="a"/><root><row v="1"/></root><root><row v="1"/></root></root>`},
		{name: "rows of two scopes with one key become one row", schema: tree, most: 2, invalid: true,
			document: `<root><wrap><root><row v="1"/></root><root><row v="+001"/></root></wrap><ref v="1"/></root>`},
		{name: "local row replaces the inherited one", schema: tree, most: 3,
			document: `<root><root><row v="1"/><row v="2"/></root><row v="1"/><ref v="1"/></root>`},
		{name: "conflicting rows excluded where the middle scope completes", schema: tree, most: 4,
			document: `<root><root><root><row v="1"/></root><root><row v="1"/></root><row v="2"/></root><row v="1"/><ref v="2"/><ref v="1"/></root>`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			session, err := newSessionForTest(compileRuntimeForTest(t, test.schema), Options{})
			if err != nil {
				t.Fatal(err)
			}
			reader := &storedFactsReader{t: t, identity: &session.session.doc.identity, document: test.document}
			if err := session.Validate(reader); (err != nil) != test.invalid {
				t.Fatalf("Validate() error = %v, want invalid = %t", err, test.invalid)
			}
			if reader.most != test.most {
				t.Fatalf("most identity facts stored at one time = %d, want %d", reader.most, test.most)
			}
		})
	}
}
