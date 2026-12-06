package xmlstream

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestReaderSkippedProcessingInstructionErrors(t *testing.T) {
	readErr := errors.New("PI source failed")
	wrappedEOF := fmt.Errorf("closed: %w", io.EOF)
	for _, test := range []struct {
		name    string
		input   string
		readErr error
		message string
		cause   error
		wantEOF bool
	}{
		{name: "pending question EOF", input: "<r><?p ?", message: "unexpected EOF in processing instruction"},
		{name: "reader error", input: "<r><?p ?", readErr: readErr, cause: readErr},
		{name: "joined EOF and reader error", input: "<r><?p ?", readErr: errors.Join(io.EOF, readErr), cause: readErr, wantEOF: true},
		{name: "wrapped EOF", input: "<r><?p ?", readErr: wrappedEOF, cause: wrappedEOF, wantEOF: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reader Reader
			input := &scriptedReader{reads: []scriptedRead{{data: []byte(test.input), err: test.readErr}}}
			if err := reader.Reset(input, Config{}); err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, &reader)
			if _, _, err := reader.Start(); err != nil {
				t.Fatal(err)
			}
			token, err := reader.Next()
			boundary, ok := errors.AsType[*boundaryError](err)
			wantKind := failureDocument
			if test.readErr != nil {
				wantKind = failureInput
			}
			if token != nil || !ok || classOf(boundary) != wantKind {
				t.Fatalf("Next() = %v, %v, want kind %v", token, err, wantKind)
			}
			if test.message != "" && err.Error() != test.message {
				t.Fatalf("error = %q, want %q", err, test.message)
			}
			if test.cause != nil && !errors.Is(err, test.cause) {
				t.Fatalf("error = %v, lost cause %v", err, test.cause)
			}
			if test.wantEOF && !errors.Is(err, io.EOF) {
				t.Fatalf("error = %v, lost joined EOF cause", err)
			}
			reader.Detach()
			if err := reader.Reset(strings.NewReader("<ok/>"), Config{}); err != nil {
				t.Fatal(err)
			}
			if token := mustNextToken(t, &reader); token.Kind != KindStart || token.Start.name.Local != "ok" {
				t.Fatalf("reset token = %+v, want ok", token)
			}
		})
	}
}

func TestReaderProcessingInstructionLimits(t *testing.T) {
	input := "<r><?p " + strings.Repeat("?xé", 20000) + "?></r>"
	for _, emit := range []bool{false, true} {
		var reader Reader
		if err := reader.Reset(strings.NewReader(input), Config{EmitCommentPI: emit, Limits: Limits{MaxTokenBytes: 2}}); err != nil {
			t.Fatal(err)
		}
		_ = mustNextToken(t, &reader)
		frame, _, err := reader.Start()
		if err != nil {
			t.Fatal(err)
		}
		token, err := reader.Next()
		if emit {
			if err != nil || token.Kind != KindPI {
				t.Fatalf("emitted PI = %v, %v, want a processing instruction token", token, err)
			}
			token, err = reader.Next()
		}
		if err != nil || token.Kind != KindEnd || token.end.name.Local != "r" {
			t.Fatalf("token after the PI (emit=%t) = %v, %v, want root end", emit, token, err)
		}
		if err := reader.endForTest(frame); err != nil {
			t.Fatal(err)
		}
	}
	for _, limit := range []int64{int64(len(input)), int64(len(input) - 1)} {
		var reader Reader
		if err := reader.Reset(strings.NewReader(input), Config{Limits: Limits{MaxInputBytes: limit}}); err != nil {
			t.Fatal(err)
		}
		_ = mustNextToken(t, &reader)
		frame, _, err := reader.Start()
		if err != nil {
			t.Fatal(err)
		}
		token, err := reader.Next()
		if limit < int64(len(input)) {
			boundary, ok := errors.AsType[*boundaryError](err)
			if token != nil || !ok || classOf(boundary) != failureLimit || !isLimit(err, LimitInputBytes) {
				t.Fatalf("limited PI = %v, %v, want input limit", token, err)
			}
			if _, nextErr := reader.Next(); !IsMisuse(nextErr) {
				t.Fatalf("Next() after the limit ended the input = %v, want misuse", nextErr)
			}
			continue
		}
		if err != nil || token.Kind != KindEnd {
			t.Fatalf("exact input limit = %v, %v, want root end", token, err)
		}
		if err := reader.endForTest(frame); err != nil {
			t.Fatal(err)
		}
		if _, err := reader.Next(); err != io.EOF { //nolint:errorlint // Token-boundary EOF is the exact sentinel.
			t.Fatalf("exact input limit EOF = %v", err)
		}
		if err := reader.Complete(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReaderSkippedProcessingInstructionBoundaries(t *testing.T) {
	for _, test := range []struct {
		name   string
		input  string
		chunks []scriptedRead
		start  int
		line   int
		column int
	}{
		{name: "overlapping questions", input: "<r><?p ??><c/></r>", start: 10, line: 1, column: 11},
		{name: "false prefix", input: "<r><?p ?x?><c/></r>", start: 11, line: 1, column: 12},
		{name: "Unicode clears prefix", input: "<r><?p ?é>tail?><c/></r>", start: 17, line: 1, column: 18},
		{name: "line endings", input: "<r><?p \r\r\n?><c/></r>", start: 12, line: 3, column: 3},
		{name: "split rune and terminator", chunks: []scriptedRead{
			{data: []byte("<r><?p ?\xc3")},
			{data: []byte("\xa9>tail?")},
			{data: []byte("><c/></r>"), err: io.EOF},
		}, start: 17, line: 1, column: 18},
	} {
		t.Run(test.name, func(t *testing.T) {
			var input io.Reader = strings.NewReader(test.input)
			if test.chunks != nil {
				input = &scriptedReader{reads: test.chunks}
			}
			var reader Reader
			if err := reader.Reset(input, Config{}); err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, &reader)
			root, _, err := reader.Start()
			if err != nil {
				t.Fatal(err)
			}
			child := mustNextToken(t, &reader)
			if child.Kind != KindStart || child.Start.name.Local != "c" || child.StartOffset != test.start || child.EndOffset != test.start+4 || child.Line != test.line || child.Column != test.column {
				t.Fatalf("following token = %+v, want c at [%d,%d], %d:%d", child, test.start, test.start+4, test.line, test.column)
			}
			frame, _, err := reader.Start()
			if err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, &reader)
			if err := reader.endForTest(frame); err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, &reader)
			if err := reader.endForTest(root); err != nil {
				t.Fatal(err)
			}
			if token, err := reader.Next(); token != nil || err != io.EOF { //nolint:errorlint // Token-boundary EOF is the exact sentinel.
				t.Fatalf("Next() = %v, %v, want EOF", token, err)
			}
			if err := reader.Complete(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestProcessingInstructionTargetFailsAtItsFirstImpossibleByte(t *testing.T) {
	t.Parallel()
	past := strings.Repeat("a", 4096)
	for _, test := range []struct {
		name   string
		input  string
		column int
	}{
		{name: "markup after the target", input: "<r><?p<x>" + past + "</x></r>", column: 7},
		{name: "quote in the target", input: "<r><?p\"" + past + " ?></r>", column: 7},
		{name: "semicolon in the target", input: "<r><?p;q ?></r>", column: 7},
		{name: "digit starting the target", input: "<r><?1" + past + " ?></r>", column: 6},
		{name: "hyphen starting the target", input: "<r><?-" + past + " ?></r>", column: 6},
		{name: "colon in the target", input: "<r><?p:" + past + " ?></r>", column: 7},
		{name: "colon after xml", input: "<r><?xml:" + past + " ?></r>", column: 9},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(test.input), Config{Limits: Limits{MaxTokenBytes: 1024}}); err != nil {
				t.Fatal(err)
			}
			err := drainReader(&reader)
			if err == nil {
				t.Fatal("reader accepted an invalid processing instruction target")
			}
			if limit, ok := LimitOf(err); ok {
				t.Errorf("LimitOf(%v) = %v; want a syntax error", err, limit)
			}
			if line, column := reader.ErrorPos(err); line != 1 || column != test.column {
				t.Errorf("ErrorPos(%v) = %d:%d, want 1:%d", err, line, column, test.column)
			}
		})
	}
}
