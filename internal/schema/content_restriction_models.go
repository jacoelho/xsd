package schema

// restrictionModelView borrows semantic input and owns append-only comparison
// nodes. Readers borrow its slices without mutation. Temporary IDs never enter
// the build or its analysis caches.
type restrictionModelView struct {
	original []contentModelNode
	added    []restrictionModel
}

func (m *restrictionModelView) model(id contentModelID) (contentModelNode, bool) {
	if uint64(id) < uint64(len(m.original)) {
		return m.original[id], true
	}
	added, ok := m.addedModel(id)
	if !ok {
		return contentModelNode{}, false
	}
	return added.model, true
}

// addedModel returns the comparison node id names when id is past the
// borrowed models.
func (m *restrictionModelView) addedModel(id contentModelID) (*restrictionModel, bool) {
	if uint64(id) < uint64(len(m.original)) {
		return nil, false
	}
	index := uint64(id) - uint64(len(m.original))
	if index >= uint64(len(m.added)) {
		return nil, false
	}
	return &m.added[index], true
}

// A comparison node owns its order provenance. Whole generated choices need
// only the marker; flattening into an explicit choice materializes local spans.
type restrictionModel struct {
	order restrictionChoiceOrder
	model contentModelNode
	// term belongs to the declared group, not to model: Particle Emptiable
	// and the effective total range are read from the group as declared,
	// whatever members clause 2.2 removed from model.
	term countRange
	// ignorable reports that Particle Valid (Restriction) clause 2.2.1 finds
	// the group pointless. Only a parent group removes it.
	ignorable bool
}

func (m *restrictionModelView) ignorable(id contentModelID) bool {
	added, ok := m.addedModel(id)
	return ok && added.ignorable
}

func (m *restrictionModelView) term(id contentModelID) (countRange, bool) {
	added, ok := m.addedModel(id)
	if !ok {
		return countRange{}, false
	}
	return added.term, true
}

type restrictionChoiceOrder struct {
	spans     []restrictionChoiceSpan
	unordered bool
}

func (o restrictionChoiceOrder) ordered() bool {
	return !o.unordered && len(o.spans) == 0
}

func (m *restrictionModelView) choiceOrder(id contentModelID) restrictionChoiceOrder {
	added, ok := m.addedModel(id)
	if !ok {
		return restrictionChoiceOrder{}
	}
	return added.order
}

func (v contentRestrictionValidator) choiceOrder(id contentModelID) restrictionChoiceOrder {
	if v.analysis.models == nil {
		return restrictionChoiceOrder{}
	}
	return v.analysis.models.choiceOrder(id)
}

// restrictionChoiceSpan preserves an unordered substitution-generated choice
// after normalization flattens it into an explicitly ordered parent choice.
// Positions outside these disjoint half-open spans retain source order.
// See I-005 in docs/spec/INTERPRETATIONS.md.
type restrictionChoiceSpan struct {
	start int
	end   int
}

// A generated derived span may reuse a target: removing the order condition
// leaves a functional mapping, not an injective one. Earliest matching targets
// minimize the next explicit boundary, so no permutation search is needed.
func (v contentRestrictionValidator) validateChoiceSpans(base, derived []contentParticle, baseOrder, derivedOrder restrictionChoiceOrder) error {
	after, err := v.choiceTargetBoundaries(len(base), baseOrder)
	if err != nil {
		return err
	}
	lower, spanIndex := 0, 0
	for i := 0; i < len(derived); {
		end := i + 1
		if derivedOrder.unordered {
			end = len(derived)
		} else if spanIndex < len(derivedOrder.spans) && derivedOrder.spans[spanIndex].start == i {
			end = derivedOrder.spans[spanIndex].end
			spanIndex++
		}
		lower, err = v.matchDerivedChoiceSpan(base, derived[i:end], after, lower)
		if err != nil {
			return err
		}
		i = end
	}
	return nil
}

func (v contentRestrictionValidator) choiceTargetBoundaries(size int, order restrictionChoiceOrder) ([]int, error) {
	if err := v.spend(size); err != nil {
		return nil, err
	}
	after := make([]int, size)
	if order.unordered {
		if err := v.spend(size); err != nil {
			return nil, err
		}
		return after, nil
	}
	for i := range after {
		after[i] = i + 1
	}
	for _, span := range order.spans {
		if err := v.spend(span.end - span.start); err != nil {
			return nil, err
		}
		for i := span.start; i < span.end; i++ {
			after[i] = span.start
		}
	}
	return after, nil
}

func (v contentRestrictionValidator) matchDerivedChoiceSpan(base, derived []contentParticle, after []int, lower int) (int, error) {
	next := lower
	for _, particle := range derived {
		boundary, err := v.matchChoiceSpanBranch(base, after, lower, particle)
		if err != nil {
			return 0, err
		}
		next = max(next, boundary)
	}
	return next, nil
}

func (v contentRestrictionValidator) matchChoiceSpanBranch(base []contentParticle, after []int, start int, derived contentParticle) (int, error) {
	target, matched, err := v.firstRestrictedBranch(base, start, derived)
	if err != nil {
		return 0, err
	}
	if !matched {
		return 0, contentRestrictionMismatch("choice restriction branch is not subset of base")
	}
	return after[target], nil
}
