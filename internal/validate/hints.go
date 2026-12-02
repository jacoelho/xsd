package validate

import (
	"github.com/jacoelho/xsd/internal/lex"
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
	typ, err := e.declaredType()
	if err != nil {
		return err
	}
	v, err := e.value(typ, lexical, 0)
	if err != nil || !v.invalid {
		return err
	}
	return validation(e.ctx, xsderrors.CodeValidationAttribute, invalidURIMessage("xsi:"+e.name.Local, lex.TrimXMLWhitespaceString(v.invalidItem)))
}
