package xmlstream_test

import (
	"fmt"
	"strings"

	"github.com/jacoelho/xsd/pkg/xmlstream"
)

func ExampleReader() {
	const document = `<items xmlns="urn:shop"><item id="42">tea &amp; coffee</item></items>`
	var reader xmlstream.Reader
	defer reader.Detach()
	config := xmlstream.Config{Limits: xmlstream.Limits{
		MaxInputBytes: 1 << 20, MaxTokenBytes: 64 << 10, MaxAttrs: 32, MaxDepth: 32,
	}}
	if err := reader.Reset(strings.NewReader(document), config); err != nil {
		fmt.Println(err)
		return
	}
	for {
		tok, err := reader.Next()
		if xmlstream.IsEOF(err) {
			break
		}
		if err != nil {
			line, column := reader.ErrorPos(err)
			fmt.Printf("%d:%d %v\n", line, column, err)
			return
		}
		switch tok.Kind {
		case xmlstream.KindStart:
			fmt.Println(tok.Start.Name.Space, tok.Start.Name.Local)
		case xmlstream.KindCharData:
			fmt.Print(string(tok.Data))
		case xmlstream.KindEnd, xmlstream.KindComment, xmlstream.KindPI:
		}
	}
	// Output:
	// urn:shop items
	// urn:shop item
	// tea & coffee
}
