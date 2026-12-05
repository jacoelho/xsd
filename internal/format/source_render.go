package format

import (
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/xmlstream"
)

// invalidSpan reports a tape span that analysis should have rejected. Rendering
// replays input the reader already accepted, so it never reports malformed XML.
func invalidSpan(msg string) error {
	return errors.New("format: " + msg)
}

func sourceNameSpan(input string, start, end int) (nameStart, nameEnd int) {
	i := start
	if i < end && input[i] == '<' {
		i++
	}
	if i < end && input[i] == '/' {
		i++
	}
	nameStart = i
	for i < end && !lex.IsNameTerminator(input[i]) {
		i++
	}
	nameEnd = i
	return nameStart, nameEnd
}

//nolint:gocognit // This scanner owns the validated start-tag source grammar.
func writeSourceStart(w io.Writer, input string, end, nameStart, nameEnd int) error {
	if nameStart >= nameEnd || nameEnd > len(input) {
		return invalidSpan("invalid start element source span")
	}
	if _, err := io.WriteString(w, "<"); err != nil {
		return err
	}
	if _, err := io.WriteString(w, input[nameStart:nameEnd]); err != nil {
		return err
	}
	i := nameEnd
	for {
		for i < end && lex.IsXMLWhitespaceByte(input[i]) {
			i++
		}
		if i >= end {
			return invalidSpan("invalid start element source span")
		}
		switch input[i] {
		case '>':
			_, err := io.WriteString(w, ">")
			return err
		case '/':
			i++
			for i < end && lex.IsXMLWhitespaceByte(input[i]) {
				i++
			}
			if i >= end || input[i] != '>' {
				return invalidSpan("invalid empty start element source span")
			}
			_, err := io.WriteString(w, ">")
			return err
		}

		attrStart := i
		for i < end && !lex.IsNameTerminator(input[i]) {
			i++
		}
		attrEnd := i
		if attrStart == attrEnd {
			return invalidSpan("invalid attribute source span")
		}
		for i < end && lex.IsXMLWhitespaceByte(input[i]) {
			i++
		}
		if i >= end || input[i] != '=' {
			return invalidSpan("invalid attribute source span")
		}
		i++
		for i < end && lex.IsXMLWhitespaceByte(input[i]) {
			i++
		}
		if i >= end || (input[i] != '\'' && input[i] != '"') {
			return invalidSpan("invalid attribute source span")
		}
		quote := input[i]
		valueStart := i + 1
		quoteOffset := strings.IndexByte(input[valueStart:end], quote)
		if quoteOffset < 0 {
			return invalidSpan("invalid attribute source span")
		}
		valueEnd := valueStart + quoteOffset
		if _, err := io.WriteString(w, " "); err != nil {
			return err
		}
		if _, err := io.WriteString(w, input[attrStart:attrEnd]); err != nil {
			return err
		}
		if _, err := io.WriteString(w, "=\""); err != nil {
			return err
		}
		if err := writeSourceAttributeValue(w, input[valueStart:valueEnd]); err != nil {
			return err
		}
		if _, err := io.WriteString(w, "\""); err != nil {
			return err
		}
		i = valueEnd + 1
	}
}

func writeSourceEnd(w io.Writer, input string, start, end int) error {
	nameStart, nameEnd := sourceNameSpan(input, start, end)
	if nameStart >= nameEnd || nameEnd > len(input) {
		return invalidSpan("invalid end element source span")
	}
	if _, err := io.WriteString(w, "</"); err != nil {
		return err
	}
	if _, err := io.WriteString(w, input[nameStart:nameEnd]); err != nil {
		return err
	}
	_, err := io.WriteString(w, ">")
	return err
}

// Already-canonical references stay in their source span. Only normalization
// boundaries flush the span, so escaped input does not require a write per rune.
//
//nolint:gocognit // Entity, quote, and XML-whitespace normalization share one scan.
func writeSourceAttributeValue(w io.Writer, value string) error {
	start := 0
	for scan := 0; scan < len(value); {
		i := strings.IndexAny(value[scan:], "&\r\n\t\"")
		if i < 0 {
			break
		}
		i += scan
		end := i + 1
		var decoded rune
		switch value[i] {
		case '&':
			semi := strings.IndexByte(value[end:], ';')
			if semi < 0 {
				return invalidSpan("invalid entity source span")
			}
			end += semi + 1
			var err error
			decoded, err = xmlstream.DecodeEntityReferenceString(value[i+1 : end-1])
			if err != nil {
				return invalidSpan("invalid attribute entity source span")
			}
			if decoded < utf8.RuneSelf {
				escape := xmlAttributeEscape(byte(decoded)) //nolint:gosec // decoded is below utf8.RuneSelf.
				if escape != "" && value[i:end] == escape {
					scan = end
					continue
				}
			}
		case '"':
			decoded = '"'
		default:
			decoded = ' '
			if value[i] == '\r' && end < len(value) && value[end] == '\n' {
				end++
			}
		}
		if err := writeString(w, value[start:i]); err != nil {
			return err
		}
		if err := writeXMLAttributeRune(w, decoded); err != nil {
			return err
		}
		start = end
		scan = end
	}
	return writeString(w, value[start:])
}

//nolint:gocognit // One scan decodes each reference and escapes the text between them.
func writeSourceText(w io.Writer, input string, event formatEvent) error {
	raw := input[event.start:event.end]
	if event.cdata {
		return writeNormalizedSource(w, raw)
	}
	start := 0
	for i := 0; i < len(raw); i++ {
		if raw[i] != '&' {
			continue
		}
		if err := writeEscapedTextString(w, raw[start:i]); err != nil {
			return err
		}
		semi := strings.IndexByte(raw[i+1:], ';')
		if semi < 0 {
			return invalidSpan("invalid entity source span")
		}
		semi += i + 1
		decoded, err := xmlstream.DecodeEntityReferenceString(raw[i+1 : semi])
		if err != nil {
			return invalidSpan("invalid text entity source span")
		}
		if err := writeEscapedTextRune(w, decoded); err != nil {
			return err
		}
		i = semi
		start = i + 1
	}
	return writeEscapedTextString(w, raw[start:])
}

func writeSourceComment(w io.Writer, input string, start, end int) error {
	raw := input[start:end]
	if !strings.HasPrefix(raw, "<!--") || !strings.HasSuffix(raw, "-->") {
		return invalidSpan("invalid comment source span")
	}
	if _, err := io.WriteString(w, "<!--"); err != nil {
		return err
	}
	if err := writeNormalizedSource(w, raw[len("<!--"):len(raw)-len("-->")]); err != nil {
		return err
	}
	_, err := io.WriteString(w, "-->")
	return err
}

//nolint:gocognit // PI separators and content use XML line-ending rules.
func writeSourcePI(w io.Writer, input string, start, end int) error {
	raw := input[start:end]
	if !strings.HasPrefix(raw, "<?") || !strings.HasSuffix(raw, "?>") {
		return invalidSpan("invalid processing instruction source span")
	}
	limit := len(raw) - len("?>")
	i := 2
	targetStart := i
	for i < limit && !lex.IsXMLWhitespaceByte(raw[i]) && raw[i] != '?' {
		i++
	}
	if targetStart == i {
		return invalidSpan("invalid processing instruction source span")
	}
	if _, err := io.WriteString(w, "<?"); err != nil {
		return err
	}
	if _, err := io.WriteString(w, raw[targetStart:i]); err != nil {
		return err
	}
	if i < limit {
		if raw[i] == '\r' && i+1 < limit && raw[i+1] == '\n' {
			i++
		}
		i++
		if _, err := io.WriteString(w, " "); err != nil {
			return err
		}
		if err := writeNormalizedSource(w, raw[i:limit]); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "?>")
	return err
}

func writeNormalizedSource(w io.Writer, source string) error {
	start := 0
	for i := 0; i < len(source); i++ {
		if source[i] != '\r' {
			continue
		}
		if err := writeString(w, source[start:i]); err != nil {
			return err
		}
		if _, err := io.WriteString(w, "\n"); err != nil {
			return err
		}
		if i+1 < len(source) && source[i+1] == '\n' {
			i++
		}
		start = i + 1
	}
	return writeString(w, source[start:])
}

// writeEscapedTextString writes source text, in which a carriage return is a
// line end (XML 1.0 section 2.11).
//
//nolint:gocognit // One scan escapes the text and folds each literal line end into one reference.
func writeEscapedTextString(w io.Writer, source string) error {
	start := 0
	for i := 0; i < len(source); i++ {
		escape := xmlTextEscape(source[i])
		end := i + 1
		if source[i] == '\r' {
			escape = xmlEscapeLF
			if end < len(source) && source[end] == '\n' {
				end++
			}
		}
		if escape == "" {
			continue
		}
		if err := writeString(w, source[start:i]); err != nil {
			return err
		}
		if _, err := io.WriteString(w, escape); err != nil {
			return err
		}
		start = end
		i = end - 1
	}
	return writeString(w, source[start:])
}

// writeEscapedTextRune writes a character the source gave by reference, so a
// carriage return is data and stays a reference.
func writeEscapedTextRune(w io.Writer, value rune) error {
	if value == '\r' {
		return writeString(w, "&#xD;")
	}
	if value < utf8.RuneSelf {
		if escape := xmlTextEscape(byte(value)); escape != "" { //nolint:gosec // value is below utf8.RuneSelf.
			return writeString(w, escape)
		}
		return writeByte(w, byte(value)) //nolint:gosec // value is below utf8.RuneSelf.
	}
	var buf [utf8.UTFMax]byte
	n := utf8.EncodeRune(buf[:], value)
	for _, b := range buf[:n] {
		if err := writeByte(w, b); err != nil {
			return err
		}
	}
	return nil
}

func writeXMLAttributeRune(w io.Writer, value rune) error {
	if value < utf8.RuneSelf {
		if escape := xmlAttributeEscape(byte(value)); escape != "" { //nolint:gosec // value is below utf8.RuneSelf.
			return writeString(w, escape)
		}
		return writeByte(w, byte(value)) //nolint:gosec // value is below utf8.RuneSelf.
	}
	var buf [utf8.UTFMax]byte
	n := utf8.EncodeRune(buf[:], value)
	for _, b := range buf[:n] {
		if err := writeByte(w, b); err != nil {
			return err
		}
	}
	return nil
}

func writeString(w io.Writer, value string) error {
	_, err := io.WriteString(w, value)
	return err
}

func writeByte(w io.Writer, value byte) error {
	if sw, ok := w.(io.ByteWriter); ok {
		return sw.WriteByte(value)
	}
	_, err := w.Write([]byte{value})
	return err
}

const (
	xmlEscapeAmp = "&amp;"
	xmlEscapeLT  = "&lt;"
	xmlEscapeLF  = "&#xA;"
)

// xmlTextEscape returns the reference written for b in text, or "" when b is
// written as it is. It has no entry for a carriage return, which is a line end
// when literal and data when referenced: each caller decides it.
func xmlTextEscape(b byte) string {
	switch b {
	case '&':
		return xmlEscapeAmp
	case '<':
		return xmlEscapeLT
	case '>':
		return "&gt;"
	case '\'':
		return "&#39;"
	case '"':
		return "&#34;"
	case '\n':
		return xmlEscapeLF
	case '\t':
		return "&#x9;"
	default:
		return ""
	}
}

func xmlAttributeEscape(b byte) string {
	switch b {
	case '&':
		return xmlEscapeAmp
	case '<':
		return xmlEscapeLT
	case '"':
		return "&quot;"
	case '\n':
		return "&#10;"
	case '\r':
		return "&#13;"
	case '\t':
		return "&#9;"
	default:
		return ""
	}
}
