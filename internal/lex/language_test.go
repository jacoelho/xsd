package lex

import "testing"

func TestIsLanguage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want bool
	}{
		{in: "en", want: true},
		{in: "en-US", want: true},
		{in: "AbCdEfGh-01234567-x", want: true},
		{in: "e1-US", want: false},
		{in: "en-123456789", want: false},
		{in: "en--US", want: false},
		{in: "-US", want: false},
		{in: "en-é", want: false},
		{in: "x-private", want: true},
		{in: "", want: false},
		{in: " ", want: false},
		{in: "en-", want: false},
		{in: "1-en", want: false},
		{in: "abcdefghi", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()

			if got := IsLanguage([]byte(tt.in)); got != tt.want {
				t.Fatalf("IsLanguage(bytes %q) = %v, want %v", tt.in, got, tt.want)
			}
			if got := IsLanguage(tt.in); got != tt.want {
				t.Fatalf("IsLanguage(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
