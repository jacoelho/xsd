package schema

import (
	"testing"
)

func allReachable(n int) publishedElements {
	return identityElements(n)
}

func TestElementReadTableOwnsCanonicalFacts(t *testing.T) {
	fixed := &valueConstraint{Lexical: "01", Value: builtinValueForTest(t, "integer", "01"), Fixed: true}
	def := &valueConstraint{Lexical: "default", Value: builtinValueForTest(t, "string", "default")}
	decls := []elementDecl{
		{
			Name:            QName{namespace: 1, local: 2},
			Type:            simpleRef(3),
			Block:           DerivationRestriction,
			Identity:        []IdentityConstraintID{5, 6},
			ValueConstraint: fixed,
			Abstract:        true,
			Nillable:        true,
		},
		{
			Name:            QName{namespace: 7, local: 8},
			Type:            simpleRef(4),
			ValueConstraint: def,
		},
	}
	table := newElementReadTable(decls, allReachable(len(decls)))
	if name := table.name(0); name != decls[0].Name {
		t.Fatalf("name(0) = %v", name)
	}
	start := table.start(0)
	if start.typ != decls[0].Type || start.Block != decls[0].Block ||
		!start.Abstract || !start.Nillable {
		t.Fatalf("start(0) = %+v", start)
	}
	constraint := table.valueConstraint(0)
	if constraint == nil {
		t.Fatal("valueConstraint(0) = nil, want the fixed constraint")
	}
	if defaulted := table.valueConstraint(1); defaulted == nil || defaulted.Fixed() {
		t.Fatalf("valueConstraint(1) = %+v, want the default constraint", defaulted)
	}
	ids := table.identityConstraints(0)
	if ids.Len() != 2 {
		t.Fatalf("identityConstraints(0).Len() = %d", ids.Len())
	}
	if constraint.OwnerType() != decls[0].Type || !constraint.Fixed() || constraint.Value().CanonicalText() != "1" {
		t.Fatalf("valueConstraint(0) = %+v", *constraint)
	}

	decls[0].Name = QName{}
	decls[0].Identity[0] = 99
	fixed.Value = builtinValueForTest(t, "integer", "7")
	if name := table.name(0); name != (QName{namespace: 1, local: 2}) {
		t.Fatalf("retained declaration mutation changed name to %v", name)
	}
	ids = table.identityConstraints(0)
	for order, id := range ids.All() {
		if order == 0 && id != 5 {
			t.Fatalf("retained declaration mutation changed identity to %d", id)
		}
	}
	updated := table.valueConstraint(0)
	if updated == nil {
		t.Fatal("valueConstraint(0) became absent after source mutation")
	}
	if text := updated.Value().CanonicalText(); text != "1" {
		t.Fatalf("retained constraint mutation changed canonical value to %q", text)
	}
}
