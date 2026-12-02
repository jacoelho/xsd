package xmlstream

import (
	"encoding/xml"
	"errors"
)

// StartElement is a parsed XML start element.
type StartElement struct {
	// name.Space is the lexical namespace prefix.
	name xml.Name
	Attr []Attr
}

// endElement is a parsed XML end element.
type endElement struct {
	// name.Space is the lexical namespace prefix.
	name xml.Name
}

// errAttrValueSkipped reports a read of an attribute value the reader did not
// retain because Config.SkipOrdinaryAttrValues was set. The consumer chose the
// configuration, so the read is misuse.
var errAttrValueSkipped error = &boundaryError{misuse: true, cause: errors.New("attribute value skipped by reader configuration")}

// Attr is a parsed attribute. Its value is backed by raw parser storage that
// is valid only through the current token; read it with Reader.AttrValue,
// which returns an owned string.
type Attr struct {
	// Name is lexical before Reader.Start and expanded after successful
	// namespace admission. Namespace declarations use the XMLNS namespace URI
	// in the expanded form.
	Name  xml.Name
	value string
	// rawStart and rawEnd bound the decoded value in the tokenizer's
	// attribute value buffer; they are equal for an empty or skipped value
	// and for an attribute the tokenizer did not produce.
	rawStart    uint32
	rawEnd      uint32
	localSymbol uint32
	skipped     bool
}

// attrValue returns the owned value, materializing it from raw, the
// tokenizer's attribute value buffer, through cache on first use.
func (a *Attr) attrValue(cache *cache, raw []byte) (string, error) {
	if a.skipped {
		return "", errAttrValueSkipped
	}
	if a.value == "" && a.rawStart != a.rawEnd {
		a.value = cache.Intern(raw[a.rawStart:a.rawEnd])
	}
	return a.value, nil
}
