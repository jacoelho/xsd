package lex

import (
	"strings"
)

// IsXMLWhitespaceByte reports whether b is XML whitespace.
func IsXMLWhitespaceByte(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r':
		return true
	default:
		return false
	}
}

// IsXMLWhitespaceBytes reports whether all bytes in data are XML whitespace.
func IsXMLWhitespaceBytes(data []byte) bool {
	for i := range data {
		if !IsXMLWhitespaceByte(data[i]) {
			return false
		}
	}
	return true
}

// TrimXMLWhitespace trims XML whitespace from both ends of s.
func TrimXMLWhitespace[T ~string | ~[]byte](s T) T {
	for len(s) > 0 && IsXMLWhitespaceByte(s[0]) {
		s = s[1:]
	}
	for len(s) > 0 && IsXMLWhitespaceByte(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}

// ReplaceXMLWhitespace replaces non-space XML whitespace with spaces.
func ReplaceXMLWhitespace(s string) string {
	i := indexNonSpaceXMLWhitespace(s)
	if i < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	b.WriteString(s[:i])
	for ; i < len(s); i++ {
		if isNonSpaceXMLWhitespaceByte(s[i]) {
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func indexNonSpaceXMLWhitespace(s string) int {
	for i := range len(s) {
		if isNonSpaceXMLWhitespaceByte(s[i]) {
			return i
		}
	}
	return -1
}

// isNonSpaceXMLWhitespaceByte reports whether b is XML whitespace other than space.
func isNonSpaceXMLWhitespaceByte(b byte) bool {
	switch b {
	case '\t', '\n', '\r':
		return true
	default:
		return false
	}
}

const shortCollapseBytes = 64

// CollapseXMLWhitespace replaces XML whitespace runs with one space and trims both ends.
func CollapseXMLWhitespace(s string) string {
	trimmed := TrimXMLWhitespace(s)
	size, changed := collapseSize(trimmed)
	if !changed {
		if len(s) == len(trimmed) {
			return s
		}
		// Identity tables can retain the result long after the padded input expires.
		return strings.Clone(trimmed)
	}
	if size <= shortCollapseBytes {
		return collapseShort(trimmed)
	}
	var b strings.Builder
	b.Grow(size)
	for field := range XMLFieldsSeq(trimmed) {
		if b.Len() != 0 {
			b.WriteByte(' ')
		}
		b.WriteString(field)
	}
	return b.String()
}

func collapseShort(trimmed string) string {
	var buf [shortCollapseBytes]byte
	out := buf[:0]
	for field := range XMLFieldsSeq(trimmed) {
		if len(out) != 0 {
			out = append(out, ' ')
		}
		out = append(out, field...)
	}
	return string(out)
}

// collapseSize measures trimmed text. Once a change is found, text that
// fits on the stack needs only an upper bound. Larger results must not
// retain storage proportional to the input's whitespace.
func collapseSize(s string) (int, bool) {
	size := len(s)
	changed := false
	// The first byte and the byte after each run are non-whitespace.
	for i := 1; i < len(s); {
		if !IsXMLWhitespaceByte(s[i]) {
			i++
			continue
		}
		end := i + 1
		for end < len(s) && IsXMLWhitespaceByte(s[end]) {
			end++
		}
		size -= end - i - 1
		changed = changed || s[i] != ' ' || end != i+1
		if changed && size <= shortCollapseBytes {
			break
		}
		i = end + 1
	}
	return size, changed
}
