package xsdregex

import (
	"strings"
	"testing"
)

func TestFixedPatternLanguageAndReuse(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		source, input string
		matched       bool
	}{
		{`[A-Z]{2}\d{4}`, "AB1234", true},
		{`[A-Z]{2}\d{4}`, "AB١٢٣٤", true},
		{`[A-Z]{2}\d{4}`, "AB123", false},
		{`[A-Z]{2}\d{4}`, "AB12345", false},
		{`[A-Z]{2}\d{4}`, "aB1234", false},
		{`[A-Z]{2}\d{4}`, "AB123x", false},
		{`[A-Z]{2}\d{4}`, "AB１２３４", true},
		{`[A-Z]{2}\d{4}`, "AB¹²³⁴", false},
		{`[a-z-[aeiou]]{2}`, "bz", true},
		{`[a-z-[aeiou]]{2}`, "be", false},
		{`[^a]{2}`, "éβ", true},
		{`[^a]{2}`, "éa", false},
		{`[A-Z]{0}\d{2}`, "١٢", true},
		{`[A-Z]{0}\d{2}`, "A12", false},
		{``, "", true},
		{``, "x", false},
		{`a{1,2}`, "a", true},
		{`a{1,2}`, "aa", true},
		{`a{1,2}`, "aaa", false},
	} {
		for label, pattern := range compilations(t, test.source) {
			t.Run(test.source+"/"+label, func(t *testing.T) {
				t.Parallel()
				var reused Scratch
				for _, scratch := range []*Scratch{new(Scratch), &reused, &reused} {
					matched, _, err := match(pattern, test.input, unlimitedWork, scratch)
					if err != nil || matched != test.matched {
						t.Fatalf("pattern=%q input=%q: %v, %v; want %v", test.source, test.input, matched, err, test.matched)
					}
				}
			})
		}
	}
}

func TestFixedPatternResourceBoundaries(t *testing.T) {
	t.Parallel()
	pattern := mustCompileWithoutDFA(t, `[A-Z]{2}\d{4}`)
	if pattern.mode != modeRunLength {
		t.Fatalf("precondition: runner %s, want run-length", modeName(pattern))
	}
	for _, test := range []struct {
		input, failure string
		work           uint64
		matched        bool
	}{
		{"AB1234", "", 64, true},
		{"AB١٢٣٤", "", 68, true},
		{"aB1234", "", 64, false},
		{"AB1234", matchWorkLimitError, 63, false},
		{"aB1234", matchWorkLimitError, 63, false},
		{"AB123", "", 55, false},
		{"AB123", matchWorkLimitError, 54, false},
		{"AB12345", "", 73, false},
		{"AB12345", matchWorkLimitError, 72, false},
		{"", "", 10, false},
		{"", matchWorkLimitError, 9, false},
	} {
		var reused Scratch
		for _, scratch := range []*Scratch{new(Scratch), &reused, &reused} {
			matched, work, err := match(pattern, test.input, MatchOptions{MaxWork: test.work}, scratch)
			if test.failure != "" {
				assertMatchLimitError(t, err, test.failure)
			} else if err != nil || matched != test.matched || work != test.work {
				t.Fatalf("input=%q: %v, %d, %v; want %v, %d, nil", test.input, matched, work, err, test.matched, test.work)
			}
		}
	}
}

func TestFixedPatternLongScratchAndLiteralBudget(t *testing.T) {
	t.Parallel()
	pattern := mustCompileWithoutDFA(t, `[A-Z]{129}`)
	if pattern.mode != modeRunLength {
		t.Fatalf("precondition: runner %s, want run-length", modeName(pattern))
	}
	input := strings.Repeat("A", 129)
	var reused Scratch
	for _, limit := range []uint64{650, 649, 650} {
		matched, work, err := match(pattern, input, MatchOptions{MaxWork: limit}, &reused)
		if limit == 649 {
			assertMatchLimitError(t, err, matchWorkLimitError)
		} else if err != nil || !matched || work != 650 {
			t.Fatalf("long input: %v, %d, %v; want true, 650, nil", matched, work, err)
		}
	}
	literal := mustCompile(t, `é`)
	matched, work, err := match(literal, "é", MatchOptions{MaxWork: 2}, &reused)
	if err != nil || !matched || work != 2 {
		t.Fatalf("literal: %v, %d, %v; want true, 2, nil", matched, work, err)
	}
	matched, _, err = match(literal, "é", MatchOptions{MaxWork: 1}, &reused)
	assertMatchLimitError(t, err, matchWorkLimitError)
	if matched {
		t.Fatal("literal matched beyond the work limit")
	}
}
