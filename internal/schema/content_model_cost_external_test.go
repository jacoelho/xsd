package schema_test

import (
	"errors"
	"flag"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

var contentModelCostModels = flag.Int("content-model-cost.models", 500, "generated content models TestChoiceWithoutBranchesCostsNoMoreThanItsElementTwin compares")

// oracleCostCeiling bounds every limit the cost comparison searches, so a
// twin that needs more fails fast.
const oracleCostCeiling = 1 << 22

type oracleCostLimit struct {
	name string
	set  func(*schema.Options, int)
}

var oracleCostLimits = []oracleCostLimit{
	{name: "MaxContentModelStates", set: func(o *schema.Options, n int) { o.MaxContentModelStates = n }},
	{name: "MaxContentModelAnalysisSteps", set: func(o *schema.Options, n int) { o.MaxContentModelAnalysisSteps = n }},
	{name: "MaxSchemaDependencySteps", set: func(o *schema.Options, n int) { o.MaxSchemaDependencySteps = n }},
}

func TestChoiceWithoutBranchesCostsNoMoreThanItsElementTwin(t *testing.T) {
	t.Parallel()

	const seed = 0xc057
	t.Logf("seed %#x, %d models; model i is the first holding a choice without branches that rand.NewPCG(seed, i) generates", seed, *contentModelCostModels)
	for i := range *contentModelCostModels {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewPCG(seed, uint64(i))) //nolint:gosec // Reproducible generated models, not security-sensitive randomness.
			generator := &oracleGenerator{rng: rng, costShapes: true}
			for {
				model := generator.model()
				if twin, ok := elementTwin(model); ok {
					checkCostNoMoreThanTwin(t, model.xsdText(), twin.xsdText())
					return
				}
			}
		})
	}
}

func TestRequiredChoiceWithoutBranchesInAChoiceCostsNoState(t *testing.T) {
	t.Parallel()

	contentType := func(choices int) string {
		branches := strings.Repeat(`<xs:choice minOccurs="2" maxOccurs="2"/>`, choices)
		return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="c"><xs:choice><xs:element name="a"/>` + branches + `</xs:choice></xs:complexType></xs:schema>`
	}
	ample := schema.Options{MaxContentModelStates: oracleCostCeiling, MaxContentModelAnalysisSteps: oracleCostCeiling, MaxSchemaDependencySteps: oracleCostCeiling}
	states := oracleCostLimits[0]
	want := leastLimit(t, contentType(0), ample, states)
	for _, choices := range []int{1, 3} {
		if got := leastLimit(t, contentType(choices), ample, states); got != want {
			t.Errorf("a choice of one element and %d required choices without branches needs %s %d, want %d as without them", choices, states.name, got, want)
		}
	}
}

// TestCompetingAllGroupCostsNoMoreThanItsSequenceTwin compares an xs:all of
// optional element references whose heads have substitution members with a
// sequence of the same particles: in both, every particle competes with every
// other, so Unique Particle Attribution compares each pair once.
func TestCompetingAllGroupCostsNoMoreThanItsSequenceTwin(t *testing.T) {
	t.Parallel()

	const heads = 40
	model := func(compositor string, competing bool) string {
		var text strings.Builder
		text.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" targetNamespace="urn:t">`)
		for i := range heads {
			n := strconv.Itoa(i)
			text.WriteString(`<xs:element name="h` + n + `" type="xs:string"/>`)
			if competing {
				text.WriteString(`<xs:element name="m` + n + `" substitutionGroup="t:h` + n + `"/>`)
			}
		}
		text.WriteString(`<xs:complexType name="c"><xs:` + compositor + `>`)
		for i := range heads {
			text.WriteString(`<xs:element ref="t:h` + strconv.Itoa(i) + `" minOccurs="0"/>`)
		}
		text.WriteString(`</xs:` + compositor + `></xs:complexType></xs:schema>`)
		return text.String()
	}
	ample := schema.Options{MaxContentModelStates: oracleCostCeiling, MaxContentModelAnalysisSteps: oracleCostCeiling, MaxSchemaDependencySteps: oracleCostCeiling}
	analysis := oracleCostLimits[1]
	competition := func(compositor string) int {
		return leastLimit(t, model(compositor, true), ample, analysis) - leastLimit(t, model(compositor, false), ample, analysis)
	}
	all, sequence := competition("all"), competition("sequence")
	if all > sequence {
		t.Fatalf("substitution members add %d %s to the xs:all and %d to the sequence of the same particles; want no more for the xs:all", all, analysis.name, sequence)
	}
}

// elementTwin returns model with one element declaration no other particle
// names added to each choice without branches, and whether model holds such
// a choice.
func elementTwin(model *oracleModel) (*oracleModel, bool) {
	fresh := 0
	var twin func(*oracleParticle) *oracleParticle
	twin = func(p *oracleParticle) *oracleParticle {
		c := *p
		c.children = make([]*oracleParticle, 0, len(p.children)+1)
		for _, child := range p.children {
			c.children = append(c.children, twin(child))
		}
		if p.emptyChoice() {
			c.children = append(c.children, &oracleParticle{kind: oracleElement, namespace: oracleTargetNamespace, local: "y" + strconv.Itoa(fresh), min: 1, max: 1})
			fresh++
		}
		return &c
	}
	var extension *oracleParticle
	if model.extension != nil {
		extension = twin(model.extension)
	}
	base := twin(model.base)
	return newOracleModel(base, extension), fresh != 0
}

func checkCostNoMoreThanTwin(t *testing.T, empty, twin string) {
	t.Helper()
	ample := schema.Options{MaxContentModelStates: oracleCostCeiling, MaxContentModelAnalysisSteps: oracleCostCeiling, MaxSchemaDependencySteps: oracleCostCeiling}
	if _, err := schema.Compile(ample, []source.Source{source.Bytes("twin.xsd", []byte(twin))}); err != nil {
		t.Skipf("the twin does not compile within %d of each limit: %v", oracleCostCeiling, err)
	}
	for _, limit := range oracleCostLimits {
		least := leastLimit(t, twin, ample, limit)
		opts := ample
		limit.set(&opts, least)
		if _, err := schema.Compile(opts, []source.Source{source.Bytes("empty.xsd", []byte(empty))}); err != nil {
			t.Fatalf("with %s %d, where the element twin compiles: %v\nschema: %s\ntwin: %s", limit.name, least, err, empty, twin)
		}
	}
}

// leastLimit returns the least value of limit at which schema compiles, with
// the other limits at ample. It doubles a bound until schema compiles, then
// bisects below it.
func leastLimit(t *testing.T, xsdText string, ample schema.Options, limit oracleCostLimit) int {
	t.Helper()
	compiles := func(n int) bool {
		opts := ample
		limit.set(&opts, n)
		_, err := schema.Compile(opts, []source.Source{source.Bytes("twin.xsd", []byte(xsdText))})
		if err == nil {
			return true
		}
		if !isSchemaLimit(err) || !strings.Contains(err.Error(), limit.name) {
			t.Fatalf("Compile() with %s %d = %v, want nil or a limit error naming it\nschema: %s", limit.name, n, err, xsdText)
		}
		return false
	}
	high := 1
	for !compiles(high) {
		if high >= oracleCostCeiling {
			t.Fatalf("the twin needs more than %s %d\nschema: %s", limit.name, oracleCostCeiling, xsdText)
		}
		high *= 2
	}
	for low := high/2 + 1; low < high; {
		if mid := low + (high-low)/2; compiles(mid) {
			high = mid
		} else {
			low = mid + 1
		}
	}
	return high
}

func isSchemaLimit(err error) bool {
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	return ok && diagnostic.Code() == xsderrors.CodeSchemaLimit
}
