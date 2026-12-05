package lex

import (
	"slices"
	"unicode/utf8"
)

// IsXMLName reports whether s is an XML Name.
func IsXMLName(s string) bool {
	return isName(s, xmlName)
}

// IsNCName reports whether s is an XML NCName.
func IsNCName(s string) bool {
	return isName(s, ncName)
}

// IsNMTOKEN reports whether s is an XML NMTOKEN.
func IsNMTOKEN(s string) bool {
	return IsNMTOKENBytes([]byte(s))
}

// IsXMLNameBytes reports whether b is an XML Name.
func IsXMLNameBytes(b []byte) bool {
	return isNameBytes(b, xmlName)
}

// IsNCNameBytes reports whether b is an XML NCName.
func IsNCNameBytes(b []byte) bool {
	return isNameBytes(b, ncName)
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

type nameKind uint8

const (
	xmlName nameKind = iota
	ncName
)

func isName(s string, kind nameKind) bool {
	return isNameBytes([]byte(s), kind)
}

func isNameBytes(b []byte, kind nameKind) bool {
	if len(b) == 0 {
		return false
	}
	if b[0] >= utf8.RuneSelf {
		return isNameBytesUnicode(b, kind, nameFirstPosition)
	}
	if !kind.acceptsASCIIStart(b[0]) {
		return false
	}
	for i := 1; i < len(b); i++ {
		if b[i] >= utf8.RuneSelf {
			return isNameBytesUnicode(b[i:], kind, nameSubsequentPosition)
		}
		if !kind.acceptsASCIIChar(b[i]) {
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

type namePosition uint8

const (
	nameFirstPosition namePosition = iota
	nameSubsequentPosition
)

func (k nameKind) admitsColon() bool {
	return k == xmlName
}

func (k nameKind) acceptsASCIIStart(c byte) bool {
	return IsASCIINCNameStart(c) || c == ':' && k.admitsColon()
}

func (k nameKind) acceptsASCIIChar(c byte) bool {
	return IsASCIINCNameChar(c) || c == ':' && k.admitsColon()
}

func (k nameKind) acceptsRune(r rune, position namePosition) bool {
	if r == ':' && !k.admitsColon() {
		return false
	}
	if position == nameFirstPosition {
		return isXMLNameStartChar(r)
	}
	return isXMLNameChar(r)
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

// IsASCIIXMLNameChar reports whether c can appear in an ASCII XML Name.
func IsASCIIXMLNameChar(c byte) bool {
	return isASCIIXMLNameStart(c) || c == '-' || c == '.' || ('0' <= c && c <= '9')
}

// isASCIIXMLNameStart reports whether c starts an ASCII XML Name.
func isASCIIXMLNameStart(c byte) bool {
	return c == ':' || IsASCIINCNameStart(c)
}

// IsASCIINCNameStart reports whether c starts an ASCII XML NCName.
func IsASCIINCNameStart(c byte) bool {
	return c == '_' || ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z')
}

// IsASCIINCNameChar reports whether c can appear in an ASCII XML NCName.
func IsASCIINCNameChar(c byte) bool {
	return IsASCIINCNameStart(c) || c == '-' || c == '.' || ('0' <= c && c <= '9')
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

// IsNameDelimiter reports whether b can follow an XML name in a well-formed
// tag: XML whitespace, '/', '>', or '='.
func IsNameDelimiter(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '/', '>', '=':
		return true
	default:
		return false
	}
}

// RuneRange is an inclusive range of code points.
type RuneRange struct {
	Lo, Hi rune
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
