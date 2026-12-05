package schema

import (
	"slices"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// modelChildAdmission is a child term offered to a model group: its particle
// kind and, for a nested model group, the group's kind.
type modelChildAdmission struct {
	Kind      particleKind
	ModelKind modelKind
}

// modelKindForLocal classifies an XSD model-group element local name.
func modelKindForLocal(local string) (modelKind, error) {
	switch local {
	case vocab.XSDElemSequence:
		return modelSequence, nil
	case vocab.XSDElemChoice:
		return modelChoice, nil
	case vocab.XSDElemAll:
		return modelAll, nil
	default:
		return 0, xsderrors.New(xsderrors.CodeSchemaContentModel, "unsupported model "+diagnostictext.Quote(local), nil)
	}
}

// modelChildAdmissionForModelKind classifies a compiled nested model group.
func modelChildAdmissionForModelKind(kind modelKind) modelChildAdmission {
	return modelChildAdmission{Kind: particleModel, ModelKind: kind}
}

// validateModelGroupChildAdmission rejects a child other than an element in
// an xs:all group and an xs:all group nested in any group (All Group
// Limited).
func validateModelGroupChildAdmission(parent modelKind, child modelChildAdmission) error {
	if parent == modelAll && child.Kind != particleElement {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "xs:all can contain only element particles", nil)
	}
	if child.Kind == particleModel && child.ModelKind == modelAll {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "xs:all cannot be nested in model groups", nil)
	}
	return nil
}

// appendModelParticles is the only append to the particles of a model the
// model table retains. It charges one MaxSchemaDependencySteps step per
// particle before it allocates, so no model under construction retains memory
// that the dependency budget has not paid for. A model particle must name a
// model of models whose record has a unit occurrence, so only a {content type}
// root carries an occurrence on its record. The restriction normalizer builds
// transient comparison nodes, which it charges to MaxContentModelAnalysisSteps
// and never retains.
func appendModelParticles(work *workBudget, models []contentModelNode, model *contentModelNode, particles ...contentParticle) error {
	for _, p := range particles {
		if p.Kind != particleModel {
			continue
		}
		named, ok := contentModelByID(models, p.Model)
		if !ok {
			return xsderrors.InternalInvariant("model particle names a missing content model", nil)
		}
		if !named.Occurs.IsExactlyOne() {
			return xsderrors.InternalInvariant("model particle names a model with a non-unit occurrence", nil)
		}
	}
	if err := work.spend(len(particles)); err != nil {
		return err
	}
	model.Particles = append(model.Particles, particles...)
	model.NonUnitParticle = model.NonUnitParticle || slices.ContainsFunc(particles, nonUnitParticle)
	return nil
}

func nonUnitParticle(p contentParticle) bool {
	return !p.Occurs.IsExactlyOne()
}

// appendParticle admits p as a child of model and appends it. Zero-count
// particles are omitted from the lowered model. The occurrence range of an
// xs:all member was admitted at its start tag; see occurrenceAdmission.
func appendParticle(work *workBudget, models []contentModelNode, model *contentModelNode, p contentParticle) error {
	if err := validateModelGroupChildAdmission(model.Kind, modelChildAdmission{Kind: p.Kind}); err != nil {
		return err
	}
	if p.Occurs.IsAbsent() {
		return nil
	}
	return appendModelParticles(work, models, model, p)
}
