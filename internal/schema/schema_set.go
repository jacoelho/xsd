package schema

import (
	"cmp"
	"encoding/xml"
	"errors"
	"slices"
	"strconv"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

type schemaPlan struct {
	documents []schemaSetDocument
}

type loadedSchemaGraph struct {
	byKey          map[string]loadedSchemaDocument
	dependencyWork *workBudget
	documents      []schemaSetDocument
	limits         Limits
}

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

// locateSetWide locates a failure that belongs to no single document at the
// first explicit root in plan order, which is by document name.
func locateSetWide(documents []schemaSetDocument, err error) error {
	for i := range documents {
		if documents[i].explicitRoot {
			return withSchemaCompileLocation(documents[i].doc.root, err)
		}
	}
	return err
}

type schemaSetDocument struct {
	doc               *schemaDocument
	imports           map[string]bool
	effectiveTargetNS string
	// view numbers the views of a plan from one (applyTargetContexts), so a
	// node of a document that several namespaces include is told apart in
	// each without its namespace name (nodeKey).
	view int
	// declared and target number the targetNamespace of doc and
	// effectiveTargetNS.
	declared      sourceNamespace
	target        sourceNamespace
	adoptedTarget bool
	explicitRoot  bool
}

// schemaSetLoader closes the source graph. byKey holds one parsed document and
// content identity per canonical source key; each further resolver context
// that reaches the key is kept as an alias in its sources so descendant
// references resolve in that context too. byKey is the only source-count
// ledger: a document counts once, when it is parsed and registered. A source
// that presents a loaded identity again is acquired, charged and compared
// like a first load unless presentsChargedContent proves it is the content
// already charged. Only the content identity is compared with the loaded
// document.
// pendingReferences holds edges whose resolver returned an
// identity without a source; they bind when a document with that key loads.
// referenceText is what remains of the reference text budget of
// docs/RESOURCE_LIMITS.md; chargeReferenceText is its only writer.
type schemaSetLoader struct {
	byKey             map[string]loadedSchemaDocument
	pendingReferences map[string][]*schemaReference
	dependencyWork    *workBudget
	patterns          *schemaPatterns
	documents         []schemaSetDocument
	parser            xmlstream.Reader
	limits            Limits
	totalBytes        int64
	referenceText     uint64
	references        int
	parsedNodes       int
}

type loadedSchemaDocument struct {
	doc          *schemaDocument
	sources      []source.Source
	content      schemaContent
	index        int
	explicitRoot bool
	// fileRead reports that a File source's bytes were read and equal
	// content. source.File names a source by its key, so a later File edge to
	// this document opens the same file and is not reread.
	fileRead bool
}

// schemaContent identifies raw source bytes without retaining the source stream.
type schemaContent struct {
	bytes  int64
	digest [32]byte
}

// schemaReferenceRequest asks the loader to resolve one reference in the
// resolver context of the source that referred to it. base is the base of the
// referring document, composed once and shared by its requests; the xml:base
// of the reference itself is applied when the request is resolved.
type schemaReferenceRequest struct {
	ref      *schemaReference
	base     source.ReferenceBase
	referrer source.Source
}

// locate places a failure of the reference at its element in the referring
// document.
func (r schemaReferenceRequest) locate(err error) error {
	return withSchemaNodeLocation(r.referrer.Name(), r.ref.node, err)
}

// schemaSourceRequest asks the loader to read one source: an explicit one, or
// the target the via reference resolved to.
type schemaSourceRequest struct {
	via    schemaReferenceRequest
	source source.Source
}

func (r schemaSourceRequest) explicit() bool {
	return r.via.ref == nil
}

// locate places a failure to obtain or admit the source: at the reference that
// reached it, or at its name when it is explicit.
func (r schemaSourceRequest) locate(err error) error {
	if r.explicit() {
		return xsderrors.WithLocation(r.source.Name(), 0, 0, err)
	}
	return r.via.locate(err)
}

type schemaReferenceKind uint8

const (
	schemaReferenceInclude schemaReferenceKind = iota
	schemaReferenceImport
)

type schemaReference struct {
	node      *schemaNode
	target    string
	namespace string
	localBase uriref.Reference
	location  uriref.Reference
	// namespaceNumber identifies namespace (numberSourceNamespaces).
	namespaceNumber sourceNamespace
	kind            schemaReferenceKind
	hasLocation     bool
	hasLocalBase    bool
}

type resolvedSchemaReference struct {
	target int
	kind   schemaReferenceKind
}

type resolvedSchemaReferenceSpan struct {
	start int
	count int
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

func (c *schemaTargetContexts) promoteAdditionalSet() {
	if c.additionalSet != nil || len(c.additional) != 8 {
		return
	}
	c.additionalSet = make(map[schemaTargetContext]struct{}, len(c.additional)*2)
	for _, existing := range c.additional {
		c.additionalSet[existing] = struct{}{}
	}
}

func loadSchemaGraphOwned(
	sources []source.Source,
	limits Limits,
	dependencyWork *workBudget,
	patterns *schemaPatterns,
) (loadedSchemaGraph, error) {
	l := schemaSetLoader{
		limits:         limits,
		referenceText:  referenceTextBound(limits),
		byKey:          make(map[string]loadedSchemaDocument),
		dependencyWork: dependencyWork,
		patterns:       patterns,
	}
	if err := l.loadOwned(sources); err != nil {
		return loadedSchemaGraph{}, err
	}
	// Plan order is by document name, independent of load order. Names are
	// unique here because the key is a function of the name.
	slices.SortFunc(l.documents, func(a, b schemaSetDocument) int {
		return cmp.Compare(a.doc.name, b.doc.name)
	})
	for i := range l.documents {
		key := l.documents[i].doc.key
		loaded := l.byKey[key]
		loaded.index = i
		l.byKey[key] = loaded
	}
	numberSourceNamespaces(l.documents)
	return loadedSchemaGraph{
		byKey:          l.byKey,
		documents:      l.documents,
		dependencyWork: l.dependencyWork,
		limits:         limits,
	}, nil
}

func (g *loadedSchemaGraph) plan() (schemaPlan, error) {
	if err := g.instantiateTargetContexts(); err != nil {
		return schemaPlan{}, err
	}
	if err := g.validateReferenceTargets(); err != nil {
		return schemaPlan{}, err
	}
	return schemaPlan{documents: g.documents}, nil
}

func (c *compiler) loadOwned(sources []source.Source) error {
	graph, err := loadSchemaGraphOwned(sources, c.limits, &c.dependencyWork, &c.patterns)
	if err != nil {
		return err
	}
	plan, err := graph.plan()
	if err != nil {
		return err
	}
	c.plan = plan
	return nil
}

// loadOwned reads every explicit source before it follows a reference, so a
// document reached both ways is loaded as an explicit root.
func (l *schemaSetLoader) loadOwned(ordered []source.Source) error {
	sortSchemaSources(ordered)
	var queue []schemaReferenceRequest
	for _, src := range ordered {
		if err := l.read(schemaSourceRequest{source: src}, &queue); err != nil {
			return err
		}
	}
	for len(queue) != 0 {
		request := queue[0]
		queue[0] = schemaReferenceRequest{}
		queue = queue[1:]
		if err := l.follow(request, &queue); err != nil {
			return err
		}
	}
	l.appendDocuments()
	return nil
}

func sortSchemaSources(ordered []source.Source) {
	slices.SortFunc(ordered, func(a, b source.Source) int {
		return cmp.Compare(a.Name(), b.Name())
	})
}

func (l *schemaSetLoader) follow(request schemaReferenceRequest, queue *[]schemaReferenceRequest) error {
	target, found, err := l.resolveReference(request)
	if err != nil || !found {
		return err
	}
	return l.read(schemaSourceRequest{source: target, via: request}, queue)
}

// appendDocuments admits one schema document per resolved source key. Distinct
// keys are distinct documents even when their bytes are identical (Structures
// 1.1 §4.2.3), so their global components conflict under sch-props-correct.2.
func (l *schemaSetLoader) appendDocuments() {
	for _, loaded := range l.byKey {
		l.documents = append(l.documents, schemaSetDocument{
			doc:          loaded.doc,
			imports:      schemaDocumentImports(loaded.doc.references),
			explicitRoot: loaded.explicitRoot,
		})
	}
}

func (l *schemaSetLoader) read(request schemaSourceRequest, queue *[]schemaReferenceRequest) error {
	src := request.source
	key := source.Key(src.Name())
	if loaded, ok := l.byKey[key]; ok {
		return l.readLoaded(request, key, loaded, queue)
	}
	doc, content, err := l.parseNewSource(request, key)
	if err != nil || doc == nil {
		return err
	}
	return l.registerDocument(request, key, doc, content, queue)
}

// parseNewSource finishes the source before the parse result is accepted, so
// close, read and byte-limit failures take precedence over an early XML syntax
// error.
func (l *schemaSetLoader) parseNewSource(request schemaSourceRequest, key string) (*schemaDocument, schemaContent, error) {
	var doc *schemaDocument
	var parseErr error
	result, missing, err := l.acquireSource(request, func(input *source.Input) error {
		if len(l.byKey) >= l.limits.MaxSchemaSources {
			// Not-found is known only after the open, so an unavailable target is
			// never counted. The over-limit document is closed unread.
			return request.locate(xsderrors.New(xsderrors.CodeSchemaLimit, "schema source count exceeds "+optionMaxSchemaSources, nil))
		}
		parseLimits := l.limits
		parseLimits.MaxSchemaInstantiatedNodes -= l.parsedNodes
		doc, parseErr = parseSchemaDocument(request.source.Name(), key, input, parseLimits, &l.parser, l.patterns)
		return nil
	})
	if err != nil || missing {
		return nil, schemaContent{}, err
	}
	if parseErr != nil {
		return nil, schemaContent{}, parseErr
	}
	return doc, schemaContent{bytes: result.Bytes, digest: result.Digest}, nil
}

// acquireSource is the loader's only opening of a source. It opens the source
// of request under the bytes the load may still read, gives the input to read,
// finishes it and charges the result against MaxSchemaTotalBytes, reporting
// whether a referenced source is missing. An error of read abandons the source
// unread, joined with its close error. The input is ended on every exit, a
// panic of the source's reader included, so an opened source is closed once
// whatever ends the read.
//
// A source that crosses its bound names the limit the bound came from: the
// total when the remaining total was the bound, the per-source limit
// otherwise. The source's own open, read and close failures are joined to
// either.
func (l *schemaSetLoader) acquireSource(request schemaSourceRequest, read func(*source.Input) error) (result source.ReadResult, missing bool, err error) {
	remaining := l.limits.MaxSchemaTotalBytes - l.totalBytes
	bound := min(l.limits.MaxSchemaSourceBytes, remaining)
	input, result := request.source.OpenInput(bound)
	if input != nil {
		// Discard closes nothing after Finish, so it reports a close error
		// only for a source that an error of read or a panic left unfinished.
		defer func() { err = withAcquireCause(err, input.Discard()) }()
		if err = read(input); err != nil {
			return source.ReadResult{}, false, err
		}
		result = input.Finish()
	}
	if result.LimitExceeded {
		var message string
		if bound == remaining {
			message = "schema sources exceed " + optionMaxSchemaTotalBytes
		} else {
			message = "schema source " + diagnostictext.Quote(request.source.Name()) + " exceeds " + optionMaxSchemaSourceBytes
		}
		limitErr := request.locate(xsderrors.New(xsderrors.CodeSchemaLimit, message, nil))
		return result, false, withAcquireCause(limitErr, result.Err)
	}
	l.totalBytes += result.Bytes
	missing, err = classifySchemaAcquireResult(request, result)
	return result, missing, err
}

func withAcquireCause(limitErr, cause error) error {
	if cause == nil {
		return limitErr
	}
	return errors.Join(limitErr, cause)
}

// classifySchemaAcquireResult reports whether a referenced source is missing,
// which leaves its reference unresolved, and fails for every other error of
// the acquisition.
func classifySchemaAcquireResult(request schemaSourceRequest, result source.ReadResult) (bool, error) {
	if result.Err == nil {
		return false, nil
	}
	if !request.explicit() && result.OpenNotFound {
		return true, nil
	}
	return false, request.locate(xsderrors.New(xsderrors.CodeSchemaRead, "read schema "+diagnostictext.Quote(request.source.Name()), result.Err))
}

func (l *schemaSetLoader) registerDocument(request schemaSourceRequest, key string, doc *schemaDocument, content schemaContent, queue *[]schemaReferenceRequest) error {
	src := request.source
	var err error
	l.parsedNodes += doc.nodes
	doc.references, err = schemaDocumentReferences(doc)
	if err != nil {
		return err
	}
	if err := l.bindPendingReferences(key); err != nil {
		return err
	}
	l.byKey[key] = loadedSchemaDocument{
		doc:          doc,
		sources:      []source.Source{src},
		content:      content,
		explicitRoot: request.explicit(),
		fileRead:     src.ContentFixedByName(),
	}
	return l.enqueueReferences(src, doc, queue)
}

func (l *schemaSetLoader) readLoaded(
	request schemaSourceRequest,
	key string,
	loaded loadedSchemaDocument,
	queue *[]schemaReferenceRequest,
) error {
	src := request.source
	sameSource := loadedSchemaContainsSource(loaded, src)
	compared, err := l.validateLoadedSourceBytes(request, key, loaded)
	if err != nil {
		return err
	}
	if compared && src.ContentFixedByName() {
		loaded.fileRead = true
		l.byKey[key] = loaded
	}
	if sameSource {
		return nil
	}
	loaded.sources = append(loaded.sources, src)
	l.byKey[key] = loaded
	return l.enqueueReferences(src, loaded.doc, queue)
}

func loadedSchemaContainsSource(loaded loadedSchemaDocument, src source.Source) bool {
	for _, existing := range loaded.sources {
		if existing.SameResolutionContext(src) && existing.Name() == src.Name() {
			return true
		}
	}
	return false
}

// validateLoadedSourceBytes checks that the source of request serves the
// content already loaded under key. A source that is not proven to present
// the content already charged is acquired, and so charged, again. compared is
// true only when the source was acquired and found equal to loaded.content.
func (l *schemaSetLoader) validateLoadedSourceBytes(request schemaSourceRequest, key string, loaded loadedSchemaDocument) (compared bool, err error) {
	if presentsChargedContent(loaded, request.source) {
		return false, nil
	}
	// A missing optional representation can use the already compiled document.
	// Its resolver context still participates in descendant resolution.
	result, useCached, err := l.acquireSource(request, func(*source.Input) error { return nil })
	if err != nil {
		return false, err
	}
	if useCached {
		return false, nil
	}
	if (schemaContent{bytes: result.Bytes, digest: result.Digest}) != loaded.content {
		return false, sourceIdentityError(request, key)
	}
	return true, nil
}

// presentsChargedContent reports whether src is proven, without reading it,
// to present the content charged for loaded. A File source already read for
// the document opens the same file again; rereading could only observe an
// on-disk change, which the first read is not protected against either. An
// in-memory source is proven by sharing its bytes with a source of the
// document, each of which was charged and found equal when it joined.
func presentsChargedContent(loaded loadedSchemaDocument, src source.Source) bool {
	if src.ContentFixedByName() {
		return loaded.fileRead
	}
	for _, registered := range loaded.sources {
		if registered.SharesContent(src) {
			return true
		}
	}
	return false
}

func sourceIdentityError(request schemaSourceRequest, key string) error {
	return request.locate(xsderrors.New(xsderrors.CodeSchemaReference, "schema source identity resolves to different document content: "+diagnostictext.Quote(key), nil))
}

func (l *schemaSetLoader) enqueueReferences(src source.Source, doc *schemaDocument, queue *[]schemaReferenceRequest) error {
	refs := doc.references
	referenceCount := len(refs)
	if referenceCount > l.limits.MaxSchemaReferences-l.references {
		return withSchemaCompileLocation(doc.root, xsderrors.New(xsderrors.CodeSchemaLimit, "schema references exceed "+optionMaxSchemaReferences, nil))
	}
	l.references += referenceCount
	var base source.ReferenceBase
	composed := false
	for i := range refs {
		ref := &refs[i]
		if !ref.hasLocation {
			continue
		}
		if !composed {
			var err error
			if base, err = l.documentReferenceBase(src, doc); err != nil {
				return err
			}
			composed = true
		}
		*queue = append(*queue, schemaReferenceRequest{referrer: src, ref: ref, base: base})
	}
	return nil
}

// documentReferenceBase composes the base that the references of doc, read
// through src, resolve against: the name of src with the xml:base of the
// schema element applied.
func (l *schemaSetLoader) documentReferenceBase(src source.Source, doc *schemaDocument) (source.ReferenceBase, error) {
	root, err := requiredSemanticSource[*schemaDocumentSource](doc.root)
	if err != nil {
		return source.ReferenceBase{}, err
	}
	base := src.ReferenceBase()
	if !root.XMLBase.Present {
		return base, nil
	}
	return l.applyXMLBase(src, doc.root, base, root.XMLBase.Reference)
}

// applyXMLBase composes the xml:base of node, an element of the document read
// through referrer, with the base in scope.
func (l *schemaSetLoader) applyXMLBase(referrer source.Source, node *schemaNode, base source.ReferenceBase, xmlBase uriref.Reference) (source.ReferenceBase, error) {
	if err := l.chargeReferenceText(base, xmlBase); err != nil {
		return source.ReferenceBase{}, withSchemaNodeLocation(referrer.Name(), node, err)
	}
	composed, err := base.WithXMLBase(xmlBase)
	if err != nil {
		return source.ReferenceBase{}, withSchemaNodeLocation(referrer.Name(), node, err)
	}
	return composed, nil
}

// referenceTextBytesPerReference is the room each reference has for the name
// of its source. An xml:base or schemaLocation value is source text, which
// MaxSchemaTotalBytes bounds; a source name is not.
const referenceTextBytesPerReference = 4096

// referenceTextBound is the reference text budget of one compilation; see
// docs/RESOURCE_LIMITS.md.
func referenceTextBound(limits Limits) uint64 {
	perReference := multiplyBounded(nonNegativeLimit(limits.MaxSchemaReferences), referenceTextBytesPerReference)
	return addBounded(uint64(max(0, limits.MaxSchemaTotalBytes)), perReference)
}

// chargeReferenceText charges one composition of reference with base before it
// runs. A composition reads at most both spellings of the base and the
// reference, the built-in ones as XLink escaping lengthens them, so the charge
// bounds the work of the composition and the base or target it returns.
func (l *schemaSetLoader) chargeReferenceText(base source.ReferenceBase, reference uriref.Reference) error {
	text := base.CompositionBytes(reference)
	if text > l.referenceText {
		return xsderrors.New(xsderrors.CodeSchemaLimit, "schema reference text budget from "+optionMaxSchemaTotalBytes+"="+strconv.FormatInt(l.limits.MaxSchemaTotalBytes, 10)+" and "+optionMaxSchemaReferences+"="+strconv.Itoa(l.limits.MaxSchemaReferences)+" exceeded", nil)
	}
	l.referenceText -= text
	return nil
}

func (l *schemaSetLoader) resolveReference(request schemaReferenceRequest) (source.Source, bool, error) {
	if err := l.dependencyWork.spend(1); err != nil {
		return source.Source{}, false, request.locate(err)
	}
	base := request.base
	if request.ref.hasLocalBase {
		var err error
		if base, err = l.applyXMLBase(request.referrer, request.ref.node, base, request.ref.localBase); err != nil {
			return source.Source{}, false, err
		}
	}
	if err := l.chargeReferenceText(base, request.ref.location); err != nil {
		return source.Source{}, false, request.locate(err)
	}
	resolution, err := request.referrer.ResolveFrom(base, request.ref.location)
	if err != nil {
		return source.Source{}, false, schemaResolutionError(request, err)
	}
	target := resolution.Target()
	next, found := resolution.Source()
	if !found {
		return source.Source{}, false, l.bindUnopenedReference(request, target)
	}
	if request.ref.target != "" && request.ref.target != target {
		return source.Source{}, false, request.locate(schemaReferenceIdentityConflict())
	}
	request.ref.target = target
	return next, true, nil
}

// schemaResolutionError reports a failure of the custom resolver as a read
// failure of the referencing document, whatever the resolver's error holds.
// Any other failure of resolution is this module's own diagnostic and is
// returned as it is.
func schemaResolutionError(request schemaReferenceRequest, err error) error {
	failure := source.ResolverFailure(err)
	if failure == nil {
		return err
	}
	return request.locate(xsderrors.New(xsderrors.CodeSchemaRead, "resolve schema "+diagnostictext.Quote(request.ref.location.Raw()), failure))
}

// bindUnopenedReference handles a resolver answer that names an identity but
// opens no source. Such an identity-only candidate is not authoritative: it
// binds now only if that key is already loaded, and otherwise stays pending
// until bindPendingReferences binds it when the document loads.
func (l *schemaSetLoader) bindUnopenedReference(request schemaReferenceRequest, target string) error {
	if target == "" || request.ref.target == target {
		return nil
	}
	if loaded, ok := l.byKey[target]; ok && loaded.doc != nil {
		if request.ref.target != "" {
			return request.locate(schemaReferenceIdentityConflict())
		}
		request.ref.target = target
		return nil
	}
	l.deferReferenceBinding(target, request.ref)
	return nil
}

func schemaReferenceIdentityConflict() error {
	return xsderrors.New(xsderrors.CodeSchemaReference, "schema reference resolves to different document identities across resolver contexts", nil)
}

func (l *schemaSetLoader) deferReferenceBinding(target string, ref *schemaReference) {
	if l.pendingReferences == nil {
		l.pendingReferences = make(map[string][]*schemaReference)
	}
	l.pendingReferences[target] = append(l.pendingReferences[target], ref)
}

func (l *schemaSetLoader) bindPendingReferences(target string) error {
	pending := l.pendingReferences[target]
	for _, ref := range pending {
		if ref.target != "" && ref.target != target {
			return withSchemaCompileLocation(ref.node, schemaReferenceIdentityConflict())
		}
	}
	for _, ref := range pending {
		ref.target = target
	}
	delete(l.pendingReferences, target)
	return nil
}

func schemaDocumentReferences(doc *schemaDocument) ([]schemaReference, error) {
	var refs []schemaReference
	for child := range doc.root.xsdChildren() {
		ref, present, err := schemaReferenceOf(child)
		if err != nil {
			return nil, err
		}
		if present {
			refs = append(refs, ref)
		}
	}
	return refs, nil
}

func schemaReferenceOf(child *schemaNode) (schemaReference, bool, error) {
	kind, present := schemaReferenceKindForLocal(child.local)
	if !present {
		return schemaReference{}, false, nil
	}
	admitted, err := requiredSemanticSource[*schemaReferenceSource](child)
	if err != nil {
		return schemaReference{}, false, err
	}
	if kind == schemaReferenceInclude && !admitted.SchemaLocation.Present {
		return schemaReference{}, false, withSchemaCompileLocation(child, xsderrors.InternalInvariant("include start tag admitted no schemaLocation", nil))
	}
	return schemaReference{
		node: child, kind: kind, namespace: admitted.Namespace,
		location: admitted.SchemaLocation.Reference, hasLocation: admitted.SchemaLocation.Present,
		localBase: admitted.XMLBase.Reference, hasLocalBase: admitted.XMLBase.Present,
	}, true, nil
}

func schemaReferenceKindForLocal(local string) (schemaReferenceKind, bool) {
	switch local {
	case vocab.XSDElemInclude:
		return schemaReferenceInclude, true
	case vocab.XSDElemImport:
		return schemaReferenceImport, true
	default:
		return 0, false
	}
}

func schemaDocumentImports(refs []schemaReference) map[string]bool {
	var imports map[string]bool
	for _, ref := range refs {
		if ref.kind != schemaReferenceImport {
			continue
		}
		if imports == nil {
			imports = make(map[string]bool)
		}
		imports[ref.namespace] = true
	}
	return imports
}

func withSchemaNodeLocation(path string, node *schemaNode, err error) error {
	return xsderrors.WithLocation(path, node.line, node.column, err)
}

// validateReferenceTargets is the authoritative src-import and src-include
// check, run per target-context view. I-021: a targetless document is checked
// against the namespace each view adopts, so the pass follows target-context
// instantiation. Views are bounded by MaxSchemaTargetContexts and their
// references by MaxSchemaInstantiatedNodes.
func (g *loadedSchemaGraph) validateReferenceTargets() error {
	for i := range g.documents {
		view := &g.documents[i]
		for j := range view.doc.references {
			if err := g.validateViewReference(view.target, &view.doc.references[j]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *loadedSchemaGraph) validateViewReference(effectiveTarget sourceNamespace, ref *schemaReference) error {
	if err := validateImportNamespace(effectiveTarget, ref); err != nil {
		return err
	}
	if ref.target == "" {
		return nil
	}
	loaded, ok := g.byKey[ref.target]
	if !ok || loaded.doc == nil {
		return nil
	}
	return validateReferenceTarget(effectiveTarget, ref, g.documents[loaded.index].declared)
}

// guaranteedTargetNamespace owns which view a document has regardless of how
// it is reached: its declared targetNamespace, or the no-namespace view of an
// explicit root. Import targets gain a view too, but that is known only once
// the whole graph is loaded.
func guaranteedTargetNamespace(declared sourceNamespace, explicitRoot bool) (sourceNamespace, bool) {
	return declared, declared != 0 || explicitRoot
}

// validateImportNamespace applies src-import 1.1 and 1.2 for a view whose
// targetNamespace is effectiveTarget.
func validateImportNamespace(effectiveTarget sourceNamespace, ref *schemaReference) error {
	if ref.kind != schemaReferenceImport {
		return nil
	}
	switch {
	case ref.namespaceNumber == 0 && effectiveTarget == 0:
		return schemaCompileAt(ref.node, xsderrors.CodeSchemaReference, "import without namespace requires enclosing schema targetNamespace")
	case ref.namespaceNumber == effectiveTarget:
		return schemaCompileAt(ref.node, xsderrors.CodeSchemaReference, "import namespace cannot match enclosing schema targetNamespace")
	default:
		return nil
	}
}

// validateReferenceTarget applies src-include 2.1 and src-import 3 for a view
// whose targetNamespace is effectiveTarget and a referenced document whose
// targetNamespace is referencedTarget.
func validateReferenceTarget(effectiveTarget sourceNamespace, ref *schemaReference, referencedTarget sourceNamespace) error {
	switch ref.kind {
	case schemaReferenceInclude:
		if referencedTarget != 0 && referencedTarget != effectiveTarget {
			return schemaCompileAt(ref.node, xsderrors.CodeSchemaReference, "included schema targetNamespace does not match including schema")
		}
	case schemaReferenceImport:
		if referencedTarget != ref.namespaceNumber {
			return schemaCompileAt(ref.node, xsderrors.CodeSchemaReference, "import namespace does not match imported schema targetNamespace")
		}
	default:
		return xsderrors.InternalInvariant("schema reference target validation received invalid edge kind", nil)
	}
	return nil
}

func (g *loadedSchemaGraph) instantiateTargetContexts() error {
	references, contexts := g.schemaTargetContextInputs()
	if err := g.seedTargetContexts(&contexts); err != nil {
		return err
	}
	if err := g.propagateTargetContexts(&contexts, references); err != nil {
		return err
	}
	if err := g.seedUnassignedTargetContexts(&contexts); err != nil {
		return err
	}
	if err := g.propagateTargetContexts(&contexts, references); err != nil {
		return err
	}

	g.applyTargetContexts(contexts)
	return nil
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

func (g *loadedSchemaGraph) seedUnassignedTargetContexts(contexts *schemaTargetContexts) error {
	for i := range g.documents {
		if contexts.documents[i].hasPrimary {
			continue
		}
		if err := contexts.add(i, 0); err != nil {
			return withSchemaCompileLocation(g.documents[i].doc.root, err)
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

func (g *loadedSchemaGraph) applyTargetContexts(contexts schemaTargetContexts) {
	baseCount := len(g.documents)
	var views []schemaSetDocument
	for i := range baseCount {
		document := &g.documents[i]
		state := contexts.documents[i]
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
}

func effectiveReferenceNamespace(ctx *schemaSetDocument, name xml.Name) string {
	namespace := name.Space
	if namespace == "" && ctx.adoptedTarget {
		namespace = ctx.effectiveTargetNS
	}
	return namespace
}

func checkReferenceNamespace(ctx *schemaSetDocument, n *schemaNode, name xml.Name) (string, error) {
	namespace := effectiveReferenceNamespace(ctx, name)
	// Adopted WG correction 1890 (I-006 in docs/spec/INTERPRETATIONS.md)
	// exempts these namespaces from import licensing;
	// ordinary component lookup still owns kind, existence and source authority.
	if namespace == vocab.XSDNamespaceURI || namespace == vocab.XSINamespaceURI || namespace == ctx.effectiveTargetNS || ctx.imports[namespace] {
		return namespace, nil
	}
	return "", schemaCompileAt(n, xsderrors.CodeSchemaReference, "namespace is not imported: "+diagnostictext.Quote(namespace))
}
