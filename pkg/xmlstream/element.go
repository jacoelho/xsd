package xmlstream

import (
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"math"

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
	if p.br.off < p.br.end && p.br.buf[p.br.off] == '>' {
		p.br.consumeBuffered(1)
		return '>', nil
	}
	b, hadSpace, err := p.readPastSpace()
	if err == nil && !hadSpace && b != '>' && b != '/' {
		return 0, fmt.Errorf("expected whitespace before attribute")
	}
	return b, err
}

func (p *parser) completeEmptyElement(name xml.Name) (xml.Name, bool, error) {
	var err error
	next, ok := p.br.take()
	if !ok {
		next, err = p.br.readByte()
	}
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
	if p.skipOrdinaryAttrValues && !isLexicalNamespaceName(name) && !isLexicalXMLSpaceName(name) {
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
	window := p.br.buf[p.br.off:p.br.end]
	if len(window) >= 2 && window[0] == '=' && (window[1] == '"' || window[1] == '\'') {
		p.br.consumeBuffered(2)
		return window[1], nil
	}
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
		var err error
		b, ok := p.br.take()
		if !ok {
			b, err = p.br.readByte()
		}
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
	for {
		chunk, err := p.br.buffered()
		if err != nil {
			return streamSyntaxError("unexpected EOF in attribute value", err)
		}
		n := printableRun(chunk, quote, '<', '&')
		if err := p.appendTokenBytes(dst, chunk[:n]); err != nil {
			return err
		}
		p.br.consumeBuffered(n)
		switch {
		case n == len(chunk):
			continue
		case chunk[n] == quote:
			p.br.consumeBuffered(1)
			return nil
		default:
			if err := p.readAttributeValueByte(dst); err != nil {
				return err
			}
		}
	}
}

func (p *parser) readAttributeValueByte(dst *[]byte) error {
	b, err := p.br.readByte()
	if err != nil {
		return err
	}
	switch b {
	case '<':
		return fmt.Errorf("attribute value cannot contain <")
	case '\r':
		return p.appendNormalizedAttributeSpace(dst)
	case '\n', '\t':
		return p.appendTokenByte(dst, ' ')
	case '&':
		return p.readEntity(dst)
	default:
		return p.appendXMLRune(dst, b)
	}
}

func (p *parser) appendNormalizedAttributeSpace(dst *[]byte) error {
	if err := p.consumeLineFeed(); err != nil {
		return err
	}
	return p.appendTokenByte(dst, ' ')
}

// isLexicalXMLSpaceName reports whether name is the lexical xml:space
// attribute. The parser retains its value even when ordinary values are
// skipped; the check is valid before namespace expansion.
func isLexicalXMLSpaceName(name xml.Name) bool {
	return name.Space == vocab.XMLPrefix && name.Local == vocab.XMLAttrSpace
}

func (p *parser) readEndElement(expected *lexicalName) (endElement, error) {
	if expected != nil {
		window := p.br.buf[p.br.off:p.br.end]
		if n := expectedNameLen(window, expected); n != 0 {
			p.endMatched = true
			// The start tag already admitted this spelling under the same
			// token limit, and an end tag retains only its name.
			name := xml.Name{Space: expected.prefix, Local: expected.local}
			if window[n] == '>' {
				p.br.consumeBuffered(n + 1)
				return endElement{name: name}, nil
			}
			p.br.consumeBuffered(n)
			return p.finishEndElement(name)
		}
	}
	var err error
	b, ok := p.br.take()
	if !ok {
		b, err = p.br.readByte()
	}
	if err != nil {
		return endElement{}, streamSyntaxError("unexpected EOF after </", err)
	}
	if lex.IsXMLWhitespaceByte(b) {
		return endElement{}, fmt.Errorf("unexpected whitespace after </")
	}
	name, err := p.readName(b)
	if err != nil {
		return endElement{}, err
	}
	return p.finishEndElement(name)
}

func (p *parser) finishEndElement(name xml.Name) (endElement, error) {
	b, _, err := p.readPastSpace()
	if err != nil {
		return endElement{}, err
	}
	if b != '>' {
		return endElement{}, fmt.Errorf("expected > after end element name")
	}
	return endElement{name: name}, nil
}

func expectedNameLen(window []byte, expected *lexicalName) int {
	rest := window
	if expected.prefix != "" {
		var ok bool
		rest, ok = trimSpelling(rest, expected.prefix)
		if !ok || len(rest) == 0 || rest[0] != ':' {
			return 0
		}
		rest = rest[1:]
	}
	rest, ok := trimSpelling(rest, expected.local)
	if !ok || len(rest) == 0 || nameByteClasses[rest[0]]&nameByteDelimiter == 0 {
		return 0
	}
	return len(window) - len(rest)
}

func trimSpelling(b []byte, s string) ([]byte, bool) {
	n := len(s)
	if len(b) < n {
		return nil, false
	}
	var same bool
	switch {
	case n > 16:
		same = string(b[:n]) == s
	case n >= 8:
		same = binary.LittleEndian.Uint64(b) == stringWord(s) &&
			binary.LittleEndian.Uint64(b[n-8:]) == stringWord(s[n-8:])
	case n >= 4:
		same = binary.LittleEndian.Uint32(b) == stringHalfWord(s) &&
			binary.LittleEndian.Uint32(b[n-4:]) == stringHalfWord(s[n-4:])
	default:
		same = b[0] == s[0] && b[n/2] == s[n/2] && b[n-1] == s[n-1]
	}
	return b[n:], same
}

// stringWord returns the first eight bytes of s in little-endian order.
func stringWord(s string) uint64 {
	_ = s[7]
	return uint64(s[0]) | uint64(s[1])<<8 | uint64(s[2])<<16 | uint64(s[3])<<24 |
		uint64(s[4])<<32 | uint64(s[5])<<40 | uint64(s[6])<<48 | uint64(s[7])<<56
}

// stringHalfWord returns the first four bytes of s in little-endian order.
func stringHalfWord(s string) uint32 {
	_ = s[3]
	return uint32(s[0]) | uint32(s[1])<<8 | uint32(s[2])<<16 | uint32(s[3])<<24
}
