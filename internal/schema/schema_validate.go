package schema

import (
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// validateSchema performs the record checks before a schema program is sealed.
// It decides no schema rule: compilation decided each one, and the audit
// checks only that the records the program is projected from are well formed.
func validateSchema(rt *schemaBuild, work contentModelWork) error {
	if err := validateNameTable(rt); err != nil {
		return err
	}
	if err := validateRuntimeGlobals(rt); err != nil {
		return err
	}
	if err := validateBuiltinIDs(rt); err != nil {
		return err
	}
	return validateRuntimeComponents(rt, work)
}

// validateSchemaBuildOwnership checks the compiler's reverse indexes before
// publication. The publication program only retains forward read views, so a
// missing or duplicate owner binding must be rejected while the mutable build
// is still available.
func validateSchemaBuildOwnership(build *schemaBuild) error {
	if err := validateAttributeBuildOwnership(build); err != nil {
		return err
	}
	if err := validateElementBuildOwnership(build); err != nil {
		return err
	}
	if err := validateSimpleTypeBuildOwnership(build); err != nil {
		return err
	}
	if err := validateComplexTypeBuildOwnership(build); err != nil {
		return err
	}
	if err := validateIdentityBuildOwnership(build); err != nil {
		return err
	}
	if err := validateIdentityConstraintOwnership(build.Elements, build.Identities); err != nil {
		return auditError("", err)
	}
	return nil
}

func validateAttributeBuildOwnership(build *schemaBuild) error {
	for i, decl := range build.Attributes {
		id, ok := build.GlobalAttributes[decl.Name]
		if !ok || id != AttributeID(i) {
			return xsderrors.InternalInvariant("global attribute declaration is missing its exact name binding", nil)
		}
	}
	return nil
}

func validateElementBuildOwnership(build *schemaBuild) error {
	for i, decl := range build.Elements {
		id, bound := build.GlobalElements[decl.Name]
		exact := bound && id == ElementID(i)
		switch decl.Scope { //nolint:exhaustive // default rejects invalid and future scope values.
		case declarationScopeGlobal:
			if !exact {
				return xsderrors.InternalInvariant("global element declaration is missing its exact name binding", nil)
			}
		case declarationScopeNonGlobal:
			if exact {
				return xsderrors.InternalInvariant("non-global element declaration has a global name binding", nil)
			}
		default:
			return xsderrors.InternalInvariant("element declaration scope is invalid", nil)
		}
	}
	return nil
}

func validateSimpleTypeBuildOwnership(build *schemaBuild) error {
	for i, typ := range build.SimpleTypes {
		id := SimpleTypeID(i)
		bound, ok := build.GlobalTypes[typ.Name]
		unnamed := typ.Name == noQName() || intrinsicNamedSimpleType(id, typ)
		ownership := typeOwnership{kind: "simple type", scope: typ.Scope, exact: ok && bound == simpleRef(id), unnamed: unnamed}
		if err := ownership.validate(); err != nil {
			return err
		}
	}
	return nil
}

func validateComplexTypeBuildOwnership(build *schemaBuild) error {
	for i, typ := range build.ComplexTypes {
		bound, ok := build.GlobalTypes[typ.Name]
		ownership := typeOwnership{kind: "complex type", scope: typ.Scope, exact: ok && bound == complexRef(complexTypeID(i)), unnamed: typ.Name == noQName()}
		if err := ownership.validate(); err != nil {
			return err
		}
	}
	return nil
}

// typeOwnership is what publication knows of one type declaration of kind:
// its scope, whether the global types bind its name to it exactly, and
// whether it is unnamed or an admitted named intrinsic.
type typeOwnership struct {
	kind    string
	scope   declarationScope
	exact   bool
	unnamed bool
}

// validate checks that a global type has its exact name binding and that a
// non-global type has neither a binding nor a name.
func (o typeOwnership) validate() error {
	kind := o.kind
	switch o.scope { //nolint:exhaustive // default rejects invalid and future scope values.
	case declarationScopeGlobal:
		if !o.exact {
			return xsderrors.InternalInvariant("global "+kind+" is missing its exact name binding", nil)
		}
	case declarationScopeNonGlobal:
		if o.exact {
			return xsderrors.InternalInvariant("non-global "+kind+" has a global name binding", nil)
		}
		if !o.unnamed {
			return xsderrors.InternalInvariant("non-global "+kind+" has a name", nil)
		}
	default:
		return xsderrors.InternalInvariant(kind+" declaration scope is invalid", nil)
	}
	return nil
}

// intrinsicNamedSimpleType reports whether the non-global simple type id is
// one of the two intrinsics that keep a name: the xsi:schemaLocation list
// type and the unavailable-type sentinel. validateBuiltinSchemaLocationType
// and missingSimpleTypeID pin their names.
func intrinsicNamedSimpleType(id SimpleTypeID, typ simpleType) bool {
	return id == builtinSchemaLocationTypeID || typ.Missing
}

func validateIdentityBuildOwnership(build *schemaBuild) error {
	for i, identity := range build.Identities {
		id, ok := build.GlobalIdentities[identity.Name]
		if !ok || id != IdentityConstraintID(i) {
			return xsderrors.InternalInvariant("identity constraint is missing its exact name binding", nil)
		}
	}
	return nil
}

func validateNameTable(rt *schemaBuild) error {
	if err := rt.Names.Validate(); err != nil {
		return auditError("", err)
	}
	return nil
}

func validateRuntimeGlobals(rt *schemaBuild) error {
	if err := validateGlobalAttributes(rt); err != nil {
		return err
	}
	if err := validateGlobalElements(rt); err != nil {
		return err
	}
	if err := validateGlobalTypes(rt); err != nil {
		return err
	}
	if err := validateGlobalIdentities(rt); err != nil {
		return err
	}
	return validateGlobalNotations(rt)
}

func validateGlobalAttributes(rt *schemaBuild) error {
	for q, id := range rt.GlobalAttributes {
		if !rt.Names.ValidQName(q) || !validID(id, len(rt.Attributes)) {
			return xsderrors.InternalInvariant("global attribute references invalid declaration", nil)
		}
		if rt.Attributes[id].Name != q {
			return xsderrors.InternalInvariant("global attribute name does not match declaration", nil)
		}
	}
	return nil
}

func validateGlobalElements(rt *schemaBuild) error {
	for q, id := range rt.GlobalElements {
		if !rt.Names.ValidQName(q) || !validID(id, len(rt.Elements)) {
			return xsderrors.InternalInvariant("global element references invalid declaration", nil)
		}
		if rt.Elements[id].Name != q {
			return xsderrors.InternalInvariant("global element name does not match declaration", nil)
		}
	}
	return nil
}

func validateGlobalTypes(rt *schemaBuild) error {
	for q, typ := range rt.GlobalTypes {
		name, ok := typeNameByID(rt.SimpleTypes, rt.ComplexTypes, typ)
		if !rt.Names.ValidQName(q) || !ok {
			return xsderrors.InternalInvariant("global type references invalid declaration", nil)
		}
		if name != q {
			return xsderrors.InternalInvariant("global type name does not match declaration", nil)
		}
	}
	return nil
}

func validateGlobalIdentities(rt *schemaBuild) error {
	for q, id := range rt.GlobalIdentities {
		if !rt.Names.ValidQName(q) || !validID(id, len(rt.Identities)) {
			return xsderrors.InternalInvariant("global identity references invalid declaration", nil)
		}
		if rt.Identities[id].Name != q {
			return xsderrors.InternalInvariant("global identity name does not match declaration", nil)
		}
	}
	return nil
}

func validateGlobalNotations(rt *schemaBuild) error {
	for q := range rt.Notations {
		if !rt.Names.ValidQName(q) {
			return xsderrors.InternalInvariant("notation references invalid name", nil)
		}
	}
	return nil
}

func validateRuntimeComponents(rt *schemaBuild, work contentModelWork) error {
	if err := validateRuntimeSimpleComponents(rt); err != nil {
		return err
	}
	if err := validateRuntimeElementAndAttributeRecords(rt); err != nil {
		return err
	}
	if err := validateRuntimeWildcards(rt); err != nil {
		return err
	}
	if err := validateRuntimeAttributeUseSets(rt); err != nil {
		return err
	}
	if err := validateRuntimeContentModelComponents(rt, work); err != nil {
		return err
	}
	return validateRuntimeComplexComponents(rt)
}

func validateRuntimeSimpleComponents(rt *schemaBuild) error {
	if err := validateMissingSimpleType(rt); err != nil {
		return err
	}
	// Instance validation reads availability from simpleTypeUnavailable alone,
	// so every entry must belong to a simple type with a value definition.
	if len(rt.simpleTypeUnavailable) != len(rt.SimpleTypes) {
		return xsderrors.InternalInvariant("simple type availability does not match simple types", nil)
	}
	for i := range rt.SimpleTypes {
		if err := validateSimpleType(rt, SimpleTypeID(i), rt.SimpleTypes[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateRuntimeElementAndAttributeRecords(rt *schemaBuild) error {
	for i := range rt.Elements {
		if err := validateElementDeclShape(rt, rt.Elements[i]); err != nil {
			return err
		}
	}
	for i := range rt.Attributes {
		if err := validateAttributeDecl(rt, rt.Attributes[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateRuntimeWildcards(rt *schemaBuild) error {
	for i := range rt.Wildcards {
		if err := validateWildcard(&rt.Names, rt.Wildcards[i]); err != nil {
			return auditError("", err)
		}
	}
	return nil
}

func validateRuntimeAttributeUseSets(rt *schemaBuild) error {
	for i := range rt.AttributeUseSets {
		if err := validateAttributeUseSetRuntime(rt, rt.AttributeUseSets[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateRuntimeContentModelComponents(rt *schemaBuild, work contentModelWork) error {
	refs := contentModelRefLimits{
		ElementCount:  len(rt.Elements),
		WildcardCount: len(rt.Wildcards),
	}
	return validateContentModelTable(rt.Models, refs, work)
}

func validateRuntimeComplexComponents(rt *schemaBuild) error {
	if err := validateRuntimeComplexTypeRecords(rt); err != nil {
		return err
	}
	if err := validateIdentityConstraints(&rt.Names, rt.Identities); err != nil {
		return auditError("", err)
	}
	return validateRuntimeElementValueConstraints(rt)
}

func validateRuntimeComplexTypeRecords(rt *schemaBuild) error {
	for i := range rt.ComplexTypes {
		if err := validateComplexTypeRecord(rt, complexTypeID(i), rt.ComplexTypes[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateRuntimeElementValueConstraints(rt *schemaBuild) error {
	for i := range rt.Elements {
		if err := validateElementDeclValueConstraints(rt, rt.Elements[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateMissingSimpleType(rt *schemaBuild) error {
	missingID, err := missingSimpleTypeID(rt)
	if err != nil || missingID == NoSimpleType {
		return err
	}
	if err := validateMissingSimpleTypeReferences(rt, missingID); err != nil {
		return err
	}
	return validateMissingSimpleTypeGlobals(rt, missingID)
}

func missingSimpleTypeID(rt *schemaBuild) (SimpleTypeID, error) {
	missingName, hasMissingName := rt.Names.LookupQName(vocab.EmptyNamespaceURI, missingSimpleTypeLocalName)
	sentinel := missingSimpleType(missingName)
	expected := sentinel.decl
	expected.Scope = declarationScopeNonGlobal
	missingID := NoSimpleType
	for i := range rt.SimpleTypes {
		st := rt.SimpleTypes[i]
		if !st.Missing {
			continue
		}
		id := SimpleTypeID(i) // #nosec G115 -- i indexes the simple-type table.
		if missingID != NoSimpleType || !hasMissingName || st != expected ||
			!completedAsIntrinsic(rt.valueBuilder, id, sentinel.spec) {
			return NoSimpleType, xsderrors.InternalInvariant("missing simple type sentinel is invalid", nil)
		}
		missingID = id
	}
	return missingID, nil
}

// completedAsIntrinsic reports whether the value record of id is the list or
// the restriction the member-free intrinsic specification want defines, with
// no enumeration. TypeView exposes no other facet, so the audit cannot see one.
func completedAsIntrinsic(builder *value.Builder, id SimpleTypeID, want value.TypeSpec) bool {
	view, ok := builder.TypeView(id)
	if !ok || view.Variety == value.Union || len(want.Union) != 0 || view.HasEnumeration {
		return false
	}
	if want.ListItem != value.NoType {
		return view.ListItem == want.ListItem
	}
	whitespace := want.Facets.Whitespace
	return view.Base == want.Base && (!whitespace.Present || view.Whitespace == whitespace.Mode)
}

func validateMissingSimpleTypeReferences(rt *schemaBuild, missingID SimpleTypeID) error {
	for i, st := range rt.SimpleTypes {
		view, ok := rt.valueBuilder.TypeView(SimpleTypeID(i)) // #nosec G115 -- i indexes the simple-type table.
		if !ok {
			return xsderrors.InternalInvariant("simple type has no value definition", nil)
		}
		if !st.Missing && view.Base == missingID {
			return xsderrors.InternalInvariant("missing simple type sentinel has invalid type reference", nil)
		}
	}
	return validateMissingSimpleTypeComplexReferences(rt, missingID)
}

func validateMissingSimpleTypeComplexReferences(rt *schemaBuild, missingID SimpleTypeID) error {
	for _, ct := range rt.ComplexTypes {
		base, simpleBase := ct.Base.simpleID()
		if ct.TextType == missingID || (simpleBase && base == missingID) {
			return xsderrors.InternalInvariant("missing simple type sentinel has invalid complex type reference", nil)
		}
	}
	return nil
}

func validateMissingSimpleTypeGlobals(rt *schemaBuild, missingID SimpleTypeID) error {
	for _, typ := range rt.GlobalTypes {
		if simple, ok := typ.simpleID(); ok && simple == missingID {
			return xsderrors.InternalInvariant("missing simple type sentinel is globally registered", nil)
		}
	}
	return nil
}

func validateBuiltinIDs(rt *schemaBuild) error {
	if err := validateBuiltinDeclarations(rt); err != nil {
		return err
	}
	for id := range value.BuiltinTypeCount {
		if err := validateBuiltinSimpleBinding(rt, id); err != nil {
			return err
		}
	}
	if err := validateBuiltinXSIAttributes(rt); err != nil {
		return err
	}
	return validateBuiltinAnyType(rt)
}

func validateBuiltinXSIAttributes(rt *schemaBuild) error {
	for _, attribute := range builtinXSIAttributes {
		q, ok := rt.Names.LookupQName(vocab.XSINamespaceURI, attribute.local)
		if !ok {
			return xsderrors.InternalInvariant("intrinsic XSI attribute name is missing", nil)
		}
		id, ok := rt.GlobalAttributes[q]
		if !ok || !validID(id, len(rt.Attributes)) {
			return xsderrors.InternalInvariant("intrinsic XSI attribute binding is missing", nil)
		}
		decl := rt.Attributes[id]
		if decl.Name != q || decl.Type != attribute.typ || decl.ValueConstraint != nil {
			return xsderrors.InternalInvariant("intrinsic XSI attribute declaration differs from its definition", nil)
		}
	}
	return validateBuiltinSchemaLocationType(rt)
}

func validateBuiltinSchemaLocationType(rt *schemaBuild) error {
	if !validID(builtinSchemaLocationTypeID, len(rt.SimpleTypes)) {
		return xsderrors.InternalInvariant("intrinsic schemaLocation type is missing", nil)
	}
	name, ok := rt.Names.LookupQName(vocab.XSINamespaceURI, builtinSchemaLocationTypeLocal)
	if !ok || rt.SimpleTypes[builtinSchemaLocationTypeID] != (simpleType{Name: name, Scope: declarationScopeNonGlobal}) {
		return xsderrors.InternalInvariant("intrinsic schemaLocation type differs from its definition", nil)
	}
	if !completedAsIntrinsic(rt.valueBuilder, builtinSchemaLocationTypeID, builtinSchemaLocationTypeSpec()) {
		return xsderrors.InternalInvariant("intrinsic schemaLocation value metadata differs from its definition", nil)
	}
	return nil
}

func validateBuiltinSimpleBinding(rt *schemaBuild, id SimpleTypeID) error {
	name, ok := value.BuiltinTypeName(id)
	if !ok || !validID(id, len(rt.SimpleTypes)) {
		return xsderrors.InternalInvariant("builtin simple type declaration is missing", nil)
	}
	q, ok := rt.Names.LookupQName(vocab.XSDNamespaceURI, name)
	if !ok {
		return xsderrors.InternalInvariant("builtin simple type name is missing", nil)
	}
	simple := rt.SimpleTypes[id]
	if simple.Name != q || simple.Scope != declarationScopeGlobal {
		return xsderrors.InternalInvariant("builtin simple type declaration does not match its value definition", nil)
	}
	if rt.GlobalTypes[q] != simpleRef(id) {
		return xsderrors.InternalInvariant("builtin simple type global binding does not match its value definition", nil)
	}
	return nil
}

func validateBuiltinDeclarations(rt *schemaBuild) error {
	if err := validateBuiltinDeclarationCounts(builtinDeclarationCounts{
		SimpleTypes:      len(rt.SimpleTypes),
		Attributes:       len(rt.Attributes),
		ComplexTypes:     len(rt.ComplexTypes),
		Wildcards:        len(rt.Wildcards),
		AttributeUseSets: len(rt.AttributeUseSets),
		Models:           len(rt.Models),
	}); err != nil {
		return auditError("", err)
	}
	return nil
}

func validateBuiltinAnyType(rt *schemaBuild) error {
	anyType := rt.AnyType
	if !validID(anyType, len(rt.ComplexTypes)) {
		return xsderrors.InternalInvariant("builtin anyType references invalid declaration", nil)
	}
	q, ok := builtinAnyTypeQName(&rt.Names)
	if !ok {
		return xsderrors.InternalInvariant("builtin anyType name is missing", nil)
	}
	typ, ok := rt.GlobalTypes[q]
	id, isComplex := typ.complexID()
	if !ok || !isComplex || id != anyType {
		return xsderrors.InternalInvariant("builtin anyType handle does not match global type", nil)
	}
	ct := rt.ComplexTypes[anyType]
	if ct.Name != q ||
		ct.Base != (TypeID{}) ||
		ct.ContentKind != contentMixed ||
		ct.TextType != NoSimpleType ||
		!validID(ct.Content, len(rt.Models)) ||
		!validID(ct.Attrs, len(rt.AttributeUseSets)) {
		return xsderrors.InternalInvariant("builtin anyType shape does not match handle", nil)
	}
	return validateBuiltinAnyTypeComponents(rt, ct)
}

func validateBuiltinAnyTypeComponents(rt *schemaBuild, ct complexTypeMetadata) error {
	set := rt.AttributeUseSets[ct.Attrs]
	if len(set.Uses) != 0 || len(set.Index) != 0 {
		return xsderrors.InternalInvariant("builtin anyType attribute set does not match handle", nil)
	}
	w, ok := wildcardByID(rt.Wildcards, set.Wildcard)
	if !ok || !builtinAnyTypeWildcardShape(w) {
		return xsderrors.InternalInvariant("builtin anyType attribute wildcard does not match handle", nil)
	}
	if !builtinAnyTypeContent(rt.Models[ct.Content], set.Wildcard) {
		return xsderrors.InternalInvariant("builtin anyType content model does not match handle", nil)
	}
	return nil
}

func builtinAnyTypeContent(content contentModelNode, wildcard WildcardID) bool {
	want := builtinAnyTypeContentModel()
	return content.Kind == want.Kind && content.Occurs == want.Occurs &&
		len(content.Particles) == 1 && content.Particles[0] == builtinAnyTypeContentParticle(wildcard)
}

func validateElementDeclShape(rt *schemaBuild, decl elementDecl) error {
	if err := validateElementDeclRuntime(&rt.Names, decl, declRefLimits{
		SimpleTypeCount:  len(rt.SimpleTypes),
		ComplexTypeCount: len(rt.ComplexTypes),
		ElementCount:     len(rt.Elements),
	}); err != nil {
		return auditError("", err)
	}
	return nil
}

func validateElementDeclValueConstraints(rt *schemaBuild, decl elementDecl) error {
	defaultType, err := auditElementValueConstraintType(rt, decl)
	if err != nil {
		return err
	}
	return validateValueConstraintRuntime(rt, decl.ValueConstraint, defaultType, valueConstraintOwnerElementDeclaration)
}

func validateAttributeDecl(rt *schemaBuild, decl attributeDecl) error {
	if err := validateAttributeDeclRuntime(&rt.Names, decl, declRefLimits{
		SimpleTypeCount: len(rt.SimpleTypes),
	}); err != nil {
		return auditError("", err)
	}
	return validateValueConstraintRuntime(rt, decl.ValueConstraint, decl.Type, valueConstraintOwnerAttributeDeclaration)
}

func validateSimpleType(rt *schemaBuild, id SimpleTypeID, st simpleType) error {
	if !validSimpleFinalMask(st.Final) {
		return xsderrors.InternalInvariant("simple type final mask contains invalid derivation", nil)
	}
	if _, ok := rt.valueBuilder.InputRequirements(id); !ok {
		return xsderrors.InternalInvariant("simple type has no admitted value definition", nil)
	}
	return nil
}

func validateComplexTypeRecord(build *schemaBuild, id complexTypeID, ct complexTypeMetadata) error {
	if err := validateComplexTypeRuntime(id, ct, build.Models, complexTypeRefLimits{
		SimpleTypeCount:      len(build.SimpleTypes),
		ComplexTypeCount:     len(build.ComplexTypes),
		AttributeUseSetCount: len(build.AttributeUseSets),
		AnyType:              build.AnyType,
	}); err != nil {
		return auditError("", err)
	}
	return nil
}

func validateAttributeUseSetRuntime(rt *schemaBuild, set attributeUseSet) error {
	if set.Wildcard != NoWildcard && !validID(set.Wildcard, len(rt.Wildcards)) {
		return xsderrors.InternalInvariant("attribute use set references invalid wildcard", nil)
	}
	if err := validateAttributeUseSetRecord(&rt.Names, len(rt.SimpleTypes), set); err != nil {
		return auditError("", err)
	}
	for _, use := range set.Uses {
		if err := validateValueConstraintRuntime(rt, use.ValueConstraint, use.Type, valueConstraintOwnerAttributeUse); err != nil {
			return err
		}
	}
	return nil
}

func auditElementValueConstraintType(rt *schemaBuild, decl elementDecl) (SimpleTypeID, error) {
	if decl.ValueConstraint == nil {
		return NoSimpleType, nil
	}
	id, _, err := elementValueConstraintOwner(rt, decl.Type)
	if err != nil {
		return NoSimpleType, auditError("", err)
	}
	return id, nil
}

// validateValueConstraintRuntime audits the shape of a cached value
// constraint: that a typed constraint has the type of its owner, and that the
// constraint of mixed content is its untyped lexical text. It reads the text
// of a mixed-content constraint only, so auditing the uses that share a typed
// constraint costs the same whatever its length, and it never re-evaluates
// the lexical value, because compilation charged and proved that evaluation.
func validateValueConstraintRuntime(rt *schemaBuild, vc *valueConstraint, expected SimpleTypeID, owner valueConstraintOwner) error {
	if vc == nil {
		return nil
	}
	if err := validateValueConstraintShape(rt, vc, expected); err != nil {
		return auditError(owner.label()+" "+vc.kind().label(), err)
	}
	return nil
}
