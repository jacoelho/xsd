package lex

import "testing"

func TestSplitQName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		in     string
		prefix string
		local  string
		ok     bool
	}{
		{name: "local", in: "row", local: "row", ok: true},
		{name: "prefixed", in: "xs:int", prefix: "xs", local: "int", ok: true},
		{name: "unicode", in: "\u00e9:name", prefix: "\u00e9", local: "name", ok: true},
		{name: "empty"},
		{name: "leading_colon", in: ":bad"},
		{name: "trailing_colon", in: "bad:"},
		{name: "duplicate_colon", in: "a:b:c"},
		{name: "invalid_char", in: "bad@name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			name, ok := SplitQName(tt.in)
			if ok != tt.ok {
				t.Fatalf("SplitQName(%q) ok = %v, want %v", tt.in, ok, tt.ok)
			}
			if name.Prefix != tt.prefix || name.Local != tt.local {
				t.Fatalf("SplitQName(%q) = (%q, %q), want (%q, %q)", tt.in, name.Prefix, name.Local, tt.prefix, tt.local)
			}
			prefix, local, ok := SplitQNameParts([]byte(tt.in))
			if ok != tt.ok {
				t.Fatalf("SplitQNameParts(%q) ok = %v, want %v", tt.in, ok, tt.ok)
			}
			if ok && (string(prefix) != tt.prefix || string(local) != tt.local) {
				t.Fatalf("SplitQNameParts(%q) = (%q, %q), want (%q, %q)", tt.in, prefix, local, tt.prefix, tt.local)
			}
		})
	}
}

func BenchmarkSplitQName(b *testing.B) {
	for _, input := range []string{"purchaseOrder", "po:purchaseOrder"} {
		b.Run(input, func(b *testing.B) {
			for b.Loop() {
				qnameSink, nameBytesSink = SplitQName(input)
			}
		})
	}
}

var qnameSink QName
