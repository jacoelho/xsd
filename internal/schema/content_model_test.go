package schema

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestContentModelByID(t *testing.T) {
	t.Parallel()

	models := []contentModelNode{
		{Kind: modelEmpty},
		{
			Kind:      modelSequence,
			Occurs:    occurrence{Min: 1, Max: 1},
			Particles: []contentParticle{elementParticle(1, occurrence{Min: 1, Max: 1})},
		},
	}
	got, ok := contentModelByID(models, 1)
	if !ok ||
		got.Kind != modelSequence ||
		!slices.Equal(got.Particles, models[1].Particles) {
		t.Fatalf("ContentModelByID(valid) = %+v, %v; want stored model 1, true", got, ok)
	}
	if &got.Particles[0] != &models[1].Particles[0] {
		t.Fatalf("ContentModelByID copied the stored particle slice: %+v", models[1])
	}
	for _, id := range []contentModelID{noContentModel, 2} {
		got, ok := contentModelByID(models, id)
		if ok || got.Kind != 0 || len(got.Particles) != 0 {
			t.Fatalf("ContentModelByID(%d) = %+v, %v; want zero, false", id, got, ok)
		}
	}
}

func TestValidateContentModelTableRejectsInvalidShapes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		wantErr string
		in      contentModelNode
	}{
		{
			name: "empty",
			in:   contentModelNode{Kind: modelEmpty},
		},
		{
			name: "sequence",
			in: contentModelNode{
				Kind:      modelSequence,
				Occurs:    occurrence{Min: 1, Max: 1},
				Particles: []contentParticle{elementParticle(1, occurrence{Min: 1, Max: 1})},
			},
		},
		{
			name: "choice",
			in: contentModelNode{
				Kind:      modelChoice,
				Occurs:    occurrence{Min: 0, Unbounded: true},
				Particles: []contentParticle{elementParticle(1, occurrence{Min: 1, Max: 1})},
			},
		},
		{
			name: "all",
			in: contentModelNode{
				Kind:            modelAll,
				Occurs:          occurrence{Min: 0, Max: 1},
				Particles:       []contentParticle{elementParticle(1, occurrence{Min: 0, Max: 1})},
				NonUnitParticle: true,
			},
		},
		{
			name: "empty stores inactive fields",
			in: contentModelNode{
				Kind:      modelEmpty,
				Particles: []contentParticle{elementParticle(1, occurrence{Min: 1, Max: 1})},
			},
			wantErr: "empty content model stores inactive fields",
		},
		{
			name:    "sequence invalid occurrence",
			in:      contentModelNode{Kind: modelSequence, Occurs: occurrence{Min: 2, Max: 1}},
			wantErr: "content model occurrence is invalid",
		},
		{
			name:    "all cannot be unbounded",
			in:      contentModelNode{Kind: modelAll, Occurs: occurrence{Min: 0, Unbounded: true}},
			wantErr: "all content model occurrence is invalid",
		},
		{
			name:    "invalid kind",
			in:      contentModelNode{Kind: modelKind(99)},
			wantErr: "content model has invalid kind",
		},
		{
			name: "particle shape",
			in: contentModelNode{
				Kind:      modelSequence,
				Occurs:    occurrence{Min: 1, Max: 1},
				Particles: []contentParticle{{Kind: particleElement, Element: 1, Model: 2, Occurs: occurrence{Min: 1, Max: 1}}},
			},
			wantErr: "particle stores content model ID for non-model kind",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateContentModelTable([]contentModelNode{tt.in}, contentModelRefLimits{ElementCount: 2}, unlimitedContentModelWork)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateContentModelTable() error = %v", err)
				}
				return
			}
			expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("validateContentModelTable() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateContentModelTableRejectsInvalidParticleReferences(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	limits := contentModelRefLimits{ElementCount: 1, WildcardCount: 1}
	tests := []struct {
		name    string
		wantErr string
		model   contentModelNode
	}{
		{
			name: "valid element",
			model: contentModelNode{
				Kind:      modelSequence,
				Occurs:    one,
				Particles: []contentParticle{elementParticle(0, one)},
			},
		},
		{
			name: "invalid element",
			model: contentModelNode{
				Kind:      modelSequence,
				Occurs:    one,
				Particles: []contentParticle{elementParticle(1, one)},
			},
			wantErr: "particle references invalid element",
		},
		{
			name: "invalid content model",
			model: contentModelNode{
				Kind:      modelSequence,
				Occurs:    one,
				Particles: []contentParticle{modelParticle(1, one)},
			},
			wantErr: "particle references invalid content model",
		},
		{
			name: "invalid wildcard",
			model: contentModelNode{
				Kind:      modelSequence,
				Occurs:    one,
				Particles: []contentParticle{wildcardParticle(1, one)},
			},
			wantErr: "particle references invalid wildcard",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateContentModelTable([]contentModelNode{tt.model}, limits, unlimitedContentModelWork)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateContentModelTable() error = %v", err)
				}
				return
			}
			expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("validateContentModelTable() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateContentModelTableRejectsNonUnitParticleFlagThatDisagreesWithParticles(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	optional := occurrence{Min: 0, Max: 1}
	limits := contentModelRefLimits{ElementCount: 1}
	tests := []struct {
		name  string
		model contentModelNode
		valid bool
	}{
		{name: "unit particles unflagged", model: contentModelNode{Kind: modelChoice, Occurs: one, Particles: []contentParticle{elementParticle(0, one)}}, valid: true},
		{name: "non-unit particle flagged", model: contentModelNode{Kind: modelChoice, Occurs: one, Particles: []contentParticle{elementParticle(0, one), elementParticle(0, optional)}, NonUnitParticle: true}, valid: true},
		{name: "non-unit particle unflagged", model: contentModelNode{Kind: modelChoice, Occurs: one, Particles: []contentParticle{elementParticle(0, one), elementParticle(0, optional)}}},
		{name: "unit particles flagged", model: contentModelNode{Kind: modelChoice, Occurs: one, Particles: []contentParticle{elementParticle(0, one)}, NonUnitParticle: true}},
		{name: "empty model flagged", model: contentModelNode{Kind: modelEmpty, NonUnitParticle: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateContentModelTable([]contentModelNode{tt.model}, limits, unlimitedContentModelWork)
			if tt.valid {
				if err != nil {
					t.Fatalf("validateContentModelTable() error = %v", err)
				}
				return
			}
			expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestValidateContentModelTableRejectsCycles(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	model := func(children ...contentModelID) contentModelNode {
		particles := make([]contentParticle, len(children))
		for i, child := range children {
			particles[i] = modelParticle(child, one)
		}
		return contentModelNode{Kind: modelSequence, Occurs: one, Particles: particles}
	}
	tests := []struct {
		name    string
		wantErr string
		models  []contentModelNode
	}{
		{name: "acyclic", models: []contentModelNode{model(1), model()}},
		{name: "self cycle", models: []contentModelNode{model(0)}, wantErr: "content model graph contains cycle"},
		{name: "multi-node cycle", models: []contentModelNode{model(1), model(0)}, wantErr: "content model graph contains cycle"},
		{name: "invalid reference", models: []contentModelNode{model(1)}, wantErr: "particle references invalid content model"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateContentModelTable(tt.models, contentModelRefLimits{}, unlimitedContentModelWork)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateContentModelTable() error = %v", err)
				}
				return
			}
			expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
			if err.Error() != "internal.invariant: "+tt.wantErr {
				t.Fatalf("validateContentModelTable() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestContentModelTableAuditChargesEachModelAndParticleOnce(t *testing.T) {
	t.Parallel()

	const copies, particles = 4, 25
	one := occurrence{Min: 1, Max: 1}
	shared := make([]contentParticle, particles)
	for i := range shared {
		shared[i] = elementParticle(0, one)
	}
	models := make([]contentModelNode, 0, copies+1)
	for range copies {
		models = append(models, contentModelNode{Kind: modelSequence, Occurs: one, Particles: shared})
	}
	models = append(models, contentModelNode{Kind: modelSequence, Occurs: one, Particles: []contentParticle{modelParticle(0, one), modelParticle(1, one)}})
	tableWork := copies*(1+particles) + 1 + 2
	refs := contentModelRefLimits{ElementCount: 1}

	exact := newWorkBudget(contentModelWorkBudget, tableWork)
	if err := validateContentModelTable(models, refs, exact.spend); err != nil {
		t.Fatalf("validateContentModelTable() with %d units = %v", tableWork, err)
	}
	short := newWorkBudget(contentModelWorkBudget, tableWork-1)
	expectDiagnostic(t, validateContentModelTable(models, refs, short.spend), xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
}

func TestValidateContentModelTableHandlesDeepChain(t *testing.T) {
	t.Parallel()

	const count = 10_000
	one := occurrence{Min: 1, Max: 1}
	models := make([]contentModelNode, count)
	for i := range count - 1 {
		models[i] = contentModelNode{
			Kind:      modelSequence,
			Occurs:    one,
			Particles: []contentParticle{modelParticle(contentModelID(i+1), one)},
		}
	}
	models[count-1] = contentModelNode{Kind: modelSequence, Occurs: one}
	if err := validateContentModelTable(models, contentModelRefLimits{}, unlimitedContentModelWork); err != nil {
		t.Fatalf("validateContentModelTable() error = %v", err)
	}
}

func TestValidateContentModelTableHandlesWideFlatTable(t *testing.T) {
	t.Parallel()

	models := make([]contentModelNode, 10_000)
	for i := range models {
		models[i] = contentModelNode{Kind: modelEmpty}
	}
	if err := validateContentModelTable(models, contentModelRefLimits{}, unlimitedContentModelWork); err != nil {
		t.Fatalf("validateContentModelTable() error = %v", err)
	}
}

func TestContentRestrictionRejectsRepeatedElementAgainstUnitChoiceBranch(t *testing.T) {
	t.Parallel()
	const (
		choiceID  contentModelID = 0
		baseID    contentModelID = 1
		derivedID contentModelID = 2
	)
	one := occurrence{Min: 1, Max: 1}
	repeat := occurrence{Min: 0, Unbounded: true}
	models := []contentModelNode{
		{Kind: modelChoice, Occurs: one, Particles: []contentParticle{elementParticle(1, one), elementParticle(2, one)}},
		{Kind: modelSequence, Occurs: one, Particles: []contentParticle{modelParticle(choiceID, repeat)}},
		{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(1, repeat)}},
	}
	rt := contentRestrictionRuntimeWith(models)
	if err := validateContentRestriction(rt.build(), baseID, derivedID, unlimitedContentModelWork, unlimitedContentModelAnalysis(rt.build())); !isContentRestrictionMismatch(err) {
		t.Fatalf("ValidateContentRestriction() error = %v, want repeated element/unit branch mismatch", err)
	}
}

func TestContentRestrictionUsesFixedValueIdentity(t *testing.T) {
	t.Parallel()

	const (
		baseType    = fixtureRoot
		derivedType = fixtureRestriction
	)
	one := occurrence{Min: 1, Max: 1}
	name := QName{namespace: emptyNamespaceID, local: 1}
	rt := contentRestrictionFixture{
		models: []contentModelNode{
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(0, one)}},
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(1, one)}},
		},
		elements: []QName{name, name},
		elementRestrictions: []particleRestrictionElement{
			{Type: simpleRef(baseType), Fixed: fixedConstraintForTest(t, "decimal", "5.0"), Scope: declarationScopeNonGlobal},
			{Type: simpleRef(derivedType), Fixed: fixedConstraintForTest(t, "integer", "5"), Scope: declarationScopeNonGlobal},
		},
		simpleDerivations: restrictionFixtureTypes(),
	}
	if err := validateContentRestriction(rt.build(), 0, 1, unlimitedContentModelWork, unlimitedContentModelAnalysis(rt.build())); err != nil {
		t.Fatalf("ValidateContentRestriction() error = %v", err)
	}

	rt.elementRestrictions[1].Fixed.Value = builtinValueForTest(t, "string", "5")
	if err := validateContentRestriction(rt.build(), 0, 1, unlimitedContentModelWork, unlimitedContentModelAnalysis(rt.build())); err == nil {
		t.Fatal("ValidateContentRestriction() accepted different fixed value identities")
	}
}

func TestContentRestrictionAdmitsIdentityConstraintsOnlyOfTheBaseDeclaration(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	name := QName{namespace: emptyNamespaceID, local: 1}
	rt := contentRestrictionFixture{
		models: []contentModelNode{
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(0, one)}},
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(1, one)}},
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(0, one)}},
		},
		elements: []QName{name, name},
		elementRestrictions: []particleRestrictionElement{
			{Type: simpleRef(fixtureRoot), Scope: declarationScopeNonGlobal, Identities: borrowedIdentityConstraintIDs([]IdentityConstraintID{0, 1})},
			{Type: simpleRef(fixtureRoot), Scope: declarationScopeNonGlobal},
		},
		simpleDerivations: restrictionFixtureTypes(),
	}
	if err := validateContentRestriction(rt.build(), 0, 1, unlimitedContentModelWork, unlimitedContentModelAnalysis(rt.build())); err != nil {
		t.Fatalf("ValidateContentRestriction(no constraints) error = %v", err)
	}
	if err := validateContentRestriction(rt.build(), 0, 2, unlimitedContentModelWork, unlimitedContentModelAnalysis(rt.build())); err != nil {
		t.Fatalf("ValidateContentRestriction(same declaration) error = %v", err)
	}
	rt.elementRestrictions[1].Identities = borrowedIdentityConstraintIDs([]IdentityConstraintID{2})
	if err := validateContentRestriction(rt.build(), 0, 1, unlimitedContentModelWork, unlimitedContentModelAnalysis(rt.build())); err == nil {
		t.Fatal("ValidateContentRestriction() accepted an identity constraint of another declaration")
	}
}

func TestContentRestrictionHonorsWorkBudget(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	name := QName{namespace: emptyNamespaceID, local: 1}
	rt := contentRestrictionFixture{
		models: []contentModelNode{
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(0, one)}},
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(1, one)}},
		},
		elements: []QName{name, name},
		elementRestrictions: []particleRestrictionElement{
			{Type: simpleRef(fixtureRoot), Scope: declarationScopeNonGlobal},
			{Type: simpleRef(fixtureRoot), Scope: declarationScopeNonGlobal},
		},
		simpleDerivations: restrictionFixtureTypes(),
	}
	budgetExceeded := errors.New("content work exceeded")
	remaining := 2
	work := func(steps int) error {
		remaining -= steps
		if remaining < 0 {
			return budgetExceeded
		}
		return nil
	}
	analysis := newContentModelAnalysis(rt.build(), work)
	err := validateContentRestriction(rt.build(), 0, 1, work, analysis)
	if !errors.Is(err, budgetExceeded) {
		t.Fatalf("ValidateContentRestriction() error = %v, want budget error", err)
	}
}

func TestContentRestrictionChargesTypeDerivation(t *testing.T) {
	t.Parallel()

	const depth = 32
	derivations := map[SimpleTypeID]simpleTypeDerivation{userSimpleType(0): {Base: NoSimpleType, Variety: value.Atomic}}
	for i := SimpleTypeID(1); i < depth; i++ {
		derivations[userSimpleType(i)] = simpleTypeDerivation{Base: userSimpleType(i - 1), Variety: value.Atomic}
	}
	name := QName{namespace: emptyNamespaceID, local: 1}
	rt := contentRestrictionFixture{
		elements: []QName{name, name},
		elementRestrictions: []particleRestrictionElement{
			{Type: simpleRef(userSimpleType(0)), Scope: declarationScopeNonGlobal},
			{Type: simpleRef(userSimpleType(depth - 1)), Scope: declarationScopeNonGlobal},
		},
		simpleDerivations: derivations,
	}
	budgetExceeded := errors.New("content work exceeded")
	remaining := 8
	work := func(steps int) error {
		if steps > remaining {
			return budgetExceeded
		}
		remaining -= steps
		return nil
	}
	analysis := newContentModelAnalysis(rt.build(), work)
	validator := newContentRestrictionValidator(rt.build(), work, analysis)
	one := occurrence{Min: 1, Max: 1}
	err := validator.validateParticleRestrictsElement(elementParticle(0, one), elementParticle(1, one))
	if !errors.Is(err, budgetExceeded) {
		t.Fatalf("validateParticleRestrictsElement() error = %v, want budget error", err)
	}
}

func TestContentRestrictionRejectsInvalidElementScope(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	name := QName{namespace: emptyNamespaceID, local: 1}
	rt := contentRestrictionFixture{
		models: []contentModelNode{
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(0, one)}},
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(1, one)}},
		},
		elements: []QName{name, name},
		elementRestrictions: []particleRestrictionElement{
			{Type: simpleRef(fixtureRoot), Scope: declarationScopeNonGlobal},
			{Type: simpleRef(fixtureRoot), Scope: declarationScopeInvalid},
		},
		simpleDerivations: restrictionFixtureTypes(),
	}
	err := validateContentRestriction(rt.build(), 0, 1, unlimitedContentModelWork, unlimitedContentModelAnalysis(rt.build()))
	if !isBuildDefect(err) || !strings.Contains(err.Error(), "invalid scope") {
		t.Fatalf("ValidateContentRestriction() error = %v, want invalid-scope invariant", err)
	}
}

func TestContentRestrictionPropagatesMissingNestedModel(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	models := []contentModelNode{
		{Kind: modelSequence, Occurs: one, Particles: []contentParticle{modelParticle(99, one)}},
		{Kind: modelSequence, Occurs: one},
	}
	rt := contentRestrictionRuntimeWith(models)
	err := validateContentRestriction(rt.build(), 0, 1, unlimitedContentModelWork, unlimitedContentModelAnalysis(rt.build()))
	if !isBuildDefect(err) || !strings.Contains(err.Error(), "missing content model") {
		t.Fatalf("ValidateContentRestriction() error = %v, want missing-model invariant", err)
	}
}

func TestContentRestrictionRejectsRepeatedUnitChoiceBranchWithTail(t *testing.T) {
	t.Parallel()
	const (
		choiceID  contentModelID = 0
		baseID    contentModelID = 1
		derivedID contentModelID = 2
		elemA     ElementID      = 1
		elemB     ElementID      = 2
	)
	one := occurrence{Min: 1, Max: 1}
	repeat := occurrence{Min: 0, Unbounded: true}
	models := []contentModelNode{
		{Kind: modelChoice, Occurs: one, Particles: []contentParticle{elementParticle(elemA, one), elementParticle(elemB, one)}},
		{Kind: modelSequence, Occurs: one, Particles: []contentParticle{modelParticle(choiceID, repeat), elementParticle(elemB, one)}},
		{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(elemA, repeat), elementParticle(elemB, repeat)}},
	}
	rt := contentRestrictionRuntimeWith(models)
	if err := validateContentRestriction(rt.build(), baseID, derivedID, unlimitedContentModelWork, unlimitedContentModelAnalysis(rt.build())); !isContentRestrictionMismatch(err) {
		t.Fatalf("ValidateContentRestriction() error = %v, want repeated element/unit branch mismatch", err)
	}
}

func TestContentRestrictionReportsCorruptTablesAsBuildDefects(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	sequence := func(particles ...contentParticle) contentModelNode {
		return contentModelNode{Kind: modelSequence, Occurs: one, Particles: particles}
	}
	unknownParticle := contentParticle{Kind: particleKind(200), Occurs: one, Element: NoElement, Model: noContentModel, Wildcard: NoWildcard}
	unknownModel := contentModelNode{Kind: modelKind(200), Occurs: one, Particles: []contentParticle{elementParticle(1, one), elementParticle(2, one)}}
	for name, models := range map[string][]contentModelNode{
		"base particle of unknown kind":     {sequence(unknownParticle), sequence(elementParticle(1, one))},
		"derived particle of unknown kind":  {sequence(elementParticle(1, one)), sequence(unknownParticle)},
		"base wildcard outside the table":   {sequence(wildcardParticle(7, one)), sequence(elementParticle(1, one))},
		"base element outside the table":    {sequence(elementParticle(9, one)), sequence(elementParticle(1, one))},
		"derived element outside the table": {sequence(elementParticle(1, one)), sequence(elementParticle(9, one))},
		"base model of unknown kind":        {unknownModel, sequence(elementParticle(1, one))},
		"derived model of unknown kind":     {sequence(elementParticle(1, one), elementParticle(2, one)), unknownModel},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rt := contentRestrictionRuntimeWith(models).build()
			err := validateContentRestriction(rt, 0, 1, unlimitedContentModelWork, unlimitedContentModelAnalysis(rt))
			if !isBuildDefect(err) {
				t.Fatalf("validateContentRestriction() error = %v, want a build defect", err)
			}
		})
	}
}

func TestContentModelRuleDecidersReportCorruptTablesAsInternalInvariant(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	many := occurrence{Min: 1, Unbounded: true}
	unknownParticle := contentParticle{Kind: particleKind(200), Occurs: one, Element: NoElement, Model: noContentModel, Wildcard: NoWildcard}
	unknownModel := []contentModelNode{{Kind: modelKind(200), Occurs: one}}
	analysisOf := func(models []contentModelNode) *contentModelAnalysis {
		return unlimitedContentModelAnalysis(contentRestrictionRuntimeWith(models).build())
	}
	restrictionOf := func(models []contentModelNode) contentRestrictionValidator {
		rt := contentRestrictionRuntimeWith(models).build()
		return newContentRestrictionValidator(rt, unlimitedContentModelWork, unlimitedContentModelAnalysis(rt))
	}
	automatonCompiler := func(models []contentModelNode) *contentModelCompiler {
		rt := contentRestrictionRuntimeWith(models).build()
		work := newWorkBudget(contentModelWorkBudget, 100)
		c := newContentModelCompiler(rt, 32, &work, testDependencyWork(), unlimitedContentModelAnalysis(rt))
		return &c
	}
	for name, check := range map[string]func() error{
		"xs:all holding a model group": func() error {
			nested := []contentModelNode{{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(1, one)}}}
			_, err := automatonCompiler(nested).compileAllModel(contentModelNode{Kind: modelAll, Occurs: one, Particles: []contentParticle{modelParticle(0, one)}})
			return err
		},
		"automaton over an xs:all group": func() error {
			_, err := (&dfaBuilder{c: automatonCompiler(nil)}).groupNode(0, contentModelNode{Kind: modelAll, Occurs: one})
			return err
		},
		"overlap of wildcards outside the table": func() error {
			_, _, err := analysisOf(nil).Overlap(wildcardParticle(0, one), wildcardParticle(1, one))
			return err
		},
		"overlap with an element outside the table": func() error {
			_, _, err := analysisOf(nil).Overlap(elementParticle(1, one), elementParticle(9, one))
			return err
		},
		"overlap of an element with a wildcard outside the table": func() error {
			_, _, err := analysisOf(nil).Overlap(elementParticle(1, one), wildcardParticle(0, one))
			return err
		},
		"overlap starting at a model of unknown kind": func() error {
			_, _, err := analysisOf(unknownModel).Overlap(modelParticle(0, one), elementParticle(1, one))
			return err
		},
		"count range of a particle of unknown kind": func() error {
			_, err := analysisOf(nil).ParticleCountRange(unknownParticle)
			return err
		},
		"count range of a model of unknown kind": func() error {
			_, err := analysisOf(unknownModel).ModelCountRange(0)
			return err
		},
		"restriction of a particle of unknown kind": func() error {
			return restrictionOf(nil).compareParticleRestriction(unknownParticle, elementParticle(1, one))
		},
		"restriction of a wildcard by a particle of unknown kind": func() error {
			return restrictionOf(nil).compareParticleRestriction(wildcardParticle(0, one), unknownParticle)
		},
		"equivalence of wildcards outside the table": func() error {
			_, err := automatonCompiler(nil).wildcardEquivalentOverlap(wildcardParticle(0, one), wildcardParticle(1, one))
			return err
		},
		"sequence of wildcards outside the table": func() error {
			_, err := automatonCompiler(nil).sequenceHasWildcardEquivalentOverlap(contentModelNode{Kind: modelSequence, Occurs: one, Particles: []contentParticle{wildcardParticle(0, many), wildcardParticle(1, one)}})
			return err
		},
		"choice-without-branches test of a model outside the table": func() error {
			_, _, err := automatonCompiler(nil).choiceWithoutBranches(modelParticle(0, one))
			return err
		},
		"continuations of a model of unknown kind": func() error {
			_, err := analysisOf(unknownModel).ModelContinuations(0)
			return err
		},
		"continuations of a repeated particle naming a model of unknown kind": func() error {
			_, err := analysisOf(unknownModel).ParticleContinuations([]contentParticle{modelParticle(0, many)}, 0)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			expectDiagnostic(t, compileRuleError(xsderrors.CodeSchemaContentModel, "", check()), xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
		})
	}
}

func contentRestrictionRuntimeWith(models []contentModelNode) contentRestrictionFixture {
	nameA := QName{namespace: emptyNamespaceID, local: 1}
	nameB := QName{namespace: emptyNamespaceID, local: 2}
	return contentRestrictionFixture{
		models:   models,
		elements: []QName{{}, nameA, nameB},
		elementRestrictions: []particleRestrictionElement{
			{},
			{Type: complexRef(0), Scope: declarationScopeNonGlobal},
			{Type: complexRef(0), Scope: declarationScopeNonGlobal},
		},
		anyType: 0,
	}
}

type contentRestrictionFixture struct {
	models              []contentModelNode
	elements            []QName
	elementRestrictions []particleRestrictionElement
	complexDerivations  []complexTypeDerivation
	simpleDerivations   map[SimpleTypeID]simpleTypeDerivation
	anyType             complexTypeID
}

func TestValidateParticleShape(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		wantErr string
		in      contentParticle
	}{
		{
			name: "element constructor",
			in:   elementParticle(1, occurrence{Min: 1, Max: 1}),
		},
		{
			name: "model constructor",
			in:   modelParticle(2, occurrence{Min: 0, Max: 1}),
		},
		{
			name: "wildcard constructor",
			in:   wildcardParticle(3, occurrence{Min: 0, Unbounded: true}),
		},
		{
			name:    "invalid occurrence",
			in:      elementParticle(1, occurrence{Min: 1, Max: 1, Unbounded: true}),
			wantErr: "particle occurrence is invalid",
		},
		{
			name:    "invalid kind",
			in:      contentParticle{Kind: particleKind(99), Occurs: occurrence{Min: 1, Max: 1}},
			wantErr: "particle has invalid kind",
		},
		{
			name:    "element stores model",
			in:      contentParticle{Kind: particleElement, Element: 1, Model: 2, Wildcard: NoWildcard, Occurs: occurrence{Min: 1, Max: 1}},
			wantErr: "particle stores content model ID for non-model kind",
		},
		{
			name:    "model stores element",
			in:      contentParticle{Kind: particleModel, Element: 1, Model: 2, Wildcard: NoWildcard, Occurs: occurrence{Min: 1, Max: 1}},
			wantErr: "particle stores element ID for non-element kind",
		},
		{
			name:    "wildcard stores model",
			in:      contentParticle{Kind: particleWildcard, Element: NoElement, Model: 2, Wildcard: 3, Occurs: occurrence{Min: 1, Max: 1}},
			wantErr: "particle stores content model ID for non-model kind",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateParticleShape(tt.in)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateParticleShape() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ValidateParticleShape() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestOccurrenceIsExactlyOne(t *testing.T) {
	t.Parallel()

	if !((occurrence{Min: 1, Max: 1}).IsExactlyOne()) {
		t.Fatal("1..1 occurrence should be exactly one")
	}
	for _, o := range []occurrence{
		{},
		{Min: 0, Max: 1},
		{Min: 1, Unbounded: true},
	} {
		if o.IsExactlyOne() {
			t.Fatalf("%+v should not be exactly one", o)
		}
	}
}

func (f contentRestrictionFixture) build() *schemaBuild {
	b := (&derivationFixture{simple: f.simpleDerivations, complex: f.complexDerivations, anyType: f.anyType}).build()
	b.Models = cloneContentModels(f.models)
	b.typeWork = testDependencyWork()
	b.Elements = fixtureElements(f.elements, f.elementRestrictions)
	return b
}
