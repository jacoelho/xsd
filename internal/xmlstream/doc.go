// Package xmlstream reads an XML 1.0 document in UTF-8 as a stream of
// borrowed tokens through a Reader. It owns tokenization, the XML declaration
// and prolog policy, line-ending normalization and token positions,
// namespace admission, duplicate-attribute detection, document topology, the
// limits it enforces and the classification of its own failures.
//
// It does not own XML character, name or whitespace classes, which it takes
// from internal/lex, nor the text or codes of diagnostics, which its
// consumers choose for each failure class. It knows no schema: the symbols a
// consumer attaches through NameSymbols are opaque to it.
package xmlstream
