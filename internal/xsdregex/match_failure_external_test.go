package xsdregex_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var matchEntryPoints = []string{"MatchString", "MatchBytes"}

func TestMatchingNeverBuildsAnInternalError(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	reached, offenders := internalErrorsReachedFromMatching(files)
	for _, entry := range matchEntryPoints {
		if !slices.Contains(reached, entry) {
			t.Fatalf("entry point %s not found among the package's functions", entry)
		}
	}
	if !slices.Contains(reached, "addClosure") {
		t.Fatalf("the NFA closure walk is not reached from matching: %v", reached)
	}
	if len(offenders) != 0 {
		t.Fatalf("functions reached from matching build an internal error: %v; transition validity is checked once by checkTransitions at compile", offenders)
	}
}

func TestInternalErrorGuardFindsAnInternalErrorReachedFromMatching(t *testing.T) {
	t.Parallel()
	const source = `package xsdregex

func (p *Pattern) MatchString() error { return p.walk() }

func (p *Pattern) MatchBytes() error { return nil }

func (p *Pattern) walk() error {
	check := step
	return check()
}

func step() error { return &patternError{kind: errorInternal} }

func compileOnly() error { return &patternError{kind: errorInternal} }
`
	file, err := parser.ParseFile(token.NewFileSet(), "fixture.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, offenders := internalErrorsReachedFromMatching([]*ast.File{file})
	if !slices.Equal(offenders, []string{"step"}) {
		t.Fatalf("offenders = %v, want [step]", offenders)
	}
}

// internalErrorsReachedFromMatching returns, sorted, the functions and methods
// reached from matchEntryPoints and those of them that name errorInternal. A
// function is reached when a reached body names it, called or as a value;
// methods are matched by name alone, so a name shared with a compile-time
// method is followed too.
func internalErrorsReachedFromMatching(files []*ast.File) (reached, offenders []string) {
	bodies := make(map[string][]*ast.BlockStmt)
	for _, file := range files {
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
				bodies[fn.Name.Name] = append(bodies[fn.Name.Name], fn.Body)
			}
		}
	}
	seen := make(map[string]bool)
	queue := slices.Clone(matchEntryPoints)
	for len(queue) != 0 {
		name := queue[0]
		queue = queue[1:]
		if seen[name] || bodies[name] == nil {
			continue
		}
		seen[name] = true
		reached = append(reached, name)
		internal := false
		for _, body := range bodies[name] {
			ast.Inspect(body, func(n ast.Node) bool {
				ident, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				if ident.Name == "errorInternal" {
					internal = true
				}
				if bodies[ident.Name] != nil && !seen[ident.Name] {
					queue = append(queue, ident.Name)
				}
				return true
			})
		}
		if internal {
			offenders = append(offenders, name)
		}
	}
	slices.Sort(reached)
	slices.Sort(offenders)
	return reached, offenders
}
