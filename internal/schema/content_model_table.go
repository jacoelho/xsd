package schema

// compiledModelKind identifies the runtime representation used for a compiled
// content model.
type compiledModelKind uint8

const (
	// compiledModelEmpty is the compiled representation for empty content.
	compiledModelEmpty compiledModelKind = iota
	// compiledModelAny is the compiled representation for content that is one
	// lax ##any wildcard 0..unbounded, such as xs:anyType's.
	compiledModelAny
	// compiledModelAll is the compiled representation for xs:all content.
	compiledModelAll
	// compiledModelDFA is the compiled DFA representation.
	compiledModelDFA
)

// compiledModel is one content model's compiled table, which lives only while
// that model is compiled and projected to its published form.
type compiledModel struct {
	Rows []compiledModelRow
	// Run, when set, is the edge array every row's Edges is a window of; edge
	// k targets row k+1. Only a direct sequence has one.
	Run      []compiledModelEdge
	All      []compiledAllTerm
	Start    uint32
	AllWords uint32
	Kind     compiledModelKind
	Empty    bool
}

// compiledContent holds one record for each content model that
// complexTypeReachableModels returns, and no other. A root model validation
// can enter (entersContent) holds its published form over the published
// element IDs of Elements, which publication takes as it is; any other root
// holds the kind and the scalars of its form, and any other model its kind
// alone.
type compiledContent struct {
	// Elements is the element numbering the published tables were built
	// over, or nil for the identity, which publication checks against
	// schemaBuild.ReachableElements.
	Elements *publishedElements
	// Sources holds the source IDs of the compiled models, ascending and
	// distinct.
	Sources []contentModelID
	// Models is parallel to Sources.
	Models []compiledModelRead
	// Runs is parallel to Models: the edge run that every row of a root's
	// published table is a window of, or nil when each row holds its own
	// edges. It lets publication check each published edge once.
	Runs [][]compiledModelEdgeRead
}

// compiledModelRow stores a compiled DFA state.
type compiledModelRow struct {
	Edges         []compiledModelEdge
	CountParticle contentParticle
	Min           uint32
	Max           uint32
	Accept        bool
	Counted       bool
	Unbounded     bool
}

// compiledModelEdge stores one transition in a compiled DFA row.
type compiledModelEdge struct {
	Particle contentParticle
	To       uint32
}

func (e compiledModelEdge) particle() contentParticle { return e.Particle }

// compiledAllTerm stores one xs:all term in compiled form.
type compiledAllTerm struct {
	Particle contentParticle
	Required bool
}
