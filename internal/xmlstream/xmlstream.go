package xmlstream

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
)

// TokenKind identifies the parser token variant.
type TokenKind uint8

const (
	// KindStart is a start-element token.
	KindStart TokenKind = iota
	// KindEnd is an end-element token.
	KindEnd
	// KindCharData is a character-data token.
	KindCharData
	// KindComment is an XML comment token.
	KindComment
	// KindPI is a processing-instruction token.
	KindPI
)

const (
	maxByteStringCacheEntries = 512
	maxByteStringCacheLen     = 256
)

// CharacterDataKind preserves the lexical origin needed to distinguish legal
// document whitespace from decoded references and CDATA sections.
type CharacterDataKind uint8

const (
	// CharacterDataInvalid is not a character-data source.
	CharacterDataInvalid CharacterDataKind = iota
	// CharacterDataText contains only literal XML character data.
	CharacterDataText
	// CharacterDataReference contains at least one decoded entity or character reference.
	CharacterDataReference
	// CharacterDataCDATA comes from a CDATA section.
	CharacterDataCDATA
)

// Token is one borrowed parser token. Consumers must treat the token and its
// fields as read-only. Byte slices in token fields are valid only until the
// next parser call.
type Token struct {
	End   EndElement
	Start StartElement
	// Data is character data, or a processing instruction's target. Content
	// is a comment's text or a processing instruction's body.
	Data    []byte
	Content []byte
	// StartOffset and EndOffset delimit the token's source bytes in the
	// parser input. They are byte offsets in [StartOffset, EndOffset].
	StartOffset int
	EndOffset   int
	// Line and Column locate the token's first byte, both starting at 1;
	// Column counts bytes. The end token of an empty element has no bytes of
	// its own and is located at the element's closing '>'.
	Line     int
	Column   int
	Kind     TokenKind
	TextKind CharacterDataKind
}

// begin retires only the previous active payload. t must be zero or a produced
// token with zero inactive fields. Clear headers, never their borrowed backing:
// a publisher may already have prepared its next payload in that same storage.
func (t *Token) begin(kind TokenKind, line, column int) {
	switch t.Kind {
	case KindStart:
		t.Start = StartElement{}
	case KindEnd:
		t.End = EndElement{}
	case KindCharData:
		t.Data = nil
		t.TextKind = CharacterDataInvalid
	case KindPI:
		t.Data = nil
		t.Content = nil
	case KindComment:
		t.Content = nil
	}
	t.StartOffset = 0
	t.EndOffset = 0
	t.Kind = kind
	t.Line = line
	t.Column = column
}

var (
	errUnsupportedEntityReference = errors.New("unsupported entity reference")
	errXMLAttributeLimit          = errors.New("XML attribute count limit exceeded")
	errXMLInputLimit              = errors.New("XML input byte limit exceeded")
	errXMLTokenLimit              = errors.New("XML token byte limit exceeded")
	errXMLDepthLimit              = errors.New("XML nesting depth limit exceeded")
	errXMLCommentMode             = errors.New("XML comment mode is invalid")
	errXMLNegativeLimit           = errors.New("XML parser limit cannot be negative")
)

var (
	doctypeDirective = []byte("DOCTYPE")
	xmlPITarget      = []byte(xmlPrefix)
)

// parser tokenizes XML into borrowed stream tokens for Reader.
type parser struct {
	values *cache
	names  *nameCache
	// expectedEnd is the open element's name, supplied by Reader before each
	// token. It only lets an end tag that spells it skip interning; Reader
	// still owns topology and the closing-name match.
	expectedEnd       lexicalName
	pendingEnd        EndElement
	attrs             []Attr
	nameBuf           []byte
	attrValueBuf      []byte
	attrValueEnds     []int
	attrValueRetained []bool
	entityBuf         []byte
	textBuf           []byte
	directive         []byte
	br                byteStream
	cdataChunkOffset  int
	// maxAttrs is the attribute bound of one start tag, from attributeBound.
	maxAttrs         int
	maxTokenBytes    int64
	retainedBytes    int64
	cdataMatched     int
	reference        referenceContent
	cdataOffset      int
	pendingEndOffset int
	// nameSymbol is the local symbol of the name readName last returned, and
	// startSymbol that of the start tag being read.
	nameSymbol             uint32
	startSymbol            uint32
	inCDATA                bool
	atStart                bool
	tokenBoundsAttrs       bool
	commentMode            CommentMode
	emitPI                 bool
	lazyAttrValue          bool
	skipOrdinaryAttrValues bool
}

const (
	// attrRecordBytes is what the reader holds for one attribute of a start
	// tag beyond its charged name and value bytes: the Attr, its value end
	// offset and retained flag, its resolved name, and its duplicate-set
	// entry.
	attrRecordBytes = 176
	// unchargedAttrRecords is the number of attributes every token limit
	// admits. Their records are fixed reader state, as the read window is, so
	// a limit below one record still measures lexical bytes and admits an
	// ordinary start tag.
	unchargedAttrRecords = 16
)

// Limits bounds parser-owned input and token state. Zero disables a limit;
// production callers are responsible for supplying normalized finite values.
type Limits struct {
	MaxInputBytes int64
	// MaxTokenBytes bounds the name, value and payload bytes of one token.
	// It also bounds the attribute records of one start tag, at 176 bytes
	// each: a start tag with more than 16 attributes and more than
	// MaxTokenBytes/176 exceeds it, whatever MaxAttrs allows.
	MaxTokenBytes int64
	// MaxAttrs is the consumer's bound on the attributes of one start tag.
	// The reader's memory for them is bounded by MaxTokenBytes without it.
	MaxAttrs int
	// MaxDepth bounds admitted element nesting. Zero leaves the bound
	// disabled; production callers should provide a finite value.
	MaxDepth int
	// MaxRetained bounds slice and namespace storage retained by Reset.
	// Zero uses the package default.
	MaxRetained int
}

// CommentMode controls whether comments are discarded or exposed as tokens.
// Discard mode validates XML syntax without retaining comment payload bytes;
// bounded discard additionally applies MaxTokenBytes to normalized payload;
// emit mode applies that bound and exposes the payload in the borrowed token.
type CommentMode uint8

const (
	// CommentModeDiscard validates comments without retaining or charging payload bytes.
	CommentModeDiscard CommentMode = iota
	// CommentModeBoundedDiscard validates and charges normalized comment payload bytes without retaining them.
	CommentModeBoundedDiscard
	// CommentModeEmit validates, charges, and exposes comments as borrowed tokens.
	CommentModeEmit
)

// Config defines one parser input lifecycle. Modes cannot change after reset.
type Config struct {
	Limits         Limits
	CommentMode    CommentMode
	EmitPI         bool
	LazyAttrValues bool
	// SkipOrdinaryAttrValues validates ordinary attribute values but does not
	// retain their decoded bytes. Namespace declarations and xml:space remain
	// retained for namespace admission and formatting decisions.
	SkipOrdinaryAttrValues bool
}

// reset atomically prepares p to read r with one validated configuration.
func (p *parser) reset(r io.Reader, names *nameCache, values *cache, config Config) error {
	limits := config.Limits
	if r == nil {
		p.detach()
		return errNilReader()
	}
	p.names = names
	p.values = values
	p.expectedEnd = lexicalName{}
	p.pendingEnd = EndElement{}
	p.pendingEndOffset = 0
	p.resetBuffers()
	p.br.reset(r, limits.MaxInputBytes)
	p.maxAttrs, p.tokenBoundsAttrs = attributeBound(limits)
	p.maxTokenBytes = limits.MaxTokenBytes
	p.retainedBytes = 0
	p.cdataMatched = 0
	p.cdataOffset = 0
	p.cdataChunkOffset = 0
	p.reference = referenceContent{}
	p.inCDATA = false
	p.atStart = true
	p.commentMode = config.CommentMode
	p.emitPI = config.EmitPI
	p.lazyAttrValue = config.LazyAttrValues
	p.skipOrdinaryAttrValues = config.SkipOrdinaryAttrValues
	if err := p.prepareXMLProlog(); err != nil {
		p.detach()
		return err
	}
	return nil
}

// attributeBound returns the most attributes one start tag may carry and
// whether MaxTokenBytes rather than MaxAttrs sets that bound. Deriving it
// from the token limit keeps the records of one start tag within that limit
// for every configuration, whether or not the consumer sets MaxAttrs.
func attributeBound(limits Limits) (bound int, byTokenBytes bool) {
	bound = math.MaxInt
	if limits.MaxAttrs > 0 {
		bound = limits.MaxAttrs
	}
	if limits.MaxTokenBytes > 0 {
		records := max(limits.MaxTokenBytes/attrRecordBytes, unchargedAttrRecords)
		if records < int64(bound) {
			return int(records), true
		}
	}
	return bound, false
}

// resetBuffers clears parser scratch and drops capacities above the bounded
// reuse thresholds. Reset and detach share this owner so an idle reader does
// not retain a large token indefinitely while ordinary small tokens remain
// reusable across inputs.
func (p *parser) resetBuffers() {
	p.nameBuf = resetRetainedBytes(p.nameBuf)
	p.attrValueBuf = resetRetainedBytes(p.attrValueBuf)
	p.attrValueEnds = resetRetainedSlice(p.attrValueEnds)
	p.attrValueRetained = resetRetainedSlice(p.attrValueRetained)
	p.entityBuf = resetRetainedBytes(p.entityBuf)
	p.textBuf = resetRetainedBytes(p.textBuf)
	p.directive = resetRetainedBytes(p.directive)
	p.attrs = resetRetainedSlice(p.attrs)
}

// detach drops references to the current input while retaining bounded parser
// buffers for reuse.
func (p *parser) detach() {
	p.br.detach()
	p.resetBuffers()
	p.names = nil
	p.values = nil
	p.expectedEnd = lexicalName{}
	p.pendingEnd = EndElement{}
	p.pendingEndOffset = 0
	p.inCDATA = false
	p.cdataOffset = 0
	p.cdataChunkOffset = 0
	p.reference = referenceContent{}
	p.atStart = false
	p.cdataMatched = 0
	p.retainedBytes = 0
	p.maxAttrs = 0
	p.tokenBoundsAttrs = false
	p.maxTokenBytes = 0
	p.commentMode = CommentModeDiscard
	p.emitPI = false
	p.lazyAttrValue = false
	p.skipOrdinaryAttrValues = false
}

// next fills dst with the next token. Returned token byte slices are valid
// until the next call to Next or Reset. On error dst is unspecified; Reader
// clears its owned token before exposing the error.
//
//nolint:gocognit,funlen // This loop owns parser state; splitting it adds a call to every token transition.
func (p *parser) next(dst *Token) error {
	clear(p.attrs)
	p.attrs = p.attrs[:0]
	if p.inCDATA {
		p.retainedBytes = 0
		// The pending ']' bytes that open this chunk are the bytes just
		// before the next unread byte, all on its line.
		line, col := p.br.nextBytePos()
		return p.readCDATAChunk(dst, line, col-p.cdataMatched)
	}
	if p.pendingEnd.Name.Local != "" {
		end := p.pendingEnd
		start := p.pendingEndOffset
		p.pendingEnd = EndElement{}
		p.pendingEndOffset = 0
		line, col := p.br.pos()
		dst.begin(KindEnd, line, col)
		dst.End = end
		p.withTokenSpan(dst, start)
		return nil
	}
	for {
		tokenStart := p.br.offset()
		line, col := p.br.nextBytePos()
		p.retainedBytes = 0
		b, err := p.br.readByte()
		if err != nil {
			return err
		}
		if b != '<' {
			p.atStart = false
			if charErr := p.readCharData(dst, b, line, col); charErr != nil {
				return charErr
			}
			p.withTokenSpan(dst, tokenStart)
			return nil
		}
		next, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF after <", err)
		}
		switch next {
		case '/':
			end, err := p.readEndElement()
			if err != nil {
				return err
			}
			p.atStart = false
			dst.begin(KindEnd, line, col)
			dst.End = end
			p.withTokenSpan(dst, tokenStart)
			return nil
		case '!':
			skip, err := p.readMarkup(dst, line, col)
			if err != nil {
				return err
			}
			p.atStart = false
			if skip {
				continue
			}
			if dst.Kind != KindCharData {
				p.withTokenSpan(dst, tokenStart)
			}
			return nil
		case '?':
			position := processingInstructionWithinDocument
			if p.atStart {
				position = processingInstructionAtDocumentStart
			}
			skip, err := p.readPI(dst, position, line, col)
			if err != nil {
				return err
			}
			p.atStart = false
			if skip {
				continue
			}
			p.withTokenSpan(dst, tokenStart)
			return nil
		default:
			name, selfClosing, err := p.readStartElement(next)
			if err != nil {
				return err
			}
			p.atStart = false
			if selfClosing {
				p.pendingEnd = EndElement{Name: name}
				p.pendingEndOffset = tokenStart
			}
			dst.begin(KindStart, line, col)
			dst.Start = StartElement{Name: name, Attr: p.attrs}
			p.withTokenSpan(dst, tokenStart)
			return nil
		}
	}
}

func (p *parser) withTokenSpan(token *Token, start int) {
	token.StartOffset = start
	token.EndOffset = p.br.offset()
}

// pos returns the current parser line and byte column.
func (p *parser) pos() (line, column int) {
	return p.br.pos()
}

// IsEOF reports whether err is io.EOF itself. Reader.Next returns io.EOF itself
// at the end of input; every other error, one that wraps or joins io.EOF
// included, is a failure.
func IsEOF(err error) bool { return err == io.EOF } //nolint:errorlint // identity is the rule

//nolint:funlen,gocognit // One loop owns byte consumption, delimiter state, and token position.
func (p *parser) readCharData(dst *Token, first byte, line, col int) error {
	p.textBuf = p.textBuf[:0]
	cdataEnd := 0
	kind := CharacterDataText
	borrowFirst := isBorrowedASCIITextByte(first)
	switch first {
	case '&':
		borrowFirst = false
		if err := p.readCharDataReference(kind, line, col); err != nil {
			return err
		}
		kind = CharacterDataReference
	case '\r':
		borrowFirst = false
		if err := p.consumeLineFeed(); err != nil {
			return err
		}
		if err := p.appendTokenByte(&p.textBuf, '\n'); err != nil {
			return err
		}
	default:
		cdataEnd = advanceCDataEnd(cdataEnd, first)
		if cdataEnd == len(cdataEndTerm) {
			return fmt.Errorf("]]> cannot appear in character data")
		}
		if !borrowFirst {
			if err := p.appendXMLRune(&p.textBuf, first); err != nil {
				return err
			}
		}
	}
	for {
		chunk, err := p.br.buffered()
		if IsEOF(err) {
			if borrowFirst {
				handled, borrowErr := p.borrowCharData(dst, chunk, 0, line, col)
				if handled {
					return borrowErr
				}
			}
			dst.begin(KindCharData, line, col)
			dst.TextKind = kind
			dst.Data = p.textBuf
			return nil
		}
		if err != nil {
			return err
		}
		n, nextCDataEnd := scanCharDataChunk(chunk, cdataEnd)
		if borrowFirst {
			handled, borrowErr := p.borrowCharData(dst, chunk, n, line, col)
			if handled {
				return borrowErr
			}
			if appendErr := p.appendXMLRune(&p.textBuf, first); appendErr != nil {
				return appendErr
			}
			borrowFirst = false
		}
		if n > 0 {
			if appendErr := p.appendTokenBytes(&p.textBuf, chunk[:n]); appendErr != nil {
				return appendErr
			}
			p.br.consumeBuffered(n)
			cdataEnd = nextCDataEnd
			continue
		}
		if len(chunk) > 0 && chunk[0] == '\n' {
			n := 1
			for n < len(chunk) && chunk[n] == '\n' {
				n++
			}
			if appendErr := p.appendTokenBytes(&p.textBuf, chunk[:n]); appendErr != nil {
				return appendErr
			}
			p.br.consumeBufferedLF(n)
			cdataEnd = 0
			continue
		}
		b, err := p.br.peekByte()
		if err != nil {
			return err
		}
		if b == '<' {
			dst.begin(KindCharData, line, col)
			dst.TextKind = kind
			dst.Data = p.textBuf
			return nil
		}
		b, err = p.br.readByte()
		if err != nil {
			return err
		}
		if b == '\r' {
			if err = p.consumeLineFeed(); err != nil {
				return err
			}
			if err = p.appendTokenByte(&p.textBuf, '\n'); err != nil {
				return err
			}
			cdataEnd = 0
			continue
		}
		if b == '&' {
			if err = p.readCharDataReference(kind, line, col); err != nil {
				return err
			}
			kind = CharacterDataReference
			cdataEnd = 0
			continue
		}
		cdataEnd = advanceCDataEnd(cdataEnd, b)
		if cdataEnd == len(cdataEndTerm) {
			return fmt.Errorf("]]> cannot appear in character data")
		}
		if err := p.appendXMLRune(&p.textBuf, b); err != nil {
			return err
		}
	}
}

func isBorrowedASCIITextByte(b byte) bool {
	return (b >= 0x20 && b < utf8.RuneSelf && b != '<' && b != '&' && b != ']') || b == '\t'
}

// borrowCharData returns a direct view into the input buffer when the complete
// text token is already contiguous. It only returns at an XML markup boundary
// or when the reader has reported terminal EOF; every other shape falls back to
// the normalized token buffer before the next refill can overwrite the bytes.
func (p *parser) borrowCharData(dst *Token, chunk []byte, n, line, col int) (bool, error) {
	if n > len(chunk) || n < len(chunk) && chunk[n] != '<' {
		return false, nil
	}
	if n == len(chunk) && !IsEOF(p.br.err) {
		return false, nil
	}
	start := p.br.off - 1
	length := n + 1
	if start < 0 || start+length > p.br.end {
		return false, nil
	}
	if err := p.reserveRetainedBytes(length); err != nil {
		return true, err
	}
	data := p.br.buf[start : start+length]
	p.br.consumeBuffered(n)
	dst.begin(KindCharData, line, col)
	dst.TextKind = CharacterDataText
	dst.Data = data
	return true, nil
}

func (p *parser) appendNormalizedLineFeed(dst *[]byte) error {
	if err := p.consumeLineFeed(); err != nil {
		return err
	}
	return p.appendTokenByte(dst, '\n')
}

//nolint:gocognit // One pass keeps ASCII and UTF-8 scan state local and avoids per-byte calls.
func scanCharDataChunk(data []byte, cdataEnd int) (chunkEnd, nextCDataEnd int) {
	i := 0
	for cdataEnd == 0 && len(data)-i >= 8 {
		x := binary.LittleEndian.Uint64(data[i:])
		if x&asciiHighBits != 0 ||
			hasByteLessThan(x, 0x20) ||
			hasByte(x, '<') ||
			hasByte(x, '&') ||
			hasByte(x, ']') {
			break
		}
		i += 8
	}
	for i < len(data) {
		b := data[i]
		if b >= 0x20 && b < utf8.RuneSelf {
			if b == '<' || b == '&' {
				return i, cdataEnd
			}
			nextCDataEnd := advanceCDataEnd(cdataEnd, b)
			if nextCDataEnd == len(cdataEndTerm) {
				return i, cdataEnd
			}
			cdataEnd = nextCDataEnd
			i++
			continue
		}
		if b == '\n' || b == '\r' {
			return i, cdataEnd
		}
		if b == '\t' {
			cdataEnd = 0
			i++
			continue
		}
		if b < utf8.RuneSelf {
			return i, cdataEnd
		}
		if !utf8.FullRune(data[i:]) {
			return i, cdataEnd
		}
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			return i, cdataEnd
		}
		if !lex.IsXMLChar(r) {
			return i, cdataEnd
		}
		cdataEnd = 0
		i += size
	}
	return len(data), cdataEnd
}

const cdataEndTerm = "]]>"
const maxEntityReferenceLength = 4 << 20

func advanceCDataEnd(matched int, b byte) int {
	switch matched {
	case 0:
		if b == ']' {
			return 1
		}
	case 1:
		if b == ']' {
			return 2
		}
	case 2:
		if b == '>' {
			return 3
		}
		if b == ']' {
			return 2
		}
	}
	return 0
}

const (
	asciiLowBits  uint64 = 0x0101010101010101
	asciiHighBits uint64 = 0x8080808080808080
)

func hasByte(x uint64, b byte) bool {
	return hasZeroByte(x ^ (asciiLowBits * uint64(b)))
}

// hasByteLessThan uses the standard zero-byte trick across eight ASCII bytes.
func hasByteLessThan(x uint64, b byte) bool {
	return ((x - asciiLowBits*uint64(b)) &^ x & asciiHighBits) != 0
}

// hasZeroByte is the shared bit-parallel zero-byte primitive.
func hasZeroByte(x uint64) bool {
	return ((x - asciiLowBits) &^ x & asciiHighBits) != 0
}

func (p *parser) readMarkup(dst *Token, line, col int) (bool, error) {
	b, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF after <!", err)
	}
	switch b {
	case '-':
		return p.readCommentMarkup(dst, line, col)
	case '[':
		return p.readCDATAMarkup(dst, line, col)
	default:
		return p.readDirectiveMarkup(b, line, col)
	}
}

func (p *parser) readCommentMarkup(dst *Token, line, col int) (bool, error) {
	next, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF in comment", err)
	}
	if next != '-' {
		return false, fmt.Errorf("invalid XML comment")
	}
	if p.commentMode != CommentModeEmit {
		return true, p.skipComment()
	}
	p.directive = p.directive[:0]
	data, err := p.readComment(p.directive)
	p.directive = data
	dst.begin(KindComment, line, col)
	dst.Content = data
	return false, err
}

func (p *parser) readCDATAMarkup(dst *Token, line, col int) (bool, error) {
	// readMarkup has consumed "<!["; retain the opening offset for the first
	// CDATA token before consuming the section name.
	p.cdataOffset = p.br.offset() - 3
	if err := p.expectString("CDATA["); err != nil {
		return false, err
	}
	p.cdataChunkOffset = p.br.offset()
	p.inCDATA = true
	p.cdataMatched = 0
	err := p.readCDATAChunk(dst, line, col)
	dst.StartOffset = p.cdataOffset
	return false, err
}

func (p *parser) readDirectiveMarkup(first byte, line, col int) (bool, error) {
	p.directive = p.directive[:0]
	if err := p.appendTokenByte(&p.directive, first); err != nil {
		return false, err
	}
	if err := p.readDirectivePrefix(); err != nil {
		return false, err
	}
	if !isDOCTYPEDeclaration(p.directive) {
		return false, fmt.Errorf("invalid markup declaration")
	}
	return false, positionedParserError(errUnsupportedDTD, line, col)
}

func (p *parser) readDirectivePrefix() error {
	for len(p.directive) <= len(doctypeDirective) {
		next, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF in markup declaration", err)
		}
		if err := p.appendTokenByte(&p.directive, next); err != nil {
			return err
		}
	}
	return nil
}

func (p *parser) readCDATAChunk(dst *Token, line, col int) error {
	p.textBuf = p.textBuf[:0]
	chunkOffset := p.cdataChunkOffset
	matched := p.cdataMatched
	for {
		done, err := p.readCDATAByte(&matched)
		if err != nil {
			return err
		}
		if done {
			p.inCDATA = false
			p.cdataMatched = 0
			p.cdataToken(dst, line, col, chunkOffset, p.br.offset())
			return nil
		}
		if len(p.textBuf) >= xmlInputBufferSize {
			p.cdataMatched = matched
			p.cdataChunkOffset = p.br.offset() - matched
			p.cdataToken(dst, line, col, chunkOffset, p.cdataChunkOffset)
			return nil
		}
	}
}

func (p *parser) cdataToken(dst *Token, line, col, startOffset, endOffset int) {
	dst.begin(KindCharData, line, col)
	dst.Data = p.textBuf
	dst.TextKind = CharacterDataCDATA
	dst.StartOffset = startOffset
	dst.EndOffset = endOffset
}

func (p *parser) readCDATAByte(matched *int) (bool, error) {
	b, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF in CDATA section", err)
	}
	switch b {
	case ']':
		return false, p.appendCDATABracket(matched)
	case '>':
		return p.appendCDATAGreaterThan(matched)
	case '\r':
		return false, p.appendNormalizedCDATA(matched)
	default:
		return false, p.appendCDATARune(matched, b)
	}
}

func (p *parser) appendCDATABracket(matched *int) error {
	if *matched == 2 {
		return p.appendTokenByte(&p.textBuf, ']')
	}
	*matched++
	return nil
}

func (p *parser) appendCDATAGreaterThan(matched *int) (bool, error) {
	if *matched == 2 {
		return true, nil
	}
	if err := p.appendPendingCDATA(matched); err != nil {
		return false, err
	}
	return false, p.appendTokenByte(&p.textBuf, '>')
}

func (p *parser) appendNormalizedCDATA(matched *int) error {
	if err := p.appendPendingCDATA(matched); err != nil {
		return err
	}
	return p.appendNormalizedLineFeed(&p.textBuf)
}

func (p *parser) appendCDATARune(matched *int, first byte) error {
	if err := p.appendPendingCDATA(matched); err != nil {
		return err
	}
	return p.appendXMLRune(&p.textBuf, first)
}

func (p *parser) appendPendingCDATA(matched *int) error {
	for *matched > 0 {
		if err := p.appendTokenByte(&p.textBuf, ']'); err != nil {
			return err
		}
		*matched--
	}
	return nil
}

func (p *parser) readStartElement(first byte) (xml.Name, bool, error) {
	name, err := p.readName(first)
	if err != nil {
		return xml.Name{}, false, err
	}
	p.startSymbol = p.nameSymbol
	p.attrValueBuf = p.attrValueBuf[:0]
	p.attrValueEnds = p.attrValueEnds[:0]
	p.attrValueRetained = p.attrValueRetained[:0]
	for {
		b, hadSpace, err := p.readPastSpace()
		if err != nil {
			return xml.Name{}, false, err
		}
		switch b {
		case '>':
			return p.completedStartElement(name, false)
		case '/':
			return p.completeEmptyElement(name)
		default:
			if err := p.readStartAttributeLead(startAttributeLead{first: b, spaceBefore: hadSpace}); err != nil {
				return xml.Name{}, false, err
			}
		}
	}
}

type startAttributeLead struct {
	first       byte
	spaceBefore bool
}

func (p *parser) readStartAttributeLead(lead startAttributeLead) error {
	if !lead.spaceBefore {
		return fmt.Errorf("expected whitespace before attribute")
	}
	return p.readStartAttribute(lead.first)
}

func (p *parser) completedStartElement(name xml.Name, selfClosing bool) (xml.Name, bool, error) {
	p.finishLazyAttrValues()
	return name, selfClosing, nil
}

func (p *parser) completeEmptyElement(name xml.Name) (xml.Name, bool, error) {
	next, err := p.br.readByte()
	if err != nil {
		return xml.Name{}, false, streamSyntaxError("unexpected EOF in empty element tag", err)
	}
	if next != '>' {
		return xml.Name{}, false, fmt.Errorf("expected > after / in empty element tag")
	}
	return p.completedStartElement(name, true)
}

func (p *parser) readStartAttribute(first byte) error {
	name, err := p.readName(first)
	if err != nil {
		return err
	}
	symbol := p.nameSymbol
	if len(p.attrs) >= p.maxAttrs {
		if p.tokenBoundsAttrs {
			return errXMLTokenLimit
		}
		return errXMLAttributeLimit
	}
	quote, err := p.readAttributeQuote()
	if err != nil {
		return err
	}
	if p.skipOrdinaryAttrValues && !isLexicalNamespaceName(name) && !IsLexicalXMLSpaceName(name) {
		if skipErr := p.skipAttributeValue(quote); skipErr != nil {
			return skipErr
		}
		p.recordSkippedAttribute(name, symbol)
		return nil
	}
	value, err := p.readRetainedAttributeValue(quote)
	if err != nil {
		return err
	}
	p.recordRetainedAttribute(name, symbol, value)
	return nil
}

func (p *parser) readAttributeQuote() (byte, error) {
	b, _, err := p.readPastSpace()
	if err != nil {
		return 0, err
	}
	if b != '=' {
		return 0, fmt.Errorf("expected = after attribute name")
	}
	b, _, err = p.readPastSpace()
	if err != nil {
		return 0, err
	}
	if b != '"' && b != '\'' {
		return 0, fmt.Errorf("attribute value must be quoted")
	}
	return b, nil
}

func (p *parser) readRetainedAttributeValue(quote byte) ([]byte, error) {
	if !p.lazyAttrValue {
		p.attrValueBuf = p.attrValueBuf[:0]
	}
	return p.readAttributeValueBytes(quote, &p.attrValueBuf)
}

func (p *parser) skipAttributeValue(quote byte) error {
	_, err := p.readAttributeValueBytes(quote, nil)
	return err
}

func (p *parser) recordRetainedAttribute(name xml.Name, symbol uint32, value []byte) {
	attr := Attr{Name: name, localSymbol: symbol}
	if p.lazyAttrValue {
		p.attrValueEnds = append(p.attrValueEnds, len(p.attrValueBuf))
		if p.skipOrdinaryAttrValues {
			p.attrValueRetained = append(p.attrValueRetained, true)
		}
	} else {
		attr.value = p.values.Intern(value)
	}
	p.attrs = append(p.attrs, attr)
}

func (p *parser) recordSkippedAttribute(name xml.Name, symbol uint32) {
	attr := Attr{Name: name, localSymbol: symbol, skipped: true}
	if !p.lazyAttrValue {
		p.attrs = append(p.attrs, attr)
		return
	}
	p.attrValueEnds = append(p.attrValueEnds, len(p.attrValueBuf))
	p.attrValueRetained = append(p.attrValueRetained, false)
	p.attrs = append(p.attrs, attr)
}

// IsLexicalXMLSpaceName reports whether name is the lexical xml:space
// attribute. The parser retains its value even when ordinary values are
// skipped; the check is valid before namespace expansion.
func IsLexicalXMLSpaceName(name xml.Name) bool {
	return name.Space == vocab.XMLPrefix && name.Local == vocab.XMLAttrSpace
}

func (p *parser) finishLazyAttrValues() {
	if !p.lazyAttrValue {
		return
	}
	if !p.skipOrdinaryAttrValues {
		p.finishAllLazyAttrValues()
		return
	}
	p.finishRetainedLazyAttrValues()
}

func (p *parser) finishAllLazyAttrValues() {
	start := 0
	for i := range p.attrs {
		end := p.attrValueEnds[i]
		p.attrs[i].raw = p.attrValueBuf[start:end]
		start = end
	}
}

func (p *parser) finishRetainedLazyAttrValues() {
	start := 0
	for i := range p.attrs {
		end := p.attrValueEnds[i]
		if p.attrValueRetained[i] {
			p.attrs[i].raw = p.attrValueBuf[start:end]
		}
		start = end
	}
}

func (p *parser) readEndElement() (EndElement, error) {
	b, err := p.br.readByte()
	if err != nil {
		return EndElement{}, streamSyntaxError("unexpected EOF after </", err)
	}
	if lex.IsXMLWhitespaceByte(b) {
		return EndElement{}, fmt.Errorf("unexpected whitespace after </")
	}
	name, ok, err := p.readExpectedEndName(b)
	if !ok {
		name, err = p.readName(b)
	}
	if err != nil {
		return EndElement{}, err
	}
	b, _, err = p.readPastSpace()
	if err != nil {
		return EndElement{}, err
	}
	if b != '>' {
		return EndElement{}, fmt.Errorf("expected > after end element name")
	}
	return EndElement{Name: name}, nil
}

// readExpectedEndName admits an end-tag name that spells expectedEnd and ends
// inside the read window, returning the expected strings without interning.
// It charges token bytes in readWindowName's order, so limits keep their
// precedence. ok is false, with nothing charged or consumed, whenever the name
// differs or may continue past the window; readName then decides.
func (p *parser) readExpectedEndName(first byte) (name xml.Name, ok bool, err error) {
	expected := p.expectedEnd
	if expected.Local == "" {
		return xml.Name{}, false, nil
	}
	b := &p.br
	off := b.off
	window := b.buf[off:b.end]
	n, matched := expectedNameLen(first, window, expected)
	if !matched || off == 0 || b.buf[off-1] != first {
		return xml.Name{}, false, nil
	}
	if err = p.chargeTokenBytes(1); err != nil {
		return xml.Name{}, true, err
	}
	if n > 0 {
		if err = p.chargeTokenBytes(n); err != nil {
			return xml.Name{}, true, err
		}
		b.consumeBuffered(n)
	}
	return xml.Name{Space: expected.Prefix, Local: expected.Local}, true, nil
}

// expectedNameLen reports whether first followed by window spells expected
// and is then terminated inside window, and returns the bytes after first.
func expectedNameLen(first byte, window []byte, expected lexicalName) (int, bool) {
	head, tail := expected.Local, ""
	if expected.Prefix != "" {
		head, tail = expected.Prefix, expected.Local
	}
	if first != head[0] {
		return 0, false
	}
	rest, ok := trimSpelling(window, head[1:])
	if ok && tail != "" {
		if rest, ok = trimSpelling(rest, ":"); ok {
			rest, ok = trimSpelling(rest, tail)
		}
	}
	if !ok || len(rest) == 0 || nameByteClasses[rest[0]]&nameByteTerminator == 0 {
		return 0, false
	}
	return len(window) - len(rest), true
}

func trimSpelling(b []byte, s string) ([]byte, bool) {
	if len(b) < len(s) || string(b[:len(s)]) != s {
		return nil, false
	}
	return b[len(s):], true
}

func (p *parser) readAttributeValueBytes(quote byte, dst *[]byte) ([]byte, error) {
	start := 0
	if dst != nil {
		start = len(*dst)
	}
	for done := false; !done; {
		progressed, err := p.appendBufferedAttributeValue(quote, dst)
		if err != nil {
			return nil, err
		}
		if progressed {
			continue
		}
		done, err = p.readAttributeValueByte(quote, dst)
		if err != nil {
			return nil, err
		}
	}
	if dst == nil {
		return nil, nil
	}
	return (*dst)[start:], nil
}

func (p *parser) appendBufferedAttributeValue(quote byte, dst *[]byte) (bool, error) {
	chunk, err := p.br.buffered()
	if IsEOF(err) {
		return false, streamSyntaxError("unexpected EOF in attribute value", err)
	}
	if err != nil {
		return false, err
	}
	n := attributeValueChunkLen(chunk, quote)
	if n == 0 {
		return false, nil
	}
	if err := p.appendTokenBytes(dst, chunk[:n]); err != nil {
		return false, err
	}
	p.br.consumeBuffered(n)
	return true, nil
}

func (p *parser) readAttributeValueByte(quote byte, dst *[]byte) (bool, error) {
	b, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF in attribute value", err)
	}
	switch b {
	case quote:
		return true, nil
	case '<':
		return false, fmt.Errorf("attribute value cannot contain <")
	case '\r':
		return false, p.appendNormalizedAttributeSpace(dst)
	case '\n', '\t':
		return false, p.appendTokenByte(dst, ' ')
	case '&':
		return false, p.readEntity(dst)
	default:
		return false, p.appendXMLRune(dst, b)
	}
}

func (p *parser) appendNormalizedAttributeSpace(dst *[]byte) error {
	if err := p.consumeLineFeed(); err != nil {
		return err
	}
	return p.appendTokenByte(dst, ' ')
}

func attributeValueChunkLen(chunk []byte, quote byte) int {
	for i, b := range chunk {
		if b >= utf8.RuneSelf || b < 0x20 || b == quote || b == '<' || b == '&' {
			return i
		}
	}
	return len(chunk)
}

func (p *parser) readComment(dst []byte) ([]byte, error) {
	if err := p.scanComment(&dst); err != nil {
		return nil, err
	}
	return dst, nil
}

func (p *parser) skipComment() error {
	return p.scanComment(nil)
}

func (p *parser) scanComment(dst *[]byte) error {
	prevDash := false
	for {
		b, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF in comment", err)
		}
		done, err := p.consumeCommentByte(dst, b, &prevDash)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
}

func (p *parser) consumeCommentByte(dst *[]byte, b byte, prevDash *bool) (bool, error) {
	switch {
	case b == '-' && *prevDash:
		return true, p.finishCommentAfterDoubleDash()
	case b == '-':
		*prevDash = true
		return false, nil
	default:
		if err := p.appendPendingCommentDash(dst, prevDash); err != nil {
			return false, err
		}
		return false, p.appendCommentRune(dst, b)
	}
}

func (p *parser) appendPendingCommentDash(dst *[]byte, pending *bool) error {
	if !*pending {
		return nil
	}
	*pending = false
	if dst == nil && p.commentMode != CommentModeBoundedDiscard {
		return nil
	}
	return p.appendTokenByte(dst, '-')
}

func (p *parser) appendCommentRune(dst *[]byte, first byte) error {
	if first == '\r' {
		if err := p.consumeLineFeed(); err != nil {
			return err
		}
		if dst == nil && p.commentMode != CommentModeBoundedDiscard {
			return nil
		}
		return p.appendTokenByte(dst, '\n')
	}
	if dst == nil && p.commentMode != CommentModeBoundedDiscard {
		return p.consumeXMLRune(first)
	}
	return p.appendXMLRune(dst, first)
}

func (p *parser) finishCommentAfterDoubleDash() error {
	next, err := p.br.readByte()
	if err != nil {
		return streamSyntaxError("unexpected EOF in comment", err)
	}
	if next != '>' {
		return fmt.Errorf("invalid XML comment")
	}
	return nil
}

type processingInstructionPosition uint8

const (
	processingInstructionWithinDocument processingInstructionPosition = iota
	processingInstructionAtDocumentStart
)

func (p *parser) readPI(dst *Token, position processingInstructionPosition, line, col int) (bool, error) {
	p.nameBuf = p.nameBuf[:0]
	for {
		b, err := p.br.readByte()
		if err != nil {
			return false, streamSyntaxError("unexpected EOF in processing instruction", err)
		}
		if b == '?' {
			return p.finishPIWithoutContent(dst, position, line, col)
		}
		if lex.IsXMLWhitespaceByte(b) {
			return p.finishPIAfterWhitespace(dst, position, line, col, b)
		}
		if err := p.appendTokenByte(&p.nameBuf, b); err != nil {
			return false, err
		}
	}
}

func (p *parser) finishPIAfterWhitespace(dst *Token, position processingInstructionPosition, line, col int, whitespace byte) (bool, error) {
	if whitespace == '\r' {
		if err := p.consumeLineFeed(); err != nil {
			return false, err
		}
	}
	return p.finishPIWithContent(dst, position, line, col)
}

func (p *parser) finishPIWithoutContent(dst *Token, position processingInstructionPosition, line, col int) (bool, error) {
	isXMLDecl, err := p.validatePITarget(position)
	if err != nil {
		return false, err
	}
	if isXMLDecl {
		return false, fmt.Errorf("invalid XML declaration")
	}
	next, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF in processing instruction", err)
	}
	if next != '>' {
		return false, fmt.Errorf("processing instruction target must be followed by whitespace or ?>")
	}
	if !p.emitPI {
		return true, nil
	}
	dst.begin(KindPI, line, col)
	dst.Data = p.nameBuf
	return false, nil
}

func (p *parser) finishPIWithContent(dst *Token, position processingInstructionPosition, line, col int) (bool, error) {
	isXMLDecl, err := p.validatePITarget(position)
	if err != nil {
		return false, err
	}
	if isXMLDecl {
		return true, p.readXMLDeclContent()
	}
	if !p.emitPI {
		return true, p.skipPIContent()
	}
	p.directive = p.directive[:0]
	data, err := p.readPIContent(p.directive)
	if err != nil {
		return false, err
	}
	p.directive = data
	dst.begin(KindPI, line, col)
	dst.Data = p.nameBuf
	dst.Content = data
	return false, nil
}

func (p *parser) readXMLDeclContent() error {
	p.directive = p.directive[:0]
	data, err := p.readPIContent(p.directive)
	p.directive = data
	if err != nil {
		return err
	}
	return validateXMLDeclContent(p.directive)
}

//nolint:gocognit // Delimiter state and XML character admission belong to one scan.
func (p *parser) skipPIContent() error {
	pendingQuestion := false
	for {
		b, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF in processing instruction", err)
		}
		if b >= utf8.RuneSelf {
			pendingQuestion = false
			if err := p.consumeXMLRune(b); err != nil {
				return err
			}
			continue
		}
		if !lex.IsXMLChar(rune(b)) {
			return fmt.Errorf("invalid XML character")
		}
		if pendingQuestion && b == '>' {
			return nil
		}
		pendingQuestion = b == '?'
	}
}

func (p *parser) validatePITarget(position processingInstructionPosition) (bool, error) {
	// Namespaces in XML §7: PI targets contain no colon.
	if !lex.IsNCNameBytes(p.nameBuf) {
		return false, fmt.Errorf("invalid processing instruction target")
	}
	if bytes.EqualFold(p.nameBuf, xmlPITarget) {
		if position != processingInstructionAtDocumentStart || !bytes.Equal(p.nameBuf, xmlPITarget) {
			return false, fmt.Errorf("xml processing instruction target is reserved")
		}
		return true, nil
	}
	return false, nil
}

func (p *parser) readPIContent(dst []byte) ([]byte, error) {
	pendingQuestion := false
	for {
		done, err := p.readPIContentByte(&dst, &pendingQuestion)
		if err != nil {
			return nil, err
		}
		if done {
			if err := validatePIContentUTF8(dst); err != nil {
				return nil, err
			}
			return dst, nil
		}
	}
}

func (p *parser) readPIContentByte(dst *[]byte, pendingQuestion *bool) (bool, error) {
	b, err := p.br.readByte()
	if err != nil {
		return false, streamSyntaxError("unexpected EOF", err)
	}
	if *pendingQuestion {
		if b == '>' {
			return true, nil
		}
		if err := p.appendTokenByte(dst, '?'); err != nil {
			return false, err
		}
		*pendingQuestion = false
	}
	switch b {
	case '?':
		*pendingQuestion = true
		return false, nil
	case '\r':
		return false, p.appendNormalizedLineFeed(dst)
	default:
		return false, p.appendTokenByte(dst, b)
	}
}

func validatePIContentUTF8(data []byte) error {
	valid, err := validXMLPrefix(data)
	if err != nil {
		return err
	}
	if valid != len(data) {
		return fmt.Errorf("invalid UTF-8")
	}
	return nil
}

// validateXMLDeclContent validates the content inside an XML declaration.
func validateXMLDeclContent(content []byte) error {
	rest, err := validateXMLVersionAttribute(content)
	if err != nil {
		return err
	}
	rest, err = validateOptionalXMLEncoding(rest)
	if err != nil {
		return err
	}
	rest, err = validateOptionalXMLStandalone(rest)
	if err != nil {
		return err
	}
	if len(lex.TrimXMLWhitespaceBytes(rest)) != 0 {
		return fmt.Errorf("invalid XML declaration")
	}
	return nil
}

func validateXMLVersionAttribute(content []byte) ([]byte, error) {
	attr := scanXMLDeclAttr(content, xmlDeclFirstAttr)
	if !attr.Valid || attr.Name != "version" {
		return nil, fmt.Errorf("invalid XML declaration")
	}
	if !isVersionNum(attr.Value) {
		return nil, errors.New("invalid XML declaration version " + diagnostictext.Quote(attr.Value))
	}
	if attr.Value != xmlVersion10 {
		return nil, newUnsupportedXMLVersionError(attr.Value)
	}
	return attr.Rest, nil
}

func validateOptionalXMLEncoding(content []byte) ([]byte, error) {
	attr := scanXMLDeclAttr(content, xmlDeclNextAttr)
	if !attr.Valid || attr.Name != "encoding" {
		return content, nil
	}
	if !isEncName(attr.Value) {
		return nil, errors.New("invalid XML declaration encoding " + diagnostictext.Quote(attr.Value))
	}
	if !strings.EqualFold(attr.Value, "UTF-8") && !strings.EqualFold(attr.Value, "UTF8") {
		return nil, errUnsupportedNonUTF8
	}
	return attr.Rest, nil
}

// isVersionNum implements XML 1.0 Second Edition [26], whose character set is
// the ASCII XML name characters; a well-formed version other than 1.0 is
// unsupported rather than malformed. See I-020 in docs/spec/INTERPRETATIONS.md.
func isVersionNum(value string) bool {
	if value == "" {
		return false
	}
	for i := range len(value) {
		if !lex.IsASCIIXMLNameChar(value[i]) {
			return false
		}
	}
	return true
}

// isEncName implements XML 1.0 [81]: an ASCII letter followed by ASCII NCName
// characters.
func isEncName(value string) bool {
	if value == "" || value[0] == '_' || !lex.IsASCIINCNameStart(value[0]) {
		return false
	}
	for i := 1; i < len(value); i++ {
		if !lex.IsASCIINCNameChar(value[i]) {
			return false
		}
	}
	return true
}

func validateOptionalXMLStandalone(content []byte) ([]byte, error) {
	attr := scanXMLDeclAttr(content, xmlDeclNextAttr)
	if !attr.Valid || attr.Name != "standalone" {
		return content, nil
	}
	if attr.Value != "yes" && attr.Value != "no" {
		return nil, fmt.Errorf("invalid XML declaration")
	}
	return attr.Rest, nil
}

// xmlDeclAttrPosition identifies whether an XML declaration attribute is first
// or follows a prior declaration attribute.
type xmlDeclAttrPosition uint8

const (
	// xmlDeclFirstAttr allows optional leading whitespace.
	xmlDeclFirstAttr xmlDeclAttrPosition = iota
	// xmlDeclNextAttr requires leading whitespace.
	xmlDeclNextAttr
)

// xmlDeclAttr is one scanned XML declaration attribute.
type xmlDeclAttr struct {
	Name  string
	Value string
	Rest  []byte
	Valid bool
}

// scanXMLDeclAttr scans the next name="value" pair of an XML declaration.
// The first attribute may have optional leading whitespace; later attributes
// require it.
func scanXMLDeclAttr(content []byte, pos xmlDeclAttrPosition) xmlDeclAttr {
	content, ok := startXMLDeclAttribute(content, pos)
	if !ok {
		return xmlDeclAttr{Rest: content}
	}
	name, content, ok := scanXMLDeclAttributeName(content)
	if !ok {
		return xmlDeclAttr{Rest: content}
	}
	value, rest, ok := scanXMLDeclAttributeValue(content)
	if !ok {
		return xmlDeclAttr{Rest: content}
	}
	return xmlDeclAttr{Name: name, Value: value, Rest: rest, Valid: true}
}

func startXMLDeclAttribute(content []byte, pos xmlDeclAttrPosition) ([]byte, bool) {
	if pos == xmlDeclNextAttr && (len(content) == 0 || !lex.IsXMLWhitespaceByte(content[0])) {
		return content, false
	}
	return trimLeftXMLWhitespace(content), true
}

func scanXMLDeclAttributeName(content []byte) (string, []byte, bool) {
	nameLen := 0
	for nameLen < len(content) && !isXMLDeclNameTerminator(content[nameLen]) {
		nameLen++
	}
	if nameLen == 0 {
		return "", content, false
	}
	return string(content[:nameLen]), trimLeftXMLWhitespace(content[nameLen:]), true
}

func isXMLDeclNameTerminator(b byte) bool {
	return b == '=' || b == '"' || b == '\'' || lex.IsXMLWhitespaceByte(b)
}

func scanXMLDeclAttributeValue(content []byte) (string, []byte, bool) {
	if len(content) == 0 || content[0] != '=' {
		return "", content, false
	}
	content = trimLeftXMLWhitespace(content[1:])
	if len(content) == 0 || content[0] != '"' && content[0] != '\'' {
		return "", content, false
	}
	quote := content[0]
	content = content[1:]
	end := bytes.IndexByte(content, quote)
	if end < 0 {
		return "", content, false
	}
	return string(content[:end]), content[end+1:], true
}

func (p *parser) appendXMLRune(dst *[]byte, first byte) error {
	var buf [utf8.UTFMax]byte
	n, err := p.readXMLRune(first, &buf)
	if err != nil {
		return err
	}
	if n == 1 {
		return p.appendTokenByte(dst, first)
	}
	return p.appendTokenBytes(dst, buf[:n])
}

func (p *parser) readXMLRune(first byte, buf *[utf8.UTFMax]byte) (int, error) {
	buf[0] = first
	if first < utf8.RuneSelf {
		if !lex.IsXMLChar(rune(first)) {
			return 0, fmt.Errorf("invalid XML character")
		}
		return 1, nil
	}
	return p.readMultibyteXMLRune(buf)
}

func (p *parser) readMultibyteXMLRune(buf *[utf8.UTFMax]byte) (int, error) {
	n := 1
	for !utf8.FullRune(buf[:n]) {
		if n == len(buf) {
			return 0, fmt.Errorf("invalid UTF-8")
		}
		b, err := p.br.readByte()
		if err != nil {
			return 0, streamSyntaxError("unexpected EOF in UTF-8 sequence", err)
		}
		buf[n] = b
		n++
	}
	r, size := utf8.DecodeRune(buf[:n])
	if r == utf8.RuneError && size == 1 {
		return 0, fmt.Errorf("invalid UTF-8")
	}
	if !lex.IsXMLChar(r) {
		return 0, fmt.Errorf("invalid XML character")
	}
	return size, nil
}

func (p *parser) consumeXMLRune(first byte) error {
	var buf [utf8.UTFMax]byte
	_, err := p.readXMLRune(first, &buf)
	return err
}
