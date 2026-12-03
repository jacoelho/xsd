package lex

import (
	"strings"
	"testing"
)

func TestNameAdmissionAcrossEncodingBoundaries(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		input  string
		xml    bool
		ncname bool
	}{
		{input: "é", xml: true, ncname: true},
		{input: "aé", xml: true, ncname: true},
		{input: "a\u0301", xml: true, ncname: true},
		{input: "\u0301a"},
		{input: ":a", xml: true},
		{input: "a:b", xml: true},
		{input: "\uFFFD", xml: true, ncname: true},
		{input: "a\uFFFE"},
		{input: "\xffa"},
		{input: "a\xc3"},
		{input: "a\xc0\xaf"},
		{input: "a\xed\xa0\x80"},
	} {
		t.Run(test.input, func(t *testing.T) {
			t.Parallel()
			if got := IsXMLName(test.input); got != test.xml {
				t.Errorf("IsXMLName(%q) = %v, want %v", test.input, got, test.xml)
			}
			if got := IsNCName(test.input); got != test.ncname {
				t.Errorf("IsNCName(%q) = %v, want %v", test.input, got, test.ncname)
			}
			if got := IsNCNameBytes([]byte(test.input)); got != test.ncname {
				t.Errorf("IsNCNameBytes(%q) = %v, want %v", test.input, got, test.ncname)
			}
		})
	}
}

func TestASCIINameAdmissionAtEachPosition(t *testing.T) {
	t.Parallel()
	const ncNameStart = "_ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	const ncNameChar = ncNameStart + "-.0123456789"
	for i := range 256 {
		b := byte(i)
		starts := strings.IndexByte(ncNameStart, b) >= 0
		continues := strings.IndexByte(ncNameChar, b) >= 0
		for _, test := range []struct {
			input  []byte
			ncname bool
		}{
			{input: []byte{b}, ncname: starts},
			{input: []byte{b, 'a'}, ncname: starts},
			{input: []byte{'a', b}, ncname: continues},
			{input: []byte{'a', b, 'z'}, ncname: continues},
		} {
			xml := test.ncname || b == ':'
			if got := IsXMLNameBytes(test.input); got != xml {
				t.Errorf("IsXMLNameBytes(%q) = %v, want %v", test.input, got, xml)
			}
			if got := IsXMLName(string(test.input)); got != xml {
				t.Errorf("IsXMLName(%q) = %v, want %v", test.input, got, xml)
			}
			if got := IsNCNameBytes(test.input); got != test.ncname {
				t.Errorf("IsNCNameBytes(%q) = %v, want %v", test.input, got, test.ncname)
			}
			if got := IsNCName(string(test.input)); got != test.ncname {
				t.Errorf("IsNCName(%q) = %v, want %v", test.input, got, test.ncname)
			}
		}
	}
}
