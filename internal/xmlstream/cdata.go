package xmlstream

func (p *parser) readCDATAMarkup(dst *Token, line, col int) (bool, error) {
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
	dst.textKind = characterDataCDATA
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
