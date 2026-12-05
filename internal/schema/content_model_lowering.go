package schema

import (
	"slices"

	"github.com/jacoelho/xsd/xsderrors"
)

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

// appendParticle appends p to model unless p has a zero count, which the
// lowered model omits. The start tags admitted p as a child of model: the
// child order of a model group (allModelGroupChildOrder,
// nestedModelGroupChildOrder) and the occurrence range of an xs:all member
// (occurrenceAdmission).
func appendParticle(work *workBudget, models []contentModelNode, model *contentModelNode, p contentParticle) error {
	if p.Occurs.IsAbsent() {
		return nil
	}
	return appendModelParticles(work, models, model, p)
}
