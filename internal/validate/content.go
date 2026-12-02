package validate

import (
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

type validationIssue struct {
	code    xsderrors.Code
	message string
}

func (i validationIssue) present() bool {
	return i.code != ""
}

func childContentPolicy(typ schema.TypeID, simpleContent schema.SimpleTypeID) validationIssue {
	if !typ.IsComplex() {
		return validationIssue{code: xsderrors.CodeValidationContent, message: msgSimpleTypeChild}
	}
	if simpleContent != schema.NoSimpleType {
		return validationIssue{code: xsderrors.CodeValidationContent, message: msgSimpleContentChild}
	}
	return validationIssue{}
}

func contentCompletionRequired(nilled bool, typ schema.TypeID) bool {
	return !nilled && typ.IsComplex()
}
