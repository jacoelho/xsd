package validate

import (
	"encoding/xml"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

// identityKey returns the verdict on the attribute's value lexical with its
// identity-field key: its key in the simple type the schema declares for the
// attribute. For xsi:type that type is QName, so a bound QName naming an
// unknown or non-derived type is still an identity value. A value that is not
// valid has no diagnostic here: XSI validity diagnostics belong to start
// assessment.
func (e *xsiEvaluation) identityKey(lexical string) (xsiValue, error) {
	typ, err := e.declaredType()
	if err != nil {
		return xsiValue{}, err
	}
	return e.value(typ, lexical, value.NeedIdentity)
}

// declaredType returns the simple type of the global attribute declaration
// the schema holds for the attribute. Every published schema declares the XSI
// attributes, so a missing declaration is reported as an internal invariant.
func (e *xsiEvaluation) declaredType() (schema.SimpleTypeID, error) {
	name, known := e.rt.ResolveName(e.name.Space, e.name.Local).QName()
	if !known {
		return schema.NoSimpleType, xsderrors.InternalInvariant("XSI attribute name is missing", nil)
	}
	id, present, valid := e.rt.GlobalAttribute(name)
	if !valid {
		return schema.NoSimpleType, xsderrors.InternalInvariant("XSI attribute declaration is invalid", nil)
	}
	if !present {
		return schema.NoSimpleType, xsderrors.InternalInvariant("XSI attribute is not declared", nil)
	}
	decl, ok := e.rt.AttributeDecl(id)
	if !ok {
		return schema.NoSimpleType, xsderrors.InternalInvariant("XSI attribute declaration is missing", nil)
	}
	return decl.TypeID(), nil
}

// xsiEvaluation evaluates the value of the XSI attribute name, at ctx, against
// its declared type. It is the only evaluator of XSI attribute values after
// start assessment: the schema-location hint check and identity capture both
// read its verdict.
type xsiEvaluation struct {
	rt       *schema.Schema
	scratch  *value.Scratch
	resolver value.Resolver
	name     xml.Name
	eval     value.EvaluationLimits
	ctx      startContext
}

// xsiValue is the verdict on an evaluated XSI attribute value. A value that
// is not valid names its first item that is not; a valid one carries its
// identity when the evaluation asked for it.
type xsiValue struct {
	invalidItem string
	key         string
	textBytes   int
	invalid     bool
}

// value evaluates lexical in typ and returns an error only for a failure
// that ends the document. Each item of a list type is a separate evaluation
// with its own work budget: no limit counts hint items, and
// MaxInstanceTokenBytes bounds the attribute.
func (e *xsiEvaluation) value(typ schema.SimpleTypeID, lexical string, needs value.Needs) (xsiValue, error) {
	item, isList := e.rt.ValueProgram().ListItem(typ)
	if !isList {
		return e.atom(typ, lexical, needs)
	}
	var (
		keys      []string
		textBytes int
	)
	for field := range lex.XMLFieldsSeq(lexical) {
		v, err := e.atom(item, field, needs)
		if err != nil || v.invalid {
			return v, err
		}
		if !needs.Has(value.NeedIdentity) {
			continue
		}
		if len(keys) != 0 {
			textBytes++
		}
		textBytes += v.textBytes
		keys = append(keys, v.key)
	}
	if !needs.Has(value.NeedIdentity) {
		return xsiValue{}, nil
	}
	return xsiValue{key: value.ListIdentityKey(keys), textBytes: textBytes}, nil
}

func (e *xsiEvaluation) atom(typ schema.SimpleTypeID, lexical string, needs value.Needs) (xsiValue, error) {
	v, err := e.rt.ValueProgram().Validate(typ, lexical, e.resolver, needs, e.eval, e.scratch)
	if err != nil {
		if terminalErr := terminalValueError(e.ctx, err, e.eval); terminalErr != nil {
			return xsiValue{}, terminalErr
		}
		return xsiValue{invalidItem: lexical, invalid: true}, nil
	}
	if !needs.Has(value.NeedIdentity) {
		return xsiValue{}, nil
	}
	if !v.HasIdentity() {
		return xsiValue{}, xsderrors.InternalInvariant("XSI attribute value has no identity", nil)
	}
	return xsiValue{key: v.IdentityKey(), textBytes: v.IdentityTextBytes()}, nil
}
