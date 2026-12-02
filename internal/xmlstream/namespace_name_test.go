package xmlstream

import (
	"bytes"
	"testing"
	"unicode/utf8"
)

func TestReaderRejectsANamespaceNameThatIsNotUTF8(t *testing.T) {
	for _, tt := range []struct {
		name  string
		input string
	}{
		{name: "prefixed declaration", input: "<r xmlns:p=\"urn:\xff\"><p:c/></r>"},
		{name: "default declaration", input: "<r xmlns=\"urn:\xff\"/>"},
		{name: "overlong encoding", input: "<r xmlns:p=\"urn:\xc0\x80\"/>"},
		{name: "truncated sequence", input: "<r xmlns:p=\"urn:\xe2\x82\"/>"},
		{name: "surrogate reference", input: "<r xmlns:p=\"urn:&#xD800;\"/>"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var reader Reader
			if err := reader.Reset(bytes.NewReader([]byte(tt.input)), Config{}); err != nil {
				t.Fatal(err)
			}
			if _, err := reader.Next(); err == nil {
				uri, _ := reader.Lookup("p")
				t.Fatalf("Next() accepted the declaration; Lookup(p) = %q", uri)
			}
		})
	}
}

func TestReaderReportsNamespaceNamesAsUTF8(t *testing.T) {
	var reader Reader
	input := "<r xmlns=\"urn:défaut&#x20AC;\" xmlns:p=\"urn:&#xE9;&amp;\"/>"
	if err := reader.Reset(bytes.NewReader([]byte(input)), Config{}); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Next(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reader.Start(); err != nil {
		t.Fatal(err)
	}
	for prefix, want := range map[string]string{"": "urn:défaut€", "p": "urn:é&"} {
		uri, ok := reader.Lookup(prefix)
		if !ok || uri != want || !utf8.ValidString(uri) {
			t.Fatalf("Lookup(%q) = %q, %t; want %q", prefix, uri, ok, want)
		}
	}
}
