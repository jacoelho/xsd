package schema

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// outsideTable is an ID past every table of buildDefectSchema.
const outsideTable = 1 << 20

const buildDefectSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base">
    <xs:sequence><xs:element name="a" type="xs:string"/></xs:sequence>
    <xs:attribute name="x" type="xs:string"/>
    <xs:anyAttribute namespace="##any"/>
  </xs:complexType>
  <xs:complexType name="Derived">
    <xs:complexContent><xs:extension base="Base"><xs:sequence><xs:element name="b" type="xs:string"/></xs:sequence></xs:extension></xs:complexContent>
  </xs:complexType>
  <xs:simpleType name="Code"><xs:restriction base="xs:token"/></xs:simpleType>
  <xs:simpleType name="ShortCode"><xs:restriction base="Code"><xs:maxLength value="4"/></xs:restriction></xs:simpleType>
  <xs:element name="head" type="Base"/>
  <xs:element name="member" type="Derived" substitutionGroup="head"/>
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element ref="head"/><xs:element name="c" type="xs:string"/></xs:sequence></xs:complexType>
    <xs:key name="k"><xs:selector xpath="c"/><xs:field xpath="."/></xs:key>
  </xs:element>
</xs:schema>`

func TestPublishReportsCorruptBuildStateAsInternalInvariant(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		corrupt func(t *testing.T, rt *schemaBuild)
		// defect is set when a check that returns a build defect is the
		// first to see the corruption, so the invariant must carry it.
		defect bool
	}{
		{
			name: "particle kind out of range",
			corrupt: func(t *testing.T, rt *schemaBuild) {
				t.Helper()
				model := &rt.Models[rt.ComplexTypes[buildDefectComplexType(t, rt, "Base")].Content]
				model.Particles[0].Kind = particleKind(200)
			},
			defect: true,
		},
		{
			name: "complex base outside the type table",
			corrupt: func(t *testing.T, rt *schemaBuild) {
				t.Helper()
				rt.ComplexTypes[buildDefectComplexType(t, rt, "Derived")].Base = complexRef(complexTypeID(outsideTable))
			},
			defect: true,
		},
		{
			name: "complex derivation cycle",
			corrupt: func(t *testing.T, rt *schemaBuild) {
				t.Helper()
				base := buildDefectComplexType(t, rt, "Base")
				rt.ComplexTypes[base].Base = complexRef(buildDefectComplexType(t, rt, "Derived"))
				rt.ComplexTypes[base].Derivation = derivationKindExtension
			},
		},
		{
			name: "simple type availability shorter than the type table",
			corrupt: func(_ *testing.T, rt *schemaBuild) {
				rt.simpleTypeUnavailable = rt.simpleTypeUnavailable[:1]
			},
		},
		{
			name: "substitution head outside the element table",
			corrupt: func(t *testing.T, rt *schemaBuild) {
				t.Helper()
				rt.Elements[buildDefectGlobalElement(t, rt, "member")].SubstitutionGroupAffiliation = ElementID(outsideTable)
			},
			defect: true,
		},
		{
			name: "identity constraint kind out of range",
			corrupt: func(_ *testing.T, rt *schemaBuild) {
				rt.Identities[0].Kind = IdentityKind(200)
			},
			defect: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, _ := newEmptyComplexTypePublicationCompiler(t, buildDefectSchema)
			if err := c.compileReachedContentModelsForTest(); err != nil {
				t.Fatal(err)
			}
			tt.corrupt(t, &c.rt)
			published, err := c.publishSchema()
			if published != nil {
				t.Fatal("publication returned a schema for corrupt build state")
			}
			expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if _, ok := errors.AsType[*buildDefectError](err); tt.defect && !ok {
				t.Fatalf("error = %v, want the build defect as its cause", err)
			}
		})
	}
}

func TestDFAGuardsAndActionsReportCounterOutOfRangeAsInternalInvariant(t *testing.T) {
	t.Parallel()
	counters, caps := []uint32{0}, []uint32{3}
	outside := uint32(1)
	for name, err := range map[string]error{
		"guard slot": func() error {
			_, err := dfaGuardOK(counters, caps, compiledGuard{Kind: compiledGuardExitMin, Slot: outside, N: 1})
			return err
		}(),
		"guard kind": func() error {
			_, err := dfaGuardOK(counters, caps, compiledGuard{Kind: compiledGuardKind(200), Slot: 0, N: 1})
			return err
		}(),
		"cap slot":           dfaCounterBounds{caps: caps, mins: caps}.add([]compiledGuard{{Kind: compiledGuardLoopMax, Slot: outside, N: 2}}),
		"action counter":     applyDFAActions(counters, caps, []compiledAction{{Kind: compiledActionInc, Slot: outside}}),
		"action without cap": applyDFAActions([]uint32{0, 0}, caps, []compiledAction{{Kind: compiledActionInc, Slot: outside}}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestContentModelStepsReportUnknownKindsAsInternalInvariant(t *testing.T) {
	t.Parallel()
	unknown := contentParticle{Kind: particleKind(200), Occurs: occurrence{Min: 1, Max: 1}}
	for name, err := range map[string]error{
		"DFA edge": func() error {
			_, err := dfaTransitionKeyOf(unknown, 0)
			return err
		}(),
		"emptiability of an optional particle": func() error {
			analysis := newContentModelAnalysis(&schemaBuild{}, func(int) error { return nil })
			_, err := analysis.ParticleEmptiable(contentParticle{Kind: particleKind(200)})
			return err
		}(),
		"emptiability of an optional model": func() error {
			analysis := newContentModelAnalysis(&schemaBuild{}, func(int) error { return nil })
			_, err := analysis.modelTermCountRange(contentModelNode{Kind: modelKind(200)})
			return err
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			expectDiagnostic(t, compileRuleError(xsderrors.CodeSchemaContentModel, "", err), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestContentRestrictionLookupsReturnTheWorkFailureWhenTheBudgetIsSpent(t *testing.T) {
	t.Parallel()
	limit := xsderrors.New(xsderrors.CodeSchemaLimit, "content model work exhausted", nil)
	v := newContentRestrictionValidator(&schemaBuild{}, func(int) error { return limit }, nil)
	for name, err := range map[string]error{
		"content model": func() error { _, err := v.requireContentModel(0); return err }(),
		"element name":  func() error { _, err := v.requireElementName(0); return err }(),
		"wildcard":      func() error { _, err := v.requireWildcard(0); return err }(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if !errors.Is(err, limit) || isBuildDefect(err) {
				t.Fatalf("error = %v, want the work failure", err)
			}
		})
	}
}

func TestUntypedFailureBecomesInternalInvariantAndDiagnosticsPassThrough(t *testing.T) {
	t.Parallel()
	for _, untyped := range []error{
		fmt.Errorf("walk: %w", newBuildDefect("walk references invalid type")),
		errors.New("plain failure"),
	} {
		got := untypedFailure(untyped)
		expectDiagnostic(t, got, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		if !errors.Is(got, untyped) {
			t.Fatalf("untypedFailure(%v) = %v, want it as the cause", untyped, got)
		}
	}
	limit := fmt.Errorf("located: %w", xsderrors.New(xsderrors.CodeSchemaLimit, "budget", nil))
	if got := untypedFailure(limit); !errors.Is(got, limit) {
		t.Fatalf("diagnostic = %v, want it unchanged", got)
	}
	expectDiagnostic(t, untypedFailure(limit), xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
}

func TestPublishReportsAPlainWorkFailureAsInternalInvariant(t *testing.T) {
	t.Parallel()
	c, _ := newEmptyComplexTypePublicationCompiler(t, buildDefectSchema)
	if err := c.compileReachedContentModelsForTest(); err != nil {
		t.Fatal(err)
	}
	plain := errors.New("work account failed")
	published, err := publishSchema(&c.rt, func(int) error { return plain })
	if published != nil {
		t.Fatal("publication returned a schema after its work account failed")
	}
	expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	if !errors.Is(err, plain) {
		t.Fatalf("error = %v, want the work failure as its cause", err)
	}
}

func TestAuditErrorKeepsLimitsAndInvariantsAndMakesEverythingElseAnInvariant(t *testing.T) {
	t.Parallel()
	limit := xsderrors.New(xsderrors.CodeSchemaLimit, "budget", nil)
	invariant := xsderrors.InternalInvariant("broken", nil)
	expectDiagnostic(t, auditError("", limit), xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	if got := auditError("", invariant); !errors.Is(got, invariant) || errors.Unwrap(got) != nil {
		t.Fatalf("invariant = %v, want it unchanged", got)
	}
	for _, err := range []error{
		xsderrors.New(xsderrors.CodeSchemaContentModel, "element declarations inconsistent", nil),
		errors.New("restriction is not a subset"),
		newBuildDefect("invalid ID"),
	} {
		got := auditError("subject", err)
		expectDiagnostic(t, got, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		if !errors.Is(got, err) {
			t.Fatalf("auditError(%v) = %v, want it as the cause", err, got)
		}
	}
}

func buildDefectComplexType(t *testing.T, rt *schemaBuild, local string) complexTypeID {
	t.Helper()
	name, ok := rt.Names.LookupQName("", local)
	if !ok {
		t.Fatalf("missing type name %q", local)
	}
	id, ok := rt.GlobalTypes[name].complexID()
	if !ok {
		t.Fatalf("type %q is not complex", local)
	}
	return id
}

func builtinSimpleTypeIDOf(t *testing.T, rt *schemaBuild, local string) SimpleTypeID {
	t.Helper()
	name, ok := rt.Names.LookupQName(vocab.XSDNamespaceURI, local)
	if !ok {
		t.Fatalf("missing built-in type name %q", local)
	}
	id, ok := rt.GlobalTypes[name].simpleID()
	if !ok {
		t.Fatalf("built-in type %q is not simple", local)
	}
	return id
}

func buildDefectGlobalElement(t *testing.T, rt *schemaBuild, local string) ElementID {
	t.Helper()
	name, ok := rt.Names.LookupQName("", local)
	if !ok {
		t.Fatalf("missing element name %q", local)
	}
	return rt.GlobalElements[name]
}

func TestDerivationWalksReportMissingTypesAndCyclesAsInternalInvariants(t *testing.T) {
	t.Parallel()
	complexWalks := map[string]func(rt *schemaBuild, derived complexTypeID) error{
		"substitution blocks": func(rt *schemaBuild, derived complexTypeID) error {
			_, err := substitutionTypeBlocks(rt, complexRef(derived), complexRef(rt.AnyType), unboundedTypeDerivationWork)
			return err
		},
		"derivation to a complex base": func(rt *schemaBuild, derived complexTypeID) error {
			_, _, err := complexTypeDerivationMask(rt, derived, rt.AnyType, unboundedTypeDerivationWork)
			return err
		},
		"derivation to anyType": func(rt *schemaBuild, derived complexTypeID) error {
			_, _, err := deriveTypeMask(rt, complexRef(derived), complexRef(rt.AnyType), unboundedTypeDerivationWork)
			return err
		},
		"derivation to a simple base": func(rt *schemaBuild, derived complexTypeID) error {
			_, _, err := deriveTypeMask(rt, complexRef(derived), simpleRef(value.AnySimpleTypeID), unboundedTypeDerivationWork)
			return err
		},
	}
	complexCorruptions := map[string]func(rt *schemaBuild, derived, base complexTypeID){
		"base outside the type table": func(rt *schemaBuild, derived, _ complexTypeID) {
			rt.ComplexTypes[derived].Base = complexRef(complexTypeID(outsideTable))
		},
		"cycle": func(rt *schemaBuild, derived, base complexTypeID) {
			rt.ComplexTypes[base].Base = complexRef(derived)
		},
	}
	for walkName, walk := range complexWalks {
		t.Run(walkName+"/intact", func(t *testing.T) {
			t.Parallel()
			c, _ := newEmptyComplexTypePublicationCompiler(t, buildDefectSchema)
			if err := walk(&c.rt, buildDefectComplexType(t, &c.rt, "Derived")); err != nil {
				t.Fatalf("walk error = %v, want none", err)
			}
		})
		for corruptionName, corrupt := range complexCorruptions {
			t.Run(walkName+"/"+corruptionName, func(t *testing.T) {
				t.Parallel()
				c, _ := newEmptyComplexTypePublicationCompiler(t, buildDefectSchema)
				derived, base := buildDefectComplexType(t, &c.rt, "Derived"), buildDefectComplexType(t, &c.rt, "Base")
				corrupt(&c.rt, derived, base)
				expectDiagnostic(t, walk(&c.rt, derived), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			})
		}
		t.Run(walkName+"/derived outside the type table", func(t *testing.T) {
			t.Parallel()
			c, _ := newEmptyComplexTypePublicationCompiler(t, buildDefectSchema)
			expectDiagnostic(t, walk(&c.rt, complexTypeID(outsideTable)), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
	baseWalks := map[string]func(rt *schemaBuild, derived, base complexTypeID) error{
		"substitution blocks": func(rt *schemaBuild, derived, base complexTypeID) error {
			_, err := substitutionTypeBlocks(rt, complexRef(derived), complexRef(base), unboundedTypeDerivationWork)
			return err
		},
		"derivation to a complex base": func(rt *schemaBuild, derived, base complexTypeID) error {
			_, _, err := complexTypeDerivationMask(rt, derived, base, unboundedTypeDerivationWork)
			return err
		},
	}
	for walkName, walk := range baseWalks {
		t.Run(walkName+"/walk base outside the type table", func(t *testing.T) {
			t.Parallel()
			c, _ := newEmptyComplexTypePublicationCompiler(t, buildDefectSchema)
			expectDiagnostic(t, walk(&c.rt, buildDefectComplexType(t, &c.rt, "Derived"), complexTypeID(outsideTable)), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
	t.Run("simple derivation/intact", func(t *testing.T) {
		t.Parallel()
		c, _ := newEmptyComplexTypePublicationCompiler(t, buildDefectSchema)
		derived := buildDefectSimpleType(t, &c.rt, "ShortCode")
		_, _, found, err := simpleTypeDerivationMaskOf(&c.rt, derived, builtinSimpleTypeIDOf(t, &c.rt, "boolean"), unboundedTypeDerivationWork)
		if err != nil || found {
			t.Fatalf("derivation = %v, %v, want not derived and no error", found, err)
		}
	})
	t.Run("simple derivation/derived outside the type table", func(t *testing.T) {
		t.Parallel()
		c, _ := newEmptyComplexTypePublicationCompiler(t, buildDefectSchema)
		_, _, _, err := simpleTypeDerivationMaskOf(&c.rt, SimpleTypeID(outsideTable), builtinSimpleTypeIDOf(t, &c.rt, "boolean"), unboundedTypeDerivationWork)
		expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	})
}

func TestComplexRestrictionCheckReportsASimpleBaseAsInternalInvariant(t *testing.T) {
	t.Parallel()
	c, _ := newEmptyComplexTypePublicationCompiler(t, buildDefectSchema)
	derived := buildDefectComplexType(t, &c.rt, "Derived")
	c.rt.ComplexTypes[derived].Derivation = derivationKindRestriction
	c.rt.ComplexTypes[derived].Base = simpleRef(buildDefectSimpleType(t, &c.rt, "Code"))
	expectDiagnostic(t, c.validateComplexRestrictionModel(derived), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func TestIndexingReportsAnUnnamedTopLevelComponentAsInternalInvariant(t *testing.T) {
	t.Parallel()
	for _, local := range []string{vocab.XSDElemNotation, vocab.XSDElemElement} {
		t.Run(local, func(t *testing.T) {
			t.Parallel()
			c, _ := newEmptyComplexTypePublicationCompiler(t, buildDefectSchema)
			child := &schemaNode{doc: c.plan.documents[0].doc, local: local}
			err := c.indexTopLevelSchemaDeclaration(&c.plan.documents[0], lexicalAttribute{}, child)
			expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func buildDefectSimpleType(t *testing.T, rt *schemaBuild, local string) SimpleTypeID {
	t.Helper()
	name, ok := rt.Names.LookupQName("", local)
	if !ok {
		t.Fatalf("missing type name %q", local)
	}
	id, ok := rt.GlobalTypes[name].simpleID()
	if !ok {
		t.Fatalf("type %q is not simple", local)
	}
	return id
}

func TestCompileRuleChecksReportCorruptInputsAsInternalInvariantAndViolationsAsSchemaErrors(t *testing.T) {
	t.Parallel()
	const invalidMaskBit = DerivationMask(1 << 7)
	c, _ := newEmptyComplexTypePublicationCompiler(t, buildDefectSchema)
	_, forestCycle := substitutionForestDepths([]ElementID{1, 0})
	_, identityKindErr := identityConstraintKindForLocal("selector")
	tests := []struct {
		name     string
		err      error
		category xsderrors.Category
		code     xsderrors.Code
	}{
		{"complex final mask outside its domain", checkComplexTypeFinalAllows(invalidMaskBit, derivationKindExtension), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant},
		{"complex final blocks extension", checkComplexTypeFinalAllows(DerivationExtension, derivationKindExtension), xsderrors.CategorySchema, xsderrors.CodeSchemaReference},
		{"simple final mask outside its domain", checkSimpleTypeFinalAllows(invalidMaskBit, DerivationRestriction), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant},
		{"simple final blocks restriction", checkSimpleTypeFinalAllows(DerivationRestriction, DerivationRestriction), xsderrors.CategorySchema, xsderrors.CodeSchemaReference},
		{"NOTATION use of a type outside the type table", c.admitNotationTypeUse(nil, SimpleTypeID(outsideTable)), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant},
		{"substitution forest with a cycle", c.substitutionTableError(forestCycle, nil), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant},
		{"identity constraint kind of another element", identityKindErr, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			expectDiagnostic(t, tt.err, tt.category, tt.code)
		})
	}
}
