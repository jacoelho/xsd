package schema

import (
	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/xsderrors"
)

const invalidQNameMessagePrefix = "invalid QName "

// parseQNameParts parses and validates a lexical QName.
func parseQNameParts(lexical string) (lex.QName, error) {
	lexical = lex.TrimXMLWhitespaceString(lexical)
	parts, ok := lex.SplitQName(lexical)
	if !ok {
		return lex.QName{}, xsderrors.SchemaCompile(xsderrors.CodeSchemaReference, invalidQNameMessagePrefix+diagnostictext.Quote(lexical), nil)
	}
	return parts, nil
}
