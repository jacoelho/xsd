package tests_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

var exportedGoName = regexp.MustCompile(`\b[A-Z][A-Za-z0-9]*(?:\.[A-Z][A-Za-z0-9]*)?\b`)

func TestUnusableEngineAndSessionDiagnosticsNameOnlyDocumentedAPI(t *testing.T) {
	t.Parallel()
	document := func() *strings.Reader { return strings.NewReader("<root/>") }
	var (
		nilEngine  *xsd.Engine
		nilSession *xsd.Session
	)
	_, zeroEngineSession := new(xsd.Engine).NewSession(xsd.ValidateOptions{})
	for _, test := range []struct {
		name string
		err  error
	}{
		{"nil Engine validates", nilEngine.Validate(document())},
		{"zero Engine validates", new(xsd.Engine).Validate(document())},
		{"zero Engine creates a session", zeroEngineSession},
		{"nil Session validates", nilSession.Validate(document())},
		{"zero Session validates", new(xsd.Session).Validate(document())},
	} {
		diagnostic, ok := errors.AsType[*xsderrors.Error](test.err)
		if !ok || diagnostic.Code() != xsderrors.CodeValidationSession {
			t.Errorf("%s: error = %v, want %s", test.name, test.err, xsderrors.CodeValidationSession)
			continue
		}
		for _, name := range exportedGoName.FindAllString(diagnostic.Message(), -1) {
			if !slices.Contains(rootPublicAPI, name) {
				t.Errorf("%s: message %q names %s, which is not documented root API", test.name, diagnostic.Message(), name)
			}
		}
	}
}

var limitOptionName = regexp.MustCompile(`\bMax[A-Z][A-Za-z0-9]*\b`)

// optionNameOwners maps the package that normalizes each public option struct
// to that struct. The package declares the name of an option once, as the
// constant "option" + name, and every diagnostic takes the name from there.
var optionNameOwners = map[string]reflect.Type{
	"internal/schema":   reflect.TypeFor[xsd.CompileOptions](),
	"internal/validate": reflect.TypeFor[xsd.ValidateOptions](),
}

func TestOptionNamesBehindTheFacadeHaveOneDeclaration(t *testing.T) {
	t.Parallel()
	for dir, options := range optionNameOwners {
		for field := range options.Fields() {
			if limitOptionName.FindString(field.Name) != field.Name {
				t.Errorf("%s.%s: the rule recognises an option name by its Max prefix", options, field.Name)
			}
		}
		if info, err := os.Stat(filepath.Join(repoRoot(t), dir)); err != nil || !info.IsDir() {
			t.Errorf("optionNameOwners lists %s, which is not a package directory", dir)
		}
	}
	root := repoRoot(t)
	fset := token.NewFileSet()
	for importPath := range listPackages(t, "-deps", ".") {
		if importPath != module && !strings.HasPrefix(importPath, module+"/") {
			continue
		}
		dir := strings.TrimPrefix(strings.TrimPrefix(importPath, module), "/")
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			t.Fatalf("read %s: %v", importPath, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(fset, filepath.Join(root, dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("parse %s: %v", name, err)
			}
			for _, problem := range optionNameProblems(fset, file, optionFieldNames(optionNameOwners[dir])) {
				t.Error(problem)
			}
		}
	}
}

func optionFieldNames(options reflect.Type) []string {
	if options == nil {
		return nil
	}
	var names []string
	for field := range options.Fields() {
		names = append(names, field.Name)
	}
	return names
}

// optionNameProblems reports every string literal of file that spells an
// option name, other than the constant "option" + name whose whole value is
// name, one of options.
func optionNameProblems(fset *token.FileSet, file *ast.File, options []string) []string {
	declarations := make(map[*ast.BasicLit]bool)
	ast.Inspect(file, func(node ast.Node) bool {
		decl, ok := node.(*ast.GenDecl)
		if !ok || decl.Tok != token.CONST {
			return true
		}
		for _, spec := range decl.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok || len(value.Names) != 1 || len(value.Values) != 1 {
				continue
			}
			lit, ok := value.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			name, err := strconv.Unquote(lit.Value)
			if err == nil && value.Names[0].Name == "option"+name && slices.Contains(options, name) {
				declarations[lit] = true
			}
		}
		return true
	})
	var problems []string
	ast.Inspect(file, func(node ast.Node) bool {
		lit, ok := node.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING || declarations[lit] {
			return true
		}
		text, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		for _, name := range limitOptionName.FindAllString(text, -1) {
			problems = append(problems, fset.Position(lit.Pos()).String()+": string literal spells option "+name+"; name it through its option constant")
		}
		return true
	})
	return problems
}

func TestOptionNameRule(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		source string
		want   int
	}{
		{"declaration of a public option", `const optionMaxDepth = "MaxDepth"`, 0},
		{"message built from the declaration", `const optionMaxDepth = "MaxDepth"; var message = "depth exceeds " + optionMaxDepth`, 0},
		{"message that spells the option", `var message = "depth exceeds MaxDepth"`, 1},
		{"declaration of a name that is not an option", `const optionMaxWidth = "MaxWidth"`, 1},
		{"declaration under another constant name", `const depthOption = "MaxDepth"`, 1},
		{"second spelling in a variable", `var optionMaxDepth = "MaxDepth"`, 1},
		{"word that only contains Max", `var message = "the Maximum and MaxOf"`, 1},
		{"lower-case continuation", `var message = "Maximum"`, 0},
	} {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "fixture.go", "package fixture; "+test.source, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if got := optionNameProblems(fset, file, []string{"MaxDepth"}); len(got) != test.want {
			t.Errorf("%s: problems = %q, want %d", test.name, got, test.want)
		}
	}
}
