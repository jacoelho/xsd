package xmlstream

import (
	"bytes"
	"encoding/xml"
	"errors"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
)

// Name byte classes let one pass find where a name ends and judge its ASCII
// QName syntax. A name ends at the first ASCII byte that cannot continue it,
// its terminator; only a delimiter terminator may follow a well-formed name.
// Bytes at or above utf8.RuneSelf have no class.
const (
	nameByteTerminator uint8 = 1 << iota
	nameByteDelimiter
	nameByteColon
	nameByteChar
	nameByteStart
)

// nameByteClasses is derived from the lex name predicates, so the name rules
// keep one owner.
var nameByteClasses = func() (classes [256]uint8) {
	for i := range classes {
		b := byte(i)
		switch {
		case lex.IsNameDelimiter(b):
			classes[i] = nameByteTerminator | nameByteDelimiter
		case b == ':':
			classes[i] = nameByteColon
		case lex.IsASCIINCNameStart(b):
			classes[i] = nameByteStart | nameByteChar
		case lex.IsASCIINCNameChar(b):
			classes[i] = nameByteChar
		case b < utf8.RuneSelf:
			classes[i] = nameByteTerminator
		}
	}
	return classes
}()

// continuesName reports whether b can be a byte of a name that a token reads
// to its own delimiter: an ASCII name character, a colon, or any byte of a
// non-ASCII character, which the name's own check judges.
func continuesName(b byte) bool {
	return b >= utf8.RuneSelf || nameByteClasses[b]&(nameByteChar|nameByteColon) != 0
}

// readName reads a name whose first byte the caller has consumed. The name
// fails at the first byte it cannot hold: an ASCII first byte that cannot start
// a name, or a terminator that is not a delimiter. Bytes are charged in order
// before that judgement, so a valid name prefix longer than the token limit
// fails on the limit.
func (p *parser) readName(first byte) (xml.Name, error) {
	if first < utf8.RuneSelf && nameByteClasses[first]&nameByteStart == 0 {
		return xml.Name{}, p.rejectNameStart()
	}
	if name, ok, err := p.readWindowName(first); ok {
		return name, err
	}
	return p.readChunkedName(first)
}

// readChunkedName reads a name into nameBuf one buffered chunk at a time.
func (p *parser) readChunkedName(first byte) (xml.Name, error) {
	p.nameBuf = p.nameBuf[:0]
	if err := p.appendTokenByte(&p.nameBuf, first); err != nil {
		return xml.Name{}, err
	}
	scan := startQNameScan(first)
	chunk, err := p.br.buffered()
	for err == nil {
		n := scan.scan(chunk, len(p.nameBuf))
		if n > 0 {
			if appendErr := p.appendTokenBytes(&p.nameBuf, chunk[:n]); appendErr != nil {
				return xml.Name{}, appendErr
			}
			p.br.consumeBuffered(n)
		}
		if n < len(chunk) {
			return p.endName(p.nameBuf, scan, chunk[n])
		}
		chunk, err = p.br.buffered()
	}
	return xml.Name{}, streamSyntaxError("unexpected EOF in XML name", err)
}

// rejectNameStart fails a name whose consumed first byte cannot start one,
// after charging that byte.
func (p *parser) rejectNameStart() error {
	if err := p.chargeTokenBytes(1); err != nil {
		return err
	}
	return errInvalidQName
}

// endName ends name at stop, the next buffered byte: a terminator, or a byte
// the scan rejected. A rejected byte, a terminator that is not a delimiter,
// and a delimiter directly after a colon are consumed and fail the name, so
// the failure is positioned at that byte. After any other delimiter the name
// is interned if its QName verdict admits it.
func (p *parser) endName(name []byte, scan qnameScan, stop byte) (xml.Name, error) {
	if scan.rejected || nameByteClasses[stop]&nameByteDelimiter == 0 || scan.need == nameByteStart {
		if _, err := p.br.readByte(); err != nil {
			return xml.Name{}, err
		}
		return xml.Name{}, errInvalidQName
	}
	prefix, local, ok := scan.split(name)
	if !ok {
		return xml.Name{}, errInvalidQName
	}
	return p.internQNameParts(prefix, local), nil
}

// readWindowName admits a name whose first byte, remaining bytes, and
// terminator are all in the read window, interning it from the window instead
// of copying it to nameBuf. ok is false, with nothing charged or consumed, when
// first is no longer the window byte before off or the name may continue past
// the window; readName then takes the chunked path. It charges and judges in
// the chunked path's order, so both paths report the same failure.
func (p *parser) readWindowName(first byte) (name xml.Name, ok bool, err error) {
	b := &p.br
	off, end := b.off, b.end
	// An equal byte before off spells the same name even if it came from an
	// earlier window, because the name is interned by value.
	if off == 0 || off >= end || b.buf[off-1] != first {
		return xml.Name{}, false, nil
	}
	window := b.buf[off:end]
	scan := startQNameScan(first)
	n := 0
	if nameByteClasses[window[0]]&nameByteTerminator == 0 {
		if n = scan.scan(window, 1); n == len(window) {
			return xml.Name{}, false, nil
		}
	}
	if err = p.chargeTokenBytes(1 + n); err != nil {
		return xml.Name{}, true, err
	}
	if n == 0 && first < utf8.RuneSelf && nameByteClasses[window[0]]&nameByteDelimiter != 0 {
		// readName admits only a start byte as an ASCII first byte, and alone
		// it is a valid unprefixed name; split is skipped because it does not
		// inline.
		local, symbol := p.names.intern(b.buf[off-1 : off])
		p.nameSymbol = symbol
		return xml.Name{Local: local}, true, nil
	}
	b.consumeBuffered(n)
	name, err = p.endName(b.buf[off-1:off+n], scan, window[n])
	return name, true, err
}

// qnameScan judges a name read in chunks byte by byte. An ASCII byte its
// position does not admit, a second colon or a byte after a colon that cannot
// start a name, stops the scan as rejected. Non-ASCII characters are judged
// whole by the Unicode split once the name ends.
type qnameScan struct {
	// colon is the name index of the colon; zero means none, because a
	// leading colon already fails the start-byte rule.
	colon int
	// need is the class the next ASCII byte must carry: start after a colon,
	// char otherwise.
	need uint8
	// high is the OR of every name byte; its top bit marks non-ASCII input,
	// which the Unicode split judges instead.
	high     byte
	rejected bool
}

// startQNameScan starts the scan after the first name byte, which the caller
// has consumed and judged.
func startQNameScan(first byte) qnameScan {
	return qnameScan{need: nameByteChar, high: first}
}

// scan classifies chunk up to its first name terminator or rejected byte and
// returns the number of name bytes before it. base is the name index of
// chunk[0].
func (s *qnameScan) scan(chunk []byte, base int) int {
	need, high := s.need, s.high
	n := len(chunk)
names:
	for i, b := range chunk {
		class := nameByteClasses[b]
		switch {
		case class&nameByteTerminator != 0:
			n = i
			break names
		case b >= utf8.RuneSelf:
			high |= b
			need = nameByteChar
		case class&nameByteColon != 0:
			if s.colon != 0 {
				s.rejected = true
				n = i
				break names
			}
			s.colon = base + i
			need = nameByteStart
		case class&need == 0:
			s.rejected = true
			n = i
			break names
		default:
			need = nameByteChar
		}
	}
	s.need, s.high = need, high
	return n
}

// split returns the QName parts of name, a complete name the scan admitted.
func (s *qnameScan) split(name []byte) (prefix, local []byte, valid bool) {
	if s.high >= utf8.RuneSelf {
		return splitUnicodeQName(name)
	}
	if s.colon == 0 {
		return nil, name, true
	}
	return name[:s.colon], name[s.colon+1:], true
}

var errInvalidQName = errors.New("invalid XML qualified name")

// splitUnicodeQName splits and judges a name containing non-ASCII bytes,
// rescanning for colons. It does not reuse qnameScan's colon index and
// second-colon flag: in serialized A/B runs that showed no significant change
// on ParserNameVocabulary/unicode or ParserEndTagNames/unicode.
func splitUnicodeQName(name []byte) (prefix, local []byte, valid bool) {
	colon := bytes.IndexByte(name, ':')
	if colon < 0 {
		return nil, name, lex.IsNCNameBytes(name)
	}
	if colon == 0 || colon == len(name)-1 || bytes.IndexByte(name[colon+1:], ':') >= 0 {
		return nil, nil, false
	}
	prefix, local = name[:colon], name[colon+1:]
	return prefix, local, lex.IsNCNameBytes(prefix) && lex.IsNCNameBytes(local)
}

func (p *parser) internQNameParts(prefix, local []byte) xml.Name {
	if prefix == nil {
		name, symbol := p.names.intern(local)
		p.nameSymbol = symbol
		return xml.Name{Local: name}
	}
	space, _ := p.names.intern(prefix)
	name, symbol := p.names.intern(local)
	p.nameSymbol = symbol
	return xml.Name{Space: space, Local: name}
}
