package xmlstream

import (
	"errors"
	"strings"
	"testing"
)

func TestReaderEndOwnershipErrorsRemainStateErrors(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<root><child/></root>`), Config{}); err != nil {
		t.Fatal(err)
	}

	_ = mustNextToken(t, &reader)
	rootFrame, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	childFrame, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)

	matchErr := reader.MatchEnd(rootFrame)
	if !errors.Is(matchErr, errInvalidFrame) {
		t.Fatalf("MatchEnd with non-top frame = %v, want %v", matchErr, errInvalidFrame)
	}
	boundary, ok := errors.AsType[*boundaryError](matchErr)
	if !ok || classOf(boundary) != failureMisuse {
		t.Fatalf("MatchEnd error = %#v, want failureMisuse", matchErr)
	}
	if err := reader.MatchEnd(childFrame); err != nil {
		t.Fatal(err)
	}
	commitErr := reader.CommitEnd(rootFrame)
	if !errors.Is(commitErr, errInvalidFrame) {
		t.Fatalf("CommitEnd with non-top frame = %v, want %v", commitErr, errInvalidFrame)
	}
	boundary, ok = errors.AsType[*boundaryError](commitErr)
	if !ok || classOf(boundary) != failureMisuse {
		t.Fatalf("CommitEnd error = %#v, want failureMisuse", commitErr)
	}
	if reader.ns.depth() != 2 {
		t.Fatalf("depth after rejected CommitEnd = %d, want 2", reader.ns.depth())
	}
	if err := reader.CommitEnd(childFrame); err != nil {
		t.Fatal(err)
	}
}

func TestReaderRejectsForeignHandlesWithoutConsumingTransitions(t *testing.T) {
	var reader, other Reader
	for _, current := range []*Reader{&reader, &other} {
		if err := current.Reset(strings.NewReader(`<r/>`), Config{}); err != nil {
			t.Fatal(err)
		}
		_ = mustNextToken(t, current)
	}
	own, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	foreign, _, err := other.Start()
	if err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	if err := reader.MatchEnd(foreign); !errors.Is(err, errInvalidFrame) {
		t.Fatalf("MatchEnd with foreign handle = %v, want %v", err, errInvalidFrame)
	}
	if err := reader.MatchEnd(own); err != nil {
		t.Fatal(err)
	}
	if err := reader.CommitEnd(foreign); !errors.Is(err, errInvalidFrame) {
		t.Fatalf("CommitEnd with foreign handle = %v, want %v", err, errInvalidFrame)
	}
	if err := reader.CommitEnd(own); err != nil {
		t.Fatal(err)
	}
	if reader.ns.depth() != 0 || other.ns.depth() != 1 {
		t.Fatalf("depths after commit = %d, %d, want 0, 1", reader.ns.depth(), other.ns.depth())
	}
}

func TestReaderResetInvalidatesFrames(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r xmlns:p="urn"><p:c/></r>`), Config{}); err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	frame, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Reset(strings.NewReader(`<new/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	if err := reader.CommitEnd(frame); !errors.Is(err, errInvalidFrame) {
		t.Fatalf("stale CommitEnd() = %v, want %v", err, errInvalidFrame)
	}
}

func TestReaderRequiresExplicitTokenTransitions(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r><c/></r>`), Config{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reader.Start(); !errors.Is(err, errPendingStart) {
		t.Fatalf("Start without token = %v, want %v", err, errPendingStart)
	}
	startToken := mustNextToken(t, &reader)
	wantStart := snapshotPublicationToken(startToken)
	if _, err := reader.Next(); !errors.Is(err, errPendingStart) {
		t.Fatalf("Next before Start = %v, want %v", err, errPendingStart)
	}
	assertPublicationSnapshot(t, startToken, wantStart)
	rootFrame, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, startErr := reader.Start(); !errors.Is(startErr, errPendingStart) {
		t.Fatalf("repeated Start = %v, want %v", startErr, errPendingStart)
	}
	_ = mustNextToken(t, &reader)
	childFrame, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	endToken := mustNextToken(t, &reader)
	wantEnd := snapshotPublicationToken(endToken)
	if _, err := reader.Next(); !errors.Is(err, errPendingEnd) {
		t.Fatalf("Next before MatchEnd = %v, want %v", err, errPendingEnd)
	}
	assertPublicationSnapshot(t, endToken, wantEnd)
	if err := reader.CommitEnd(childFrame); !errors.Is(err, errPendingEnd) {
		t.Fatalf("CommitEnd before MatchEnd = %v, want %v", err, errPendingEnd)
	}
	if err := reader.MatchEnd(childFrame); err != nil {
		t.Fatal(err)
	}
	if err := reader.CommitEnd(childFrame); err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	if err := reader.MatchEnd(rootFrame); err != nil {
		t.Fatal(err)
	}
	if err := reader.CommitEnd(rootFrame); err != nil {
		t.Fatal(err)
	}
}
