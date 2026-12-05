package lex

import (
	"slices"
	"testing"
)

func TestXMLFieldSplittersSplitOnXMLWhitespace(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		in   string
		want []string
	}{
		{name: "empty"},
		{name: "only whitespace", in: " \t\r\n"},
		{name: "one field", in: "a", want: []string{"a"}},
		{name: "each whitespace character", in: " \ta\nb\rc ", want: []string{"a", "b", "c"}},
		{name: "whitespace run", in: "ab \t\n cd", want: []string{"ab", "cd"}},
		{name: "unicode space is field text", in: "a\u00a0b c", want: []string{"a\u00a0b", "c"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := slices.Collect(XMLFieldsSeq(tt.in)); !slices.Equal(got, tt.want) {
				t.Errorf("XMLFieldsSeq(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if got := XMLFieldCount(tt.in); got != len(tt.want) {
				t.Errorf("XMLFieldCount(%q) = %d, want %d", tt.in, got, len(tt.want))
			}
			var fromString, fromBytes []string
			for start := 0; ; {
				field, next, ok := NextXMLField(tt.in, start)
				if !ok {
					break
				}
				fromString = append(fromString, field)
				start = next
			}
			for start := 0; ; {
				field, next, ok := NextXMLField([]byte(tt.in), start)
				if !ok {
					break
				}
				fromBytes = append(fromBytes, string(field))
				start = next
			}
			if !slices.Equal(fromString, tt.want) || !slices.Equal(fromBytes, tt.want) {
				t.Errorf("NextXMLField(%q) fields = %q from a string, %q from bytes, want %q", tt.in, fromString, fromBytes, tt.want)
			}
		})
	}
}
