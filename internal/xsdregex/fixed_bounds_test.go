package xsdregex

import (
	"errors"
	"strings"
	"testing"
)

func TestCompileAppliesFixedBounds(t *testing.T) {
	t.Parallel()
	nested := func(depth int) string { return strings.Repeat("(", depth) + "a" + strings.Repeat(")", depth) }
	for _, test := range []struct {
		name, source string
		limit        string
	}{
		// The leading zeros of a count add no node and build no set, so the
		// byte bound is the only one a megabyte of source reaches.
		{name: "source of 1 MiB", source: "a{" + strings.Repeat("0", 1<<20-4) + "1}"},
		{name: "source of 1 MiB and one byte", source: "a{" + strings.Repeat("0", 1<<20-3) + "1}", limit: "byte limit"},
		{name: "a class of 200,000 characters", source: "[" + strings.Repeat("a", 200_000) + "]"},
		{name: "a class of 250,000 characters", source: "[" + strings.Repeat("a", 250_000) + "]", limit: "character-set construction"},
		{name: "counted repeats expanding into states", source: "((a{100}){100}){100}", limit: "state count"},
		// The retained character-range bound counts distinct range arrays, so
		// a shared category set is cheap while each negated class owns its own.
		{name: "5000 negated classes", source: strings.Repeat(`[^\p{L}]`, 5000), limit: "character-range"},
		{name: "10 negated classes", source: strings.Repeat(`[^\p{L}]`, 10)},
		{name: "5000 shared category sets", source: strings.Repeat(`\p{L}`, 5000)},
		{name: "1025 nested groups", source: nested(1025), limit: "nesting"},
		{name: "1024 nested groups", source: nested(1024)},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := Compile(test.source)
			if test.limit == "" {
				if err != nil {
					t.Fatalf("Compile() error = %v, want nil", err)
				}
				return
			}
			diagnostic, ok := errors.AsType[*patternError](err)
			if !ok || diagnostic.kind != errorLimit || !strings.Contains(string(diagnostic.what), test.limit) {
				t.Fatalf("Compile() error = %v, want a limit naming %q", err, test.limit)
			}
		})
	}
}
