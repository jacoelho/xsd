package validate

import (
	"io"

	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

// CheckXMLWellFormed checks XML instance syntax without compiling or using a sealed validation schema.
func CheckXMLWellFormed(r io.Reader, opts Options) error {
	limits, err := normalizeOptions(opts)
	if err != nil {
		return err
	}
	// The checker is allocated zeroed on the heap. Assigning its field fills it
	// in place; a composite literal is built on the stack and copied over it.
	var c xmlWellFormedChecker
	c.limits = limits
	return c.check(r)
}

type xmlWellFormedChecker struct {
	doc    xmlDocument[struct{}]
	reader xmlstream.Reader
	limits validationLimits
}

func (c *xmlWellFormedChecker) check(r io.Reader) error {
	if err := resetInstanceReader(&c.reader, r, &c.doc, c.limits); err != nil {
		return err
	}
	defer c.reader.Detach()
	return c.checkTokens()
}

func (c *xmlWellFormedChecker) checkTokens() error {
	for {
		tok, err := c.reader.Next()
		if err != nil {
			return c.finishTokenStream(err)
		}
		if err := c.checkToken(tok); err != nil {
			return err
		}
	}
}

func (c *xmlWellFormedChecker) finishTokenStream(err error) error {
	if xmlstream.IsEOF(err) {
		if completeErr := c.reader.Complete(); completeErr != nil {
			return c.streamError(completeErr)
		}
		return nil
	}
	return c.streamError(err)
}

func (c *xmlWellFormedChecker) checkToken(tok *xmlstream.Token) error {
	switch tok.Kind {
	case xmlstream.KindStart:
		return c.doc.syntaxStart(&c.reader, c.limits)
	case xmlstream.KindEnd:
		return c.doc.syntaxEnd(&c.reader, c.limits)
	case xmlstream.KindCharData, xmlstream.KindComment, xmlstream.KindPI:
		return nil
	}
	return xsderrors.InternalInvariant("unknown xmlstream token kind", nil)
}

func (c *xmlWellFormedChecker) streamError(err error) error {
	return streamError(&c.reader, err, &c.doc, c.limits)
}
