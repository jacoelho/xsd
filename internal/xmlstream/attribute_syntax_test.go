package xmlstream

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestReaderAttributeScannerTerminalFailures(t *testing.T) {
	t.Parallel()
	sourceErr := errors.New("attribute source failed")
	wrappedEOF := fmt.Errorf("closed: %w", io.EOF)
	for _, mode := range []struct {
		name string
		skip bool
	}{{"retained", false}, {"skipped", true}} {
		for _, test := range []struct {
			name       string
			terminal   error
			wantSource bool
			wantEOF    bool
			wantCause  error
		}{
			{name: "EOF", terminal: io.EOF},
			{name: "source", terminal: sourceErr, wantSource: true, wantCause: sourceErr},
			{name: "joined", terminal: errors.Join(io.EOF, sourceErr), wantSource: true, wantEOF: true, wantCause: sourceErr},
			{name: "wrapped EOF", terminal: wrappedEOF, wantSource: true, wantEOF: true, wantCause: wrappedEOF},
		} {
			t.Run(mode.name+"/"+test.name, func(t *testing.T) {
				t.Parallel()
				input := &scriptedReader{reads: []scriptedRead{
					{data: []byte(`<r a="ab`)},
					{data: []byte("c"), err: test.terminal},
				}}
				var reader Reader
				t.Cleanup(reader.Detach)
				config := Config{SkipOrdinaryAttrValues: mode.skip}
				if err := reader.Reset(input, config); err != nil {
					t.Fatal(err)
				}
				token, err := reader.Next()
				boundary, ok := errors.AsType[*boundaryError](err)
				wantKind := failureDocument
				if test.wantSource {
					wantKind = failureInput
				}
				if token != nil || !ok || classOf(boundary) != wantKind || boundary.line != 1 || boundary.column != 9 {
					t.Fatalf("Next() = %v, %#v, want kind %v at 1:9", token, boundary, wantKind)
				}
				if !test.wantSource && err.Error() != "unexpected EOF in attribute value" {
					t.Fatalf("error = %q, want attribute EOF context", err)
				}
				if (test.wantCause != nil) != test.wantSource || test.wantCause != nil && !errors.Is(err, test.wantCause) || errors.Is(err, io.EOF) != test.wantEOF {
					t.Fatalf("error causes = %v, want source=%v EOF=%v", err, test.wantSource, test.wantEOF)
				}
				assertAttributeReaderReset(t, &reader, config)
			})
		}
	}
}

func assertAttributeReaderReset(t *testing.T, reader *Reader, config Config) {
	t.Helper()
	reader.Detach()
	if err := reader.Reset(strings.NewReader(`<ok/>`), config); err != nil {
		t.Fatal(err)
	}
	if token := mustNextToken(t, reader); token.Kind != KindStart || token.Start.name.Local != "ok" {
		t.Fatalf("reset token = %+v, want ok start", token)
	}
	handle, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if token := mustNextToken(t, reader); token.Kind != KindEnd {
		t.Fatalf("reset token = %+v, want end", token)
	}
	if err := reader.endForTest(handle); err != nil {
		t.Fatal(err)
	}
	if token, err := reader.Next(); token != nil || !errors.Is(err, io.EOF) {
		t.Fatalf("reset completion = %v, %v, want EOF", token, err)
	}
	if err := reader.Complete(); err != nil {
		t.Fatal(err)
	}
}

func TestReaderAttributeErrorsPreserveSyntaxAndSourceFailure(t *testing.T) {
	t.Parallel()
	sourceErr := errors.New("attribute CR lookahead failed")
	for _, mode := range []struct {
		name string
		skip bool
	}{{"retained", false}, {"skipped", true}} {
		for _, test := range []struct {
			name       string
			reads      []scriptedRead
			message    string
			wantSource bool
			line       int
			column     int
			limit      int64
		}{
			{
				name:    "forbidden-markup",
				reads:   []scriptedRead{{data: []byte(`<r a="x<"/>`)}},
				message: "attribute value cannot contain <",
				line:    1,
				column:  8,
			},
			{
				name: "CR-source-before-token-limit",
				reads: []scriptedRead{
					{data: []byte(`<r a="x`)},
					{data: []byte("\r"), err: sourceErr},
				},
				wantSource: true,
				line:       2,
				limit:      3,
			},
		} {
			t.Run(mode.name+"/"+test.name, func(t *testing.T) {
				t.Parallel()
				var reader Reader
				t.Cleanup(reader.Detach)
				config := Config{SkipOrdinaryAttrValues: mode.skip, Limits: Limits{MaxTokenBytes: test.limit}}
				if err := reader.Reset(&scriptedReader{reads: test.reads}, config); err != nil {
					t.Fatal(err)
				}
				token, err := reader.Next()
				boundary, ok := errors.AsType[*boundaryError](err)
				wantKind := failureDocument
				if test.wantSource {
					wantKind = failureInput
				}
				if token != nil || !ok || classOf(boundary) != wantKind || boundary.line != test.line || boundary.column != test.column {
					t.Fatalf("Next() = %v, %#v, want kind %v at %d:%d", token, boundary, wantKind, test.line, test.column)
				}
				if test.message != "" && err.Error() != test.message {
					t.Fatalf("error = %q, want %q", err, test.message)
				}
				if errors.Is(err, sourceErr) != test.wantSource || errors.Is(err, io.EOF) {
					t.Fatalf("error causes = %v, want source=%v and no EOF", err, test.wantSource)
				}
				assertAttributeReaderReset(t, &reader, config)
			})
		}
	}
}
