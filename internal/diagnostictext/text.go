// Package diagnostictext bounds and escapes values included in diagnostics.
package diagnostictext

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// MaxAlternatives bounds displayed alternatives in a diagnostic.
	MaxAlternatives = 8
	// maxValueBytes bounds each UTF-8 prefix before quoting and escaping.
	maxValueBytes = 128
	// MaxEscapedValueBytes bounds what AppendEscaped appends for one value:
	// each byte escapes to at most four, and "..." marks an omitted tail.
	MaxEscapedValueBytes = 4*maxValueBytes + len(Omitted)
)

// Omitted marks what a diagnostic leaves out: the tail of a displayed value or
// the items of a list past its bound.
const Omitted = "..."

// stackValueBytes sizes the stack buffers a value is quoted into: any value
// that needs no escaping fits. One that needs escaping may grow on the heap,
// which costs less than clearing a buffer of the full escaped bound on every
// call.
const stackValueBytes = maxValueBytes + len(`""`) + len(Omitted)

// Quote returns an owned, escaped representation. A suffix outside the quotes
// marks an omitted tail. It never copies or retains more than maxValueBytes of
// input, and preserves complete UTF-8 characters at the truncation boundary.
func Quote[T ~string | ~[]byte](text T) string {
	end := valueEnd(text)
	var buffer [stackValueBytes]byte
	quoted := strconv.AppendQuote(buffer[:0], string(text[:end]))
	if end < len(text) {
		quoted = append(quoted, Omitted...)
	}
	return string(quoted)
}

// ExpandedName quotes {namespace}local. The namespace and the local name are
// bounded separately, so a long namespace cannot hide the local name: a cut
// namespace ends with "..." before its closing brace, and a cut local name is
// marked after the closing quote as Quote marks it. An empty namespace uses
// the local name alone.
func ExpandedName(namespace, local string) string {
	if namespace == "" {
		return Quote(local)
	}
	namespaceEnd, localEnd := valueEnd(namespace), valueEnd(local)
	var buffer [2 * stackValueBytes]byte
	name := append(buffer[:0], '{')
	name = append(name, namespace[:namespaceEnd]...)
	if namespaceEnd < len(namespace) {
		name = append(name, Omitted...)
	}
	name = append(name, '}')
	name = append(name, local[:localEnd]...)
	var quotedBuffer [2 * stackValueBytes]byte
	quoted := strconv.AppendQuote(quotedBuffer[:0], string(name))
	if localEnd < len(local) {
		quoted = append(quoted, Omitted...)
	}
	return string(quoted)
}

// QuoteParts quotes concatenated parts without allocating their complete
// concatenation. It reads at most maxValueBytes+1 bytes across all parts.
func QuoteParts(parts ...string) string {
	prefix := make([]byte, 0, maxValueBytes+1)
	for _, part := range parts {
		prefix = append(prefix, part[:min(len(part), maxValueBytes+1-len(prefix))]...)
		if len(prefix) > maxValueBytes {
			break
		}
	}
	return Quote(prefix)
}

// WriteList writes at most MaxAlternatives of count items to message as a
// bracketed, comma-separated list; a last entry "..." marks the items past
// the bound. item returns the text of one item, already bounded and escaped.
func WriteList(message *strings.Builder, count int, item func(index int) string) {
	shown := min(count, MaxAlternatives)
	message.WriteByte('[')
	writeItems(message, shown, listSeparator, item)
	if shown < count {
		writeOmitted(message, shown)
	}
	message.WriteByte(']')
}

// WriteDisjunction is WriteList for at most limit items that " or " separates.
// It returns how many items it wrote.
func WriteDisjunction(message *strings.Builder, count, limit int, item func(index int) string) (shown int) {
	shown = min(count, limit)
	message.WriteByte('[')
	writeItems(message, shown, " or ", item)
	if shown < count {
		writeOmitted(message, shown)
	}
	message.WriteByte(']')
	return shown
}

// WriteTruncatedList is WriteList for items the caller already cut from a
// longer list: the last entry "..." is always present.
func WriteTruncatedList(message *strings.Builder, count int, item func(index int) string) {
	shown := min(count, MaxAlternatives)
	message.WriteByte('[')
	writeItems(message, shown, listSeparator, item)
	writeOmitted(message, shown)
	message.WriteByte(']')
}

// QuoteList is WriteList over quoted values.
func QuoteList(values []string) string {
	var list strings.Builder
	WriteList(&list, len(values), quotedItem(values))
	return list.String()
}

// QuoteTruncatedList is WriteTruncatedList over quoted values.
func QuoteTruncatedList(values []string) string {
	var list strings.Builder
	WriteTruncatedList(&list, len(values), quotedItem(values))
	return list.String()
}

const listSeparator = ", "

func quotedItem(values []string) func(index int) string {
	return func(index int) string { return Quote(values[index]) }
}

func writeItems(message *strings.Builder, shown int, separator string, item func(index int) string) {
	for i := range shown {
		if i > 0 {
			message.WriteString(separator)
		}
		message.WriteString(item(i))
	}
}

func writeOmitted(message *strings.Builder, shown int) {
	if shown > 0 {
		message.WriteString(listSeparator)
	}
	message.WriteString(Omitted)
}

// AppendEscaped appends text escaped as Quote escapes it, without the
// surrounding quotes and without escaping '"'. It reads at most maxValueBytes
// of text, keeps complete UTF-8 characters at the cut, and appends "..." when
// the tail was omitted. One value appends at most MaxEscapedValueBytes bytes.
func AppendEscaped(dst []byte, text string) []byte {
	end := valueEnd(text)
	var scratch [32]byte
	for i := 0; i < end; {
		// Printable ASCII other than backslash is appended as one run, so
		// ordinary names cost one copy.
		if run := plainASCIIEnd(text, i, end); run > i {
			dst = append(dst, text[i:run]...)
			i = run
			continue
		}
		r, size := utf8.DecodeRuneInString(text[i:end])
		switch {
		case r == utf8.RuneError && size == 1, r == '\\', !strconv.IsPrint(r):
			quoted := strconv.AppendQuote(scratch[:0], text[i:i+size])
			dst = append(dst, quoted[1:len(quoted)-1]...)
		default:
			dst = append(dst, text[i:i+size]...)
		}
		i += size
	}
	if end < len(text) {
		dst = append(dst, Omitted...)
	}
	return dst
}

// plainASCIIEnd returns the end of the run in text[start:end] of printable
// ASCII bytes that escape to themselves.
func plainASCIIEnd(text string, start, end int) int {
	for start < end && text[start] >= ' ' && text[start] < 0x7f && text[start] != '\\' {
		start++
	}
	return start
}

// valueEnd returns the length of the displayed prefix of text: at most
// maxValueBytes, backed off to a UTF-8 character boundary.
func valueEnd[T ~string | ~[]byte](text T) int {
	end := min(len(text), maxValueBytes)
	if end < len(text) {
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
	}
	return end
}
