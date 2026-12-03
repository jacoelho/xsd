package value_test

import (
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

// chainBound is one bound facet that a restriction step declares.
type chainBound struct {
	lexical string
	facet   value.FacetMask
	fixed   bool
}

// chainStep holds the bound facets of one restriction step: at most one on
// each side.
type chainStep []chainBound

func (s chainStep) facets() value.FacetText {
	var facets value.FacetText
	for _, bound := range s {
		text := value.BoundText{Lexical: bound.lexical, Present: true}
		//nolint:exhaustive // a chainBound holds one of the four bound facets.
		switch bound.facet {
		case value.FacetMinInclusive:
			facets.MinInclusive = text
		case value.FacetMinExclusive:
			facets.MinExclusive = text
		case value.FacetMaxInclusive:
			facets.MaxInclusive = text
		case value.FacetMaxExclusive:
			facets.MaxExclusive = text
		default:
			panic("chainBound holds no bound facet")
		}
		if bound.fixed {
			facets.Fixed |= bound.facet
		}
	}
	return facets
}

// boundChains generates restriction chains over the grid of one ordered
// builtin and decides each step and each value one declared bound at a time.
type boundChains struct {
	t       *testing.T
	rng     *rand.Rand
	alone   map[chainBound]value.TypeID
	values  *value.Builder
	forms   []string
	builtin value.TypeID
}

func newBoundChains(t *testing.T, table valueLawTable, seed uint64) *boundChains {
	t.Helper()
	builtin, ok := value.BuiltinTypeByName(table.builtin)
	if !ok {
		t.Fatalf("unknown builtin %q", table.builtin)
	}
	return &boundChains{
		t:       t,
		rng:     rand.New(rand.NewPCG(seed, 1)), //nolint:gosec // a fixed seed makes the generated chains reproducible.
		alone:   map[chainBound]value.TypeID{},
		values:  newChainBuilder(),
		forms:   valueLawGrids[table.builtin],
		builtin: builtin,
	}
}

func newChainBuilder() *value.Builder {
	return value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 1 << 40})
}

// restricts reports whether b completes step as a restriction of base into
// id, a reserved slot. Only a facet failure is a rejection.
func (c *boundChains) restricts(b *value.Builder, id, base value.TypeID, step chainStep) bool {
	c.t.Helper()
	err := value.CompleteText(b, id, value.TypeText{Base: base, ListItem: value.NoType, Facets: step.facets()})
	if err != nil && !errors.Is(err, value.ErrFacet) {
		c.t.Fatalf("restriction by %+v: %v, want nil or ErrFacet", step, err)
	}
	return err == nil
}

func (c *boundChains) reserve(b *value.Builder) value.TypeID {
	c.t.Helper()
	id, err := b.Reserve()
	if err != nil {
		c.t.Fatal(err)
	}
	return id
}

// restrictsAlone reports whether step restricts the builtin when inherited is
// nil, and otherwise a type holding the one bound inherited.
func (c *boundChains) restrictsAlone(inherited *chainBound, step chainStep) bool {
	c.t.Helper()
	b := newChainBuilder()
	base := c.builtin
	if inherited != nil {
		base = c.reserve(b)
		if !c.restricts(b, base, c.builtin, chainStep{*inherited}) {
			c.t.Fatalf("%+v, declared by an accepted step, does not restrict the builtin alone", *inherited)
		}
	}
	return c.restricts(b, c.reserve(b), base, step)
}

// acceptedAlone reports whether a type holding the one bound accepts form.
func (c *boundChains) acceptedAlone(bound chainBound, form string) bool {
	c.t.Helper()
	bound.fixed = false
	id, ok := c.alone[bound]
	if !ok {
		id = c.reserve(c.values)
		if !c.restricts(c.values, id, c.builtin, chainStep{bound}) {
			c.t.Fatalf("%+v, declared by an accepted step, does not restrict the builtin alone", bound)
		}
		c.alone[bound] = id
	}
	return c.accepts(c.values, id, form)
}

func (c *boundChains) accepts(b *value.Builder, id value.TypeID, form string) bool {
	c.t.Helper()
	_, err := b.Validate(id, form, value.Resolver{}, 0)
	if err != nil && !errors.Is(err, value.ErrFacet) {
		c.t.Fatalf("value %q: %v, want nil or ErrFacet", form, err)
	}
	return err == nil
}

// form returns a grid form, often one a bound of the chain already holds, so
// that steps restate, meet and cross the bounds they inherit.
func (c *boundChains) form(declared []chainBound) string {
	if len(declared) != 0 && c.rng.IntN(5) < 2 {
		return declared[c.rng.IntN(len(declared))].lexical
	}
	return c.forms[c.rng.IntN(len(c.forms))]
}

func (c *boundChains) step(declared []chainBound) chainStep {
	lower := [2]value.FacetMask{value.FacetMinInclusive, value.FacetMinExclusive}
	upper := [2]value.FacetMask{value.FacetMaxInclusive, value.FacetMaxExclusive}
	var step chainStep
	sides := c.rng.IntN(4)
	for _, side := range [][2]value.FacetMask{lower, upper} {
		if side == lower && sides == 1 || side == upper && sides == 0 {
			continue
		}
		step = append(step, chainBound{lexical: c.form(declared), facet: side[c.rng.IntN(2)], fixed: c.rng.IntN(5) == 0})
	}
	return step
}

// chain builds one chain of at most depth steps, offering attempts steps at
// each depth and extending the chain by the first one accepted.
func (c *boundChains) chain(depth, attempts int) {
	c.t.Helper()
	b := newChainBuilder()
	base := c.builtin
	var declared []chainBound
	pending := value.NoType
	for range depth {
		extended := false
		for range attempts {
			step := c.step(declared)
			want := c.restrictsAlone(nil, step)
			for i := range declared {
				want = c.restrictsAlone(&declared[i], step) && want
			}
			if pending == value.NoType {
				pending = c.reserve(b)
			}
			if got := c.restricts(b, pending, base, step); got != want {
				c.t.Fatalf("step %+v after %+v: accepted = %v, each declared bound alone gives %v", step, declared, got, want)
			}
			if !want {
				continue
			}
			base, pending = pending, value.NoType
			declared = append(declared, step...)
			extended = true
			break
		}
		if !extended {
			return
		}
		forms := make([]string, 0, len(declared)+6)
		for _, bound := range declared {
			forms = append(forms, bound.lexical)
		}
		for range 6 {
			forms = append(forms, c.forms[c.rng.IntN(len(c.forms))])
		}
		for _, form := range forms {
			want := true
			for _, bound := range declared {
				want = c.acceptedAlone(bound, form) && want
			}
			if got := c.accepts(b, base, form); got != want {
				c.t.Fatalf("value %q after %+v: accepted = %v, each declared bound alone gives %v", form, declared, got, want)
			}
		}
	}
}

// TestRestrictionChainDecidesAsEachDeclaredBoundAlone holds a type that keeps
// only the nearest bounds of its restriction chain to the decisions of the
// whole chain. On generated chains of every ordered builtin, a step is
// accepted exactly when it restricts the builtin and, alone, each bound an
// earlier step declared, and a value is accepted exactly when each declared
// bound alone accepts it.
func TestRestrictionChainDecidesAsEachDeclaredBoundAlone(t *testing.T) {
	t.Parallel()
	for i, table := range valueLawTables {
		if !table.ordered {
			continue
		}
		t.Run(table.builtin, func(t *testing.T) {
			t.Parallel()
			chains := newBoundChains(t, table, uint64(i)) //nolint:gosec // i is a slice index and never negative.
			for range 250 {
				chains.chain(12, 8)
			}
		})
	}
}
