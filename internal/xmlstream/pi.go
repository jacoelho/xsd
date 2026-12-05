package xmlstream

import (
	"bytes"
	"fmt"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
)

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
	if !p.emitCommentPI {
		return true, nil
	}
	dst.begin(KindPI, line, col)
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
	if err := p.scanPIContent(); err != nil {
		return false, err
	}
	if !p.emitCommentPI {
		return true, nil
	}
	dst.begin(KindPI, line, col)
	return false, nil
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

var xmlPITarget = []byte(vocab.XMLPrefix)

// scanPIContent reads the content of a processing instruction that is not
// the XML declaration, through its closing delimiter.
func (p *parser) scanPIContent() error {
	pendingQuestion := false
	for {
		b, err := p.br.readByte()
		if err != nil {
			return streamSyntaxError("unexpected EOF in processing instruction", err)
		}
		if pendingQuestion && b == '>' {
			return nil
		}
		pendingQuestion = b == '?'
		if pendingQuestion {
			continue
		}
		if err := p.scanMarkupRune(b); err != nil {
			return err
		}
	}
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
