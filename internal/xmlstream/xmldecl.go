package xmlstream

import (
	"bytes"
	"errors"
	"slices"
	"strings"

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
	// are left to the parser so they carry a position. Admission stops at the
	// first defect in document order, so both paths classify a declaration alike.
	err = validateXMLDeclContent(content)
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

func (p *parser) readXMLDeclContent() error {
	p.declaration = p.declaration[:0]
	data, err := p.readXMLDeclText(p.declaration)
	p.declaration = data
	if err != nil {
		return err
	}
	return validateXMLDeclContent(p.declaration)
}

func (p *parser) readXMLDeclText(dst []byte) ([]byte, error) {
	pendingQuestion := false
	for {
		done, err := p.readXMLDeclTextByte(&dst, &pendingQuestion)
		if err != nil {
			return nil, err
		}
		if done {
			return dst, nil
		}
	}
}

func (p *parser) readXMLDeclTextByte(dst *[]byte, pendingQuestion *bool) (bool, error) {
	b, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF", err)
	}
	if *pendingQuestion {
		if b == '>' {
			return true, nil
		}
		return false, xmlDeclEndedEarly(*dst, b)
	}
	switch {
	case b == '?':
		// A '?' is in a declaration only as the start of its '?>'.
		if _, open := openXMLDeclQuote(*dst); open {
			return false, xmlDeclEndedEarly(*dst, b)
		}
		*pendingQuestion = true
		return false, nil
	case b == '\r':
		return false, p.appendNormalizedLineFeed(dst)
	case !continuesXMLDecl(b):
		return false, xmlDeclEndedEarly(*dst, b)
	default:
		return false, p.appendTokenByte(dst, b)
	}
}

// continuesXMLDecl reports whether b can be in an XML declaration before its
// '?>': whitespace, '=', a quote, or a byte of a pseudo-attribute name or value,
// all of which are ASCII name characters (XML 1.0 [23]-[32], [80]-[81]).
func continuesXMLDecl(b byte) bool {
	return b == '=' || b == '"' || b == '\'' || lex.IsXMLWhitespaceByte(b) || lex.IsASCIIXMLNameChar(b)
}

// xmlDeclEndedEarly reports a declaration that holds bad, a byte no
// declaration holds, after read. A bad byte inside a quoted value ends that
// value, which is reported as the version or encoding it makes invalid. A
// version or encoding the bytes before it already reject as unsupported keeps
// that classification, as the first defect in document order.
func xmlDeclEndedEarly(read []byte, bad byte) error {
	if quote, open := openXMLDeclQuote(read); open {
		err := validateXMLDeclContent(append(slices.Clip(read), bad, quote))
		if err != nil {
			return err
		}
		return errInvalidXMLDeclaration
	}
	err := validateXMLDeclContent(read)
	if _, unsupported := UnsupportedFeatureOf(err); unsupported {
		return err
	}
	return errInvalidXMLDeclaration
}

// openXMLDeclQuote returns the quote of the pseudo-attribute value read ends
// inside, if any.
func openXMLDeclQuote(read []byte) (byte, bool) {
	var quote byte
	for _, b := range read {
		switch {
		case quote == 0 && (b == '"' || b == '\''):
			quote = b
		case b == quote:
			quote = 0
		}
	}
	return quote, quote != 0
}

var errInvalidXMLDeclaration = errors.New("invalid XML declaration")

// validateXMLDeclContent validates the content inside an XML declaration.
func validateXMLDeclContent(content []byte) error {
	rest, err := validateXMLVersionAttribute(content)
	if err != nil {
		return err
	}
	rest, err = validateOptionalXMLEncoding(rest)
	if err != nil {
		return err
	}
	rest, err = validateOptionalXMLStandalone(rest)
	if err != nil {
		return err
	}
	if len(lex.TrimXMLWhitespace(rest)) != 0 {
		return errInvalidXMLDeclaration
	}
	return nil
}

func validateXMLVersionAttribute(content []byte) ([]byte, error) {
	attr := scanXMLDeclAttr(content, xmlDeclFirstAttr)
	if !attr.valid || attr.name != "version" {
		return nil, errInvalidXMLDeclaration
	}
	if !isVersionNum(attr.value) {
		return nil, errors.New("invalid XML declaration version " + diagnostictext.Quote(attr.value))
	}
	if attr.value != vocab.XMLVersion10 {
		return nil, newUnsupportedXMLVersionError(attr.value)
	}
	return attr.rest, nil
}

// isVersionNum implements XML 1.0 Second Edition [26], whose character set is
// the ASCII XML name characters; a well-formed version other than 1.0 is
// unsupported rather than malformed. See I-020 in docs/spec/INTERPRETATIONS.md.
func isVersionNum(value string) bool {
	if value == "" {
		return false
	}
	for i := range len(value) {
		if !lex.IsASCIIXMLNameChar(value[i]) {
			return false
		}
	}
	return true
}

func validateOptionalXMLEncoding(content []byte) ([]byte, error) {
	attr := scanXMLDeclAttr(content, xmlDeclNextAttr)
	if !attr.valid || attr.name != "encoding" {
		return content, nil
	}
	if !isEncName(attr.value) {
		return nil, errors.New("invalid XML declaration encoding " + diagnostictext.Quote(attr.value))
	}
	if !strings.EqualFold(attr.value, "UTF-8") && !strings.EqualFold(attr.value, "UTF8") {
		return nil, errUnsupportedNonUTF8
	}
	return attr.rest, nil
}

// isEncName implements XML 1.0 [81]: an ASCII letter followed by ASCII NCName
// characters.
func isEncName(value string) bool {
	if value == "" || value[0] == '_' || !lex.IsASCIINCNameStart(value[0]) {
		return false
	}
	for i := 1; i < len(value); i++ {
		if !lex.IsASCIINCNameChar(value[i]) {
			return false
		}
	}
	return true
}

func validateOptionalXMLStandalone(content []byte) ([]byte, error) {
	attr := scanXMLDeclAttr(content, xmlDeclNextAttr)
	if !attr.valid || attr.name != "standalone" {
		return content, nil
	}
	if attr.value != "yes" && attr.value != "no" {
		return nil, errInvalidXMLDeclaration
	}
	return attr.rest, nil
}

// xmlDeclAttrPosition identifies whether an XML declaration attribute is first
// or follows a prior declaration attribute.
type xmlDeclAttrPosition uint8

const (
	// xmlDeclFirstAttr allows optional leading whitespace.
	xmlDeclFirstAttr xmlDeclAttrPosition = iota
	// xmlDeclNextAttr requires leading whitespace.
	xmlDeclNextAttr
)

// xmlDeclAttr is one scanned XML declaration attribute.
type xmlDeclAttr struct {
	name  string
	value string
	rest  []byte
	valid bool
}

// scanXMLDeclAttr scans the next name="value" pair of an XML declaration.
// The first attribute may have optional leading whitespace; later attributes
// require it.
func scanXMLDeclAttr(content []byte, pos xmlDeclAttrPosition) xmlDeclAttr {
	content, ok := startXMLDeclAttribute(content, pos)
	if !ok {
		return xmlDeclAttr{rest: content}
	}
	name, content, ok := scanXMLDeclAttributeName(content)
	if !ok {
		return xmlDeclAttr{rest: content}
	}
	value, rest, ok := scanXMLDeclAttributeValue(content)
	if !ok {
		return xmlDeclAttr{rest: content}
	}
	return xmlDeclAttr{name: name, value: value, rest: rest, valid: true}
}

func startXMLDeclAttribute(content []byte, pos xmlDeclAttrPosition) ([]byte, bool) {
	if pos == xmlDeclNextAttr && (len(content) == 0 || !lex.IsXMLWhitespaceByte(content[0])) {
		return content, false
	}
	return trimLeftXMLWhitespace(content), true
}

func scanXMLDeclAttributeName(content []byte) (string, []byte, bool) {
	nameLen := 0
	for nameLen < len(content) && !isXMLDeclNameTerminator(content[nameLen]) {
		nameLen++
	}
	if nameLen == 0 {
		return "", content, false
	}
	return string(content[:nameLen]), trimLeftXMLWhitespace(content[nameLen:]), true
}

func isXMLDeclNameTerminator(b byte) bool {
	return b == '=' || b == '"' || b == '\'' || lex.IsXMLWhitespaceByte(b)
}

func scanXMLDeclAttributeValue(content []byte) (string, []byte, bool) {
	if len(content) == 0 || content[0] != '=' {
		return "", content, false
	}
	content = trimLeftXMLWhitespace(content[1:])
	if len(content) == 0 || content[0] != '"' && content[0] != '\'' {
		return "", content, false
	}
	quote := content[0]
	content = content[1:]
	end := bytes.IndexByte(content, quote)
	if end < 0 {
		return "", content, false
	}
	return string(content[:end]), content[end+1:], true
}

func trimLeftXMLWhitespace(b []byte) []byte {
	for len(b) > 0 && lex.IsXMLWhitespaceByte(b[0]) {
		b = b[1:]
	}
	return b
}
