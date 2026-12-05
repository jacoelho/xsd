package schema

import (
	"slices"

	"github.com/jacoelho/xsd/xsderrors"
)

// sourceNamespace identifies the namespace name that a document of the
// schema set declares as its targetNamespace: one more than the position, in
// plan order, of the first document that declares the name. Equal names have
// one value and no namespace has zero, so planning compares values and reads
// no name.
type sourceNamespace uint32

// undeclaredSourceNamespace is the namespace of an import whose name no
// document of the set declares.
const undeclaredSourceNamespace = ^sourceNamespace(0)

// sourceNamespaceName returns the name namespace stands for among documents.
func sourceNamespaceName(documents []schemaSetDocument, namespace sourceNamespace) string {
	if namespace == 0 {
		return ""
	}
	return documents[namespace-1].doc.defaults.TargetNamespace
}

// declaredTargetLinearLimit is the number of distinct target namespaces
// declaredTargets finds by comparing names, before it indexes them.
const declaredTargetLinearLimit = 8

// declaredTargets finds the sourceNamespace of a name among the target
// namespaces that documents declare. It holds the first few in place, so a
// schema set of few namespaces allocates nothing to number them.
type declaredTargets struct {
	index     map[string]sourceNamespace
	documents []schemaSetDocument
	first     [declaredTargetLinearLimit]sourceNamespace
	count     int
}

// find returns the sourceNamespace of name. It reads name once: against each
// of the first few declared names, or to hash it.
func (t *declaredTargets) find(name string) sourceNamespace {
	if name == "" {
		return 0
	}
	if t.index != nil {
		if namespace, ok := t.index[name]; ok {
			return namespace
		}
		return undeclaredSourceNamespace
	}
	for _, namespace := range t.first[:t.count] {
		if sourceNamespaceName(t.documents, namespace) == name {
			return namespace
		}
	}
	return undeclaredSourceNamespace
}

// declare returns the sourceNamespace of the targetNamespace of the document
// at position, which is the first to declare it unless an earlier one did.
func (t *declaredTargets) declare(position int) sourceNamespace {
	name := t.documents[position].doc.defaults.TargetNamespace
	if namespace := t.find(name); namespace != undeclaredSourceNamespace {
		return namespace
	}
	//nolint:gosec // MaxSchemaSources bounds the documents of a set far below 2^32.
	namespace := sourceNamespace(position + 1)
	if t.index == nil && t.count == len(t.first) {
		t.index = make(map[string]sourceNamespace, 2*len(t.first))
		for _, known := range t.first {
			t.index[sourceNamespaceName(t.documents, known)] = known
		}
	}
	if t.index != nil {
		t.index[name] = namespace
		return namespace
	}
	t.first[t.count] = namespace
	t.count++
	return namespace
}

// numberSourceNamespaces sets the sourceNamespace of the targetNamespace of
// each document and of the namespace of each of its references. documents
// are in plan order.
func numberSourceNamespaces(documents []schemaSetDocument) {
	targets := declaredTargets{documents: documents}
	for i := range documents {
		documents[i].declared = targets.declare(i)
	}
	for i := range documents {
		references := documents[i].doc.references
		for j := range references {
			references[j].namespaceNumber = targets.find(references[j].namespace)
		}
	}
}

type schemaTargetContext struct {
	source int
	target sourceNamespace
}

type schemaTargetDocumentState struct {
	references   resolvedSchemaReferenceSpan
	primary      sourceNamespace
	importTarget bool
	hasPrimary   bool
}

type schemaTargetContexts struct {
	documents     []schemaTargetDocumentState
	additional    []schemaTargetContext
	additionalSet map[schemaTargetContext]struct{}
	queue         []schemaTargetContext
	nodeCounts    []int
	next          int
	limit         int
	nodes         int
	nodeLimit     int
}

func newSchemaTargetContexts(documents []schemaSetDocument, limit, nodeLimit int) schemaTargetContexts {
	nodeCounts := make([]int, len(documents))
	for i := range documents {
		nodeCounts[i] = documents[i].doc.nodes
	}
	return schemaTargetContexts{
		documents:  make([]schemaTargetDocumentState, len(documents)),
		queue:      make([]schemaTargetContext, 0, len(documents)),
		limit:      limit,
		nodeCounts: nodeCounts,
		nodeLimit:  nodeLimit,
	}
}

func (c *schemaTargetContexts) checkAddLimits(sourceIndex int) error {
	if len(c.queue) >= c.limit {
		return xsderrors.New(xsderrors.CodeSchemaLimit, "schema target contexts exceed "+optionMaxSchemaTargetContexts, nil)
	}
	nodes := c.nodeCounts[sourceIndex]
	if nodes > c.nodeLimit-c.nodes {
		return xsderrors.New(xsderrors.CodeSchemaLimit, "schema context nodes exceed "+optionMaxSchemaInstantiatedNodes, nil)
	}
	return nil
}

func (c *schemaTargetContexts) add(sourceIndex int, target sourceNamespace) error {
	context := schemaTargetContext{source: sourceIndex, target: target}
	document := &c.documents[sourceIndex]
	if document.hasPrimary && document.primary == target {
		return nil
	}
	if c.hasAdditional(context) {
		return nil
	}
	if err := c.checkAddLimits(sourceIndex); err != nil {
		return err
	}
	c.promoteAdditionalSet()
	if !document.hasPrimary {
		document.hasPrimary = true
		document.primary = target
	} else {
		c.additional = append(c.additional, context)
		if c.additionalSet != nil {
			c.additionalSet[context] = struct{}{}
		}
	}
	c.queue = append(c.queue, context)
	c.nodes += c.nodeCounts[sourceIndex]
	return nil
}

func (c *schemaTargetContexts) hasAdditional(context schemaTargetContext) bool {
	if c.additionalSet != nil {
		_, ok := c.additionalSet[context]
		return ok
	}
	return slices.Contains(c.additional, context)
}

// additionalContextScanLimit is how many additional contexts hasAdditional
// scans before promoteAdditionalSet indexes them in additionalSet.
const additionalContextScanLimit = 8

func (c *schemaTargetContexts) promoteAdditionalSet() {
	if c.additionalSet != nil || len(c.additional) != additionalContextScanLimit {
		return
	}
	c.additionalSet = make(map[schemaTargetContext]struct{}, len(c.additional)*2)
	for _, existing := range c.additional {
		c.additionalSet[existing] = struct{}{}
	}
}

func (g *loadedSchemaGraph) instantiateTargetContexts() error {
	references, contexts := g.schemaTargetContextInputs()
	if err := g.seedTargetContexts(&contexts); err != nil {
		return err
	}
	if err := g.propagateTargetContexts(&contexts, references); err != nil {
		return err
	}
	return g.applyTargetContexts(contexts)
}

func (g *loadedSchemaGraph) seedTargetContexts(contexts *schemaTargetContexts) error {
	for i, document := range g.documents {
		target, guaranteed := guaranteedTargetNamespace(document.declared, document.explicitRoot)
		if !guaranteed && !contexts.documents[i].importTarget {
			continue
		}
		if err := contexts.add(i, target); err != nil {
			return withSchemaCompileLocation(document.doc.root, err)
		}
	}
	return nil
}

func (g *loadedSchemaGraph) schemaTargetContextInputs() ([]resolvedSchemaReference, schemaTargetContexts) {
	builder := schemaTargetContextInputBuilder{
		graph:    g,
		contexts: newSchemaTargetContexts(g.documents, g.limits.MaxSchemaTargetContexts, g.limits.MaxSchemaInstantiatedNodes),
	}
	for i, document := range g.documents {
		builder.addDocument(i, document.doc)
	}
	return builder.references, builder.contexts
}

type schemaTargetContextInputBuilder struct {
	graph      *loadedSchemaGraph
	references []resolvedSchemaReference
	contexts   schemaTargetContexts
}

func (b *schemaTargetContextInputBuilder) addDocument(index int, doc *schemaDocument) {
	start := len(b.references)
	for _, ref := range doc.references {
		b.addReference(ref)
	}
	b.contexts.documents[index].references = resolvedSchemaReferenceSpan{start: start, count: len(b.references) - start}
}

func (b *schemaTargetContextInputBuilder) addReference(ref schemaReference) {
	if !ref.hasLocation {
		return
	}
	loaded := b.graph.byKey[ref.target]
	if loaded.doc == nil {
		return
	}
	target := loaded.index
	b.references = append(b.references, resolvedSchemaReference{
		target: target, kind: ref.kind,
	})
	if ref.kind == schemaReferenceImport {
		b.contexts.documents[target].importTarget = true
	}
}

func (g *loadedSchemaGraph) propagateTargetContexts(contexts *schemaTargetContexts, references []resolvedSchemaReference) error {
	for contexts.next < len(contexts.queue) {
		context := contexts.queue[contexts.next]
		contexts.next++
		if err := g.propagateTargetContext(contexts, references, context); err != nil {
			return err
		}
	}
	return nil
}

func (g *loadedSchemaGraph) propagateTargetContext(contexts *schemaTargetContexts, references []resolvedSchemaReference, context schemaTargetContext) error {
	span := contexts.documents[context.source].references
	for _, ref := range references[span.start : span.start+span.count] {
		if err := g.dependencyWork.spend(1); err != nil {
			return withSchemaCompileLocation(g.documents[context.source].doc.root, err)
		}
		if ref.kind != schemaReferenceInclude {
			continue
		}
		if g.documents[ref.target].declared != 0 {
			continue
		}
		if err := contexts.add(ref.target, context.target); err != nil {
			return withSchemaCompileLocation(g.documents[context.source].doc.root, err)
		}
	}
	return nil
}

// applyTargetContexts gives every document its primary context and appends a
// view for each additional one. Every loaded document is an explicit root, an
// import target, declares its target namespace, or is included from a
// document that has a context, so seeding and propagation give each one a
// primary context.
func (g *loadedSchemaGraph) applyTargetContexts(contexts schemaTargetContexts) error {
	baseCount := len(g.documents)
	var views []schemaSetDocument
	for i := range baseCount {
		document := &g.documents[i]
		state := contexts.documents[i]
		if !state.hasPrimary {
			return withSchemaCompileLocation(document.doc.root, xsderrors.InternalInvariant("loaded schema document has no target context", nil))
		}
		document.target = state.primary
		document.effectiveTargetNS = sourceNamespaceName(g.documents, state.primary)
		document.adoptedTarget = document.declared == 0 && state.primary != 0
	}
	for _, context := range contexts.additional {
		document := &g.documents[context.source]
		// A chameleon target is a view over the immutable source document. The
		// effective target and adopted flag belong to the view, so the source
		// tree and its namespace contexts are shared without cloning nodes.
		views = append(views, schemaSetDocument{
			doc:               document.doc,
			imports:           document.imports,
			declared:          document.declared,
			target:            context.target,
			effectiveTargetNS: sourceNamespaceName(g.documents, context.target),
			adoptedTarget:     document.declared == 0 && context.target != 0,
		})
	}
	g.documents = append(g.documents, views...)
	for i := range g.documents {
		g.documents[i].view = i + 1
	}
	return nil
}
