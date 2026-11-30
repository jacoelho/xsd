// Package lex owns shared XML lexical predicates.
package lex

import (
	"iter"
	"slices"
	"strings"
	"unicode/utf8"
)

// IsNameTerminator reports whether b ends an XML name in a tag context.
func IsNameTerminator(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '/', '>', '=':
		return true
	default:
		return false
	}
}

// IsXMLWhitespaceByte reports whether b is XML whitespace.
func IsXMLWhitespaceByte(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r':
		return true
	default:
		return false
	}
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

// IsXMLWhitespaceBytes reports whether all bytes in data are XML whitespace.
func IsXMLWhitespaceBytes(data []byte) bool {
	for i := range data {
		if !IsXMLWhitespaceByte(data[i]) {
			return false
		}
	}
	return true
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

// XMLFieldsSeq returns fields split on XML whitespace.
func XMLFieldsSeq(s string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for start := 0; ; {
			field, next, ok := NextXMLField(s, start)
			if !ok || !yield(field) {
				return
			}
			start = next
		}
	}
}

// NextXMLField returns the first field of s at or after the offset start,
// where XML whitespace separates fields, and the offset to continue from. It
// reports false when only XML whitespace remains.
func NextXMLField[T ~string | ~[]byte](s T, start int) (field T, next int, ok bool) {
	// The unsigned comparisons prove both byte reads in bounds for any start.
	for uint(start) < uint(len(s)) && IsXMLWhitespaceByte(s[start]) {
		start++
	}
	if start == len(s) {
		return field, start, false
	}
	next = start
	for uint(next) < uint(len(s)) && !IsXMLWhitespaceByte(s[next]) {
		next++
	}
	return s[start:next], next, true
}

// XMLFieldCount returns the number of fields XMLFieldsSeq yields for s.
func XMLFieldCount(s string) int {
	count := 0
	inField := false
	for i := range len(s) {
		if IsXMLWhitespaceByte(s[i]) {
			inField = false
			continue
		}
		if !inField {
			count++
			inField = true
		}
	}
	return count
}

// QName is a lexical XML QName split at its colon. Prefix is empty exactly
// when the name has no prefix.
type QName struct {
	Prefix string
	Local  string
}

// SplitQName splits s into its prefix and local part and reports whether s is
// an XML QName. The result is the zero QName when it is not.
func SplitQName(s string) (QName, bool) {
	prefix, local, prefixed := strings.Cut(s, ":")
	if !prefixed {
		prefix, local = "", s
	} else if !IsNCName(prefix) {
		return QName{}, false
	}
	if !IsNCName(local) {
		return QName{}, false
	}
	return QName{Prefix: prefix, Local: local}, true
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

func indexNonSpaceXMLWhitespace(s string) int {
	for i := range len(s) {
		if isNonSpaceXMLWhitespaceByte(s[i]) {
			return i
		}
	}
	return -1
}

// IsXMLChar reports whether r is an XML character.
func IsXMLChar(r rune) bool {
	return r == '\t' ||
		r == '\n' ||
		r == '\r' ||
		(r >= 0x20 && r <= 0xD7FF) ||
		(r >= 0xE000 && r <= 0xFFFD) ||
		(r >= 0x10000 && r <= 0x10FFFF)
}

// RuneRange is an inclusive range of code points.
type RuneRange struct {
	Lo, Hi rune
}

// xmlNameStartCharRanges is XML 1.0 (Fifth Edition) production [4] in
// ascending order; TestXMLNameRangesMatchNamePredicates checks it against
// isXMLNameStartChar.
var xmlNameStartCharRanges = [...]RuneRange{
	{':', ':'}, {'A', 'Z'}, {'_', '_'}, {'a', 'z'},
	{0xC0, 0xD6}, {0xD8, 0xF6}, {0xF8, 0x2FF}, {0x370, 0x37D},
	{0x37F, 0x1FFF}, {0x200C, 0x200D}, {0x2070, 0x218F}, {0x2C00, 0x2FEF},
	{0x3001, 0xD7FF}, {0xF900, 0xFDCF}, {0xFDF0, 0xFFFD}, {0x10000, 0xEFFFF},
}

// xmlNameCharExtraRanges is XML 1.0 (Fifth Edition) production [4a] minus
// production [4].
var xmlNameCharExtraRanges = [...]RuneRange{
	{'-', '.'}, {'0', '9'}, {0xB7, 0xB7}, {0x300, 0x36F}, {0x203F, 0x2040},
}

// XMLNameStartCharRanges returns the code points that can start an XML Name,
// as ascending disjoint ranges.
func XMLNameStartCharRanges() []RuneRange {
	return slices.Clone(xmlNameStartCharRanges[:])
}

// XMLNameCharRanges returns the code points that can appear in an XML Name,
// as ranges that may be unordered but are disjoint.
func XMLNameCharRanges() []RuneRange {
	return slices.Concat(xmlNameStartCharRanges[:], xmlNameCharExtraRanges[:])
}

// isXMLNameStartChar reports whether r can start an XML Name. Name classes
// follow XML 1.0 Fifth Edition production [4] for every consumer (I-020).
func isXMLNameStartChar(r rune) bool {
	switch {
	case r == ':', r == '_',
		inRuneRange(r, 'A', 'Z'),
		inRuneRange(r, 'a', 'z'),
		inRuneRange(r, 0xC0, 0xD6),
		inRuneRange(r, 0xD8, 0xF6),
		inRuneRange(r, 0xF8, 0x2FF),
		inRuneRange(r, 0x370, 0x37D),
		inRuneRange(r, 0x37F, 0x1FFF),
		inRuneRange(r, 0x200C, 0x200D),
		inRuneRange(r, 0x2070, 0x218F),
		inRuneRange(r, 0x2C00, 0x2FEF),
		inRuneRange(r, 0x3001, 0xD7FF),
		inRuneRange(r, 0xF900, 0xFDCF),
		inRuneRange(r, 0xFDF0, 0xFFFD),
		inRuneRange(r, 0x10000, 0xEFFFF):
		return true
	default:
		return false
	}
}

func inRuneRange(r, first, last rune) bool {
	return r >= first && r <= last
}

// isXMLNameChar reports whether r can appear in an XML Name.
func isXMLNameChar(r rune) bool {
	return isXMLNameStartChar(r) ||
		r == '-' ||
		r == '.' ||
		(r >= '0' && r <= '9') ||
		r == 0xB7 ||
		(r >= 0x0300 && r <= 0x036F) ||
		(r >= 0x203F && r <= 0x2040)
}

// IsXMLName reports whether s is an XML Name.
func IsXMLName(s string) bool {
	return isName(s, xmlName)
}

// IsNCName reports whether s is an XML NCName.
func IsNCName(s string) bool {
	return isName(s, ncName)
}

type nameKind uint8

const (
	xmlName nameKind = iota
	ncName
)

func isName(s string, kind nameKind) bool {
	return isNameBytes([]byte(s), kind)
}

type namePosition uint8

const (
	nameFirstPosition namePosition = iota
	nameSubsequentPosition
)

func (k nameKind) acceptsRune(r rune, position namePosition) bool {
	if k == ncName && r == ':' {
		return false
	}
	if position == nameFirstPosition {
		return isXMLNameStartChar(r)
	}
	return isXMLNameChar(r)
}

// IsNMTOKEN reports whether s is an XML NMTOKEN.
func IsNMTOKEN(s string) bool {
	return IsNMTOKENBytes([]byte(s))
}

// IsLanguage reports whether s matches the lexical space of xs:language.
func IsLanguage(s string) bool {
	kind := primaryLanguageSubtag
	for part := range strings.SplitSeq(s, "-") {
		if !kind.valid(part) {
			return false
		}
		kind = subsequentLanguageSubtag
	}
	return true
}

type languageSubtagKind uint8

const (
	primaryLanguageSubtag languageSubtagKind = iota
	subsequentLanguageSubtag
)

func (k languageSubtagKind) valid(part string) bool {
	if part == "" || len(part) > 8 {
		return false
	}
	for i := range len(part) {
		if !k.accepts(part[i]) {
			return false
		}
	}
	return true
}

func (k languageSubtagKind) accepts(c byte) bool {
	return isASCIILetter(c) || k == subsequentLanguageSubtag && isASCIIDigit(c)
}

// IsXMLNameBytes reports whether b is an XML Name.
func IsXMLNameBytes(b []byte) bool {
	return isNameBytes(b, xmlName)
}

// IsNCNameBytes reports whether b is an XML NCName.
func IsNCNameBytes(b []byte) bool {
	return isNameBytes(b, ncName)
}

func isNameBytes(b []byte, kind nameKind) bool {
	if len(b) == 0 {
		return false
	}
	if b[0] >= utf8.RuneSelf {
		return isNameBytesUnicode(b, kind, nameFirstPosition)
	}
	if !kind.acceptsASCII(b[0], nameFirstPosition) {
		return false
	}
	for i := 1; i < len(b); i++ {
		if b[i] >= utf8.RuneSelf {
			return isNameBytesUnicode(b[i:], kind, nameSubsequentPosition)
		}
		if !kind.acceptsASCII(b[i], nameSubsequentPosition) {
			return false
		}
	}
	return true
}

func isNameBytesUnicode(b []byte, kind nameKind, position namePosition) bool {
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		if r == utf8.RuneError && size == 1 {
			return false
		}
		if !kind.acceptsRune(r, position) {
			return false
		}
		position = nameSubsequentPosition
		b = b[size:]
	}
	return true
}

func (k nameKind) acceptsASCII(c byte, position namePosition) bool {
	if k == ncName {
		if position == nameFirstPosition {
			return IsASCIINCNameStart(c)
		}
		return IsASCIINCNameChar(c)
	}
	if position == nameFirstPosition {
		return isASCIIXMLNameStart(c)
	}
	return IsASCIIXMLNameChar(c)
}

// IsNMTOKENBytes reports whether b is an XML NMTOKEN.
func IsNMTOKENBytes(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for i, c := range b {
		if c >= utf8.RuneSelf {
			return isNMTOKENBytesUnicode(b[i:])
		}
		if !IsASCIIXMLNameChar(c) {
			return false
		}
	}
	return true
}

func isNMTOKENBytesUnicode(b []byte) bool {
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		if r == utf8.RuneError && size == 1 {
			return false
		}
		if !isXMLNameChar(r) {
			return false
		}
		b = b[size:]
	}
	return true
}

// isASCIIXMLNameStart reports whether c starts an ASCII XML Name.
func isASCIIXMLNameStart(c byte) bool {
	return c == ':' || IsASCIINCNameStart(c)
}

// IsASCIIXMLNameChar reports whether c can appear in an ASCII XML Name.
func IsASCIIXMLNameChar(c byte) bool {
	return isASCIIXMLNameStart(c) || c == '-' || c == '.' || ('0' <= c && c <= '9')
}

// IsASCIINCNameStart reports whether c starts an ASCII XML NCName.
func IsASCIINCNameStart(c byte) bool {
	return c == '_' || ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z')
}

// IsASCIINCNameChar reports whether c can appear in an ASCII XML NCName.
func IsASCIINCNameChar(c byte) bool {
	return IsASCIINCNameStart(c) || c == '-' || c == '.' || ('0' <= c && c <= '9')
}

func isASCIILetter(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}
