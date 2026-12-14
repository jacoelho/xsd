package xmlstream

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestReaderKeepsBindingsThroughEnd(t *testing.T) {
	for _, child := range []string{`<p:c xmlns:p="urn:c"/>`, `<p:c xmlns:p="urn:c"></p:c>`} {
		var reader Reader
		if err := reader.Reset(strings.NewReader(`<p:r xmlns:p="urn:r">`+child+`</p:r>`), Config{}); err != nil {
			t.Fatal(err)
		}
		for _, step := range []struct {
			uri   string
			local string
			kind  TokenKind
		}{
			{"urn:r", "r", KindStart},
			{"urn:c", "c", KindStart},
			{"urn:c", "", KindEnd},
			{"urn:r", "", KindEnd},
		} {
			token := mustNextToken(t, &reader)
			if token.Kind != step.kind {
				t.Fatalf("%s: kind = %v, want %v", child, token.Kind, step.kind)
			}
			if step.kind == KindStart && token.Start.Name != (xml.Name{Space: step.uri, Local: step.local}) {
				t.Fatalf("%s: start = %v, want {%s}%s", child, token.Start.Name, step.uri, step.local)
			}
			if got, ok := reader.Lookup("p"); !ok || got != step.uri {
				t.Fatalf("%s: Lookup(p) = %q, %t, want %q", child, got, ok, step.uri)
			}
		}
		if _, err := reader.Next(); !IsEOF(err) {
			t.Fatalf("%s: Next after root = %v, want EOF", child, err)
		}
		if _, ok := reader.Lookup("p"); ok {
			t.Fatal("root binding survived EOF")
		}
	}
}

func TestReaderResetOrDetachAtEndClearsScope(t *testing.T) {
	for _, detach := range []bool{false, true} {
		var reader Reader
		if err := reader.Reset(strings.NewReader(`<r xmlns:p="urn:r"/>`), Config{}); err != nil {
			t.Fatal(err)
		}
		mustNextToken(t, &reader)
		mustNextToken(t, &reader)
		if detach {
			reader.Detach()
			if _, ok := reader.Lookup("p"); ok {
				t.Fatal("binding survived Detach")
			}
			if _, err := reader.Next(); !IsMisuse(err) {
				t.Fatalf("Next after Detach = %v, want misuse", err)
			}
		}
		if err := reader.Reset(strings.NewReader(`<fresh/>`), Config{}); err != nil {
			t.Fatal(err)
		}
		if _, ok := reader.Lookup("p"); ok {
			t.Fatal("binding survived Reset")
		}
		if err := drainReader(&reader); err != nil {
			t.Fatal(err)
		}
	}
}
