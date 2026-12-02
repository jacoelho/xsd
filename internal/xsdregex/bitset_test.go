package xsdregex

import "testing"

func TestBitsetMatchExactLimits(t *testing.T) {
	t.Parallel()
	pattern := mustCompileWithoutDFA(t, `(a|aa)*b`)
	if pattern.mode != modeBitset {
		t.Fatalf("precondition: runner %s, want bitset", modeName(pattern))
	}
	for _, tc := range []struct {
		name    string
		options MatchOptions
		limited bool
	}{
		// 27 units of transition and closure work plus 3 input bytes.
		{"at-work", MatchOptions{MaxWork: 30}, false},
		{"below-work", MatchOptions{MaxWork: 29}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var scratch Scratch
			for _, bytes := range []bool{false, true} {
				var matched bool
				var err error
				if bytes {
					matched, _, err = pattern.MatchBytesWithScratch([]byte("aab"), tc.options, &scratch)
				} else {
					matched, _, err = pattern.MatchStringWithScratch("aab", tc.options, &scratch)
				}
				if tc.limited {
					if !IsLimit(err) {
						t.Fatalf("bytes=%v: error = %v, want limit", bytes, err)
					}
				} else if err != nil || !matched {
					t.Fatalf("bytes=%v: match = %v, %v", bytes, matched, err)
				}
			}
		})
	}
}
