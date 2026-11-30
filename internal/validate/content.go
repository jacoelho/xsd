package validate

import (
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

type validationIssue struct {
	code    xsderrors.Code
	message string
}

func (i validationIssue) valid() bool {
	return i.code != ""
}

type childStartPolicy struct {
	issue validationIssue
}

func childFramePolicy(parent *frame) childStartPolicy {
	if parent.Nilled {
		return childStartPolicy{issue: nilledContentIssue()}
	}
	return childStartPolicy{}
}

func childContentPolicy(typ schema.TypeID, simpleContent schema.SimpleTypeID, state schema.ContentState, name schema.RuntimeName) validationIssue {
	if !typ.IsComplex() {
		return validationIssue{code: xsderrors.CodeValidationContent, message: msgSimpleTypeChild}
	}
	if simpleContent != schema.NoSimpleType {
		return validationIssue{code: xsderrors.CodeValidationContent, message: msgSimpleContentChild}
	}
	if !state.HasModel() {
		return unexpectedChildIssue(name)
	}
	return validationIssue{}
}

func contentCompletionRequired(nilled bool, typ schema.TypeID, content schema.ContentState) bool {
	return !nilled && typ.IsComplex() && content.HasModel()
}
