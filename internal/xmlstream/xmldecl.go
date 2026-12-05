package xmlstream

import (
	"bytes"
	"errors"
	"slices"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
)

func (p *parser) prepareXMLProlog() error {
	peek, err := p.initialXMLBytes()
	if err != nil {
		return err
	}
	if startsUTF16(peek) {
		return errUnsupportedNonUTF8
	}
	if !startsXMLDeclaration(peek) {
		return nil
	}
	content, complete := bytes.CutSuffix(p.peekXMLDeclaration()[len("<?xml"):], []byte("?>"))
	if !complete {
		return nil
	}
	// Reset reports only version and encoding rejections early; grammar errors
	// are left to the parser so they carry a position. Both read the
	// declaration with one grammar that stops at its first defect in byte
	// order, so they classify a declaration alike.
	err = scanXMLDeclPreview(content)
	if _, unsupported := UnsupportedFeatureOf(err); unsupported {
		return err
	}
	return nil
}

func (p *parser) initialXMLBytes() ([]byte, error) {
	peek, err := p.br.ensure(xmlDeclarationPrefixLen)
	if err != nil && !IsEOF(err) {
		return nil, err
	}
	if !hasUTF8BOM(peek) {
		return peek, nil
	}
	p.br.discardUTF8BOM()
	peek, err = p.br.ensure(xmlDeclarationPrefixLen)
	if err != nil && !IsEOF(err) {
		return nil, err
	}
	return peek, nil
}

const utf8BOMLen = 3

// hasUTF8BOM reports whether buf begins with the UTF-8 byte order mark.
func hasUTF8BOM(buf []byte) bool {
	return len(buf) >= utf8BOMLen && buf[0] == 0xEF && buf[1] == 0xBB && buf[2] == 0xBF
}

func startsUTF16(peek []byte) bool {
	return len(peek) >= 2 &&
		(peek[0] == 0xFE && peek[1] == 0xFF || peek[0] == 0xFF && peek[1] == 0xFE)
}

// xmlDeclarationPrefixLen is the minimum bytes needed to recognize "<?xml ".
const xmlDeclarationPrefixLen = len("<?xml ")

// startsXMLDeclaration reports whether buf starts with an XML declaration.
func startsXMLDeclaration(buf []byte) bool {
	const declLen = len("<?xml")
	return len(buf) > declLen &&
		buf[0] == '<' &&
		buf[1] == '?' &&
		buf[2] == 'x' &&
		buf[3] == 'm' &&
		buf[4] == 'l' &&
		lex.IsXMLWhitespaceByte(buf[declLen])
}

const maxXMLDeclarationPreviewBytes = xmlInputBufferSize

func (p *parser) peekXMLDeclaration() []byte {
	n := xmlDeclarationPrefixLen
	for {
		peek, err := p.br.ensure(n)
		if end := bytes.Index(peek, []byte("?>")); end >= 0 {
			return peek[:end+2]
		}
		if err != nil || n == maxXMLDeclarationPreviewBytes {
			return peek
		}
		n *= 2
		if n > maxXMLDeclarationPreviewBytes {
			n = maxXMLDeclarationPreviewBytes
		}
	}
}

// scanXMLDeclPreview judges the bytes of a declaration after "<?xml", through
// its "?>", and returns its first defect.
func scanXMLDeclPreview(content []byte) error {
	var scan xmlDeclScan
	valueStart := 0
	for i, b := range content {
		step, err := scan.admit(b, content[valueStart:i])
		if err != nil {
			return err
		}
		if step == xmlDeclValueStart {
			valueStart = i + 1
		}
	}
	return nil
}

// readXMLDeclContent reads a declaration after "<?xml" and its first
// whitespace, through its "?>", failing at the first byte the declaration's
// grammar does not admit. Only pseudo-attribute values are retained and
// charged to the token limit.
func (p *parser) readXMLDeclContent() error {
	p.declaration = p.declaration[:0]
	var scan xmlDeclScan
	for {
		b, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF", err)
		}
		step, err := scan.admit(b, p.declaration)
		if err != nil {
			return err
		}
		switch step {
		case xmlDeclMarkup:
		case xmlDeclValueStart:
			p.declaration = p.declaration[:0]
		case xmlDeclValueByte:
			if err := p.appendTokenByte(&p.declaration, b); err != nil {
				return err
			}
		case xmlDeclComplete:
			return nil
		}
	}
}

var errInvalidXMLDeclaration = errors.New("invalid XML declaration")

type xmlDeclState uint8

const (
	// xmlDeclBeforeName follows whitespace: more whitespace, the name of a
	// pseudo-attribute that may come next, or, once version is read, '?'.
	xmlDeclBeforeName xmlDeclState = iota
	xmlDeclName
	xmlDeclBeforeEq
	xmlDeclBeforeQuote
	xmlDeclValue
	// xmlDeclAfterValue follows a closing quote: whitespace or '?'.
	xmlDeclAfterValue
	xmlDeclQuestion
)

// xmlDeclAttr is a pseudo-attribute of the declaration, in the order the
// declaration admits them (XML 1.0 [23]).
type xmlDeclAttr uint8

const (
	xmlDeclVersion xmlDeclAttr = iota
	xmlDeclEncoding
	xmlDeclStandalone
)

var xmlDeclAttrNames = [...]string{
	xmlDeclVersion:    "version",
	xmlDeclEncoding:   "encoding",
	xmlDeclStandalone: "standalone",
}

type xmlDeclStep uint8

const (
	xmlDeclMarkup xmlDeclStep = iota
	xmlDeclValueStart
	xmlDeclValueByte
	xmlDeclComplete
)

// xmlDeclScan judges a declaration byte by byte (XML 1.0 [23]-[26], [32],
// [80]-[81]): version, then optional encoding, then optional standalone,
// each as a name, optional whitespace, '=', optional whitespace and a quoted
// value whose bytes are in that value's own class. A value is judged whole at
// its closing quote, where a well-formed version other than 1.0 or encoding
// other than UTF-8 is unsupported.
type xmlDeclScan struct {
	state   xmlDeclState
	attr    xmlDeclAttr
	next    xmlDeclAttr
	matched uint8
	quote   byte
}

// admit judges b, given the bytes of the value being read, if any, and
// reports what b is.
func (s *xmlDeclScan) admit(b byte, value []byte) (xmlDeclStep, error) {
	switch s.state {
	case xmlDeclBeforeName:
		return xmlDeclMarkup, s.beforeName(b)
	case xmlDeclName:
		return xmlDeclMarkup, s.name(b)
	case xmlDeclBeforeEq:
		return xmlDeclMarkup, s.afterName(b)
	case xmlDeclBeforeQuote:
		return s.beforeQuote(b)
	case xmlDeclValue:
		return s.value(b, value)
	case xmlDeclAfterValue:
		return xmlDeclMarkup, s.afterValue(b)
	case xmlDeclQuestion:
	}
	if b != '>' {
		return xmlDeclMarkup, errInvalidXMLDeclaration
	}
	return xmlDeclComplete, nil
}

func (s *xmlDeclScan) beforeName(b byte) error {
	switch {
	case lex.IsXMLWhitespaceByte(b):
	case b == '?' && s.next > xmlDeclVersion:
		s.state = xmlDeclQuestion
	default:
		return s.startName(b)
	}
	return nil
}

// startName starts the name of the next pseudo-attribute b can begin: only
// version first, and each later one only after those before it.
func (s *xmlDeclScan) startName(b byte) error {
	for attr := s.next; int(attr) < len(xmlDeclAttrNames); attr++ {
		if xmlDeclAttrNames[attr][0] == b {
			s.attr = attr
			s.matched = 1
			s.state = xmlDeclName
			return nil
		}
		if attr == xmlDeclVersion {
			break
		}
	}
	return errInvalidXMLDeclaration
}

func (s *xmlDeclScan) name(b byte) error {
	name := xmlDeclAttrNames[s.attr]
	if int(s.matched) == len(name) {
		return s.afterName(b)
	}
	if b != name[s.matched] {
		return errInvalidXMLDeclaration
	}
	s.matched++
	return nil
}

func (s *xmlDeclScan) afterName(b byte) error {
	switch {
	case lex.IsXMLWhitespaceByte(b):
		s.state = xmlDeclBeforeEq
	case b == '=':
		s.state = xmlDeclBeforeQuote
	default:
		return errInvalidXMLDeclaration
	}
	return nil
}

func (s *xmlDeclScan) beforeQuote(b byte) (xmlDeclStep, error) {
	switch {
	case lex.IsXMLWhitespaceByte(b):
		return xmlDeclMarkup, nil
	case b == '"' || b == '\'':
		s.quote = b
		s.state = xmlDeclValue
		return xmlDeclValueStart, nil
	default:
		return xmlDeclMarkup, errInvalidXMLDeclaration
	}
}

func (s *xmlDeclScan) value(b byte, value []byte) (xmlDeclStep, error) {
	if b == s.quote {
		s.state = xmlDeclAfterValue
		s.next = s.attr + 1
		return xmlDeclMarkup, s.attr.judgeValue(value)
	}
	if !s.attr.continuesValue(value, b) {
		return xmlDeclMarkup, s.attr.malformedValue(append(slices.Clip(value), b))
	}
	return xmlDeclValueByte, nil
}

func (s *xmlDeclScan) afterValue(b byte) error {
	switch {
	case lex.IsXMLWhitespaceByte(b):
		s.state = xmlDeclBeforeName
	case b == '?':
		s.state = xmlDeclQuestion
	default:
		return errInvalidXMLDeclaration
	}
	return nil
}

// continuesValue reports whether b can follow value in the attribute's value
// class: VersionNum's ASCII name characters, EncName, or a prefix of yes or
// no.
func (a xmlDeclAttr) continuesValue(value []byte, b byte) bool {
	switch a {
	case xmlDeclVersion:
		return lex.IsASCIIXMLNameChar(b)
	case xmlDeclEncoding:
		if len(value) == 0 {
			return b != '_' && lex.IsASCIINCNameStart(b)
		}
		return lex.IsASCIINCNameChar(b)
	case xmlDeclStandalone:
	}
	n := len(value)
	return n < len("yes") && "yes"[:n] == string(value) && "yes"[n] == b ||
		n < len("no") && "no"[:n] == string(value) && "no"[n] == b
}

// judgeValue judges a complete value at its closing quote. The version class
// is XML 1.0 Second Edition [26], so a well-formed version other than 1.0 is
// unsupported rather than malformed. See I-020 in docs/spec/INTERPRETATIONS.md.
func (a xmlDeclAttr) judgeValue(value []byte) error {
	switch a {
	case xmlDeclVersion:
		switch {
		case len(value) == 0:
			return a.malformedValue(value)
		case string(value) != vocab.XMLVersion10:
			return newUnsupportedXMLVersionError(string(value))
		}
	case xmlDeclEncoding:
		switch {
		case len(value) == 0:
			return a.malformedValue(value)
		case !bytes.EqualFold(value, []byte("UTF-8")) && !bytes.EqualFold(value, []byte("UTF8")):
			return errUnsupportedNonUTF8
		}
	case xmlDeclStandalone:
		if string(value) != "yes" && string(value) != "no" {
			return errInvalidXMLDeclaration
		}
	}
	return nil
}

func (a xmlDeclAttr) malformedValue(value []byte) error {
	switch a {
	case xmlDeclVersion:
		return errors.New("invalid XML declaration version " + diagnostictext.Quote(string(value)))
	case xmlDeclEncoding:
		return errors.New("invalid XML declaration encoding " + diagnostictext.Quote(string(value)))
	case xmlDeclStandalone:
	}
	return errInvalidXMLDeclaration
}
