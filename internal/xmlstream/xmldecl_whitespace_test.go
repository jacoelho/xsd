package xmlstream

import (
	"errors"
	"strings"
	"testing"
)

// XML 1.0 [3] and [23]-[25]: S is one or more of space, tab, carriage return
// and line feed, and may stand before each pseudo-attribute, around each '='
// and before the closing "?>".
func TestXMLDeclarationAdmitsEachXMLWhitespaceCharacter(t *testing.T) {
	t.Parallel()
	for _, form := range []string{
		`<?xml_version="1.0"?><r/>`,
		`<?xml version_="1.0"?><r/>`,
		`<?xml version=_"1.0"?><r/>`,
		`<?xml version="1.0"_?><r/>`,
		`<?xml version="1.0"_encoding="UTF-8"?><r/>`,
		`<?xml version="1.0" encoding_=_"UTF-8"_standalone_=_"yes"_?><r/>`,
	} {
		for _, space := range []string{" ", "\t", "\r", "\n", "\r\n \t"} {
			document := strings.ReplaceAll(form, "_", space)
			if err := readDocument(document); err != nil {
				t.Errorf("readDocument(%q) error = %v, want accepted", document, err)
			}
		}
	}
}

func TestXMLDeclarationRejectsNoBreakSpaceAsWhitespace(t *testing.T) {
	t.Parallel()
	for _, form := range []string{
		`<?xml version_="1.0"?><r/>`,
		`<?xml version=_"1.0"?><r/>`,
		`<?xml version="1.0"_?><r/>`,
		`<?xml version="1.0"_encoding="UTF-8"?><r/>`,
		`<?xml version="1.0" encoding_="UTF-8"?><r/>`,
	} {
		document := strings.ReplaceAll(form, "_", "\u00a0")
		var xmlErr *boundaryError
		if err := readDocument(document); !errors.As(err, &xmlErr) || classOf(xmlErr) != failureDocument {
			t.Errorf("readDocument(%q) error = %v, want syntax error", document, err)
		}
	}
}
