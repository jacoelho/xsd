package source

import (
	"testing"

	"github.com/jacoelho/xsd/internal/uriref"
)

func TestAReferenceSpelledAsASourceNameResolvesToItsKey(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"urn:doc:e",
		"urn:doc:é",
		"urn:doc:a{b}",
		"urn:doc:a b",
		"urn:doc:%c3%a9",
		"http://example.com/s.xsd?v={a}",
		"http://example.com/s.xsd?v=é",
		"http://example.com/é.xsd",
		"HTTP://Example.com/a/../s.xsd",
		"file:///schemas/a%20b.xsd",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reference, err := uriref.Parse(name)
			if err != nil {
				t.Fatalf("uriref.Parse: %v", err)
			}
			resolution, err := Bytes("root.xsd", nil).ResolveFrom(NewReferenceBase("root.xsd"), reference)
			if err != nil {
				t.Fatalf("ResolveFrom: %v", err)
			}
			if got, want := resolution.Target(), Key(name); got != want {
				t.Fatalf("reference target = %q, Key(name) = %q", got, want)
			}
		})
	}
}
