package xmlstream

import (
	"encoding/xml"
	"errors"
)

// TokenKind identifies the parser token variant.
type TokenKind uint8

const (
	// KindStart is a start-element token.
	KindStart TokenKind = iota
	// KindEnd is an end-element token.
	KindEnd
	// KindCharData is a character-data token.
	KindCharData
	// KindComment is an XML comment token.
	KindComment
	// KindPI is a processing-instruction token.
	KindPI
)

// Token is one borrowed parser token. Consumers must treat the token and its
// fields as read-only. The token and its byte slices are valid until the next
// Reader.Next, Reader.Reset or Reader.Detach. Borrowed slices have capacity
// equal to their length, keeping unrelated input outside the view.
type Token struct {
	end   endElement
	Start StartElement
	// Data is character data. A comment or processing instruction token
	// carries only its kind, position and source span.
	Data []byte
	// StartOffset and EndOffset delimit the token's source bytes in the
	// parser input: the bytes from StartOffset up to, not including,
	// EndOffset. The end token of an empty element spans the element's tag.
	StartOffset int64
	EndOffset   int64
	// Line and Column locate the token's first byte, both starting at 1;
	// Column counts bytes. The end token of an empty element has no bytes of
	// its own and is located at the element's closing '>'.
	Line     int64
	Column   int64
	Kind     TokenKind
	textKind characterDataKind
}

// IsCDATA reports whether t is character data from a CDATA section.
func (t *Token) IsCDATA() bool {
	return t.textKind == characterDataCDATA
}

// begin retires only the previous active payload. t must be zero or a produced
// token with zero inactive fields. Clear headers, never their borrowed backing:
// a publisher may already have prepared its next payload in that same storage.
func (t *Token) begin(kind TokenKind, line, column int64) {
	switch t.Kind {
	case KindStart:
		t.Start = StartElement{}
	case KindEnd:
		t.end = endElement{}
	case KindCharData:
		t.Data = nil
		t.textKind = characterDataInvalid
	case KindPI, KindComment:
	}
	t.StartOffset = 0
	t.EndOffset = 0
	t.Kind = kind
	t.Line = line
	t.Column = column
}

// characterDataKind preserves the lexical origin needed to distinguish legal
// document whitespace from decoded references and CDATA sections.
type characterDataKind uint8

const (
	// characterDataInvalid is not a character-data source.
	characterDataInvalid characterDataKind = iota
	// characterDataText contains only literal XML character data.
	characterDataText
	// characterDataReference contains at least one decoded entity or character reference.
	characterDataReference
	// characterDataCDATA comes from a CDATA section.
	characterDataCDATA
)

// StartElement is a parsed XML start element.
type StartElement struct {
	// Name is the expanded element name. An empty Space means no namespace.
	Name xml.Name
	Attr []Attr
}

// endElement is a parsed XML end element.
type endElement struct {
	// name.Space is the lexical namespace prefix.
	name xml.Name
}

// Attr is a parsed attribute. Its value is backed by raw parser storage that
// is valid only through the current token; read it with Reader.AttrValue,
// which returns an owned string.
type Attr struct {
	// Name is expanded. Declarations use the XMLNS namespace URI and
	// the declared prefix as Local, or "xmlns" for the default namespace.
	Name  xml.Name
	value string
	// rawStart and rawEnd bound the decoded value in the tokenizer's
	// attribute value buffer; they are equal for an empty value and for an
	// attribute the tokenizer did not produce. A value the tokenizer skipped
	// has the bounds of skippedAttrValue, so the record holds no flag for it
	// and stays 64 bytes with both symbols.
	rawStart uint32
	rawEnd   uint32
	// namespaceSymbol is zero until the start tag is admitted.
	namespaceSymbol uint32
	localSymbol     uint32
}

// Symbols returns the namespace and local symbols of a, an attribute of the
// admitted element, zero where the reader holds no symbol. The reader holds
// no namespace symbol for a namespace declaration.
func (a *Attr) Symbols() (namespace, local uint32) {
	return a.namespaceSymbol, a.localSymbol
}

// attrValue returns the owned value, materializing it from raw, the
// tokenizer's attribute value buffer, through cache on first use.
func (a *Attr) attrValue(cache *cache, raw []byte) (string, error) {
	if a.rawStart > a.rawEnd {
		return "", misuseError(errAttrValueSkipped, 0, 0)
	}
	if a.value == "" && a.rawStart != a.rawEnd {
		a.value = cache.intern(raw[a.rawStart:a.rawEnd])
	}
	return a.value, nil
}

// errAttrValueSkipped reports a read of an attribute value the reader did not
// retain because Config.SkipOrdinaryAttrValues was set. The consumer chose the
// configuration, so the read is misuse.
var errAttrValueSkipped = errors.New("attribute value skipped by reader configuration")

// skippedAttrValue returns the bounds of a value the tokenizer skipped:
// rawStart past rawEnd, which no value in the buffer has.
func skippedAttrValue() (rawStart, rawEnd uint32) { return 1, 0 }
