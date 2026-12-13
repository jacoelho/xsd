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
	dependencyWork *workBudget
	documents      []schemaSetDocument
	limits         compileLimits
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
	declared     sourceNamespace
	target       sourceNamespace
	explicitRoot bool
}

// schemaSetLoader closes the source graph. byKey holds one parsed document and
// content identity per canonical source key. For documents with references,
// presentations records each name under which a resolver context presents
// the key, so descendants resolve once in that context against that name.
// sharedContents records the in-memory contents already compared with a
// document. byKey is the only source-count ledger: a document counts once,
// when it is parsed and registered. A source that presents a loaded identity
// again is acquired, charged and compared like a first load unless
// presentsChargedContent proves it is the content already charged. Only the
// content identity is compared with the loaded document.
// pendingReferences holds edges whose resolver returned an
// identity without a source; they bind when a document with that key loads.
// referenceText is what remains of the reference text budget of
// docs/RESOURCE_LIMITS.md; chargeReferenceText is its only writer.
type schemaSetLoader struct {
	byKey             map[string]loadedSchemaDocument
	presentations     map[documentPresentation]struct{}
	sharedContents    map[documentContent]struct{}
	pendingReferences map[string][]*schemaReference
	dependencyWork    *workBudget
	patterns          *schemaPatterns
	queue             []schemaReferenceBatch
	parser            xmlstream.Reader
	limits            compileLimits
	totalBytes        int64
	referenceText     uint64
	references        int
	parsedNodes       int
}

type loadedSchemaDocument struct {
	doc          *schemaDocument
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

// A presentation queues its references together. The document's base is
// composed once. Each reference applies its own xml:base when followed.
type schemaReferenceBatch struct {
	refs     []schemaReference
	referrer source.Source
	base     source.ReferenceBase
}

type schemaReferenceRequest struct {
	batch *schemaReferenceBatch
	ref   *schemaReference
}

// locate places a failure of the reference at its element in the referring
// document.
func (r schemaReferenceRequest) locate(err error) error {
	return withSchemaNodeLocation(r.batch.referrer.Name(), r.ref.node, err)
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

type schemaReference struct {
	node        *schemaNode
	admitted    *schemaReferenceSource
	target      string
	targetIndex int
	// namespaceNumber identifies admitted.Namespace. targetNamespace is the
	// declared namespace of the loaded target, or undeclaredSourceNamespace
	// when no document was loaded for the reference.
	namespaceNumber sourceNamespace
	targetNamespace sourceNamespace
}

func (r *schemaReference) isImport() bool {
	return r.node.local == vocab.XSDElemImport
}

// bind sets the document identity r resolves to. It reports false, and leaves r
// as it was, when r is bound to another one.
func (r *schemaReference) bind(target string) bool {
	if r.target != "" && r.target != target {
		return false
	}
	r.target = target
	return true
}

func loadSchemaGraphOwned(
	sources []source.Source,
	limits compileLimits,
	dependencyWork *workBudget,
	patterns *schemaPatterns,
) (loadedSchemaGraph, error) {
	l := schemaSetLoader{
		limits:         limits,
		referenceText:  referenceTextBound(limits),
		byKey:          make(map[string]loadedSchemaDocument, len(sources)),
		presentations:  make(map[documentPresentation]struct{}, len(sources)),
		sharedContents: make(map[documentContent]struct{}, len(sources)),
		dependencyWork: dependencyWork,
		patterns:       patterns,
	}
	if err := l.loadOwned(sources); err != nil {
		return loadedSchemaGraph{}, err
	}
	documents := l.orderedDocuments()
	numberSourceNamespaces(documents)
	return l.resolveReferenceTargets(documents), nil
}

// resolveReferenceTargets closes the graph after all pending bindings and
// namespace numbers are final. An unavailable target has no document index.
func (l *schemaSetLoader) resolveReferenceTargets(documents []schemaSetDocument) loadedSchemaGraph {
	for i := range documents {
		refs := documents[i].doc.references
		for j := range refs {
			ref := &refs[j]
			loaded, ok := l.byKey[ref.target]
			if !ok {
				ref.targetNamespace = undeclaredSourceNamespace
				continue
			}
			ref.targetIndex = loaded.index
			ref.targetNamespace = documents[loaded.index].declared
		}
	}
	return loadedSchemaGraph{
		documents:      documents,
		dependencyWork: l.dependencyWork,
		limits:         l.limits,
	}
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
	for _, src := range ordered {
		if err := l.read(schemaSourceRequest{source: src}, source.Key(src.Name())); err != nil {
			return err
		}
	}
	for len(l.queue) != 0 {
		batch := &l.queue[0]
		l.queue = l.queue[1:]
		if err := l.follow(batch); err != nil {
			return err
		}
		*batch = schemaReferenceBatch{}
	}
	return nil
}

func sortSchemaSources(ordered []source.Source) {
	slices.SortFunc(ordered, func(a, b source.Source) int {
		return cmp.Compare(a.Name(), b.Name())
	})
}

func (l *schemaSetLoader) follow(batch *schemaReferenceBatch) error {
	for i := range batch.refs {
		ref := &batch.refs[i]
		if !ref.admitted.SchemaLocation.Present {
			continue
		}
		request := schemaReferenceRequest{batch: batch, ref: ref}
		target, found, err := l.resolveReference(request)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		if err := l.read(schemaSourceRequest{source: target, via: request}, ref.target); err != nil {
			return err
		}
	}
	return nil
}

// orderedDocuments admits one schema document per resolved source key. Distinct
// keys are distinct documents even when their bytes are identical (Structures
// 1.1 §4.2.3), so their global components conflict under sch-props-correct.2.
func (l *schemaSetLoader) orderedDocuments() []schemaSetDocument {
	documents := make([]schemaSetDocument, 0, len(l.byKey))
	for _, loaded := range l.byKey {
		documents = append(documents, schemaSetDocument{
			doc:          loaded.doc,
			imports:      schemaDocumentImports(loaded.doc.references),
			explicitRoot: loaded.explicitRoot,
		})
	}
	// Plan order is by document name, independent of load order. Names are
	// unique here because the key is a function of the name.
	slices.SortFunc(documents, func(a, b schemaSetDocument) int {
		return cmp.Compare(a.doc.name, b.doc.name)
	})
	for i := range documents {
		key := documents[i].doc.key
		loaded := l.byKey[key]
		loaded.index = i
		l.byKey[key] = loaded
	}
	return documents
}

func (l *schemaSetLoader) read(request schemaSourceRequest, key string) error {
	if loaded, ok := l.byKey[key]; ok {
		return l.readLoaded(request, loaded)
	}
	doc, content, err := l.parseNewSource(request, key)
	if err != nil || doc == nil {
		return err
	}
	return l.registerDocument(request, doc, content)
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

func (l *schemaSetLoader) registerDocument(request schemaSourceRequest, doc *schemaDocument, content schemaContent) error {
	src := request.source
	var err error
	l.parsedNodes += doc.nodes
	doc.references, err = schemaDocumentReferences(doc)
	if err != nil {
		return err
	}
	if err := l.bindPendingReferences(doc.key); err != nil {
		return err
	}
	l.recordChargedContent(doc.key, src)
	l.byKey[doc.key] = loadedSchemaDocument{
		doc:          doc,
		content:      content,
		explicitRoot: request.explicit(),
		fileRead:     src.ContentFixedByName(),
	}
	return l.enqueueReferences(src, doc)
}

func (l *schemaSetLoader) readLoaded(request schemaSourceRequest, loaded loadedSchemaDocument) error {
	src := request.source
	compared, err := l.validateLoadedSourceBytes(request, loaded)
	if err != nil {
		return err
	}
	if compared {
		if src.ContentFixedByName() {
			loaded.fileRead = true
			l.byKey[loaded.doc.key] = loaded
		} else {
			l.recordChargedContent(loaded.doc.key, src)
		}
	}
	return l.enqueueReferences(src, loaded.doc)
}

// documentPresentation is one name under which, in one resolution context,
// a document was presented. The name determines the document's key.
type documentPresentation struct {
	context source.ResolutionContext
	name    string
}

// documentContent identifies the bytes of an in-memory source that was
// charged and found equal to the content of the document of key.
type documentContent struct {
	identity source.ContentIdentity
	key      string
}

func (l *schemaSetLoader) recordChargedContent(key string, src source.Source) {
	if identity, ok := src.ContentIdentity(); ok {
		l.sharedContents[documentContent{key: key, identity: identity}] = struct{}{}
	}
}

// validateLoadedSourceBytes checks that the source of request serves the
// content already loaded under the same key. A source that is not proven to present
// the content already charged is acquired, and so charged, again. compared is
// true only when the source was acquired and found equal to loaded.content.
func (l *schemaSetLoader) validateLoadedSourceBytes(request schemaSourceRequest, loaded loadedSchemaDocument) (compared bool, err error) {
	if l.presentsChargedContent(loaded, request.source) {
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
		return false, sourceIdentityError(request, loaded.doc.key)
	}
	return true, nil
}

// presentsChargedContent reports whether src is proven, without reading it,
// to present the content charged for loaded. A File source already read for
// the document opens the same file again; rereading could only observe an
// on-disk change, which the first read is not protected against either. An
// in-memory source is proven by sharing its bytes with a source of the
// document, each of which was charged and found equal when it joined.
func (l *schemaSetLoader) presentsChargedContent(loaded loadedSchemaDocument, src source.Source) bool {
	if src.ContentFixedByName() {
		return loaded.fileRead
	}
	identity, ok := src.ContentIdentity()
	if !ok {
		return false
	}
	_, shared := l.sharedContents[documentContent{key: loaded.doc.key, identity: identity}]
	return shared
}

func sourceIdentityError(request schemaSourceRequest, key string) error {
	return request.locate(xsderrors.New(xsderrors.CodeSchemaReference, "schema source identity resolves to different document content: "+diagnostictext.Quote(key), nil))
}

func (l *schemaSetLoader) enqueueReferences(src source.Source, doc *schemaDocument) error {
	if len(doc.references) == 0 {
		return nil
	}
	presentation := documentPresentation{context: src.ResolutionContext(), name: src.Name()}
	if _, seen := l.presentations[presentation]; seen {
		return nil
	}
	l.presentations[presentation] = struct{}{}
	refs := doc.references
	referenceCount := len(refs)
	if referenceCount > l.limits.MaxSchemaReferences-l.references {
		return withSchemaCompileLocation(doc.root, xsderrors.New(xsderrors.CodeSchemaLimit, "schema references exceed "+optionMaxSchemaReferences, nil))
	}
	l.references += referenceCount
	for i := range refs {
		if !refs[i].admitted.SchemaLocation.Present {
			continue
		}
		base, err := l.documentReferenceBase(src, doc)
		if err != nil {
			return err
		}
		l.queue = append(l.queue, schemaReferenceBatch{referrer: src, refs: refs[i:], base: base})
		break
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
func referenceTextBound(limits compileLimits) uint64 {
	perReference := multiplyBounded(limitBound(limits.MaxSchemaReferences), referenceTextBytesPerReference)
	return addBounded(limitBound(limits.MaxSchemaTotalBytes), perReference)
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
	base := request.batch.base
	if request.ref.admitted.XMLBase.Present {
		var err error
		if base, err = l.applyXMLBase(request.batch.referrer, request.ref.node, base, request.ref.admitted.XMLBase.Reference); err != nil {
			return source.Source{}, false, err
		}
	}
	if err := l.chargeReferenceText(base, request.ref.admitted.SchemaLocation.Reference); err != nil {
		return source.Source{}, false, request.locate(err)
	}
	resolution, err := request.batch.referrer.ResolveFrom(base, request.ref.admitted.SchemaLocation.Reference)
	if err != nil {
		return source.Source{}, false, schemaResolutionError(request, err)
	}
	target := resolution.Target()
	next, found := resolution.Source()
	if !found {
		return source.Source{}, false, l.bindUnopenedReference(request, target)
	}
	if !request.ref.bind(target) {
		return source.Source{}, false, request.locate(schemaReferenceIdentityConflict())
	}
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
	return request.locate(xsderrors.New(xsderrors.CodeSchemaRead, "resolve schema "+diagnostictext.Quote(request.ref.admitted.SchemaLocation.Reference.Raw()), failure))
}

// bindUnopenedReference handles a resolver answer that names an identity but
// opens no source. Such an identity-only candidate is not authoritative: it
// binds now only if that key is already loaded, and otherwise stays pending
// until bindPendingReferences binds it when the document loads.
func (l *schemaSetLoader) bindUnopenedReference(request schemaReferenceRequest, target string) error {
	if target == "" || request.ref.target == target {
		return nil
	}
	if _, ok := l.byKey[target]; ok {
		if !request.ref.bind(target) {
			return request.locate(schemaReferenceIdentityConflict())
		}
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
		if !ref.bind(target) {
			return withSchemaCompileLocation(ref.node, schemaReferenceIdentityConflict())
		}
	}
	delete(l.pendingReferences, target)
	return nil
}

func schemaDocumentReferences(doc *schemaDocument) ([]schemaReference, error) {
	var refs []schemaReference
	for _, child := range doc.root.children {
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
	if child.local != vocab.XSDElemImport && child.local != vocab.XSDElemInclude {
		return schemaReference{}, false, nil
	}
	admitted, err := requiredSemanticSource[*schemaReferenceSource](child)
	if err != nil {
		return schemaReference{}, false, err
	}
	if child.local == vocab.XSDElemInclude && !admitted.SchemaLocation.Present {
		return schemaReference{}, false, withSchemaCompileLocation(child, xsderrors.InternalInvariant("include start tag admitted no schemaLocation", nil))
	}
	return schemaReference{node: child, admitted: admitted}, true, nil
}

func schemaDocumentImports(refs []schemaReference) map[string]bool {
	var imports map[string]bool
	for _, ref := range refs {
		if !ref.isImport() {
			continue
		}
		if imports == nil {
			imports = make(map[string]bool)
		}
		imports[ref.admitted.Namespace] = true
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
			if err := validateViewReference(view.target, &view.doc.references[j]); err != nil {
				return err
			}
		}
	}
	return nil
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
	if !ref.isImport() {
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

// validateViewReference checks the import itself even if its location is
// unavailable. Only a loaded target is subject to src-include 2.1 or src-import 3.
func validateViewReference(effectiveTarget sourceNamespace, ref *schemaReference) error {
	if err := validateImportNamespace(effectiveTarget, ref); err != nil {
		return err
	}
	if ref.targetNamespace == undeclaredSourceNamespace {
		return nil
	}
	switch ref.node.local {
	case vocab.XSDElemInclude:
		if ref.targetNamespace != 0 && ref.targetNamespace != effectiveTarget {
			return schemaCompileAt(ref.node, xsderrors.CodeSchemaReference, "included schema targetNamespace does not match including schema")
		}
	case vocab.XSDElemImport:
		if ref.targetNamespace != ref.namespaceNumber {
			return schemaCompileAt(ref.node, xsderrors.CodeSchemaReference, "import namespace does not match imported schema targetNamespace")
		}
	default:
		return xsderrors.InternalInvariant("schema reference target validation received invalid edge kind", nil)
	}
	return nil
}

func effectiveReferenceNamespace(ctx *schemaSetDocument, name xml.Name) string {
	namespace := name.Space
	if namespace == "" && ctx.declared == 0 {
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
