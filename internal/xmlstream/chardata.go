package xmlstream

import (
	"encoding/binary"
	"errors"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
)

//nolint:funlen,gocognit // One loop owns byte consumption, delimiter state, and token position.
func (p *parser) readCharData(dst *Token, first byte, line, col int) error {
	p.textBuf = p.textBuf[:0]
	cdataEnd := 0
	kind := characterDataText
	borrowFirst := isBorrowedASCIITextByte(first)
	switch first {
	case '&':
		borrowFirst = false
		if err := p.readCharDataReference(kind, line, col); err != nil {
			return err
		}
		kind = characterDataReference
	case '\r':
		borrowFirst = false
		if err := p.consumeLineFeed(); err != nil {
			return err
		}
		if err := p.appendTokenByte(&p.textBuf, '\n'); err != nil {
			return err
		}
	default:
		cdataEnd = advanceCDataEnd(cdataEnd, first)
		if cdataEnd == len(cdataEndTerm) {
			return errCDATAEndInCharData
		}
		if !borrowFirst {
			if err := p.appendXMLRune(&p.textBuf, first); err != nil {
				return err
			}
		}
	}
	for {
		chunk, err := p.br.buffered()
		if IsEOF(err) {
			if borrowFirst {
				if appendErr := p.appendTokenByte(&p.textBuf, first); appendErr != nil {
					return appendErr
				}
			}
			dst.begin(KindCharData, line, col)
			dst.textKind = kind
			dst.Data = p.textBuf
			return nil
		}
		if err != nil {
			return err
		}
		n, nextCDataEnd := scanCharDataChunk(chunk, cdataEnd)
		if borrowFirst {
			handled, borrowErr := p.borrowCharData(dst, chunk, n, line, col)
			if handled {
				return borrowErr
			}
			if appendErr := p.appendXMLRune(&p.textBuf, first); appendErr != nil {
				return appendErr
			}
			borrowFirst = false
		}
		if n > 0 {
			if appendErr := p.appendTokenBytes(&p.textBuf, chunk[:n]); appendErr != nil {
				return appendErr
			}
			p.br.consumeBuffered(n)
			cdataEnd = nextCDataEnd
			continue
		}
		if len(chunk) > 0 && chunk[0] == '\n' {
			n := 1
			for n < len(chunk) && chunk[n] == '\n' {
				n++
			}
			if appendErr := p.appendTokenBytes(&p.textBuf, chunk[:n]); appendErr != nil {
				return appendErr
			}
			p.br.consumeBufferedLF(n)
			cdataEnd = 0
			continue
		}
		b, err := p.br.peekByte()
		if err != nil {
			return err
		}
		if b == '<' {
			dst.begin(KindCharData, line, col)
			dst.textKind = kind
			dst.Data = p.textBuf
			return nil
		}
		b, err = p.br.readByte()
		if err != nil {
			return err
		}
		if b == '\r' {
			if err = p.consumeLineFeed(); err != nil {
				return err
			}
			if err = p.appendTokenByte(&p.textBuf, '\n'); err != nil {
				return err
			}
			cdataEnd = 0
			continue
		}
		if b == '&' {
			if err = p.readCharDataReference(kind, line, col); err != nil {
				return err
			}
			kind = characterDataReference
			cdataEnd = 0
			continue
		}
		cdataEnd = advanceCDataEnd(cdataEnd, b)
		if cdataEnd == len(cdataEndTerm) {
			return errCDATAEndInCharData
		}
		if err := p.appendXMLRune(&p.textBuf, b); err != nil {
			return err
		}
	}
}

func isBorrowedASCIITextByte(b byte) bool {
	return (b >= 0x20 && b < utf8.RuneSelf && b != '<' && b != '&' && b != ']') || b == '\t'
}

// borrowCharData returns a direct view into the input window when the window
// that held the token's first byte holds the complete token: up to an XML
// markup boundary, or up to an end of input that the read of that window
// reported. No Read therefore runs between the first byte and the borrow; a
// Read may overwrite the whole window even when it returns no bytes, so every
// other shape falls back to the normalized token buffer.
func (p *parser) borrowCharData(dst *Token, chunk []byte, n, line, col int) (bool, error) {
	if n > len(chunk) || n < len(chunk) && chunk[n] != '<' {
		return false, nil
	}
	if n == len(chunk) && !IsEOF(p.br.err) {
		return false, nil
	}
	start := p.br.off - 1
	length := n + 1
	if start < 0 || start+length > p.br.end {
		return false, nil
	}
	if err := p.reserveRetainedBytes(length); err != nil {
		return true, err
	}
	data := p.br.buf[start : start+length]
	p.br.consumeBuffered(n)
	dst.begin(KindCharData, line, col)
	dst.textKind = characterDataText
	dst.Data = data
	return true, nil
}

//nolint:gocognit // One pass keeps ASCII and UTF-8 scan state local and avoids per-byte calls.
func scanCharDataChunk(data []byte, cdataEnd int) (chunkEnd, nextCDataEnd int) {
	i := 0
	for cdataEnd == 0 && len(data)-i >= 8 {
		x := binary.LittleEndian.Uint64(data[i:])
		if x&asciiHighBits != 0 ||
			hasControlByte(x) ||
			hasByte(x, '<') ||
			hasByte(x, '&') ||
			hasByte(x, ']') {
			break
		}
		i += 8
	}
	for i < len(data) {
		b := data[i]
		if b >= 0x20 && b < utf8.RuneSelf {
			if b == '<' || b == '&' {
				return i, cdataEnd
			}
			nextCDataEnd := advanceCDataEnd(cdataEnd, b)
			if nextCDataEnd == len(cdataEndTerm) {
				return i, cdataEnd
			}
			cdataEnd = nextCDataEnd
			i++
			continue
		}
		if b == '\n' || b == '\r' {
			return i, cdataEnd
		}
		if b == '\t' {
			cdataEnd = 0
			i++
			continue
		}
		if b < utf8.RuneSelf {
			return i, cdataEnd
		}
		if !utf8.FullRune(data[i:]) {
			return i, cdataEnd
		}
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			return i, cdataEnd
		}
		if !lex.IsXMLChar(r) {
			return i, cdataEnd
		}
		cdataEnd = 0
		i += size
	}
	return len(data), cdataEnd
}

const cdataEndTerm = "]]>"

var errCDATAEndInCharData = errors.New("]]> cannot appear in character data")

func advanceCDataEnd(matched int, b byte) int {
	switch matched {
	case 0:
		if b == ']' {
			return 1
		}
	case 1:
		if b == ']' {
			return 2
		}
	case 2:
		if b == '>' {
			return 3
		}
		if b == ']' {
			return 2
		}
	}
	return 0
}

const (
	asciiLowBits  uint64 = 0x0101010101010101
	asciiHighBits uint64 = 0x8080808080808080
)

func hasByte(x uint64, b byte) bool {
	return hasZeroByte(x ^ (asciiLowBits * uint64(b)))
}

// hasControlByte reports whether one of eight ASCII bytes is below 0x20, by
// the standard zero-byte trick.
func hasControlByte(x uint64) bool {
	return ((x - asciiLowBits*0x20) &^ x & asciiHighBits) != 0
}

// hasZeroByte is the shared bit-parallel zero-byte primitive.
func hasZeroByte(x uint64) bool {
	return ((x - asciiLowBits) &^ x & asciiHighBits) != 0
}

// referenceContent locates, for the current characterDataReference token, the
// first character that is not XML whitespace after decoding. Only references
// update it, so text without references pays nothing; the bytes between two
// references are literal and are walked when the next reference arrives or
// when a diagnostic asks.
type referenceContent struct {
	// Data[:scanned] is whitespace and Data[scanned] is at line:column,
	// unless found, when line:column is the content position itself.
	scanned      int
	line, column int
	found        bool
}

// readCharDataReference decodes one reference into the token buffer for the
// character-data token that starts at line:column and so far has kind; the
// token is a characterDataReference token from then on.
func (p *parser) readCharDataReference(kind characterDataKind, line, column int) error {
	if kind != characterDataReference {
		p.reference = referenceContent{line: line, column: column}
	}
	content := &p.reference
	if content.found {
		return p.readEntity(&p.textBuf)
	}
	n, contentLine, contentColumn := skipWhitespace(p.textBuf[content.scanned:], content.line, content.column)
	content.line, content.column = contentLine, contentColumn
	if content.scanned+n < len(p.textBuf) {
		content.found = true
		return p.readEntity(&p.textBuf)
	}
	start := len(p.textBuf)
	if err := p.readEntity(&p.textBuf); err != nil {
		return err
	}
	if !lex.IsXMLWhitespaceBytes(p.textBuf[start:]) {
		// The '&' directly follows the walked whitespace.
		content.found = true
		return nil
	}
	content.scanned = len(p.textBuf)
	content.line, content.column = p.br.nextBytePos()
	return nil
}

// contentPos implements Reader.ContentPos for t, the parser's current token.
func (p *parser) contentPos(t *Token) (line, column int) {
	if t.Kind != KindCharData {
		return t.Line, t.Column
	}
	data, line, column := t.Data, t.Line, t.Column
	switch t.textKind {
	case characterDataText:
	case characterDataReference:
		if p.reference.found {
			return p.reference.line, p.reference.column
		}
		data, line, column = data[p.reference.scanned:], p.reference.line, p.reference.column
	case characterDataCDATA:
		if t.StartOffset == p.cdataOffset {
			column += len("<![CDATA[")
		}
	case characterDataInvalid:
		return t.Line, t.Column
	}
	n, line, column := skipWhitespace(data, line, column)
	if n == len(data) {
		return t.Line, t.Column
	}
	return line, column
}

// readOutsideRootWhitespace reads character data outside the root element,
// where only XML whitespace is admitted (XML 1.0 [1], [27]); it fails at the
// first other byte, a reference's '&' included.
func (p *parser) readOutsideRootWhitespace(dst *Token, first byte, line, col int) error {
	p.textBuf = p.textBuf[:0]
	for b, more := first, true; more; {
		if err := p.appendOutsideRootByte(b); err != nil {
			return err
		}
		var err error
		if b, more, err = p.nextOutsideRootByte(); err != nil {
			return err
		}
	}
	dst.begin(KindCharData, line, col)
	dst.textKind = characterDataText
	dst.Data = p.textBuf
	return nil
}

// nextOutsideRootByte reads the next byte of character data outside the root
// element; more is false at '<' or the end of input, which end it.
func (p *parser) nextOutsideRootByte() (b byte, more bool, err error) {
	next, err := p.br.peekByte()
	if IsEOF(err) || err == nil && next == '<' {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	b, err = p.br.readByte()
	return b, err == nil, err
}

func (p *parser) appendOutsideRootByte(b byte) error {
	switch b {
	case ' ', '\t', '\n':
		return p.appendTokenByte(&p.textBuf, b)
	case '\r':
		if err := p.consumeLineFeed(); err != nil {
			return err
		}
		return p.appendTokenByte(&p.textBuf, '\n')
	case '&':
		return errReferenceOutsideRoot
	default:
		return errTextOutsideRoot
	}
}

// skipWhitespace walks the literal XML whitespace that starts data from source
// position line:column. data holds normalized text, so each line break is one
// '\n'. It returns the length of that whitespace and the position of the byte
// after it.
func skipWhitespace(data []byte, line, column int) (n, nextLine, nextColumn int) {
	for i, b := range data {
		switch b {
		case ' ', '\t':
			column++
		case '\n':
			line++
			column = 1
		default:
			return i, line, column
		}
	}
	return len(data), line, column
}
