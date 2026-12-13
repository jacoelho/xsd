package schema

import (
	"slices"

	"github.com/jacoelho/xsd/xsderrors"
)

// newCompiledParticleRead returns p naming its element declaration by its
// published ID in elements, rejecting a declaration elements does not publish.
func newCompiledParticleRead(p contentParticle, elements publishedElements) (compiledParticleRead, error) {
	switch p.Kind {
	case particleElement:
		id, ok := elements.id(p.Element)
		if !ok {
			return compiledParticleRead{}, xsderrors.InternalInvariant("compiled content model names an element declaration with no published ID", nil)
		}
		return compiledParticleRead{Element: publishedElementID(id), Wildcard: NoWildcard}, nil
	case particleWildcard:
		return compiledParticleRead{Element: noPublishedElement, Wildcard: p.Wildcard}, nil
	case particleModel:
		return compiledParticleRead{}, xsderrors.InternalInvariant("compiled content particle names a nested model", nil)
	default:
		return compiledParticleRead{}, xsderrors.InternalInvariant("compiled content particle has an unknown kind", nil)
	}
}

// enteredContent is the set of compiled models validation can enter, with
// each complex type's index into the published table built from Models.
type enteredContent struct {
	// Models holds the compiled-table positions of the entered models,
	// ascending and deduplicated; it is the published table's order.
	Models []int
	// Published is parallel to the complex types: the published index of the
	// model each type enters, or noContentModel for a detached type.
	Published []contentModelID
}

type rootEntry uint8

const (
	notRoot rootEntry = iota
	unenteredRoot
	enteredRoot
)

// contentRootEntries classifies the sources before projection and again
// before publication. At publication it also records each type's compiled
// position in roots. Source IDs may have gaps where no type reached a group.
// A model may be the root of both entered and detached types.
func contentRootEntries(types []complexTypeMetadata, sources, roots []contentModelID) ([]rootEntry, error) {
	entries := make([]rootEntry, len(sources))
	for i := range types {
		root, ok := compiledRoot(sources, types[i].Content)
		if !ok {
			return nil, xsderrors.InternalInvariant("schema compiled content-model table lacks a complex-type root", nil)
		}
		position := contentModelID(root) // #nosec G115 -- positions in the checked compiled table fit a content model ID.
		entry := enteredRoot
		if types[i].Detached {
			position, entry = noContentModel, unenteredRoot
		}
		entries[root] = max(entries[root], entry)
		if roots != nil {
			roots[i] = position
		}
	}
	return entries, nil
}

func compiledRoot(sources []contentModelID, id contentModelID) (int, bool) {
	if validID(id, len(sources)) && sources[id] == id {
		return int(id), true
	}
	return slices.BinarySearch(sources, id)
}

// enterContentModels publishes the entered roots in source order. Nested
// groups execute through their parents. All empty roots share the first
// empty root, even when only a later one is entered.
func enterContentModels(types []complexTypeMetadata, content *compiledContent) (enteredContent, error) {
	roots := make([]contentModelID, len(types))
	entries, err := contentRootEntries(types, content.Sources, roots)
	if err != nil {
		return enteredContent{}, err
	}
	empty, err := classifyContentRoots(entries, content.Models)
	if err != nil {
		return enteredContent{}, err
	}
	entered := make([]int, 0, min(len(entries), len(types)))
	position := make([]contentModelID, len(entries))
	for root, entry := range entries {
		if entry == enteredRoot {
			position[root] = contentModelID(len(entered)) // #nosec G115 -- at most one position per complex type.
			entered = append(entered, root)
		}
	}
	for i, root := range roots {
		switch {
		case root == noContentModel:
			continue
		case content.Models[root].Kind == compiledModelEmpty:
			roots[i] = position[empty]
		default:
			roots[i] = position[root]
		}
	}
	return enteredContent{Models: entered, Published: roots}, nil
}

func classifyContentRoots(entries []rootEntry, models []compiledModelRead) (int, error) {
	empty := -1
	for i, entry := range entries {
		if entry == notRoot && models[i].Kind == compiledModelAll {
			return -1, xsderrors.InternalInvariant("schema compiled all content model is not the content of a complex type", nil)
		}
		if entry == notRoot || models[i].Kind != compiledModelEmpty {
			continue
		}
		if empty < 0 {
			empty = i
		} else {
			entries[empty] = max(entries[empty], entry)
			entries[i] = unenteredRoot
		}
	}
	return empty, nil
}

// publishedContentModels returns the entered tables in entered order,
// sharing their storage with content, once each particle names a published
// declaration or wildcard and each edge targets one of its model's rows. A row of a run model
// is checked to be a window of its run, which is read once, so the check reads
// each edge, row and xs:all term once and charges nothing: projection charged
// them.
func publishedContentModels(content *compiledContent, entered []int, limits contentModelRefLimits) ([]compiledModelRead, error) {
	reads := make([]compiledModelRead, len(entered))
	for i, id := range entered {
		if err := validatePublishedModel(&content.Models[id], content.Runs[id], limits); err != nil {
			return nil, err
		}
		reads[i] = content.Models[id]
	}
	return reads, nil
}

func validatePublishedModel(model *compiledModelRead, run []compiledModelEdgeRead, limits contentModelRefLimits) error {
	if model.tablesDropped {
		return xsderrors.InternalInvariant("published content model has no tables", nil)
	}
	switch model.Kind {
	case compiledModelDFA:
		return validatePublishedDFA(model.Rows, run, limits)
	case compiledModelAll:
		for _, term := range model.All {
			if err := validatePublishedElement(term.Element, limits.ElementCount); err != nil {
				return err
			}
		}
	case compiledModelEmpty, compiledModelAny:
	default:
		return xsderrors.InternalInvariant("published content model has an unknown kind", nil)
	}
	return nil
}

func validatePublishedDFA(rows []compiledModelRowRead, run []compiledModelEdgeRead, limits contentModelRefLimits) error {
	if len(rows) == 0 {
		return xsderrors.InternalInvariant("published DFA has no entry row", nil)
	}
	if run != nil {
		return validatePublishedRun(rows, run, limits)
	}
	for i := range rows {
		if err := validatePublishedEdges(rows[i].Edges, limits, len(rows)); err != nil {
			return err
		}
	}
	return nil
}

func validatePublishedEdges(edges []compiledModelEdgeRead, limits contentModelRefLimits, rows int) error {
	for _, edge := range edges {
		if !validUint32Index(edge.To, rows) {
			return xsderrors.InternalInvariant("published content-model edge targets an invalid row", nil)
		}
		if err := validatePublishedParticle(edge.Particle, limits); err != nil {
			return err
		}
	}
	return nil
}

func validatePublishedRun(rows []compiledModelRowRead, run []compiledModelEdgeRead, limits contentModelRefLimits) error {
	if len(run) != len(rows)-1 {
		return xsderrors.InternalInvariant("published content-model edge run does not span its rows", nil)
	}
	for i, edge := range run {
		if !edge.targetsNextRow(uint64(i)) {
			return xsderrors.InternalInvariant("published content-model edge targets an invalid row", nil)
		}
		if err := validatePublishedParticle(edge.Particle, limits); err != nil {
			return err
		}
	}
	for i := range rows {
		row := &rows[i]
		if len(row.Edges) > 0 && !isRunWindow(row.Edges, run, row.runWindowStart()) {
			return xsderrors.InternalInvariant("published content-model row edges are not a window of the model's edge run", nil)
		}
	}
	return nil
}

func validatePublishedParticle(particle compiledParticleRead, limits contentModelRefLimits) error {
	if particle.Element == noPublishedElement {
		if !validID(particle.Wildcard, limits.WildcardCount) {
			return xsderrors.InternalInvariant("published content model references an invalid wildcard", nil)
		}
		return nil
	}
	if particle.Wildcard != NoWildcard {
		return xsderrors.InternalInvariant("published element particle also holds a wildcard", nil)
	}
	return validatePublishedElement(particle.Element, limits.ElementCount)
}

func validatePublishedElement(element publishedElementID, count int) error {
	if !validID(ElementID(element), count) {
		return xsderrors.InternalInvariant("published content model references an invalid element declaration", nil)
	}
	return nil
}

func (edge compiledModelEdgeRead) targetsNextRow(pos uint64) bool {
	return uint64(edge.To) == pos+1
}

// Both projection and publication check the backing storage of each
// nonempty window in constant time, even when successive windows overlap.
func isRunWindow[E any](row, run []E, start uint32) bool {
	return uint64(start)+uint64(len(row)) <= uint64(len(run)) && &row[0] == &run[start]
}

// newCompiledModelRead projects one compiled model to its published form over
// elements, charging one unit of work per model, row, edge and xs:all term.
// Each table is allocated at its exact length, and each row's Edges has no
// spare capacity, so appending to it never writes into another row's edges.
// When the model's rows are windows of one run of edges, the published rows
// are windows of its projected run, which newCompiledModelRead also returns.
func newCompiledModelRead(model compiledModel, work contentModelWork, elements publishedElements) (compiledModelRead, []compiledModelEdgeRead, error) {
	if err := chargeCompiledModelProjectionWork(model, work); err != nil {
		return compiledModelRead{}, nil, err
	}
	run, err := readEdges(model.Run, elements)
	if err != nil {
		return compiledModelRead{}, nil, err
	}
	var rows []compiledModelRowRead
	if model.Run == nil {
		rows, err = readRows(model.Rows, elements)
	} else {
		rows, err = readRunRows(model, run)
	}
	if err != nil {
		return compiledModelRead{}, nil, err
	}
	all, allRequired, err := readAll(model.All, elements)
	if err != nil {
		return compiledModelRead{}, nil, err
	}
	return compiledModelRead{
		Rows:        rows,
		All:         all,
		AllRequired: allRequired,
		Kind:        model.Kind,
		AllOptional: model.AllOptional,
	}, run, nil
}

func readRows(source []compiledModelRow, elements publishedElements) ([]compiledModelRowRead, error) {
	if len(source) == 0 {
		return nil, nil
	}
	edgeCount := 0
	for i := range source {
		edgeCount += len(source[i].Edges)
	}
	rows := make([]compiledModelRowRead, len(source))
	edges := make([]compiledModelEdgeRead, edgeCount)
	for i, row := range source {
		end := len(row.Edges)
		rowEdges := edges[:end:end]
		edges = edges[end:]
		if err := readEdgesInto(rowEdges, row.Edges, elements); err != nil {
			return nil, err
		}
		if end == 0 {
			rowEdges = nil
		}
		rows[i] = newCompiledModelRowRead(row, rowEdges)
	}
	return rows, nil
}

// readRunRows projects rows whose edges are windows of run, the projected
// run, so no edge is projected twice. Edge k of run targets row k+1, so a
// window's first target locates it in run.
func readRunRows(source compiledModel, run []compiledModelEdgeRead) ([]compiledModelRowRead, error) {
	for k, edge := range run {
		if !edge.targetsNextRow(uint64(k)) {
			return nil, xsderrors.InternalInvariant("compiled edge run does not target consecutive rows", nil)
		}
	}
	rows := make([]compiledModelRowRead, len(source.Rows))
	for i, row := range source.Rows {
		var window []compiledModelEdgeRead
		if len(row.Edges) > 0 {
			start := row.Edges[0].To - 1
			if !isRunWindow(row.Edges, source.Run, start) {
				return nil, xsderrors.InternalInvariant("compiled row edges are not a window of the model's edge run", nil)
			}
			end := int(start) + len(row.Edges)
			window = run[start:end:end]
		}
		rows[i] = newCompiledModelRowRead(row, window)
	}
	return rows, nil
}

func newCompiledModelRowRead(row compiledModelRow, edges []compiledModelEdgeRead) compiledModelRowRead {
	return compiledModelRowRead{
		Edges:     edges,
		Min:       row.Min,
		Max:       row.Max,
		Accept:    row.Accept,
		Counter:   row.Counter,
		Unbounded: row.Unbounded,
	}
}

func readEdges(source []compiledModelEdge, elements publishedElements) ([]compiledModelEdgeRead, error) {
	if len(source) == 0 {
		return nil, nil
	}
	edges := make([]compiledModelEdgeRead, len(source))
	if err := readEdgesInto(edges, source, elements); err != nil {
		return nil, err
	}
	return edges, nil
}

// readEdgesInto projects source into dst, which has its length.
func readEdgesInto(dst []compiledModelEdgeRead, source []compiledModelEdge, elements publishedElements) error {
	for i, edge := range source {
		particle, err := newCompiledParticleRead(edge.Particle, elements)
		if err != nil {
			return err
		}
		dst[i] = compiledModelEdgeRead{Particle: particle, To: edge.To}
	}
	return nil
}

// readAll returns the published terms of source and how many are required.
func readAll(source []contentParticle, elements publishedElements) ([]compiledAllTermRead, uint32, error) {
	if len(source) == 0 {
		return nil, 0, nil
	}
	all := make([]compiledAllTermRead, len(source))
	var required uint32
	for i, term := range source {
		particle, err := newCompiledParticleRead(term, elements)
		if err != nil {
			return nil, 0, err
		}
		all[i] = compiledAllTermRead{Element: particle.Element, Required: term.Occurs.Min > 0}
		if all[i].Required {
			required++
		}
	}
	return all, required, nil
}

// chargeCompiledModelProjectionWork charges one unit per model, row, xs:all
// term and published edge: each edge of a run once, and otherwise each edge of
// each row.
func chargeCompiledModelProjectionWork(model compiledModel, work contentModelWork) error {
	if err := work(1 + len(model.All) + len(model.Run)); err != nil {
		return err
	}
	for _, row := range model.Rows {
		edges := len(row.Edges)
		if model.Run != nil {
			edges = 0
		}
		if err := work(1 + edges); err != nil {
			return err
		}
	}
	return nil
}
