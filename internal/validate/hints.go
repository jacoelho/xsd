package validate

import (
	"encoding/xml"

	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// checkSchemaLocationHint reports an XSI schema-location hint whose value
// lexical is not valid for the simple type the schema declares for the
// attribute: xsi:schemaLocation is a list of anyURI (any item count),
// xsi:noNamespaceSchemaLocation one anyURI. It owns the hint syntax
// diagnostic. Identity capture reads the key of the same attributes through
// the same evaluation, so the verdicts cannot diverge. Hints never take part
// in component selection and no hint state is retained. The attribute must be
// one of the two hints.
func (e *xsiEvaluation) checkSchemaLocationHint(lexical string) error {
	q, known := e.rt.ResolveName(e.name.Space, e.name.Local).QName()
	if !known {
		return xsderrors.InternalInvariant("XSI schema-location hint name is missing", nil)
	}
	typ, declared, err := xsiAttributeType(e.rt, q)
	if err != nil {
		return err
	}
	if !declared {
		return xsderrors.InternalInvariant("XSI schema-location hint is not declared", nil)
	}
	_, err = e.value(typ, lexical, 0)
	return err
}

// isSchemaLocationHintName reports whether name is an XSI schema-location hint.
func isSchemaLocationHintName(name xml.Name) bool {
	return name.Space == vocab.XSINamespaceURI &&
		(name.Local == vocab.XSIAttrSchemaLocation || name.Local == vocab.XSIAttrNoNamespaceSchemaLocation)
}
