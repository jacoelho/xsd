package lex

import (
	"iter"
)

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
