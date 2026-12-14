package validate

import (
	"io"

	"github.com/jacoelho/xsd/pkg/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

// CheckXMLWellFormed checks XML instance syntax without compiling or using a sealed validation schema.
func CheckXMLWellFormed(r io.Reader, opts Options) error {
	limits, err := normalizeOptions(opts)
	if err != nil {
		return err
	}
	var doc xmlDocument[struct{}]
	var reader xmlstream.Reader
	if err := resetInstanceReader(&reader, r, &doc, limits); err != nil {
		return err
	}
	defer reader.Detach()
	return doc.checkRemaining(&reader, limits)
}

// checkRemaining tracks diagnostic paths while the reader checks the XML,
// either from the beginning or after the last permitted schema diagnostic.
func (d *xmlDocument[P]) checkRemaining(reader *xmlstream.Reader, limits validationLimits) error {
	for {
		tok, err := reader.Next()
		if xmlstream.IsEOF(err) {
			return nil
		}
		if err != nil {
			return streamError(reader, err, d, limits)
		}
		switch tok.Kind {
		case xmlstream.KindStart:
			d.commitStart(tok.Start.Name)
		case xmlstream.KindEnd:
			if d.depth() == 0 {
				return xsderrors.InternalInvariant("XML end element has no open element", nil)
			}
			d.commitEnd()
		case xmlstream.KindCharData, xmlstream.KindComment, xmlstream.KindPI:
		default:
			return xsderrors.InternalInvariant("unknown xmlstream token kind", nil)
		}
	}
}
