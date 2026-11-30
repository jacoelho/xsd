package schema

import (
	"testing"
)

func TestCompileKindPanics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		call func()
	}{
		{name: "invalid simple derivation", call: func() { simpleDerivationOrder(simpleDerivationInvalid) }},
		{name: "unknown simple derivation", call: func() { simpleDerivationOrder(simpleDerivationKind(99)) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			defer func() {
				if recover() == nil {
					t.Fatal("operation did not panic")
				}
			}()
			tt.call()
		})
	}
}
