package validate

type pathSource interface {
	PathString() string
	PathStringAtDepth(depth int) string
	retainPathAtDepth(depth int) retainedPath
	retainedPathString(path retainedPath) string
}

// startContext identifies a validation location.
type startContext struct {
	document pathSource
	Path     string
	Line     int
	Column   int
}

// PathString returns the current validation path, materializing it lazily for
// document-owned contexts.
func (ctx startContext) PathString() string {
	if ctx.Path != "" || ctx.document == nil {
		return ctx.Path
	}
	return ctx.document.PathString()
}

// PathStringAtDepth returns the validation path at depth. Explicit contexts
// already represent their requested location.
func (ctx startContext) PathStringAtDepth(depth int) string {
	if ctx.Path != "" || ctx.document == nil {
		return ctx.Path
	}
	return ctx.document.PathStringAtDepth(depth)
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
