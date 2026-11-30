package validate

import (
	"encoding/xml"

	"github.com/jacoelho/xsd/internal/lex"
	xsdSchema "github.com/jacoelho/xsd/internal/schema"
	xsdValue "github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

type xsiIdentityKey struct {
	key       string
	name      xsdSchema.QName
	textBytes int
	present   bool
}

// xsiAttributeIdentityKey returns the identity-field key of an XSI attribute:
// the key of its value in the simple type the schema declares for it. A name
// the schema does not declare has no key. For xsi:type that type is QName, so
// a bound QName naming an unknown or non-derived type is still an identity
// value; semantic xsi:type diagnostics belong to start assessment.
func xsiAttributeIdentityKey(ctx startContext, rt *xsdSchema.Schema, name xml.Name, lexical string, resolve xsdValue.QNameResolver, eval xsdValue.EvaluationLimits) (xsiIdentityKey, error) {
	q, known := rt.ResolveName(name.Space, name.Local).QName()
	if !known {
		return xsiIdentityKey{}, nil
	}
	typ, declared, err := xsiAttributeType(rt, q)
	if err != nil || !declared {
		return xsiIdentityKey{}, err
	}
	evaluation := xsiEvaluation{ctx: ctx, rt: rt, name: name, resolver: xsdValue.Resolver{QName: resolve}, needs: xsdValue.NeedIdentity, eval: eval}
	v, err := evaluation.value(typ, lexical)
	if err != nil {
		return xsiIdentityKey{}, err
	}
	return xsiIdentityKey{name: q, key: v.key, textBytes: v.textBytes, present: true}, nil
}

// xsiAttributeType returns the simple type of the global attribute
// declaration the schema holds for an XSI attribute name.
func xsiAttributeType(rt *xsdSchema.Schema, name xsdSchema.QName) (typ xsdSchema.SimpleTypeID, declared bool, err error) {
	id, present, valid := rt.GlobalAttribute(name)
	if !valid {
		return xsdSchema.NoSimpleType, false, xsderrors.InternalInvariant("XSI attribute declaration is invalid", nil)
	}
	if !present {
		return xsdSchema.NoSimpleType, false, nil
	}
	decl, ok := rt.AttributeDecl(id)
	if !ok {
		return xsdSchema.NoSimpleType, false, xsderrors.InternalInvariant("XSI attribute declaration is missing", nil)
	}
	return decl.TypeID(), true, nil
}

// xsiEvaluation evaluates one XSI attribute value against its declared type.
// It is the only evaluator of XSI attribute values after start assessment:
// the schema-location hint check and identity capture both read its verdict.
type xsiEvaluation struct {
	rt       *xsdSchema.Schema
	scratch  *xsdValue.Scratch
	resolver xsdValue.Resolver
	name     xml.Name
	eval     xsdValue.EvaluationLimits
	ctx      startContext
	needs    xsdValue.Needs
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
func (e *xsiEvaluation) value(typ xsdSchema.SimpleTypeID, lexical string) (xsiValue, error) {
	item, isList := e.rt.ValueProgram().ListItem(typ)
	if !isList {
		return e.atom(typ, lexical)
	}
	var (
		keys      []string
		textBytes int
	)
	for field := range lex.XMLFieldsSeq(lexical) {
		v, err := e.atom(item, field)
		if err != nil {
			return xsiValue{}, err
		}
		if e.needs&xsdValue.NeedIdentity == 0 {
			continue
		}
		if len(keys) != 0 {
			textBytes++
		}
		textBytes += v.textBytes
		keys = append(keys, v.key)
	}
	if e.needs&xsdValue.NeedIdentity == 0 {
		return xsiValue{}, nil
	}
	return xsiValue{key: xsdValue.ListIdentityKey(keys), textBytes: textBytes}, nil
}

func (e *xsiEvaluation) atom(typ xsdSchema.SimpleTypeID, lexical string) (xsiValue, error) {
	v, err := e.rt.ValueProgram().Validate(typ, lexical, e.resolver, e.needs, e.eval, e.scratch)
	if err != nil {
		return xsiValue{}, e.failure(lexical, err)
	}
	if e.needs&xsdValue.NeedIdentity == 0 {
		return xsiValue{}, nil
	}
	if !v.HasIdentity() {
		return xsiValue{}, xsderrors.InternalInvariant("XSI attribute value has no identity", nil)
	}
	return xsiValue{key: v.IdentityKey(), textBytes: v.IdentityTextBytes()}, nil
}

func (e *xsiEvaluation) failure(lexical string, err error) error {
	switch e.name.Local {
	case vocab.XSIAttrNil:
		return simpleValueError(e.ctx, xsderrors.CodeValidationAttribute, msgInvalidXSINil, err, e.eval)
	case vocab.XSIAttrType:
		return simpleValueError(e.ctx, xsderrors.CodeValidationAttribute, msgInvalidXSIType, err, e.eval)
	}
	if terminalErr := terminalValueError(e.ctx, err, e.eval); terminalErr != nil {
		return terminalErr
	}
	return validation(e.ctx, xsderrors.CodeValidationAttribute, invalidURIMessage("xsi:"+e.name.Local, lex.TrimXMLWhitespaceString(lexical)))
}
