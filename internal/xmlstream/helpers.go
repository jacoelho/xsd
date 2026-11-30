// Package xmlstream owns XML 1.0 tokenization, namespace admission, and
// bounded document topology.
package xmlstream

import (
	"bytes"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
)

const (
	xmlPrefix    = vocab.XMLPrefix
	xmlVersion10 = vocab.XMLVersion10

	maxRetainedSliceCap  = 4096
	maxRetainedBufferCap = 1 << 20
)

func resetRetainedSlice[T any](s []T) []T {
	if cap(s) > maxRetainedSliceCap {
		return nil
	}
	clear(s)
	return s[:0]
}

func resetRetainedBytes(s []byte) []byte {
	if cap(s) > maxRetainedBufferCap {
		return nil
	}
	return s[:0]
}

func trimLeftXMLWhitespace(b []byte) []byte {
	for len(b) > 0 && lex.IsXMLWhitespaceByte(b[0]) {
		b = b[1:]
	}
	return b
}

func stringBytesEqual(s string, b []byte) bool {
	return s == string(b)
}

// isDOCTYPEDeclaration reports whether b is a DOCTYPE declaration body.
func isDOCTYPEDeclaration(b []byte) bool {
	if len(b) <= len(doctypeDirective) {
		return false
	}
	return bytes.HasPrefix(b, doctypeDirective) && lex.IsXMLWhitespaceByte(b[len(doctypeDirective)])
}
