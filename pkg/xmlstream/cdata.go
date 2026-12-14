package xmlstream

import "unicode/utf8"

func (p *parser) readCDATAMarkup(dst *Token, line, col int64) (bool, error) {
	// readMarkup has consumed "<!["; retain the opening offset for the first
	// CDATA token before consuming the section name.
	p.cdataOffset = p.br.offset() - 3
	if err := p.expectMarkupKeyword(cdataKeyword); err != nil {
		return false, err
	}
	p.cdataChunkOffset = p.br.offset()
	p.inCDATA = true
	p.cdataMatched = 0
	err := p.readCDATAChunk(dst, line, col)
	dst.StartOffset = p.cdataOffset
	return false, err
}

//nolint:gocognit // Testing matched before the call keeps sections of a few bytes fast.
func (p *parser) readCDATAChunk(dst *Token, line, col int64) error {
	p.textBuf = p.textBuf[:0]
	chunkOffset := p.cdataChunkOffset
	matched := p.cdataMatched
	for {
		if matched == 0 {
			if err := p.appendCDATARun(); err != nil {
				return err
			}
		}
		if len(p.textBuf) >= xmlInputBufferSize {
			p.cdataMatched = matched
			p.cdataChunkOffset = p.br.offset() - int64(matched)
			p.cdataToken(dst, line, col, chunkOffset, p.cdataChunkOffset)
			return nil
		}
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
	}
}

// appendCDATARun leaves the first byte over the token limit to readCDATAByte,
// which reads it and fails at its position.
func (p *parser) appendCDATARun() error {
	window := p.br.buf[p.br.off:p.br.end]
	room := max(xmlInputBufferSize-len(p.textBuf), 0)
	if p.maxTokenBytes > 0 {
		room = int(min(int64(room), p.maxTokenBytes-p.retainedBytes))
	}
	n := printableRun(window[:min(len(window), room)], ']', ']', ']')
	if n == 0 {
		return nil
	}
	p.br.consumeBuffered(n)
	return p.appendTokenBytes(&p.textBuf, window[:n])
}

func (p *parser) cdataToken(dst *Token, line, col, startOffset, endOffset int64) {
	dst.begin(KindCharData, line, col)
	dst.Data = p.textBuf
	dst.textKind = characterDataCDATA
	dst.StartOffset = startOffset
	dst.EndOffset = endOffset
}

//nolint:gocognit // The window read stays inline because this runs for each byte outside a run.
func (p *parser) readCDATAByte(matched *int) (bool, error) {
	var err error
	b, ok := p.br.take()
	if !ok {
		b, err = p.br.readByte()
	}
	if err != nil {
		return false, streamSyntaxError("unexpected EOF in CDATA section", err)
	}
	switch {
	case b == ']':
		if *matched == 2 {
			return false, p.appendTokenByte(&p.textBuf, ']')
		}
		*matched++
		return false, nil
	case b == '>' && *matched == 2:
		return true, nil
	}
	for *matched > 0 {
		if err := p.appendTokenByte(&p.textBuf, ']'); err != nil {
			return false, err
		}
		*matched--
	}
	if b-0x20 < utf8.RuneSelf-0x20 {
		return false, p.appendTokenByte(&p.textBuf, b)
	}
	if b == '\r' {
		return false, p.appendNormalizedLineFeed(&p.textBuf)
	}
	return false, p.appendXMLRune(&p.textBuf, b)
}
