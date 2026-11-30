package validate

import (
	"encoding/xml"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

type xsiIdentityKey struct {
	key       string
	textBytes int
	present   bool
}

// identityKey returns the identity-field key of the attribute's value lexical:
// its key in the simple type the schema declares for the attribute. A name the
// schema does not declare has no key. For xsi:type that type is QName, so a
// bound QName naming an unknown or non-derived type is still an identity
// value; semantic xsi:type diagnostics belong to start assessment.
func (e *xsiEvaluation) identityKey(lexical string) (xsiIdentityKey, error) {
	q, known := e.rt.ResolveName(e.name.Space, e.name.Local).QName()
	if !known {
		return xsiIdentityKey{}, nil
	}
	typ, declared, err := xsiAttributeType(e.rt, q)
	if err != nil || !declared {
		return xsiIdentityKey{}, err
	}
	v, err := e.value(typ, lexical, value.NeedIdentity)
	if err != nil {
		return xsiIdentityKey{}, err
	}
	return xsiIdentityKey{key: v.key, textBytes: v.textBytes, present: true}, nil
}

// xsiAttributeType returns the simple type of the global attribute
// declaration the schema holds for an XSI attribute name.
func xsiAttributeType(rt *schema.Schema, name schema.QName) (typ schema.SimpleTypeID, declared bool, err error) {
	id, present, valid := rt.GlobalAttribute(name)
	if !valid {
		return schema.NoSimpleType, false, xsderrors.InternalInvariant("XSI attribute declaration is invalid", nil)
	}
	if !present {
		return schema.NoSimpleType, false, nil
	}
	decl, ok := rt.AttributeDecl(id)
	if !ok {
		return schema.NoSimpleType, false, xsderrors.InternalInvariant("XSI attribute declaration is missing", nil)
	}
	return decl.TypeID(), true, nil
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

// xsiValue is the identity of an evaluated XSI attribute value. It is empty
// unless the evaluation asked for identity.
type xsiValue struct {
	key       string
	textBytes int
}

// value evaluates lexical in typ. Each item of a list type is a separate
// evaluation with its own work budget, and the failure of one names that
// item: no limit counts hint items, and MaxInstanceTokenBytes bounds the
// attribute.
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
		if err != nil {
			return xsiValue{}, err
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
		return xsiValue{}, e.failure(lexical, err)
	}
	if !needs.Has(value.NeedIdentity) {
		return xsiValue{}, nil
	}
	if !v.HasIdentity() {
		return xsiValue{}, xsderrors.InternalInvariant("XSI attribute value has no identity", nil)
	}
	return xsiValue{key: v.IdentityKey(), textBytes: v.IdentityTextBytes()}, nil
}

func (e *xsiEvaluation) failure(lexical string, err error) error {
	switch xsiAttributeOf(e.name) {
	case xsiNilAttribute:
		return simpleValueError(e.ctx, xsderrors.CodeValidationAttribute, msgInvalidXSINil, err, e.eval)
	case xsiTypeAttribute:
		return simpleValueError(e.ctx, xsderrors.CodeValidationAttribute, msgInvalidXSIType, err, e.eval)
	case notXSIAttribute, xsiSchemaLocationAttribute, xsiNoNamespaceSchemaLocationAttribute:
	}
	if terminalErr := terminalValueError(e.ctx, err, e.eval); terminalErr != nil {
		return terminalErr
	}
	return validation(e.ctx, xsderrors.CodeValidationAttribute, invalidURIMessage("xsi:"+e.name.Local, lex.TrimXMLWhitespaceString(lexical)))
}
