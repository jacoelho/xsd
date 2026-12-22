package xmlstream

import (
	"errors"
	"io"
	"unicode/utf8"
)

// parser tokenizes XML into borrowed stream tokens for Reader.
type parser struct {
	names            *nameCache
	pendingEnd       endElement
	attrs            []Attr
	nameBuf          []byte
	attrValueBuf     []byte
	entityBuf        []byte
	textBuf          []byte
	declaration      []byte
	br               byteStream
	cdataChunkOffset int64
	// maxAttrs is the attribute bound of one start tag, from attributeBound.
	maxAttrs         int
	maxTokenBytes    int64
	retainedBytes    int64
	cdataMatched     int
	reference        referenceContent
	cdataOffset      int64
	pendingEndOffset int64
	// nameSymbol is the local symbol of the name readName last returned, and
	// startSymbol that of the start tag being read.
	nameSymbol  uint32
	startSymbol uint32
	// endMatched reports that the current token is an end tag known to repeat
	// the name of the open element. next clears it for every token, so when it
	// is false the names have not been compared. It is not a field of
	// endElement because every token would carry and clear it.
	endMatched             bool
	inCDATA                bool
	atStart                bool
	tokenBoundsAttrs       bool
	emitCommentPI          bool
	skipOrdinaryAttrValues bool
}

// reset atomically prepares p to read r with one validated configuration.
func (p *parser) reset(r io.Reader, names *nameCache, config Config) error {
	p.detach()
	if r == nil {
		return errNilReader()
	}
	limits := config.Limits
	p.names = names
	p.br.reset(r, limits.MaxInputBytes)
	p.maxAttrs, p.tokenBoundsAttrs = attributeBound(limits)
	p.maxTokenBytes = limits.MaxTokenBytes
	p.atStart = true
	p.emitCommentPI = config.EmitCommentPI
	p.skipOrdinaryAttrValues = config.SkipOrdinaryAttrValues
	if err := p.br.admitByteOrderMark(); err != nil {
		p.detach()
		return err
	}
	return nil
}

// detach drops references to the current input while retaining bounded parser
// buffers for reuse. It leaves p in the state reset configures an input from.
func (p *parser) detach() {
	p.br.detach()
	p.resetBuffers()
	p.names = nil
	p.pendingEnd = endElement{}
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
	p.emitCommentPI = false
	p.skipOrdinaryAttrValues = false
}

// resetBuffers clears parser scratch and drops capacities above the bounded
// reuse thresholds, so an idle or reset reader does not retain a large token
// indefinitely while ordinary small tokens remain reusable across inputs.
func (p *parser) resetBuffers() {
	p.nameBuf = resetRetainedBytes(p.nameBuf)
	p.attrValueBuf = resetRetainedBytes(p.attrValueBuf)
	p.entityBuf = resetRetainedBytes(p.entityBuf)
	p.textBuf = resetRetainedBytes(p.textBuf)
	p.declaration = resetRetainedBytes(p.declaration)
	p.attrs = resetRetainedSlice(p.attrs)
}

const (
	maxRetainedSliceCap  = 4096
	maxRetainedBufferCap = 1 << 20
)

func resetRetainedSlice[T any](s []T) []T {
	if cap(s) > maxRetainedSliceCap {
		return nil
	}
	clear(s)
	return s[:0]
}

func resetRetainedBytes(s []byte) []byte {
	if cap(s) > maxRetainedBufferCap {
		return nil
	}
	return s[:0]
}

// next fills dst with the next token in region. expectedEnd is the name of the
// open element: an end tag that repeats it within the buffered input reuses its
// spelling and sets endMatched. Reader.admitEnd compares the others.
// Returned token byte slices are valid until the next call to Next or Reset.
// On error dst is unspecified and Reader clears it before exposing the error.
//
//nolint:gocognit,funlen // This loop owns parser state; splitting it adds a call to every token transition.
func (p *parser) next(dst *Token, region documentRegion, expectedEnd *lexicalName) error {
	dst.retire()
	p.endMatched = false
	clear(p.attrs)
	p.attrs = p.attrs[:0]
	if p.inCDATA {
		p.retainedBytes = 0
		// The pending ']' bytes that open this chunk are the bytes just
		// before the next unread byte, all on its line.
		line, col := p.br.nextBytePos()
		return p.readCDATAChunk(dst, line, col-int64(p.cdataMatched))
	}
	if p.pendingEnd.name.Local != "" {
		end := p.pendingEnd
		start := p.pendingEndOffset
		p.pendingEnd = endElement{}
		p.pendingEndOffset = 0
		p.endMatched = true
		line, col := p.br.pos()
		dst.begin(KindEnd, line, col)
		dst.end = end
		p.withTokenSpan(dst, start)
		return nil
	}
	for {
		tokenStart := p.br.offset()
		line, col := p.br.nextBytePos()
		p.retainedBytes = 0
		var err error
		b, ok := p.br.take()
		if !ok {
			b, err = p.br.readByte()
		}
		if err != nil {
			return err
		}
		if b != '<' {
			p.atStart = false
			if region != regionElement {
				if outsideErr := p.readOutsideRootWhitespace(dst, b, line, col); outsideErr != nil {
					return outsideErr
				}
				p.withTokenSpan(dst, tokenStart)
				return nil
			}
			if charErr := p.readCharData(dst, b, line, col); charErr != nil {
				return charErr
			}
			p.withTokenSpan(dst, tokenStart)
			return nil
		}
		next, ok := p.br.take()
		if !ok {
			next, err = p.br.readByte()
		}
		if err != nil {
			return streamSyntaxError("unexpected EOF after <", err)
		}
		if err := region.admitMarkupOpen(next); err != nil {
			return err
		}
		switch next {
		case '/':
			end, err := p.readEndElement(expectedEnd)
			if err != nil {
				return err
			}
			p.atStart = false
			dst.begin(KindEnd, line, col)
			dst.end = end
			p.withTokenSpan(dst, tokenStart)
			return nil
		case '!':
			skip, err := p.readMarkup(dst, region, line, col)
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
				p.pendingEnd = endElement{name: name}
				p.pendingEndOffset = tokenStart
			}
			dst.begin(KindStart, line, col)
			dst.Start = StartElement{Name: name, Attr: p.attrs}
			p.withTokenSpan(dst, tokenStart)
			return nil
		}
	}
}

// documentRegion is the part of the document a token starts in (XML 1.0
// [1]): the prolog before the root element, the root element's content, or
// the epilogue after it.
type documentRegion uint8

const (
	regionElement documentRegion = iota
	regionProlog
	regionEpilogue
)

// admitMarkupOpen judges the byte after '<' by the document region: outside
// the root element no end tag opens, and after it no element opens.
func (region documentRegion) admitMarkupOpen(next byte) error {
	switch {
	case region == regionElement:
		return nil
	case next == '/':
		return errUnexpectedEnd
	case region == regionEpilogue && (next >= utf8.RuneSelf || nameByteClasses[next]&nameByteStart != 0):
		return errMultipleRoots
	}
	return nil
}

func (p *parser) withTokenSpan(token *Token, start int64) {
	token.StartOffset = start
	token.EndOffset = p.br.offset()
}

func streamSyntaxError(msg string, err error) error {
	if IsEOF(err) {
		return errors.New(msg)
	}
	return err
}
