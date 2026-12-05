package xmlstream

import (
	"errors"
	"strings"
	"testing"
)

func TestReaderRejectsDocumentTopologyAndOutsideRootData(t *testing.T) {
	tests := []struct {
		want error
		name string
		xml  string
	}{
		{name: "text before root", xml: `text<r/>`, want: errTextOutsideRoot},
		{name: "reference before root", xml: `&#32;<r/>`, want: errReferenceOutsideRoot},
		{name: "CDATA before root", xml: `<![CDATA[]]><r/>`, want: errCDATAOutsideRoot},
		{name: "DTD", xml: `<!DOCTYPE r><r/>`, want: errUnsupportedDTD},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reader Reader
			if err := reader.Reset(strings.NewReader(tt.xml), Config{}); err != nil {
				t.Fatal(err)
			}
			tok, err := reader.Next()
			if !errors.Is(err, tt.want) {
				t.Fatalf("Next() = %v, want cause %v", err, tt.want)
			}
			boundaryErr, ok := errors.AsType[*boundaryError](err)
			if !ok || boundaryErr == nil {
				t.Fatalf("Next() error %T = %v, want *boundaryError", err, err)
			}
			if tok != nil {
				t.Fatalf("Next() returned token %+v with error", tok)
			}
		})
	}

	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r/><s/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	frame, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	if err := reader.MatchEnd(frame); err != nil {
		t.Fatal(err)
	}
	if err := reader.CommitEnd(frame); err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	if _, _, err := reader.Start(); !errors.Is(err, errMultipleRoots) {
		t.Fatalf("second root Start() = %v, want %v", err, errMultipleRoots)
	}

	var empty Reader
	if err := empty.Reset(strings.NewReader(`</r>`), Config{}); err != nil {
		t.Fatal(err)
	}
	if _, err := empty.Next(); !errors.Is(err, errUnexpectedEnd) {
		t.Fatalf("unexpected end Next() = %v, want %v", err, errUnexpectedEnd)
	}
}

func (r *Reader) endForTest(opaque Handle) error {
	if err := r.MatchEnd(opaque); err != nil {
		return err
	}
	return r.CommitEnd(opaque)
}

func mustNextToken(t *testing.T, reader *Reader) *Token {
	t.Helper()
	tok, err := reader.Next()
	if err != nil {
		t.Fatalf("Next() = %v", err)
	}
	return tok
}
