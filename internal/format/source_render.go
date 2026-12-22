package format

import (
	"errors"
	"io"
	"strings"

	"github.com/jacoelho/xsd/internal/lex"
)

// tapeDefect reports a tape that analysis should not have produced: a span or
// event rendering cannot replay. Rendering replays input the reader already
// accepted, so it never reports malformed XML.
func tapeDefect(msg string) error {
	return errors.New("format: " + msg)
}

// tagNameEnd returns the offset after the name of the tag that starts at start,
// which includes its opening "<" or "</".
func tagNameEnd(input string, start, end int) int {
	i := start + 1
	if i < end && input[i] == '/' {
		i++
	}
	return skipName(input, i, end)
}

func skipName(input string, i, end int) int {
	for i < end && !lex.IsNameDelimiter(input[i]) {
		i++
	}
	return i
}

func skipWhitespace(input string, i, end int) int {
	for i < end && lex.IsXMLWhitespaceByte(input[i]) {
		i++
	}
	return i
}

// writeSourceStart writes the start or empty-element tag input[start:end] with
// one space before each attribute and none around its equals sign. Attribute
// values keep their quotes and references.
func writeSourceStart(w io.Writer, input string, start, end int) error {
	nameEnd := tagNameEnd(input, start, end)
	if err := writeString(w, input[start:nameEnd]); err != nil {
		return err
	}
	i := skipWhitespace(input, nameEnd, end)
	for i < end && input[i] != '>' && input[i] != '/' {
		valueEnd, err := writeSourceAttribute(w, input, i, end)
		if err != nil {
			return err
		}
		i = skipWhitespace(input, valueEnd, end)
	}
	if i >= end {
		return tapeDefect("invalid start element source span")
	}
	return writeString(w, input[i:end])
}

func writeSourceAttribute(w io.Writer, input string, start, end int) (int, error) {
	nameEnd := skipName(input, start, end)
	equals := skipWhitespace(input, nameEnd, end)
	value := skipWhitespace(input, equals+1, end)
	if nameEnd == start || value >= end || input[equals] != '=' || (input[value] != '\'' && input[value] != '"') {
		return 0, tapeDefect("invalid attribute source span")
	}
	size := strings.IndexByte(input[value+1:end], input[value])
	if size < 0 {
		return 0, tapeDefect("invalid attribute source span")
	}
	valueEnd := value + 1 + size + 1
	if err := writeStrings(w, " ", input[start:nameEnd], "="); err != nil {
		return 0, err
	}
	return valueEnd, writeNormalizedSource(w, input[value:valueEnd])
}

func writeSourceEnd(w io.Writer, input string, start, end int) error {
	return writeStrings(w, input[start:tagNameEnd(input, start, end)], ">")
}

func writeSourceComment(w io.Writer, input string, start, end int) error {
	raw := input[start:end]
	if !strings.HasPrefix(raw, "<!--") || !strings.HasSuffix(raw, "-->") {
		return tapeDefect("invalid comment source span")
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
		return tapeDefect("invalid processing instruction source span")
	}
	limit := len(raw) - len("?>")
	i := 2
	targetStart := i
	for i < limit && !lex.IsXMLWhitespaceByte(raw[i]) && raw[i] != '?' {
		i++
	}
	if targetStart == i {
		return tapeDefect("invalid processing instruction source span")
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
	for {
		line, rest, lineEnd := strings.Cut(source, "\r")
		if err := writeString(w, line); err != nil {
			return err
		}
		if !lineEnd {
			return nil
		}
		if err := writeString(w, "\n"); err != nil {
			return err
		}
		source = strings.TrimPrefix(rest, "\n")
	}
}

func writeString(w io.Writer, value string) error {
	_, err := io.WriteString(w, value)
	return err
}

func writeStrings(w io.Writer, values ...string) error {
	for _, value := range values {
		if err := writeString(w, value); err != nil {
			return err
		}
	}
	return nil
}
