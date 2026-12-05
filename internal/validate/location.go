package validate

import "github.com/jacoelho/xsd/xsderrors"

type pathSource interface {
	pathString() string
	pathStringAtDepth(depth int) string
	retainPathAtDepth(depth int) retainedPath
	retainedPathString(path retainedPath) string
}

// startContext locates a diagnostic: the open elements of its document,
// whose path is rendered only when a diagnostic needs it, and a position.
type startContext struct {
	document pathSource
	line     int
	column   int
}

func (ctx startContext) pathString() string {
	return ctx.document.pathString()
}

func (ctx startContext) pathStringAtDepth(depth int) string {
	return ctx.document.pathStringAtDepth(depth)
}

func (ctx startContext) retainedPathString(path retainedPath) string {
	return ctx.document.retainedPathString(path)
}

func (ctx startContext) retainPathAtDepth(depth int) retainedPath {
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
