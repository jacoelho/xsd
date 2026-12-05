package validate

import "github.com/jacoelho/xsd/xsderrors"

type pathSource interface {
	pathString() string
	pathStringAtDepth(depth int) string
	retainPathAtDepth(depth int) retainedPath
	retainedPathString(path retainedPath) string
}

// startContext identifies a validation location.
type startContext struct {
	document pathSource
	path     string
	line     int
	column   int
}

// pathString returns the current validation path, materializing it lazily for
// document-owned contexts.
func (ctx startContext) pathString() string {
	if ctx.path != "" || ctx.document == nil {
		return ctx.path
	}
	return ctx.document.pathString()
}

// pathStringAtDepth returns the validation path at depth. Explicit contexts
// already represent their requested location.
func (ctx startContext) pathStringAtDepth(depth int) string {
	if ctx.path != "" || ctx.document == nil {
		return ctx.path
	}
	return ctx.document.pathStringAtDepth(depth)
}

func (ctx startContext) retainedPathString(path retainedPath) string {
	if ctx.document == nil {
		panic("retained XML path requires a document context")
	}
	return ctx.document.retainedPathString(path)
}

func (ctx startContext) retainPathAtDepth(depth int) retainedPath {
	if ctx.document == nil {
		panic("retained XML path requires a document context")
	}
	return ctx.document.retainPathAtDepth(depth)
}

func (s *session) startContext(line, col int) startContext {
	return s.doc.context(line, col)
}

func (d *xmlDocument[P]) context(line, col int) startContext {
	return startContext{document: d, line: line, column: col}
}

// unlocated reports whether err is directly a non-internal diagnostic with
// neither path nor line. errors.Join values are not inspected; a site that
// joins diagnostics must locate them before joining.
func unlocated(err error) bool {
	diagnostic, ok := err.(*xsderrors.Error) //nolint:errorlint // Only a direct diagnostic can be decorated; wrappers and aggregates keep their structure.
	return ok && diagnostic != nil &&
		diagnostic.Category() != xsderrors.CategoryInternal &&
		diagnostic.Path() == "" && diagnostic.Line() == 0
}

// locatePendingStart locates an unlocated diagnostic on the admitted start
// that is not committed yet. The path is projected from the document-owned
// parent path, so diagnostics about the parent's content stay located on the
// parent by the sites that locate them. mode is the assessment mode selected
// for the start; the commit renders the same segment from the same mode. A
// fatal failure that precedes selection passes elementWildcardSkipped and so
// renders the lexical segment even for an unknown namespaced element that
// selection would have assessed: an element is expanded only once selected as
// assessed, and such a failure ends the document, so no later path renders the
// element.
func (s *session) locatePendingStart(err error, mode elementMode) error {
	if !unlocated(err) {
		return err
	}
	location, locationErr := s.reader.StartLocation()
	if locationErr != nil {
		return xsderrors.InternalInvariant("element-start diagnostic requires an admitted XML start", locationErr)
	}
	namespace, local := s.reader.StartSymbols()
	rn := s.rt.ResolveSymbols(namespace, local, location.Name.Space, location.Name.Local)
	return xsderrors.WithLocation(s.doc.pathStringWithChild(location.Name, expandedInstancePath(mode, rn)), location.Line, location.Column, err)
}

// locateCurrent locates an unlocated diagnostic on the current document path
// at the given position.
func (s *session) locateCurrent(err error, line, col int) error {
	if !unlocated(err) {
		return err
	}
	return xsderrors.WithLocation(s.doc.pathString(), line, col, err)
}
