package schema

import (
	"slices"

	"github.com/jacoelho/xsd/xsderrors"
)

// newCompiledParticleRead returns p naming its element declaration by its
// published ID in elements, rejecting a declaration elements does not publish.
func newCompiledParticleRead(p contentParticle, elements publishedElements) (compiledParticleRead, error) {
	read := compiledParticleRead{Element: noPublishedElement, Wildcard: p.Wildcard, Kind: p.Kind}
	if p.Kind != particleElement {
		return read, nil
	}
	id, ok := elements.id(p.Element)
	if !ok {
		return compiledParticleRead{}, xsderrors.InternalInvariant("compiled content model names an element declaration with no published ID", nil)
	}
	read.Element = publishedElementID(id)
	return read, nil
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

// enterContentModels derives the entered models from the complex types.
// Complex-type roots are the only entry points: nested groups are compiled into
// their ancestors' rows, so no published particle references another model.
// Validation never enters the root of a detached type, one no instance
// element reaches (complexTypeMetadata.Detached). Every empty-kind model compiles to the same read, so empty roots share
// the lowest such position and publication keeps one row for them. A compiled
// all model that is the content of no complex type violates All Group Limited
// and is an internal invariant violation.
func enterContentModels(types []complexTypeMetadata, content *compiledContent) (enteredContent, error) {
	roots, err := contentRoots(types, content)
	if err != nil {
		return enteredContent{}, err
	}
	if err := requireRootedAllModels(roots, content.Models); err != nil {
		return enteredContent{}, err
	}
	entered := make([]int, 0, len(roots))
	for i, root := range roots {
		if entersContent(&types[i]) {
			entered = append(entered, root)
		}
	}
	slices.Sort(entered)
	entered = slices.Compact(entered)
	position := make([]contentModelID, len(content.Models))
	for index, root := range entered {
		position[root] = contentModelID(index) // #nosec G115 -- entered holds at most one position per complex type, and complex-type IDs are uint32.
	}
	published := make([]contentModelID, len(roots))
	for i, root := range roots {
		published[i] = noContentModel
		if entersContent(&types[i]) {
			published[i] = position[root]
		}
	}
	return enteredContent{Models: entered, Published: published}, nil
}

// entersContent reports whether validation can enter typ's content model,
// which it cannot for a detached type (complexTypeMetadata.Detached). It decides
// both which roots publication enters and which roots compilation keeps
// tables for.
func entersContent(typ *complexTypeMetadata) bool {
	return !typ.Detached
}

func requireRootedAllModels(roots []int, models []compiledModelRead) error {
	rooted := make([]bool, len(models))
	for _, root := range roots {
		rooted[root] = true
	}
	for i := range models {
		if models[i].Kind == compiledModelAll && !rooted[i] {
			return xsderrors.InternalInvariant("schema compiled all content model is not the content of a complex type", nil)
		}
	}
	return nil
}

// contentRoots returns the compiled-table position of each complex type's root
// model, with empty roots folded to the lowest empty root position.
func contentRoots(types []complexTypeMetadata, content *compiledContent) ([]int, error) {
	roots := make([]int, len(types))
	for i := range types {
		root, ok := slices.BinarySearch(content.Sources, types[i].Content)
		if !ok {
			return nil, xsderrors.InternalInvariant("schema compiled content-model table lacks a complex-type root", nil)
		}
		roots[i] = root
	}
	foldEmptyRoots(roots, content.Models)
	return roots, nil
}

func foldEmptyRoots(roots []int, models []compiledModelRead) {
	empty := -1
	for _, root := range roots {
		if models[root].Kind == compiledModelEmpty && (empty < 0 || root < empty) {
			empty = root
		}
	}
	for i, root := range roots {
		if models[root].Kind == compiledModelEmpty {
			roots[i] = empty
		}
	}
}

// publishedContentModels returns the entered tables in entered order,
// sharing their storage with content, once each element particle they hold is
// checked to name one of count published declarations and each edge to target
// one of its model's rows. A row of a run model
// is checked to be a window of its run, which is read once, so the check reads
// each edge, row and xs:all term once and charges nothing: projection charged
// them.
func publishedContentModels(content *compiledContent, entered []int, count int) ([]compiledModelRead, error) {
	reads := make([]compiledModelRead, len(entered))
	for i, id := range entered {
		if err := validatePublishedModel(&content.Models[id], content.Runs[id], count); err != nil {
			return nil, err
		}
		reads[i] = content.Models[id]
	}
	return reads, nil
}

func validatePublishedModel(model *compiledModelRead, run []compiledModelEdgeRead, count int) error {
	if model.tablesDropped {
		return xsderrors.InternalInvariant("published content model has no tables", nil)
	}
	rows := len(model.Rows)
	if err := validatePublishedEdges(run, count, rows); err != nil {
		return err
	}
	for i := range model.Rows {
		if err := validatePublishedRow(&model.Rows[i], run, count, rows); err != nil {
			return err
		}
	}
	for _, term := range model.All {
		if err := validatePublishedParticle(term.Particle, count); err != nil {
			return err
		}
	}
	return nil
}

func validatePublishedRow(row *compiledModelRowRead, run []compiledModelEdgeRead, count, rows int) error {
	if run != nil && !isRunWindow(row.Edges, run) {
		return xsderrors.InternalInvariant("published content-model row edges are not a window of the model's edge run", nil)
	}
	if run == nil {
		if err := validatePublishedEdges(row.Edges, count, rows); err != nil {
			return err
		}
	}
	if !row.Counted {
		return nil
	}
	return validatePublishedParticle(row.CountParticle, count)
}

// validatePublishedEdges checks that each of edges targets a row below rows and
// that its particle names one of count published declarations.
func validatePublishedEdges(edges []compiledModelEdgeRead, count, rows int) error {
	for _, edge := range edges {
		if !validUint32Index(edge.To, rows) {
			return xsderrors.InternalInvariant("published content-model edge targets an invalid row", nil)
		}
		if err := validatePublishedParticle(edge.Particle, count); err != nil {
			return err
		}
	}
	return nil
}

// validatePublishedParticle checks that particle is a wildcard or names one of
// count published declarations. A published particle holds no nested model
// (enterContentModels).
func validatePublishedParticle(particle compiledParticleRead, count int) error {
	switch particle.Kind {
	case particleWildcard:
		return nil
	case particleElement:
		if !validElementID(ElementID(particle.Element), count) {
			return xsderrors.InternalInvariant("published content model references an invalid element declaration", nil)
		}
		return nil
	case particleModel:
		return xsderrors.InternalInvariant("published content model particle names a nested model", nil)
	default:
		return xsderrors.InternalInvariant("published content model particle has an unknown kind", nil)
	}
}

// isRunWindow reports whether row is empty or a window of run located by its
// first edge's target.
func isRunWindow(row, run []compiledModelEdgeRead) bool {
	if len(row) == 0 {
		return true
	}
	start := uint64(row[0].To) - 1
	return row[0].To != 0 && start+uint64(len(row)) <= uint64(len(run)) && &row[0] == &run[start]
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
		rows, err = readRunRows(model.Rows, run, elements)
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
		Start:       model.Start,
		AllBitLen:   model.AllBitLen,
		AllRequired: allRequired,
		Kind:        model.Kind,
		Empty:       model.Empty,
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
		read, err := newCompiledModelRowRead(row, rowEdges, elements)
		if err != nil {
			return nil, err
		}
		rows[i] = read
	}
	return rows, nil
}

// readRunRows projects rows whose edges are windows of run, the projected
// run, so no edge is projected twice. Edge k of run targets row k+1, so a
// window's first target locates it in run.
func readRunRows(source []compiledModelRow, run []compiledModelEdgeRead, elements publishedElements) ([]compiledModelRowRead, error) {
	for k, edge := range run {
		if uint64(edge.To) != uint64(k)+1 {
			return nil, xsderrors.InternalInvariant("compiled edge run does not target consecutive rows", nil)
		}
	}
	rows := make([]compiledModelRowRead, len(source))
	for i, row := range source {
		window, err := runWindow(row.Edges, run)
		if err != nil {
			return nil, err
		}
		if rows[i], err = newCompiledModelRowRead(row, window, elements); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// runWindow returns the part of run that holds the reads of row's edges.
func runWindow(row []compiledModelEdge, run []compiledModelEdgeRead) ([]compiledModelEdgeRead, error) {
	if len(row) == 0 {
		return nil, nil
	}
	start := uint64(row[0].To) - 1
	end := start + uint64(len(row))
	if row[0].To == 0 || end > uint64(len(run)) || uint64(row[len(row)-1].To) != end {
		return nil, xsderrors.InternalInvariant("compiled row edges are not a window of the model's edge run", nil)
	}
	return run[start:end:end], nil
}

// newCompiledModelRowRead projects row with edges, its projected edges. Only
// a counted row's count particle names a declaration.
func newCompiledModelRowRead(row compiledModelRow, edges []compiledModelEdgeRead, elements publishedElements) (compiledModelRowRead, error) {
	read := compiledModelRowRead{
		Edges:     edges,
		Min:       row.Min,
		Max:       row.Max,
		Accept:    row.Accept,
		Counted:   row.Counted,
		Unbounded: row.Unbounded,
	}
	if row.Counted {
		particle, err := newCompiledParticleRead(row.CountParticle, elements)
		if err != nil {
			return compiledModelRowRead{}, err
		}
		read.CountParticle = particle
	}
	return read, nil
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
func readAll(source []compiledAllTerm, elements publishedElements) ([]compiledAllTermRead, uint32, error) {
	if len(source) == 0 {
		return nil, 0, nil
	}
	all := make([]compiledAllTermRead, len(source))
	var required uint32
	for i, term := range source {
		particle, err := newCompiledParticleRead(term.Particle, elements)
		if err != nil {
			return nil, 0, err
		}
		all[i] = compiledAllTermRead{Particle: particle, Required: term.Required}
		if term.Required {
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
