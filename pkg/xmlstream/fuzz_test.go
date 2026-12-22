package xmlstream

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// FuzzReader exercises the public Reader lifecycle against arbitrary XML and
// requires the token stream and final outcome to be independent of how the
// input reader splits its bytes and of what it writes to the part of a buffer
// it does not fill, and every token position to have line and
// column at least 1 and match the source position of the token's first byte,
// with comments and processing instructions both discarded and emitted.
// chunks cycles through read lengths; an empty chunks reads the whole input and
// is the reference. Attaching name symbols must change no token or outcome,
// and every symbol read must be zero or the one given for that name.
func FuzzReader(f *testing.F) {
	for _, seed := range []string{
		`<root/>`,
		`<?xml version="1.0"?><root a="&amp;">text</root>`,
		`<root><![CDATA[x<y]]><!--c--><?pi v?></root>`,
		`<root><a/><b attr="value">text</b></root>`,
		`<p:r xmlns:p="urn:a" a="1" p:b="2"><c xmlns="urn:b" d="3" p:e="4"/></p:r>`,
		"\n<root>\r\n<a/>\r<![CDATA[\n]]></root>",
		`<root/> `,
	} {
		f.Add(seed, []byte(nil))
		f.Add(seed, []byte{1})
	}
	for _, seed := range []string{
		`<a:b c:d="1"></a:b>`,
		`<π:名 é="1"/>`,
		`<a:b:c/>`,
		`<1a/>`,
	} {
		for _, chunk := range []byte{1, 2, 3} {
			f.Add(seed, []byte{chunk})
		}
	}
	f.Fuzz(func(t *testing.T, input string, chunks []byte) {
		if len(input) > 4096 {
			t.Skip()
		}
		sizes := make([]int, len(chunks))
		for i, size := range chunks {
			sizes[i] = int(size)
		}
		for _, config := range []Config{{}, {EmitCommentPI: true}} {
			whole, wholeErr := recordReader(strings.NewReader(input), config, 4096)
			chunked, chunkedErr := recordReader(newChunkedReader(strings.NewReader(input), sizes...), config, 4096)
			scratched, scratchedErr := recordReader(scratchInput.open(input), config, 4096)
			// Neither config sets a token or input limit, and chunkedReader never makes
			// enough empty reads to trip no-progress, so every outcome is compared.
			symboled, symboledErr := recordReaderSymbols(newSpellingSymbols(1), strings.NewReader(input), config, 4096)
			for _, err := range []error{wholeErr, chunkedErr, scratchedErr, symboledErr} {
				if errors.Is(err, errRecordedTokenLimit) {
					t.Fatalf("Reader.Next emitted more than 4096 tokens for %d input bytes", len(input))
				}
			}
			if errors.Is(symboledErr, errWrongSymbol) {
				t.Fatal(symboledErr)
			}
			if got, want := readerOutcome(symboledErr), readerOutcome(wholeErr); got != want {
				t.Fatalf("outcome with name symbols = %s, without = %s", got, want)
			}
			if len(symboled) != len(whole) {
				t.Fatalf("tokens with name symbols = %d, without = %d", len(symboled), len(whole))
			}
			for i := range whole {
				if symboled[i] != whole[i] {
					t.Fatalf("token %d with name symbols = %+v, without = %+v", i, symboled[i], whole[i])
				}
			}
			for _, split := range []struct {
				name   string
				tokens []recordedToken
				err    error
			}{{"chunked", chunked, chunkedErr}, {"scratch", scratched, scratchedErr}} {
				if got, want := readerOutcome(split.err), readerOutcome(wholeErr); got != want {
					t.Fatalf("%s outcome = %s, whole outcome = %s", split.name, got, want)
				}
				if len(split.tokens) != len(whole) {
					t.Fatalf("%s tokens = %d, whole tokens = %d", split.name, len(split.tokens), len(whole))
				}
				for i := range whole {
					if split.tokens[i] != whole[i] {
						t.Fatalf("token %d %s = %+v, whole = %+v", i, split.name, split.tokens[i], whole[i])
					}
				}
			}
			for i := range whole {
				if whole[i].line < 1 || whole[i].column < 1 || whole[i].contentLine < 1 || whole[i].contentCol < 1 {
					t.Fatalf("token %d position = %d:%d, content position = %d:%d, want line and column at least 1", i, whole[i].line, whole[i].column, whole[i].contentLine, whole[i].contentCol)
				}
				if whole[i].kind == KindEnd && !strings.HasPrefix(input[whole[i].startOffset:], "</") {
					continue
				}
				if line, column := sourcePosition(input, whole[i].startOffset); whole[i].line != line || whole[i].column != column {
					t.Fatalf("token %d at offset %d position = %d:%d, want %d:%d", i, whole[i].startOffset, whole[i].line, whole[i].column, line, column)
				}
			}
		}
	})
}

// sourcePosition is the line and 1-based byte column of input[offset], with
// CR, LF and CRLF each ending one line and a leading byte order mark not
// counted as a column.
func sourcePosition(input string, offset int64) (line, column int64) {
	line, lineStart := int64(1), int64(0)
	if strings.HasPrefix(input, "\ufeff") {
		lineStart = int64(len("\ufeff"))
	}
	for i := lineStart; i < offset; i++ {
		switch input[i] {
		case '\r':
			line++
			lineStart = i + 1
		case '\n':
			if i == 0 || input[i-1] != '\r' {
				line++
			}
			lineStart = i + 1
		}
	}
	return line, offset - lineStart + 1
}

// recordedToken is a comparable copy of one Reader.Next token. Borrowed bytes
// are copied before the next read invalidates them.
type recordedToken struct {
	data        string
	attrs       string
	name        xml.Name
	startOffset int64
	endOffset   int64
	line        int64
	column      int64
	contentLine int64
	contentCol  int64
	kind        TokenKind
	textKind    characterDataKind
}

var errRecordedTokenLimit = errors.New("recorded token limit exceeded")

// recordReader drives the user lifecycle (Reset, Next, Detach)
// and returns every token produced before the first error. maxTokens <= 0
// does not bound the token count.
func recordReader(input io.Reader, config Config, maxTokens int) ([]recordedToken, error) {
	return recordReaderSymbols(nil, input, config, maxTokens)
}

var errWrongSymbol = errors.New("wrong name symbol")

// recordReaderSymbols is recordReader with symbols attached when non-nil. It
// fails with errWrongSymbol when the reader returns, for an element or an
// attribute, a symbol that is neither zero nor the one symbols gives the name.
func recordReaderSymbols(symbols *spellingSymbols, input io.Reader, config Config, maxTokens int) ([]recordedToken, error) {
	var reader Reader
	if symbols != nil {
		reader.SetNameSymbols(symbols)
	}
	if err := reader.Reset(input, config); err != nil {
		return nil, err
	}
	defer reader.Detach()
	var tokens []recordedToken
	for {
		tok, err := reader.Next()
		if IsEOF(err) {
			return tokens, nil
		}
		if err != nil {
			return tokens, err
		}
		if maxTokens > 0 && len(tokens) == maxTokens {
			return tokens, errRecordedTokenLimit
		}
		tokens = append(tokens, recordToken(&reader, tok))
		if symbols != nil && tok.Kind == KindStart {
			if err := checkStartSymbols(&reader, symbols, tok.Start.Name, tok.Start.Attr); err != nil {
				return tokens, err
			}
		}
	}
}

func checkStartSymbols(reader *Reader, symbols *spellingSymbols, element xml.Name, attrs []Attr) error {
	namespace, local := reader.StartSymbols()
	if err := checkNameSymbols(symbols, element, namespace, local); err != nil {
		return err
	}
	for i := range attrs {
		namespace, local := attrs[i].Symbols()
		if err := checkNameSymbols(symbols, attrs[i].Name, namespace, local); err != nil {
			return err
		}
	}
	return nil
}

func checkNameSymbols(symbols *spellingSymbols, name xml.Name, namespace, local uint32) error {
	if namespace != 0 && namespace != symbols.NamespaceSymbol(name.Space) {
		return fmt.Errorf("%w: {%s}%s namespace symbol = %d, want 0 or %d", errWrongSymbol, name.Space, name.Local, namespace, symbols.NamespaceSymbol(name.Space))
	}
	if local != 0 && local != symbols.LocalSymbol(name.Local) {
		return fmt.Errorf("%w: {%s}%s local symbol = %d, want 0 or %d", errWrongSymbol, name.Space, name.Local, local, symbols.LocalSymbol(name.Local))
	}
	return nil
}

func recordToken(reader *Reader, tok *Token) recordedToken {
	record := recordedToken{
		data:        string(tok.Data),
		startOffset: tok.StartOffset,
		endOffset:   tok.EndOffset,
		line:        tok.Line,
		column:      tok.Column,
		kind:        tok.Kind,
		textKind:    tok.textKind,
	}
	record.contentLine, record.contentCol = reader.ContentPos()
	switch tok.Kind {
	case KindStart:
		record.name = tok.Start.Name
		var attrs strings.Builder
		for i := range tok.Start.Attr {
			attr := &tok.Start.Attr[i]
			value, err := reader.AttrValue(attr)
			if err != nil {
				value = "<" + err.Error() + ">"
			}
			fmt.Fprintf(&attrs, "%s:%s=%q;", attr.Name.Space, attr.Name.Local, value)
		}
		record.attrs = attrs.String()
	case KindEnd:
		record.name = tok.end.name
	case KindCharData, KindComment, KindPI:
	}
	return record
}

// readerOutcome renders the observable parts of a lifecycle error.
func readerOutcome(err error) string {
	if err == nil {
		return "nil"
	}
	if xerr, ok := errors.AsType[*Error](err); ok {
		return fmt.Sprintf("kind=%d at %d:%d: %v", classOf(xerr), xerr.Line, xerr.Column, err)
	}
	return err.Error()
}

// FuzzReaderClosingTag requires a closing tag to be accepted exactly when it
// spells the name of the open element, optionally followed by white space, also
// after another element closed correctly. chunk is the length of every read, and
// 0 reads the whole input. The empty-element form, which closes no tag, tells
// whether the name itself is one the reader admits.
func FuzzReaderClosingTag(f *testing.F) {
	f.Add("a", byte(0), byte('X'), "", byte(0))
	f.Add("abc", byte(1), byte('X'), "\n", byte(0))
	f.Add("abcde", byte(4), byte('X'), "", byte(0))
	f.Add("abcdefgh", byte(4), byte('X'), " ", byte(0))
	f.Add("p:abcdefghi", byte(2), byte('X'), " ", byte(0))
	f.Add("abcdefghijklmnopq", byte(8), byte('X'), "r", byte(0))
	f.Add("p:abcdefghijklmnopq", byte(12), byte('X'), "", byte(7))
	f.Add("abcdefghijklmnopq", byte(16), byte('X'), "\t", byte(13))
	f.Add("π:名", byte(3), byte('X'), "", byte(1))
	f.Fuzz(func(t *testing.T, open string, at, replacement byte, inserted string, chunk byte) {
		if open == "" || len(open) > 256 || len(inserted) > 16 || strings.ContainsAny(open, " \t\r\n/<>") {
			t.Skip()
		}
		var sizes []int
		if chunk != 0 {
			sizes = []int{int(chunk)}
		}
		read := func(inner string) error {
			document := `<r xmlns:p="urn:a" xmlns:π="urn:a">` + inner + "</r>"
			var reader Reader
			if err := reader.Reset(newChunkedReader(strings.NewReader(document), sizes...), Config{}); err != nil {
				return err
			}
			return drainReader(&reader)
		}
		if read("<"+open+"/>") != nil {
			t.Skip()
		}
		matched := "<" + open + "></" + open + ">"
		i := int(at) % len(open)
		for _, closing := range []string{
			open,
			open[:i],
			open[:i] + string([]byte{replacement}) + open[i+1:],
			open[:i] + inserted + open[i:],
			open + inserted,
		} {
			if strings.ContainsAny(closing, "<>") {
				continue
			}
			want := strings.TrimRight(closing, " \t\r\n") == open
			if err := read(matched + "<" + open + "></" + closing + ">"); (err == nil) != want {
				t.Fatalf("<%s> closed by %q in reads of %d bytes: error %v, want accepted %t", open, closing, chunk, err, want)
			}
		}
	})
}

// chunkedReader serves at most sizes[i%len(sizes)] bytes on read i. Zero sizes
// produce empty reads, but never 100 in a row: the stream rejects that many as
// no progress, which would make the outcome depend on the chunk pattern.
type chunkedReader struct {
	src   io.Reader
	sizes []int
	reads int
	empty int
}

func newChunkedReader(src io.Reader, sizes ...int) *chunkedReader {
	return &chunkedReader{src: src, sizes: sizes}
}

func (r *chunkedReader) Read(p []byte) (int, error) {
	if len(r.sizes) == 0 {
		return r.src.Read(p)
	}
	size := r.sizes[r.reads%len(r.sizes)]
	r.reads++
	if size == 0 && r.empty < 99 {
		r.empty++
		return 0, nil
	}
	r.empty = 0
	return r.src.Read(p[:max(1, min(size, len(p)))])
}

// readerCase names one way of splitting the same input into reads.
type readerCase struct {
	name string
	open func(string) io.Reader
}

var (
	wholeInput   = readerCase{name: "whole", open: func(s string) io.Reader { return strings.NewReader(s) }}
	oneByteInput = readerCase{name: "one_byte", open: func(s string) io.Reader { return iotest.OneByteReader(strings.NewReader(s)) }}
	halfInput    = readerCase{name: "half", open: func(s string) io.Reader { return iotest.HalfReader(strings.NewReader(s)) }}
	dataErrInput = readerCase{name: "data_err", open: func(s string) io.Reader { return iotest.DataErrReader(strings.NewReader(s)) }}
	scratchInput = readerCase{name: "scratch", open: func(s string) io.Reader { return &scratchReader{src: strings.NewReader(s)} }}
)

// scratchReader uses the part of each buffer it does not fill as scratch
// space, which io.Reader permits: it overwrites every byte it does not return
// with fill, the whole buffer on the read that reports the end of input.
type scratchReader struct {
	src  io.Reader
	fill byte
}

func (r *scratchReader) Read(p []byte) (int, error) {
	n, err := r.src.Read(p)
	for i := n; i < len(p); i++ {
		p[i] = r.fill
	}
	return n, err
}

func chunkedInput(size int) readerCase {
	return readerCase{
		name: fmt.Sprintf("chunk_%d", size),
		open: func(s string) io.Reader { return newChunkedReader(strings.NewReader(s), size) },
	}
}
