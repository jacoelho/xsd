// Package xmlstream reads UTF-8 XML 1.0 documents as a stream of borrowed
// tokens. It expands element and attribute names, checks namespace bindings
// and rejects duplicate expanded attributes. It accepts Fifth Edition name
// characters. Namespace names are compared literally without URI validation,
// including relative names.
//
// Call [Reader.Reset] with an input and a [Config], then call [Reader.Next]
// until it returns io.EOF. Stopping earlier leaves the document unchecked.
// Call [Reader.Detach] to release the input. The reader never closes it.
// Set [Limits] for untrusted input. The caller controls blocking reads.
//
// [KindStart] carries an expanded name and attributes. [KindEnd] closes the
// most recent start. [KindCharData] carries decoded text, which can span
// multiple tokens. Literal line endings are normalized before expanding
// references. In attributes, literal tabs and line breaks become spaces.
// The reader accepts character references and the five predefined entities.
// DTDs and other entity names are unsupported. Optional comment and processing
// instruction tokens carry source spans only.
//
// Tokens and byte slices are read-only until the next advance, reset or
// detach. Plain text can alias the input window. Values that cross refills
// or need decoding can use scratch storage. Copy bytes with bytes.Clone or
// retain strings from [Reader.AttrValue] or [Reader.InternBytes].
//
// A failure is an [*Error], which carries its line and byte column.
// [LimitOf], [UnsupportedFeatureOf], [DocumentFailureOf], [IsInputFailure]
// and [IsMisuse] distinguish specific failures from other syntax errors.
package xmlstream
