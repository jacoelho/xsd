package xmlstream_test

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing/iotest"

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
			fmt.Println(err)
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

func ExampleError() {
	check := func(input io.Reader) error {
		var reader xmlstream.Reader
		defer reader.Detach()
		if err := reader.Reset(input, xmlstream.Config{Limits: xmlstream.Limits{MaxDepth: 2}}); err != nil {
			return fmt.Errorf("check document: %w", err)
		}
		for {
			_, err := reader.Next()
			if xmlstream.IsEOF(err) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("check document: %w", err)
			}
		}
	}
	describe := func(err error) string {
		if limit, ok := xmlstream.LimitOf(err); ok && limit == xmlstream.LimitDepth {
			return "nested too deeply"
		}
		if feature, ok := xmlstream.UnsupportedFeatureOf(err); ok && feature == xmlstream.UnsupportedDTD {
			return "has a DTD"
		}
		if xmlstream.IsInputFailure(err) {
			return "could not be read"
		}
		if failure, ok := xmlstream.DocumentFailureOf(err); ok && failure == xmlstream.DocumentNoRoot {
			return "is empty"
		}
		return "is not well-formed"
	}
	for _, input := range []io.Reader{
		strings.NewReader("<a><b><c/></b></a>"),
		strings.NewReader("<!DOCTYPE a><a/>"),
		strings.NewReader(""),
		strings.NewReader("<a>\n  <p:b/>\n</a>"),
		iotest.ErrReader(errors.New("connection reset")),
	} {
		err := check(input)
		if failure, ok := errors.AsType[*xmlstream.Error](err); ok {
			fmt.Printf("%d:%d: %s: %v\n", failure.Line, failure.Column, describe(err), failure)
		}
	}
	// Output:
	// 1:7: nested too deeply: XML nesting depth limit exceeded
	// 1:1: has a DTD: DTD declarations are not supported
	// 1:1: is empty: XML document has no root element
	// 2:3: is not well-formed: unbound namespace prefix "p"
	// 1:1: could not be read: connection reset
}
