package validate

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
