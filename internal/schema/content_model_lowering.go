package schema

import (
	"slices"

	"github.com/jacoelho/xsd/xsderrors"
)

// appendModelParticles is the only append to the particles of a model the
// model table retains. It charges one MaxSchemaDependencySteps step per
// particle before it allocates, so no model under construction retains memory
// that the dependency budget has not paid for. An absent particle
// (occurrence.IsAbsent) is dropped by the compilation of its source item and
// never reaches a model. A model particle must name a model of models whose
// record has a unit occurrence, so only a {content type} root carries an
// occurrence on its record. The restriction normalizer builds transient
// comparison nodes, which it charges to MaxContentModelAnalysisSteps and never
// retains.
func appendModelParticles(work *workBudget, models []contentModelNode, model *contentModelNode, particles ...contentParticle) error {
	for _, p := range particles {
		if err := checkAppendedParticle(models, p); err != nil {
			return err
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

func checkAppendedParticle(models []contentModelNode, p contentParticle) error {
	if p.Occurs.IsAbsent() {
		return xsderrors.InternalInvariant("absent particle reaches a content model", nil)
	}
	if p.Kind != particleModel {
		return nil
	}
	named, ok := contentModelByID(models, p.Model)
	if !ok {
		return xsderrors.InternalInvariant("model particle names a missing content model", nil)
	}
	if !named.Occurs.IsExactlyOne() {
		return xsderrors.InternalInvariant("model particle names a model with a non-unit occurrence", nil)
	}
	return nil
}
