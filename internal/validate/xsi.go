package validate

import (
	"encoding/xml"
	"errors"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/pkg/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

// xsiAttribute is the role the XSI namespace gives an attribute name.
type xsiAttribute uint8

const (
	notXSIAttribute xsiAttribute = iota
	xsiNilAttribute
	xsiTypeAttribute
	xsiSchemaLocationAttribute
	xsiNoNamespaceSchemaLocationAttribute
)

func xsiAttributeOf(name xml.Name) xsiAttribute {
	if name.Space != vocab.XSINamespaceURI {
		return notXSIAttribute
	}
	switch name.Local {
	case vocab.XSIAttrNil:
		return xsiNilAttribute
	case vocab.XSIAttrType:
		return xsiTypeAttribute
	case vocab.XSIAttrSchemaLocation:
		return xsiSchemaLocationAttribute
	case vocab.XSIAttrNoNamespaceSchemaLocation:
		return xsiNoNamespaceSchemaLocationAttribute
	default:
		return notXSIAttribute
	}
}

func (a xsiAttribute) schemaLocationHint() bool {
	return a == xsiSchemaLocationAttribute || a == xsiNoNamespaceSchemaLocationAttribute
}

// xsiStartIndexes locates the two attributes that affect element selection
// and assessment. A negative index means absent or already consumed.
type xsiStartIndexes struct {
	typ, nilAttr int
}

func indexXSIStart(attrs []xmlstream.Attr) xsiStartIndexes {
	xsi := xsiStartIndexes{typ: -1, nilAttr: -1}
	for i := range attrs {
		switch xsiAttributeOf(attrs[i].Name) {
		case xsiTypeAttribute:
			xsi.typ = i
		case xsiNilAttribute:
			xsi.nilAttr = i
		case notXSIAttribute, xsiSchemaLocationAttribute, xsiNoNamespaceSchemaLocationAttribute:
		}
	}
	return xsi
}

// parseXSINil parses an xsi:nil attribute value after XML whitespace collapse.
func parseXSINil(lexical string) (isNil, valid bool) {
	parsed, err := value.ParseBooleanValue(lex.TrimXMLWhitespace(lexical))
	return parsed, err == nil
}

func resolveXSIType(
	rt *schema.Schema,
	lexical string,
	resolve value.NamespaceResolver,
) (schema.TypeID, error) {
	name, err := resolve.ResolveQName(lex.TrimXMLWhitespace(lexical))
	if err != nil {
		if errors.Is(err, value.ErrMetadata) {
			return schema.TypeID{}, xsderrors.InternalInvariant("resolving xsi:type", err)
		}
		return schema.TypeID{}, xsderrors.New(xsderrors.CodeValidationType, invalidXSITypeQNameMessage(lexical), nil)
	}
	if q, knownName := rt.LookupValueName(name); knownName {
		if typ, ok := rt.LookupGlobalType(q); ok {
			return typ, nil
		}
	}
	return schema.TypeID{}, xsderrors.New(xsderrors.CodeValidationType, unknownXSITypeMessage(lexical, name), nil)
}

func validateXSITypeOverride(rt *schema.Schema, start *schemaStart, override schema.TypeID) error {
	declared := start.selected.Type
	derivation, derived := rt.LookupTypeDerivation(override, declared)
	if !derived {
		return xsiTypeDerivationError(rt, override, declared)
	}
	if !start.declared() || override == declared {
		return nil
	}
	// cvc-elt 4.3 blocks the union of both masks; the declaration is named
	// first when both block the same method.
	for _, method := range [...]struct {
		name string
		mask schema.DerivationMask
	}{{"extension", schema.DerivationExtension}, {"restriction", schema.DerivationRestriction}} {
		if derivation&method.mask == 0 {
			continue
		}
		if start.declaration.Block&method.mask != 0 {
			return xsiTypeBlockedByDeclarationError(rt, override, method.name)
		}
		if start.selected.Info.Block&method.mask != 0 {
			return xsiTypeBlockedByTypeError(rt, override, declared, method.name)
		}
	}
	return nil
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
	name, known := e.rt.ResolveName(e.name.Space, e.name.Local).LookupQName()
	if !known {
		return schema.NoSimpleType, xsderrors.InternalInvariant("XSI attribute name is missing", nil)
	}
	id, declared := e.rt.LookupGlobalAttribute(name)
	if !declared {
		return schema.NoSimpleType, xsderrors.InternalInvariant("XSI attribute is not declared", nil)
	}
	return e.rt.AttributeDecl(id).TypeID(), nil
}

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
	return validation(e.ctx, xsderrors.CodeValidationAttribute, invalidURIMessage("xsi:"+e.name.Local, lex.TrimXMLWhitespace(v.invalidItem)))
}

// value evaluates lexical in typ and returns an error only for a failure
// that ends the document. Each item of a list type is a separate evaluation
// with its own work budget: no limit counts hint items, and
// MaxInstanceTokenBytes bounds the attribute.
func (e *xsiEvaluation) value(typ schema.SimpleTypeID, lexical string, needs value.Needs) (xsiValue, error) {
	if item, isList := e.rt.ValueProgram().ListItem(typ); isList {
		return e.list(item, lexical, needs)
	}
	v, valid, err := e.evaluate(typ, lexical, needs)
	if err != nil || !valid {
		return invalidXSIValue(lexical, err)
	}
	if !needs.Has(value.NeedIdentity) {
		return xsiValue{}, nil
	}
	if !v.HasIdentity() {
		return xsiValue{}, xsderrors.InternalInvariant("XSI attribute value has no identity", nil)
	}
	return xsiValue{key: v.IdentityKey(), textBytes: v.IdentityTextBytes()}, nil
}

func (e *xsiEvaluation) list(item schema.SimpleTypeID, lexical string, needs value.Needs) (xsiValue, error) {
	var identity value.ListIdentity
	for field := range lex.XMLFieldsSeq(lexical) {
		v, valid, err := e.evaluate(item, field, needs)
		if err != nil || !valid {
			return invalidXSIValue(field, err)
		}
		if !needs.Has(value.NeedIdentity) {
			continue
		}
		if err := identity.Append(v); err != nil {
			return xsiValue{}, err
		}
	}
	if !needs.Has(value.NeedIdentity) {
		return xsiValue{}, nil
	}
	return xsiValue{key: identity.Key(), textBytes: identity.TextBytes()}, nil
}

// invalidXSIValue returns the verdict on an item that failed evaluation:
// not valid, or err when the failure ends the document.
func invalidXSIValue(item string, err error) (xsiValue, error) {
	if err != nil {
		return xsiValue{}, err
	}
	return xsiValue{invalidItem: item, invalid: true}, nil
}

// evaluate validates lexical in typ. valid is false, with no error, for a
// value that is not valid; the error reports a failure that ends the
// document.
func (e *xsiEvaluation) evaluate(typ schema.SimpleTypeID, lexical string, needs value.Needs) (v value.Value, valid bool, err error) {
	v, err = e.rt.ValueProgram().Validate(typ, lexical, e.resolver, needs, e.eval, e.scratch)
	if err != nil {
		return value.Value{}, false, terminalValueError(e.ctx, err, e.eval)
	}
	return v, true, nil
}
