package xmlstream_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/pkg/xmlstream"
)

func TestBorrowedSlicesExcludeAdjacentInput(t *testing.T) {
	var r xmlstream.Reader
	defer r.Detach()
	for _, text := range []string{"literal", "x&amp;y", "a\r\nb", "<![CDATA[text]]>"} {
		input := `<r a="one" b="two">` + text + `<next/></r>`
		if err := r.Reset(strings.NewReader(input), xmlstream.Config{}); err != nil {
			t.Fatal(err)
		}
		start, err := r.Next()
		if err != nil {
			t.Fatal(err)
		}
		attrs := start.Start.Attr
		if len(attrs) != 2 || cap(attrs) != len(attrs) {
			t.Fatalf("attributes len=%d cap=%d", len(attrs), cap(attrs))
		}
		value, ok := r.AttrRawValue(&attrs[0])
		if !ok || string(value) != "one" || cap(value) != len(value) {
			t.Fatalf("attribute value %q cap=%d", value, cap(value))
		}
		token, err := r.Next()
		if err != nil {
			t.Fatal(err)
		}
		if len(token.Data) == 0 || cap(token.Data) != len(token.Data) {
			t.Fatalf("text %q len=%d cap=%d", text, len(token.Data), cap(token.Data))
		}
	}
}
