package xmlstream

import (
	"strings"
	"testing"
)

func TestReaderIsTerminalAfterADocumentError(t *testing.T) {
	for _, test := range []struct {
		name, input string
		fail        func(*testing.T, *Reader) error
	}{
		{name: "malformed token", input: `<a><b c></b></a>`, fail: func(t *testing.T, reader *Reader) error {
			t.Helper()
			_ = mustNextToken(t, reader)
			if _, _, err := reader.Start(); err != nil {
				t.Fatal(err)
			}
			_, err := reader.Next()
			return err
		}},
		{name: "unbound prefix at start", input: `<a><p:b/></a>`, fail: func(t *testing.T, reader *Reader) error {
			t.Helper()
			_ = mustNextToken(t, reader)
			if _, _, err := reader.Start(); err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, reader)
			_, _, err := reader.Start()
			return err
		}},
		{name: "mismatched end", input: `<a></b>`, fail: func(t *testing.T, reader *Reader) error {
			t.Helper()
			_ = mustNextToken(t, reader)
			frame, _, err := reader.Start()
			if err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, reader)
			return reader.MatchEnd(frame)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(test.input), Config{}); err != nil {
				t.Fatal(err)
			}
			if err := test.fail(t, &reader); err == nil || IsMisuse(err) {
				t.Fatalf("document error = %v, want an error that is not misuse", err)
			}
			if token, err := reader.Next(); token != nil || !IsMisuse(err) {
				t.Fatalf("Next after a document error = %v, %v, want misuse", token, err)
			}
			if _, _, err := reader.Start(); !IsMisuse(err) {
				t.Fatalf("Start after a document error = %v, want misuse", err)
			}
			if err := reader.Complete(); !IsMisuse(err) {
				t.Fatalf("Complete after a document error = %v, want misuse", err)
			}
			if err := reader.Reset(strings.NewReader(`<fresh/>`), Config{}); err != nil {
				t.Fatal(err)
			}
			if token := mustNextToken(t, &reader); token.Kind != KindStart || token.Start.Name.Local != "fresh" {
				t.Fatalf("token after Reset = %+v, want the start of fresh", token)
			}
		})
	}
}
