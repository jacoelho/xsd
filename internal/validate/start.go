package validate

import (
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

// namespaceLookup resolves an XML namespace prefix to its URI and the
// value.ExpandedName NamespaceID of the namespace.
type namespaceLookup func(prefix string) (uri string, id uint32, ok bool)

// resolveLexicalQName resolves a lexical QName after XML whitespace collapse.
func resolveLexicalQName(lexical string, lookup namespaceLookup) (value.ExpandedName, bool) {
	v := lex.CollapseXMLWhitespace(lexical)
	parts, ok := lex.SplitQName(v)
	if !ok {
		return value.ExpandedName{}, false
	}
	uri, id, ok := lookup(parts.Prefix)
	if !ok {
		return value.ExpandedName{}, false
	}
	return value.ExpandedName{Namespace: uri, Local: parts.Local, NamespaceID: id}, true
}

type pathSource interface {
	PathString() string
	PathStringAtDepth(depth int) string
	retainPathAtDepth(depth int) retainedPath
	retainedPathString(path retainedPath) string
}

// startContext identifies a validation location.
type startContext struct {
	document pathSource
	Path     string
	Line     int
	Column   int
}

// PathString returns the current validation path, materializing it lazily for
// document-owned contexts.
func (ctx startContext) PathString() string {
	if ctx.Path != "" || ctx.document == nil {
		return ctx.Path
	}
	return ctx.document.PathString()
}

// PathStringAtDepth returns the validation path at depth. Explicit contexts
// already represent their requested location.
func (ctx startContext) PathStringAtDepth(depth int) string {
	if ctx.Path != "" || ctx.document == nil {
		return ctx.Path
	}
	return ctx.document.PathStringAtDepth(depth)
}

func (ctx startContext) retainedPathString(path retainedPath) string {
	if ctx.document == nil {
		panic("retained XML path requires a document context")
	}
	return ctx.document.retainedPathString(path)
}

func (ctx startContext) retainPathAtDepth(depth int) retainedPath {
	if ctx.document == nil {
		panic("retained XML path requires a document context")
	}
	return ctx.document.retainPathAtDepth(depth)
}

type startDeclaration struct {
	block    schema.DerivationMask
	present  bool
	abstract bool
	nillable bool
	fixed    bool
}

type assessedNilValue struct {
	value     bool
	specified bool
}

type elementEffectiveState struct {
	declaration startDeclaration
	nil         assessedNilValue
	typeID      schema.TypeID
	typeInfo    schema.TypeInfo
}

func (state elementEffectiveState) issue() validationIssue {
	if issue := elementEffectiveTypeIssue(state.typeID, state.typeInfo); issue.present() {
		return issue
	}
	if state.nil.specified && state.declaration.present && !state.declaration.nillable {
		return validationIssue{code: xsderrors.CodeValidationNil, message: elementNotNillableMessage}
	}
	if state.nilled() && state.declaration.fixed {
		return validationIssue{code: xsderrors.CodeValidationNil, message: msgNilledFixed}
	}
	return validationIssue{}
}

// nilled reports whether the element is nilled. Only a governing element
// declaration can nil an element (cvc-elt 3.2); without one, xsi:nil is
// checked as an xs:boolean and the element is assessed by its type alone.
// See I-018 in docs/spec/INTERPRETATIONS.md.
func (state elementEffectiveState) nilled() bool {
	return state.nil.value && state.declaration.present
}

func elementEffectiveTypeIssue(typeID schema.TypeID, info schema.TypeInfo) validationIssue {
	if typeID.IsComplex() && info.Abstract {
		return validationIssue{code: xsderrors.CodeValidationType, message: msgAbstractType}
	}
	return validationIssue{}
}

type xsiTypeOverrideInput struct {
	declared    schema.TypeID
	override    schema.TypeID
	declaration startDeclaration
	// declaredBlock is the declared type's {prohibited substitutions}; it is
	// kept apart from the declaration's mask so a rejection names its owner.
	declaredBlock schema.DerivationMask
}

func validateXSITypeOverride(
	rt *schema.Schema,
	scratch *schema.TypeDerivationScratch,
	input xsiTypeOverrideInput,
) error {
	derivation, derived := rt.TypeDerivation(input.override, input.declared, scratch)
	if !derived {
		return xsderrors.New(xsderrors.CodeValidationType, xsiTypeDerivationMessage(rt, input.override, input.declared), nil)
	}
	if !input.declaration.present || input.override == input.declared {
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
		if input.declaration.block&method.mask != 0 {
			return xsderrors.New(xsderrors.CodeValidationType, xsiTypeBlockedByDeclarationMessage(rt, input.override, method.name), nil)
		}
		if input.declaredBlock&method.mask != 0 {
			return xsderrors.New(xsderrors.CodeValidationType, xsiTypeBlockedByTypeMessage(rt, input.override, input.declared, method.name), nil)
		}
	}
	return nil
}

func resolveXSIType(
	rt *schema.Schema,
	lexical string,
	resolve value.QNameResolver,
) (schema.TypeID, error) {
	name, ok := resolve(lexical)
	if !ok {
		return schema.TypeID{}, xsderrors.New(xsderrors.CodeValidationType, invalidXSITypeQNameMessage(lexical), nil)
	}
	if q, knownName := rt.LookupValueName(name); knownName {
		if typ, ok := rt.GlobalType(q); ok {
			return typ, nil
		}
	}
	return schema.TypeID{}, xsderrors.New(xsderrors.CodeValidationType, unknownXSITypeMessage(lexical, name), nil)
}

type xsiStartAttributeFlags struct {
	Type bool
	Nil  bool
}

func xsiStartAttributeFlagsFor(attrs []xmlstream.Attr) xsiStartAttributeFlags {
	var flags xsiStartAttributeFlags
	for i := range attrs {
		switch xsiAttributeOf(attrs[i].Name) {
		case xsiTypeAttribute:
			flags.Type = true
		case xsiNilAttribute:
			flags.Nil = true
		case notXSIAttribute, xsiSchemaLocationAttribute, xsiNoNamespaceSchemaLocationAttribute:
		}
	}
	return flags
}

// parseXSINil parses an xsi:nil attribute value after XML whitespace collapse.
func parseXSINil(lexical string) (isNil, valid bool) {
	parsed, err := value.ParseBooleanValue(lex.CollapseXMLWhitespace(lexical))
	return parsed, err == nil
}
