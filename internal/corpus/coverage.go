package corpus

import (
	"errors"
	"fmt"
)

// InstanceProviders returns the providers that the instance phases of a case
// are measured with: those with a schema-valid row among rows, the rows of the
// case. A provider that rejected or could not run the schema has no instance
// rows.
func InstanceProviders(rows []Row) []Provider {
	var providers []Provider
	for i := range rows {
		if rows[i].Phase == SchemaPhase && rows[i].Verdict == SchemaValid {
			providers = append(providers, rows[i].Provider)
		}
	}
	return providers
}

// CheckCoverage reports every breach of the measured-row rule of the
// tests/README.md Corpus Contract in rows, the rows of measured case c: the
// schema phase has a row for each provider, each instance phase has a row
// for each of InstanceProviders, and there is no other row.
func (c *Case) CheckCoverage(rows []Row) error {
	required := c.measuredPhases(InstanceProviders(rows))
	present := make(map[measuredPhase]bool, len(required))
	for _, k := range required {
		present[k] = false
	}
	var errs []error
	for i := range rows {
		r := &rows[i]
		k := measuredPhase{r.Phase, r.Provider}
		if _, expected := present[k]; r.CaseID != c.ID || !expected {
			errs = append(errs, fmt.Errorf("row %s\t%s\t%s names no phase of a measured case measured with that provider", r.CaseID, r.Phase, r.Provider))
			continue
		}
		present[k] = true
	}
	for _, k := range required {
		if !present[k] {
			errs = append(errs, fmt.Errorf("measured case %q has no row for phase %q provider %s", c.ID, k.phase, k.provider))
		}
	}
	return errors.Join(errs...)
}

type measuredPhase struct {
	phase    string
	provider Provider
}

// measuredPhases returns each phase of c with each provider it is measured
// with, given the providers its instance phases are measured with.
func (c *Case) measuredPhases(instanceProviders []Provider) []measuredPhase {
	if c.Schema == nil {
		return nil
	}
	var phases []measuredPhase
	for _, p := range Providers() {
		phases = append(phases, measuredPhase{SchemaPhase, p})
	}
	for _, inst := range c.Instances {
		for _, p := range instanceProviders {
			phases = append(phases, measuredPhase{inst.TestName, p})
		}
	}
	return phases
}
