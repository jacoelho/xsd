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

// TrimXMLWhitespaceString trims XML whitespace from both ends of s.
func TrimXMLWhitespaceString(s string) string {
	start := 0
	for start < len(s) && IsXMLWhitespaceByte(s[start]) {
		start++
	}
	end := len(s)
	for end > start && IsXMLWhitespaceByte(s[end-1]) {
		end--
	}
	return s[start:end]
}

// TrimXMLWhitespaceBytes trims XML whitespace from both ends of b.
func TrimXMLWhitespaceBytes(b []byte) []byte {
	start := 0
	for start < len(b) && IsXMLWhitespaceByte(b[start]) {
		start++
	}
	end := len(b)
	for end > start && IsXMLWhitespaceByte(b[end-1]) {
		end--
	}
	return b[start:end]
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

// CollapseXMLWhitespace replaces XML whitespace runs with one space and trims both ends.
func CollapseXMLWhitespace(s string) string {
	i := firstXMLWhitespaceCollapseChange(s)
	if i < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	b.WriteString(s[:i])
	pendingSpace := false
	for ; i < len(s); i++ {
		if IsXMLWhitespaceByte(s[i]) {
			if b.Len() > 0 {
				pendingSpace = true
			}
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func firstXMLWhitespaceCollapseChange(s string) int {
	for i := 0; i < len(s); {
		if !IsXMLWhitespaceByte(s[i]) {
			i++
			continue
		}
		end := i + 1
		for end < len(s) && IsXMLWhitespaceByte(s[end]) {
			end++
		}
		if xmlWhitespaceRunNeedsCollapse(s, i, end) {
			return i
		}
		i = end
	}
	return -1
}

func xmlWhitespaceRunNeedsCollapse(s string, start, end int) bool {
	return start == 0 || end == len(s) || end-start > 1 || isNonSpaceXMLWhitespaceByte(s[start])
}
