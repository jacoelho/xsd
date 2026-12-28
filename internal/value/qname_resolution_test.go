package value_test

import (
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestNamespaceResolverResolveQName(t *testing.T) {
	t.Parallel()

	var lookup value.NamespaceResolver = func(prefix string) (value.Namespace, error) {
		switch prefix {
		case "":
			return value.Namespace{URI: "urn:default", ID: 7}, nil
		case "p":
			return value.Namespace{URI: "urn:p", ID: 9}, nil
		default:
			return value.Namespace{}, value.ErrUnresolvedQName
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
		{name: "internal whitespace", lexical: "p:\tlocal"},
		{name: "empty prefix", lexical: ":local"},
		{name: "empty local", lexical: "p:"},
		{name: "multiple colons", lexical: "p:a:b"},
		{name: "invalid prefix", lexical: "1p:local"},
		{name: "invalid UTF-8", lexical: "p:\xff"},
		{name: "invalid local", lexical: "p:1local"},
		{name: "unknown prefix", lexical: "missing:local"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := lookup.ResolveQName(tt.lexical)
			gotOK := err == nil
			want := value.ExpandedName{Namespace: tt.wantNS, Local: tt.wantLocal, NamespaceID: tt.wantID}
			if got != want || gotOK != tt.wantOK {
				t.Fatalf("ResolveQName() = (%+v, %v), want (%+v, %v)", got, gotOK, want, tt.wantOK)
			}
		})
	}
}
