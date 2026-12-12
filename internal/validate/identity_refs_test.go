package validate

import (
	"testing"
)

func TestOpenScopeResetDropsLargeReferenceLists(t *testing.T) {
	t.Parallel()
	state := identityState{scopes: []identityScope{{depth: 1}}}
	for range 10_000 {
		state.idrefs.add(identityRef{value: "document"})
		state.scopes[0].refs.add(identityTupleRef{key: "scope"})
	}
	state = state.recycled()
	if state.idrefs.full != nil || len(state.idrefs.tail) != 0 || cap(state.idrefs.tail) > maxRetainedSliceCap {
		t.Fatal("reset retained document references beyond the idle bound")
	}
	if len(state.scopes) != 0 || len(state.idleRefs) != 0 || cap(state.idleRefs) > maxRetainedSliceCap {
		t.Fatal("reset retained scope references beyond the idle bound")
	}
	for _, scope := range state.scopes[:cap(state.scopes)] {
		if scope.refs.full != nil || scope.refs.tail != nil {
			t.Fatal("reset left reference storage on a scope")
		}
	}
	for _, ref := range state.idrefs.tail[:cap(state.idrefs.tail)] {
		if ref != (identityRef{}) {
			t.Fatal("reset retained an IDREF value")
		}
	}
	for _, ref := range state.idleRefs[:cap(state.idleRefs)] {
		if ref != (identityTupleRef{}) {
			t.Fatal("reset retained a keyref value")
		}
	}
}

func TestIdentityTupleRefIdleStorageBoundsAndTransfer(t *testing.T) {
	t.Parallel()
	for _, capacity := range []int{4096, 4097} {
		refs := make([]identityTupleRef, capacity)
		refs[capacity-1] = identityTupleRef{key: "old", path: explicitRetainedPath("/old"), line: 2, col: 3, refer: 4}
		var state identityState
		state.retainScopeRefs(refs)
		if capacity == 4097 {
			if state.idleRefs != nil {
				t.Fatal("oversized reference storage retained")
			}
			continue
		}
		if len(state.idleRefs) != 0 || cap(state.idleRefs) != 4096 {
			t.Fatalf("idle refs len/cap = %d/%d, want 0/4096", len(state.idleRefs), cap(state.idleRefs))
		}
		for _, ref := range state.idleRefs[:cap(state.idleRefs)] {
			if ref != (identityTupleRef{}) {
				t.Fatal("retained backing holds document references")
			}
		}
		var scope identityScope
		ctx := identityTestContext("/new", 5, 6)
		if err := state.appendIdentityKeyRef(ctx, &scope, identityTupleRef{refer: 7, key: "new"}, identitySelection{depth: 1}, testIdentityLimits); err != nil {
			t.Fatal(err)
		}
		if state.idleRefs != nil || scope.refs.count() != 1 || &scope.refs.tail[0] != &refs[0] {
			t.Fatal("borrow did not transfer the one idle backing to the active scope")
		}
		state.scopes = []identityScope{scope}
		state = state.recycled()
		if len(state.scopes) != 0 || len(state.idleRefs) != 0 || cap(state.idleRefs) != 4096 || refs[0] != (identityTupleRef{}) {
			t.Fatal("reset did not reclaim and clear the active reference storage")
		}
		evaluation := identityEvaluation{rt: emptySchemaForTest(), identityState: state}
		evaluation.discard()
		if evaluation.idleRefs != nil {
			t.Fatal("semantic discard retained idle reference storage")
		}
	}
}

func TestIdentityTupleRefIdleStoragePrefersLargerAndPreservesAdmission(t *testing.T) {
	t.Parallel()
	var state identityState
	larger := make([]identityTupleRef, 1, 8)
	larger[0] = identityTupleRef{key: "outer"}
	state.retainScopeRefs(make([]identityTupleRef, 1, 2))
	state.retainScopeRefs(larger)
	state.retainScopeRefs(make([]identityTupleRef, 1, 4))
	if cap(state.idleRefs) != 8 || &state.idleRefs[:8][0] != &larger[0] {
		t.Fatal("smaller closed scope displaced larger idle backing")
	}
	state.entries = 1
	var scope identityScope
	if err := state.appendIdentityKeyRef(identityTestContext("/rejected", 1, 1), &scope, identityTupleRef{refer: 1, key: "rejected"}, identitySelection{}, identityLimits{entries: 1, tupleBytes: defaultMaxIdentityTupleBytes}); err == nil {
		t.Fatal("identity admission exceeded configured limit")
	}
	if scope.refs.tail != nil || cap(state.idleRefs) != 8 {
		t.Fatal("failed admission borrowed idle storage")
	}
}
