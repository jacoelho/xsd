package schema

import (
	"errors"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// IdentityKind identifies identity-constraint table semantics.
type IdentityKind uint8

const (
	// IdentityUnique records optional unique tuples.
	IdentityUnique IdentityKind = iota
	// IdentityKey records required key tuples.
	IdentityKey
	// IdentityKeyRef records key references resolved against another key.
	IdentityKeyRef
)

// identityConstraintSpec is canonical construction metadata for an XSD identity constraint.
type identityConstraintSpec struct {
	Selector []identityPath
	Fields   []identityField
	Name     QName
	Refer    IdentityConstraintID
	Kind     IdentityKind
	// Declarer is the element declaration whose source declares the
	// constraint, or NoElement for one declared under an xs:element with
	// minOccurs and maxOccurs 0, which maps to no declaration.
	Declarer ElementID
	// Detached marks a constraint whose declarer no instance element reaches,
	// or that has none (detachUnreachableComponents). It is a component of the
	// schema (Structures §3.11.2), but no instance element evaluates it.
	Detached bool
}

// identityPath is one parsed selector XPath branch.
type identityPath struct {
	Steps      []identityStep
	Descendant bool
}

// identityStep is one interned identity XPath name test, of an element step
// or of the attribute a field path ends in. A QName test holds its name in
// Name. The test * sets Wildcard and holds no name. The test prefix:* sets
// Wildcard and NamespaceSet and holds the namespace in Name.Namespace, with no
// local name.
type identityStep struct {
	Name         QName
	Wildcard     bool
	NamespaceSet bool
}

// noIdentityStep is the name test of a path that tests no attribute.
func noIdentityStep() identityStep {
	return identityStep{Name: noQName()}
}

// matches reports whether the name test admits name. A QName test holds an
// interned name, so only a wildcard admits a name the schema does not know,
// and prefix:* compares the namespace by its ID.
func (s identityStep) matches(name RuntimeName) bool {
	if !s.Wildcard {
		return name.known && s.Name == name.name
	}
	return !s.NamespaceSet || s.Name.namespace == name.name.namespace
}

// identityField is one identity field with all parsed XPath alternatives.
type identityField struct {
	Paths []identityFieldPath
}

// identityFieldPath is one parsed field XPath branch. Attribute is the name
// test of the attribute the branch ends in when Attr is set, and
// noIdentityStep otherwise.
type identityFieldPath struct {
	Steps      []identityStep
	Attribute  identityStep
	Descendant bool
	Attr       bool
}

// identityConstraintKindForLocal maps identity constraint element names to
// runtime identity kinds.
func identityConstraintKindForLocal(local string) (IdentityKind, error) {
	switch local {
	case vocab.XSDElemKey:
		return IdentityKey, nil
	case vocab.XSDElemUnique:
		return IdentityUnique, nil
	case vocab.XSDElemKeyref:
		return IdentityKeyRef, nil
	default:
		return 0, xsderrors.InternalInvariant("identity constraint compiled from element "+diagnostictext.Quote(local), nil)
	}
}

// newDeclaredIdentityConstraint returns the placeholder of a declared
// identity constraint: unnamed until nameIdentityConstraint interns its name,
// and without paths until it compiles.
func newDeclaredIdentityConstraint() identityConstraintSpec {
	return identityConstraintSpec{Name: noQName(), Refer: noIdentityConstraint}
}

// newIdentityConstraint builds an identity constraint over selector and
// fields without copying them, so the constraints compiled from one node in
// several document contexts share the paths compiler.identityPaths keeps for
// that node.
func newIdentityConstraint(kind IdentityKind, name QName, refer IdentityConstraintID, selector []identityPath, fields []identityField) identityConstraintSpec {
	if kind != IdentityKeyRef {
		refer = noIdentityConstraint
	}
	return identityConstraintSpec{
		Selector: selector,
		Fields:   fields,
		Name:     name,
		Refer:    refer,
		Kind:     kind,
	}
}

// checkIdentityConstraintNameAvailable rejects name if an identity
// constraint is already declared with it.
func (c *compiler) checkIdentityConstraintNameAvailable(name declaredIdentityName) error {
	if _, exists := c.identityNames[name]; exists {
		return xsderrors.New(xsderrors.CodeSchemaDuplicate, "duplicate identity constraint "+diagnostictext.ExpandedName(c.rt.Names.Namespace(name.namespace), name.local), nil)
	}
	return nil
}

// resolveIdentityConstraintRefer resolves the keyref refer q against every
// declared identity constraint, named or not.
func (c *compiler) resolveIdentityConstraintRefer(q QName) (IdentityConstraintID, error) {
	id, exists := c.identityNames[declaredIdentityName{namespace: q.namespace, local: c.rt.Names.Local(q.local)}]
	if !exists {
		return noIdentityConstraint, xsderrors.New(xsderrors.CodeSchemaReference, "unknown keyref refer "+c.rt.Names.Format(q), nil)
	}
	return id, nil
}

// validateKeyrefReference reports a violation of checkKeyrefReference by ic,
// one of identities, as a compile diagnostic. Kinds other than keyref have no
// reference.
func validateKeyrefReference(identities []identityConstraintSpec, ic identityConstraintSpec) error {
	if ic.Kind != IdentityKeyRef {
		return nil
	}
	return compileRuleError(xsderrors.CodeSchemaIdentity, "", checkKeyrefReference(identities, ic))
}

// checkKeyrefReference checks the reference of the keyref ic, one of
// identities: it refers to a key or unique constraint with as many fields.
func checkKeyrefReference(identities []identityConstraintSpec, ic identityConstraintSpec) error {
	if !validIdentityConstraintID(ic.Refer, len(identities)) {
		return newBuildDefect("keyref references missing identity constraint")
	}
	ref := identities[ic.Refer]
	if ref.Kind == IdentityKeyRef {
		return errors.New("keyref refer cannot be keyref")
	}
	if len(ic.Fields) != len(ref.Fields) {
		return errors.New("keyref field count does not match referenced key")
	}
	return nil
}
