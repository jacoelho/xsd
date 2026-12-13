package validate

import (
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestResolveLexicalQName(t *testing.T) {
	t.Parallel()

	lookup := func(prefix string) (string, uint32, bool) {
		switch prefix {
		case "":
			return "urn:default", 7, true
		case "p":
			return "urn:p", 9, true
		default:
			return "", 0, false
		}
	}
	tests := []struct {
		name      string
		lexical   string
		wantNS    string
		wantLocal string
		wantID    uint32
		wantOK    bool
	}{
		{name: "unprefixed", lexical: "local", wantNS: "urn:default", wantLocal: "local", wantID: 7, wantOK: true},
		{name: "prefixed", lexical: "p:local", wantNS: "urn:p", wantLocal: "local", wantID: 9, wantOK: true},
		{name: "xml whitespace collapsed", lexical: "\t p:local \n", wantNS: "urn:p", wantLocal: "local", wantID: 9, wantOK: true},
		{name: "internal whitespace", lexical: "p:\tlocal"},
		{name: "empty prefix", lexical: ":local"},
		{name: "empty local", lexical: "p:"},
		{name: "multiple colons", lexical: "p:a:b"},
		{name: "invalid prefix", lexical: "1p:local"},
		{name: "invalid local", lexical: "p:1local"},
		{name: "unknown prefix", lexical: "missing:local"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, gotOK := resolveLexicalQName(tt.lexical, lookup)
			want := value.ExpandedName{Namespace: tt.wantNS, Local: tt.wantLocal, NamespaceID: tt.wantID}
			if got != want || gotOK != tt.wantOK {
				t.Fatalf("resolveLexicalQName() = (%+v, %v), want (%+v, %v)", got, gotOK, want, tt.wantOK)
			}
		})
	}
}
