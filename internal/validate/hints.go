package validate

import (
	"encoding/xml"

	xsdSchema "github.com/jacoelho/xsd/internal/schema"
	xsdValue "github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// checkSchemaLocationHint reports an XSI schema-location hint whose value is
// not valid for the simple type the schema declares for the attribute:
// xsi:schemaLocation is a list of anyURI (any item count),
// xsi:noNamespaceSchemaLocation one anyURI. It owns the hint syntax
// diagnostic. Identity capture reads the key of the same attributes through
// the same evaluation (xsiEvaluation), so the verdicts cannot diverge. Hints
// never take part in component selection and no hint state is retained. name
// must be one of the two hint names.
func checkSchemaLocationHint(ctx startContext, rt *xsdSchema.Schema, name xml.Name, value string, eval xsdValue.EvaluationLimits, scratch *xsdValue.Scratch) error {
	q, known := rt.ResolveName(name.Space, name.Local).QName()
	if !known {
		return xsderrors.InternalInvariant("XSI schema-location hint name is missing", nil)
	}
	typ, declared, err := xsiAttributeType(rt, q)
	if err != nil {
		return err
	}
	if !declared {
		return xsderrors.InternalInvariant("XSI schema-location hint is not declared", nil)
	}
	evaluation := xsiEvaluation{ctx: ctx, rt: rt, name: name, eval: eval, scratch: scratch}
	_, err = evaluation.value(typ, value)
	return err
}

// isSchemaLocationHintName reports whether name is an XSI schema-location hint.
func isSchemaLocationHintName(name xml.Name) bool {
	return name.Space == vocab.XSINamespaceURI &&
		(name.Local == vocab.XSIAttrSchemaLocation || name.Local == vocab.XSIAttrNoNamespaceSchemaLocation)
}
