package xmlstream

import (
	"bytes"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
)

type processingInstructionPosition uint8

const (
	processingInstructionWithinDocument processingInstructionPosition = iota
	processingInstructionAtDocumentStart
)

// readPI reads a processing instruction after its '<?'. Its target is an
// NCName (Namespaces in XML §7) ending at '?' or whitespace, and the reader
// fails at the first ASCII byte its position in the target does not admit, so
// a malformed target reads none of the markup after it.
func (p *parser) readPI(dst *Token, position processingInstructionPosition, line, col int) (bool, error) {
	p.nameBuf = p.nameBuf[:0]
	need := nameByteStart
	for {
		b, err := p.br.readByte()
		if err != nil {
			return false, streamSyntaxError("unexpected EOF in processing instruction", err)
		}
		switch {
		case b == '?':
			return p.finishPIWithoutContent(dst, position, line, col)
		case lex.IsXMLWhitespaceByte(b):
			return p.finishPIAfterWhitespace(dst, position, line, col, b)
		case b < utf8.RuneSelf && nameByteClasses[b]&need == 0:
			return false, errInvalidPITarget
		}
		need = nameByteChar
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
		return false, errInvalidXMLDeclaration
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
		return false, errInvalidPITarget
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

var errInvalidPITarget = errors.New("invalid processing instruction target")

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
