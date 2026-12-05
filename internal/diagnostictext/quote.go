// Package diagnostictext bounds and escapes the values that diagnostics
// quote, and bounds the lists they show. It owns no message text, diagnostic
// code or category: each owner writes its own messages, and xsderrors owns
// their codes and presentation.
package diagnostictext

import (
	"strconv"
	"unicode/utf8"
)

const (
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

// QuoteParts returns Quote of the concatenated parts without allocating their
// complete concatenation.
func QuoteParts(parts ...string) string {
	// valueEnd reads a character that starts at maxValueBytes or before it, so
	// a prefix of maxValueBytes+utf8.UTFMax bytes decides the cut as the whole
	// concatenation does.
	const prefixBytes = maxValueBytes + utf8.UTFMax
	prefix := make([]byte, 0, prefixBytes)
	for _, part := range parts {
		prefix = append(prefix, part[:min(len(part), prefixBytes-len(prefix))]...)
		if len(prefix) == prefixBytes {
			break
		}
	}
	return Quote(prefix)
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
// maxValueBytes, backed off to the start of a character the cut would split.
// Bytes that start no character are shown one escape each, so no cut splits
// them.
func valueEnd[T ~string | ~[]byte](text T) int {
	if len(text) <= maxValueBytes {
		return len(text)
	}
	for start := maxValueBytes; start > maxValueBytes-utf8.UTFMax; start-- {
		if !utf8.RuneStart(text[start]) {
			continue
		}
		_, size := utf8.DecodeRuneInString(string(text[start:min(start+utf8.UTFMax, len(text))]))
		if start+size > maxValueBytes {
			return start
		}
		break
	}
	return maxValueBytes
}
