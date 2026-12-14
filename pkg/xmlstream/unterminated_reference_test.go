package xmlstream

import (
	"errors"
	"strings"
	"testing"
)

func TestReferenceWithoutSemicolonFailsWhereItEnds(t *testing.T) {
	t.Parallel()
	past := strings.Repeat("x", 4096) + ";"
	tests := []struct {
		name         string
		input        string
		config       Config
		line, column int64
	}{
		{name: "text before an end tag", input: "<r>&amp</r>", line: 1, column: 8},
		{name: "text before a later semicolon past the token limit", input: "<r>&amp " + past + "</r>", line: 1, column: 8},
		{name: "character reference before a tab", input: "<r>&#65\t;</r>", line: 1, column: 8},
		{name: "attribute value", input: "<r a='&amp'/>", line: 1, column: 11},
		{name: "attribute value before a later semicolon", input: "<r a='&lt b'>" + past + "</r>", line: 1, column: 10},
		{name: "skipped attribute value", input: "<r a='&amp'/>", config: Config{SkipOrdinaryAttrValues: true}, line: 1, column: 11},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			config := tt.config
			config.Limits.MaxTokenBytes = 1024
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(tt.input), config); err != nil {
				t.Fatal(err)
			}
			err := drainReader(&reader)
			if err == nil {
				t.Fatal("reader accepted a reference without its ';'")
			}
			if limit, ok := LimitOf(err); ok {
				t.Errorf("LimitOf(%v) = %v; want a syntax error", err, limit)
			}
			if feature, ok := UnsupportedFeatureOf(err); ok {
				t.Errorf("UnsupportedFeatureOf(%v) = %v; want a syntax error", err, feature)
			}
			if line, column := reader.ErrorPos(err); line != tt.line || column != tt.column {
				t.Errorf("ErrorPos(%v) = %d:%d, want %d:%d", err, line, column, tt.line, tt.column)
			}
		})
	}
}

func TestReferenceBodiesOfNameCharactersReachTheirSemicolon(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		body        string
		unsupported bool
	}{
		{body: "nbsp", unsupported: true},
		{body: "café", unsupported: true},
		{body: "a.b-c_d", unsupported: true},
	} {
		text, err := referenceInText(tt.body)
		if err == nil {
			t.Errorf("reference %q decoded to %q; want an error", tt.body, text)
			continue
		}
		if _, ok := UnsupportedFeatureOf(err); ok != tt.unsupported {
			t.Errorf("reference %q: UnsupportedFeatureOf(%v) = %t, want %t", tt.body, err, ok, tt.unsupported)
		}
	}
}

func TestReferenceFailsAtTheFirstByteItsStateRejects(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		input  string
		column int64
		want   error
	}{
		{input: "<r>& ;</r>", column: 5, want: errInvalidCharacterEntity},
		{input: "<r>&1;</r>", column: 5, want: errInvalidCharacterEntity},
		{input: "<r>&:a;</r>", column: 5, want: errInvalidCharacterEntity},
		{input: "<r>&a:b;</r>", column: 6, want: errInvalidCharacterEntity},
		{input: "<r>&#y;</r>", column: 6, want: errInvalidCharacterEntity},
		{input: "<r>&#X41;</r>", column: 6, want: errInvalidCharacterEntity},
		{input: "<r>&#x;</r>", column: 7, want: errInvalidCharacterEntity},
		{input: "<r>&#xG;</r>", column: 7, want: errInvalidCharacterEntity},
		{input: "<r>&#4a;</r>", column: 7, want: errUnterminatedReference},
		{input: "<r>&#x4G;</r>", column: 8, want: errUnterminatedReference},
		{input: "<r>&#x110000;</r>", column: 12, want: errInvalidCharacterEntity},
		{input: "<r>&#1114112;</r>", column: 12, want: errInvalidCharacterEntity},
		{input: "<r>&#0;</r>", column: 7, want: errInvalidCharacterEntity},
		{input: "<r a='&#x1F;'/>", column: 12, want: errInvalidCharacterEntity},
		{input: "<r a='&a-b c;'/>", column: 11, want: errUnterminatedReference},
	} {
		t.Run(tt.input, func(t *testing.T) {
			t.Parallel()
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(tt.input), Config{}); err != nil {
				t.Fatal(err)
			}
			err := drainReader(&reader)
			if !errors.Is(err, tt.want) {
				t.Fatalf("drain() = %v, want %v", err, tt.want)
			}
			if line, column := reader.ErrorPos(err); line != 1 || column != tt.column {
				t.Errorf("ErrorPos(%v) = %d:%d, want 1:%d", err, line, column, tt.column)
			}
		})
	}
}
