package xmlstream

import (
	"errors"
	"strings"
	"testing"
)

// A malformed qualified name is reported at the first byte it cannot hold: a
// second colon, a byte after a colon that cannot start a name, or the
// delimiter after a trailing colon; or after the whole name when only its
// non-ASCII characters decide. Columns are byte-based, regardless of how the
// input is split into reads.
func TestQualifiedNameErrorPosition(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		input  string
		line   int64
		column int64
	}{
		{name: "start_two_colons", input: `<a:b:c/>`, line: 1, column: 5},
		{name: "start_digit", input: `<1a/>`, line: 1, column: 2},
		{name: "start_quote", input: `<ab"/>`, line: 1, column: 4},
		{name: "after_lf", input: "<r>\n<a:b:c/></r>", line: 2, column: 5},
		{name: "after_crlf", input: "<r>\r\n<a:b:c/></r>", line: 2, column: 5},
		{name: "after_cr", input: "<r>\r<a:b:c/></r>", line: 2, column: 5},
		{name: "after_two_crlf", input: "<r>\r\n\r\n<1a/></r>", line: 3, column: 2},
		{name: "after_two_byte_rune", input: `<r>é<a:b:c/></r>`, line: 1, column: 10},
		{name: "after_four_byte_rune", input: `<r>😀<a:b:c/></r>`, line: 1, column: 12},
		{name: "non_ascii_prefix", input: `<r><π:1/></r>`, line: 1, column: 8},
		{name: "end_two_colons", input: `<r></a:b:c></r>`, line: 1, column: 9},
		{name: "end_digit", input: `<r></1a></r>`, line: 1, column: 6},
		{name: "end_at_sign", input: `<r></r@></r>`, line: 1, column: 7},
		{name: "end_non_ascii_prefix", input: `<r></π:1></r>`, line: 1, column: 9},
		{name: "attr_two_colons", input: `<r a:b:c="v"/>`, line: 1, column: 7},
		{name: "attr_digit", input: `<r 1a="v"/>`, line: 1, column: 4},
		{name: "attr_at_sign", input: `<r a@b="v"/>`, line: 1, column: 5},
		{name: "attr_after_crlf", input: "<r\r\n  a:b:c='v'/>", line: 2, column: 6},
		{name: "after_bom", input: "\ufeff<1a/>", line: 1, column: 2},
		{name: "after_bom_and_lf", input: "\ufeff<r>\n<1a/></r>", line: 2, column: 2},
		{name: "after_bom_on_first_line", input: "\ufeff<r><a:b:c/></r>", line: 1, column: 8},
		{name: "attr_after_mixed_space", input: "<r \t\r\n\t a:b:c='v'/>", line: 2, column: 6},
		{name: "after_end_tag_mixed_space", input: "<r><a></a \t\r\n\t ><1a/></r>", line: 2, column: 5},
		{name: "attr_two_colons_after_cr_lf", input: "<r\r\n\n\r a:b:c='v'/>", line: 4, column: 5},
		{name: "attr_after_two_byte_rune", input: `<r é='1' a:b:c='v'/>`, line: 1, column: 14},
		{name: "long_name", input: `<r>pad<abcdef:ghi:jkl/></r>`, line: 1, column: 18},
		{name: "trailing_colon", input: `<r>pad<abcdefghijkl:/></r>`, line: 1, column: 21},
		{name: "colon_before_lf", input: "<r>pad<ab:\n/></r>", line: 2, column: 0},
		{name: "colon_before_crlf", input: "<r>pad<ab:\r\n/></r>", line: 2, column: 0},
		{name: "attr_colon_before_tab", input: "<r a:\t='v'/>", line: 1, column: 6},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			for _, rc := range []readerCase{wholeInput, oneByteInput, chunkedInput(2), scratchInput} {
				_, err := recordReader(rc.open(test.input), Config{}, 0)
				xerr, ok := errors.AsType[*boundaryError](err)
				if !ok || classOf(xerr) != failureDocument || !strings.Contains(err.Error(), "invalid XML qualified name") {
					t.Fatalf("%s: error = %v, want qualified-name syntax error", rc.name, err)
				}
				if xerr.line != test.line || xerr.column != test.column {
					t.Fatalf("%s: position = %d:%d, want %d:%d", rc.name, xerr.line, xerr.column, test.line, test.column)
				}
			}
		})
	}
}
