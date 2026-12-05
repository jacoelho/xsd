package xmlstream

import (
	"encoding/xml"
	"fmt"
	"math"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
)

func (p *parser) readStartElement(first byte) (xml.Name, bool, error) {
	name, err := p.readName(first)
	if err != nil {
		return xml.Name{}, false, err
	}
	p.startSymbol = p.nameSymbol
	p.attrValueBuf = p.attrValueBuf[:0]
	for {
		b, err := p.readStartTagByte()
		if err != nil {
			return xml.Name{}, false, err
		}
		switch b {
		case '>':
			return name, false, nil
		case '/':
			return p.completeEmptyElement(name)
		default:
			if err := p.readStartAttribute(b); err != nil {
				return xml.Name{}, false, err
			}
		}
	}
}

// readStartTagByte returns the next byte of a start tag that is not
// whitespace, rejecting an attribute that no whitespace separates from what
// precedes it.
func (p *parser) readStartTagByte() (byte, error) {
	b, hadSpace, err := p.readPastSpace()
	if err == nil && !hadSpace && b != '>' && b != '/' {
		return 0, fmt.Errorf("expected whitespace before attribute")
	}
	return b, err
}

func (p *parser) completeEmptyElement(name xml.Name) (xml.Name, bool, error) {
	next, err := p.br.readByte()
	if err != nil {
		return xml.Name{}, false, streamSyntaxError("unexpected EOF in empty element tag", err)
	}
	if next != '>' {
		return xml.Name{}, false, fmt.Errorf("expected > after / in empty element tag")
	}
	return name, true, nil
}

func (p *parser) readStartAttribute(first byte) error {
	name, err := p.readName(first)
	if err != nil {
		return err
	}
	symbol := p.nameSymbol
	if len(p.attrs) >= p.maxAttrs {
		return p.attributeBoundError()
	}
	quote, err := p.readAttributeQuote()
	if err != nil {
		return err
	}
	if p.skipOrdinaryAttrValues && !isLexicalNamespaceName(name) && !IsLexicalXMLSpaceName(name) {
		if skipErr := p.readAttributeValue(quote, nil); skipErr != nil {
			return skipErr
		}
		rawStart, rawEnd := skippedAttrValue()
		p.attrs = append(p.attrs, Attr{Name: name, localSymbol: symbol, rawStart: rawStart, rawEnd: rawEnd})
		return nil
	}
	start := len(p.attrValueBuf)
	if err = p.readAttributeValue(quote, &p.attrValueBuf); err != nil {
		return err
	}
	end := len(p.attrValueBuf)
	if uint64(end) > math.MaxUint32 {
		return errXMLTokenLimit
	}
	p.attrs = append(p.attrs, Attr{
		Name:        name,
		localSymbol: symbol,
		rawStart:    uint32(start), //nolint:gosec // start is at most end, which the guard above bounds.
		rawEnd:      uint32(end),
	})
	return nil
}

func (p *parser) attributeBoundError() error {
	if p.tokenBoundsAttrs {
		return errXMLTokenLimit
	}
	return errXMLAttributeLimit
}

func (p *parser) readAttributeQuote() (byte, error) {
	b, _, err := p.readPastSpace()
	if err != nil {
		return 0, err
	}
	if b != '=' {
		return 0, fmt.Errorf("expected = after attribute name")
	}
	b, _, err = p.readPastSpace()
	if err != nil {
		return 0, err
	}
	if b != '"' && b != '\'' {
		return 0, fmt.Errorf("attribute value must be quoted")
	}
	return b, nil
}

func (p *parser) readPastSpace() (byte, bool, error) {
	hadSpace := false
	for {
		b, err := p.br.readByte()
		if err != nil {
			return 0, hadSpace, streamSyntaxError("unexpected EOF in XML tag", err)
		}
		if !lex.IsXMLWhitespaceByte(b) {
			return b, hadSpace, nil
		}
		hadSpace = true
	}
}

// readAttributeValue appends the decoded value to dst, or only validates it
// when dst is nil.
func (p *parser) readAttributeValue(quote byte, dst *[]byte) error {
	for done := false; !done; {
		progressed, err := p.appendBufferedAttributeValue(quote, dst)
		if err != nil {
			return err
		}
		if progressed {
			continue
		}
		done, err = p.readAttributeValueByte(quote, dst)
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *parser) appendBufferedAttributeValue(quote byte, dst *[]byte) (bool, error) {
	chunk, err := p.br.buffered()
	if IsEOF(err) {
		return false, streamSyntaxError("unexpected EOF in attribute value", err)
	}
	if err != nil {
		return false, err
	}
	n := attributeValueChunkLen(chunk, quote)
	if n == 0 {
		return false, nil
	}
	if err := p.appendTokenBytes(dst, chunk[:n]); err != nil {
		return false, err
	}
	p.br.consumeBuffered(n)
	return true, nil
}

func (p *parser) readAttributeValueByte(quote byte, dst *[]byte) (bool, error) {
	b, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF in attribute value", err)
	}
	switch b {
	case quote:
		return true, nil
	case '<':
		return false, fmt.Errorf("attribute value cannot contain <")
	case '\r':
		return false, p.appendNormalizedAttributeSpace(dst)
	case '\n', '\t':
		return false, p.appendTokenByte(dst, ' ')
	case '&':
		return false, p.readEntity(dst)
	default:
		return false, p.appendXMLRune(dst, b)
	}
}

func (p *parser) appendNormalizedAttributeSpace(dst *[]byte) error {
	if err := p.consumeLineFeed(); err != nil {
		return err
	}
	return p.appendTokenByte(dst, ' ')
}

func attributeValueChunkLen(chunk []byte, quote byte) int {
	for i, b := range chunk {
		if b >= utf8.RuneSelf || b < 0x20 || b == quote || b == '<' || b == '&' {
			return i
		}
	}
	return len(chunk)
}

// IsLexicalXMLSpaceName reports whether name is the lexical xml:space
// attribute. The parser retains its value even when ordinary values are
// skipped; the check is valid before namespace expansion.
func IsLexicalXMLSpaceName(name xml.Name) bool {
	return name.Space == vocab.XMLPrefix && name.Local == vocab.XMLAttrSpace
}

func (p *parser) readEndElement() (endElement, error) {
	b, err := p.br.readByte()
	if err != nil {
		return endElement{}, streamSyntaxError("unexpected EOF after </", err)
	}
	if lex.IsXMLWhitespaceByte(b) {
		return endElement{}, fmt.Errorf("unexpected whitespace after </")
	}
	name, ok, err := p.readExpectedEndName(b)
	if !ok {
		name, err = p.readName(b)
	}
	if err != nil {
		return endElement{}, err
	}
	b, _, err = p.readPastSpace()
	if err != nil {
		return endElement{}, err
	}
	if b != '>' {
		return endElement{}, fmt.Errorf("expected > after end element name")
	}
	return endElement{name: name}, nil
}

// readExpectedEndName admits an end-tag name that spells expectedEnd and ends
// inside the read window, returning the expected strings without interning.
// It charges token bytes in readWindowName's order, so limits keep their
// precedence. ok is false, with nothing charged or consumed, whenever the name
// differs or may continue past the window; readName then decides.
func (p *parser) readExpectedEndName(first byte) (name xml.Name, ok bool, err error) {
	expected := p.expectedEnd
	if expected.local == "" {
		return xml.Name{}, false, nil
	}
	b := &p.br
	off := b.off
	window := b.buf[off:b.end]
	n, matched := expectedNameLen(first, window, expected)
	if !matched || off == 0 || b.buf[off-1] != first {
		return xml.Name{}, false, nil
	}
	if err = p.chargeTokenBytes(1); err != nil {
		return xml.Name{}, true, err
	}
	if n > 0 {
		if err = p.chargeTokenBytes(n); err != nil {
			return xml.Name{}, true, err
		}
		b.consumeBuffered(n)
	}
	return xml.Name{Space: expected.prefix, Local: expected.local}, true, nil
}

// expectedNameLen reports whether first followed by window spells expected
// and is then terminated inside window, and returns the bytes after first.
func expectedNameLen(first byte, window []byte, expected lexicalName) (int, bool) {
	head, tail := expected.local, ""
	if expected.prefix != "" {
		head, tail = expected.prefix, expected.local
	}
	if first != head[0] {
		return 0, false
	}
	rest, ok := trimSpelling(window, head[1:])
	if ok && tail != "" {
		if rest, ok = trimSpelling(rest, ":"); ok {
			rest, ok = trimSpelling(rest, tail)
		}
	}
	if !ok || len(rest) == 0 || nameByteClasses[rest[0]]&nameByteTerminator == 0 {
		return 0, false
	}
	return len(window) - len(rest), true
}

func trimSpelling(b []byte, s string) ([]byte, bool) {
	if len(b) < len(s) || string(b[:len(s)]) != s {
		return nil, false
	}
	return b[len(s):], true
}
