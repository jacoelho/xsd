// Package lex owns the XML lexical classes the module shares: XML
// characters, whitespace and its normalization, the fields of a
// whitespace-separated list, XML names (Name, NCName, NMTOKEN and the split
// of a QName) and the syntax of xs:language. Its functions are pure and read
// strings or bytes the caller owns.
//
// It does not tokenize documents, which internal/xmlstream does, and does not
// decide datatype values or facets, which internal/value does.
package lex
