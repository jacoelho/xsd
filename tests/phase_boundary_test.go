package tests_test

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestRootCompileHasSingleInternalExecutionEdge(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	fset := token.NewFileSet()
	var rootFiles []*ast.File
	for _, path := range productionRootFiles(t, root) {
		parsed, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		rootFiles = append(rootFiles, parsed)
	}
	info := &types.Info{
		Uses: make(map[*ast.Ident]types.Object),
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := conf.Check("github.com/jacoelho/xsd", fset, rootFiles, info)
	if err != nil {
		t.Fatalf("type-check root compile facade: %v", err)
	}
	compilePkg := importedPackage(pkg, "github.com/jacoelho/xsd/internal/schema")
	if compilePkg == nil {
		t.Fatal("root facade does not import internal/schema")
	}
	expected := compilePkg.Scope().Lookup("Compile")
	var compileCallables []types.Object
	for _, object := range info.Uses {
		owner := object.Pkg()
		_, callable := object.Type().Underlying().(*types.Signature)
		if owner != nil && owner.Path() == compilePkg.Path() && callable {
			compileCallables = append(compileCallables, object)
		}
	}
	if len(compileCallables) != 1 {
		t.Fatalf("root facade uses internal/schema callables %d times, want exactly one", len(compileCallables))
	}
	if compileCallables[0] != expected {
		t.Fatalf("sole internal/schema callable targets %s, want Compile", compileCallables[0].Name())
	}
	directCalls := 0
	for _, file := range rootFiles {
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if ok && calledObject(info, call) == expected {
				directCalls++
			}
			return true
		})
	}
	if directCalls != 1 {
		t.Fatalf("root facade directly calls schema.Compile %d times, want exactly one", directCalls)
	}
}

func TestValidationFacadeOwnsSessionConstruction(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	fset := token.NewFileSet()
	var publicFiles []*ast.File
	var public *ast.File
	for _, path := range productionRootFiles(t, root) {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		publicFiles = append(publicFiles, file)
		if filepath.Base(path) == "session.go" {
			public = file
		}
	}
	if public == nil {
		t.Fatal("missing public validation facade session.go")
	}
	info := &types.Info{
		Uses: make(map[*ast.Ident]types.Object),
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := conf.Check("github.com/jacoelho/xsd", fset, publicFiles, info)
	if err != nil {
		t.Fatalf("type-check public validation facade: %v", err)
	}
	validatePkg := importedPackage(pkg, "github.com/jacoelho/xsd/internal/validate")
	if validatePkg == nil {
		t.Fatal("public validation facade does not import internal/validate")
	}
	wantUsed := []string{"NewSessionPool", "Session.Validate", "SessionPool.NewSession", "SessionPool.Validate"}
	if used := usedFuncs(info, validatePkg); !slices.Equal(used, wantUsed) {
		t.Fatalf("root facade uses the internal/validate functions %q, want %q: a session validates as soon as SessionPool.NewSession returns it", used, wantUsed)
	}
	sessionPoolType := validatePkg.Scope().Lookup("SessionPool")
	if sessionPoolType == nil {
		t.Fatal("validation facade does not expose SessionPool")
	}
	poolMethods := types.NewMethodSet(types.NewPointer(sessionPoolType.Type()))
	validateCall := poolMethods.Lookup(validatePkg, "Validate")
	newSessionCall := poolMethods.Lookup(validatePkg, "NewSession")
	if validateCall == nil || newSessionCall == nil {
		t.Fatal("SessionPool validation methods are incomplete")
	}
	validateWithOptions := engineMethodDeclaration(public, "ValidateWithOptions")
	if validateWithOptions == nil || !callsObject(info, validateWithOptions.Body, validateCall.Obj()) {
		t.Fatal("Engine.ValidateWithOptions does not call internal/validate.SessionPool.Validate")
	}
	newSession := engineMethodDeclaration(public, "NewSession")
	if newSession == nil || !callsObject(info, newSession.Body, newSessionCall.Obj()) {
		t.Fatal("Engine.NewSession does not call internal/validate.SessionPool.NewSession")
	}
}

// usedFuncs returns the functions and methods of pkg that info records a use
// of, each once and sorted, a method qualified by its receiver type.
func usedFuncs(info *types.Info, pkg *types.Package) []string {
	used := map[string]bool{}
	for _, object := range info.Uses {
		fn, ok := object.(*types.Func)
		if !ok || fn.Pkg() != pkg {
			continue
		}
		name := fn.Name()
		if recv := fn.Signature().Recv(); recv != nil {
			typ := recv.Type()
			if pointer, ok := typ.(*types.Pointer); ok {
				typ = pointer.Elem()
			}
			if named, ok := typ.(*types.Named); ok {
				name = named.Obj().Name() + "." + name
			}
		}
		used[name] = true
	}
	return slices.Sorted(maps.Keys(used))
}

func importedPackage(pkg *types.Package, path string) *types.Package {
	for _, imported := range pkg.Imports() {
		if imported.Path() == path {
			return imported
		}
	}
	return nil
}

func callsObject(info *types.Info, node ast.Node, expected types.Object) bool {
	return callToObject(info, node, expected) != nil
}

func callToObject(info *types.Info, node ast.Node, expected types.Object) *ast.CallExpr {
	if node == nil || expected == nil {
		return nil
	}
	var found *ast.CallExpr
	ast.Inspect(node, func(node ast.Node) bool {
		if found != nil {
			return false
		}
		if _, nested := node.(*ast.FuncLit); nested {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if ok && calledObject(info, call) == expected {
			found = call
			return false
		}
		return true
	})
	return found
}

func calledObject(info *types.Info, call *ast.CallExpr) types.Object {
	switch fun := ast.Unparen(call.Fun).(type) {
	case *ast.SelectorExpr:
		if obj := info.Uses[fun.Sel]; obj != nil {
			return obj
		}
		if selection := info.Selections[fun]; selection != nil {
			return selection.Obj()
		}
		return nil
	case *ast.Ident:
		return info.Uses[fun]
	default:
		return nil
	}
}

func TestOnlyCompileImportsSchemaInTheFacade(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	for _, file := range productionRootFiles(t, root) {
		parsed, err := parser.ParseFile(fset, file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		base := filepath.Base(file)
		if importsPath(parsed, "github.com/jacoelho/xsd/internal/schema") && base != "compile.go" {
			t.Fatalf("%s imports internal/schema implementation", file)
		}
	}
}

// rootPublicAPI is the documented root package surface, which this list owns:
// its package-level names and the methods, promoted ones included, of its
// types. Diagnostics belong to
// xsderrors and formatting to internal/format (ARCHITECTURE.md, Public
// Packages).
var rootPublicAPI = []string{
	"Bytes",
	"Compile",
	"CompileOptions",
	"CompileWithOptions",
	"Engine",
	"Engine.NewSession",
	"Engine.Validate",
	"Engine.ValidateWithOptions",
	"File",
	"Open",
	"Resolver",
	"Resolver.ResolveSchema",
	"ResolverFunc",
	"ResolverFunc.ResolveSchema",
	"SchemaSource",
	"SchemaSource.WithResolver",
	"Session",
	"Session.Validate",
	"ValidateOptions",
}

func TestRootExportsOnlyTheDocumentedAPI(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	root := checkRootPackage(t, fset, importer.ForCompiler(fset, "source", nil), "")
	if violations := rootSurfaceViolations(root, rootPublicAPI); len(violations) != 0 {
		t.Fatalf("root surface violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestRootSurfaceRuleRejectsDiagnosticAndInternalExports(t *testing.T) {
	t.Parallel()
	const (
		xsderrorsImport = "import \"github.com/jacoelho/xsd/xsderrors\"\n\n"
		validateImport  = "import \"github.com/jacoelho/xsd/internal/validate\"\n\n"
	)
	tests := []struct {
		name       string
		decl       string
		documented []string
		want       []string
	}{
		{
			name: "alias of xsderrors.Error",
			decl: xsderrorsImport + "type Diagnostic = xsderrors.Error\n",
			want: []string{
				"Diagnostic is not documented root API",
				"Diagnostic exposes github.com/jacoelho/xsd/xsderrors.Error",
			},
		},
		{
			name:       "documented name aliasing xsderrors.Error",
			decl:       xsderrorsImport + "type Diagnostic = xsderrors.Error\n",
			documented: []string{"Diagnostic"},
			want:       []string{"Diagnostic exposes github.com/jacoelho/xsd/xsderrors.Error"},
		},
		{
			name:       "documented type defined as xsderrors.Errors",
			decl:       xsderrorsImport + "type Diagnostics xsderrors.Errors\n",
			documented: []string{"Diagnostics"},
			want:       []string{"Diagnostics exposes github.com/jacoelho/xsd/xsderrors.Errors"},
		},
		{
			name: "function returning xsderrors.Code",
			decl: xsderrorsImport + "func Code(error) xsderrors.Code { return \"\" }\n",
			want: []string{
				"Code is not documented root API",
				"Code exposes github.com/jacoelho/xsd/xsderrors.Code",
			},
		},
		{
			name: "re-exported xsderrors value",
			decl: xsderrorsImport + "var ErrSchemaNotFound = xsderrors.ErrSchemaNotFound\n",
			want: []string{"ErrSchemaNotFound is not documented root API"},
		},
		{
			name:       "documented method returning an internal type",
			decl:       validateImport + "func (Engine) Limits() validate.Options { return validate.Options{} }\n",
			documented: []string{"Engine.Limits"},
			want:       []string{"Engine.Limits exposes github.com/jacoelho/xsd/internal/validate.Options"},
		},
		{
			name:       "documented struct with an exported internal field",
			decl:       validateImport + "type Limits struct{ Validate *validate.Options }\n",
			documented: []string{"Limits"},
			want:       []string{"Limits exposes github.com/jacoelho/xsd/internal/validate.Options"},
		},
		{
			name:       "unexported internal field",
			decl:       validateImport + "type Limits struct{ validate validate.Options }\n",
			documented: []string{"Limits"},
		},
		{
			name:       "method promoted from an embedded unexported struct",
			decl:       validateImport + "type inner struct{}\n\nfunc (inner) Leak() validate.Options { return validate.Options{} }\n\ntype Wrapper struct{ inner }\n",
			documented: []string{"Wrapper"},
			want: []string{
				"Wrapper.Leak is not documented root API",
				"Wrapper.Leak exposes github.com/jacoelho/xsd/internal/validate.Options",
			},
		},
		{
			name:       "method promoted from an embedded unexported interface",
			decl:       validateImport + "type inner interface{ Leak() validate.Options }\n\ntype Wrapper interface{ inner }\n",
			documented: []string{"Wrapper"},
			want: []string{
				"Wrapper exposes github.com/jacoelho/xsd/internal/validate.Options",
				"Wrapper.Leak is not documented root API",
				"Wrapper.Leak exposes github.com/jacoelho/xsd/internal/validate.Options",
			},
		},
		{
			name:       "field promoted from an embedded unexported struct",
			decl:       validateImport + "type inner struct{ Validate validate.Options }\n\ntype Wrapper struct{ *inner }\n",
			documented: []string{"Wrapper"},
			want:       []string{"Wrapper exposes github.com/jacoelho/xsd/internal/validate.Options"},
		},
	}
	fset := token.NewFileSet()
	imports := importer.ForCompiler(fset, "source", nil)
	for _, test := range tests {
		root := checkRootPackage(t, fset, imports, "package xsd\n\n"+test.decl)
		documented := slices.Concat(rootPublicAPI, test.documented)
		if got := rootSurfaceViolations(root, documented); !slices.Equal(got, test.want) {
			t.Errorf("%s: violations = %q, want %q", test.name, got, test.want)
		}
	}
}

// rootPackage is the type-checked root package with the type each of its
// defined types is declared from, which go/types keeps only as the underlying
// type.
type rootPackage struct {
	pkg      *types.Package
	declared map[*types.TypeName]types.Type
}

// checkRootPackage type-checks the production root files, plus extra as one
// more file when it is not empty.
func checkRootPackage(t *testing.T, fset *token.FileSet, imports types.Importer, extra string) rootPackage {
	t.Helper()
	var files []*ast.File
	for _, path := range productionRootFiles(t, repoRoot(t)) {
		parsed, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		files = append(files, parsed)
	}
	if extra != "" {
		parsed, err := parser.ParseFile(fset, "extra.go", extra, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse extra root file: %v", err)
		}
		files = append(files, parsed)
	}
	info := &types.Info{
		Defs:  make(map[*ast.Ident]types.Object),
		Types: make(map[ast.Expr]types.TypeAndValue),
	}
	conf := types.Config{Importer: imports}
	pkg, err := conf.Check("github.com/jacoelho/xsd", fset, files, info)
	if err != nil {
		t.Fatalf("type-check root package: %v", err)
	}
	declared := make(map[*types.TypeName]types.Type)
	for _, file := range files {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				typeSpec, isTypeSpec := spec.(*ast.TypeSpec)
				if !isTypeSpec {
					continue
				}
				if typeName, ok := info.Defs[typeSpec.Name].(*types.TypeName); ok {
					declared[typeName] = info.Types[typeSpec.Type].Type
				}
			}
		}
	}
	return rootPackage{pkg: pkg, declared: declared}
}

// rootSurfaceViolations reports each exported root name or method, promoted
// methods included, that documented omits, and each exported declaration
// whose type reaches a type of xsderrors or of an internal package through its
// signature, exported or promoted fields, alias target or declared type.
func rootSurfaceViolations(root rootPackage, documented []string) []string {
	var violations []string
	check := func(name string, typ types.Type) {
		if !slices.Contains(documented, name) {
			violations = append(violations, name+" is not documented root API")
		}
		for _, foreign := range foreignTypes(root.pkg, typ) {
			violations = append(violations, name+" exposes "+foreign)
		}
	}
	scope := root.pkg.Scope()
	for _, name := range scope.Names() {
		object := scope.Lookup(name)
		if !object.Exported() {
			continue
		}
		typeName, isType := object.(*types.TypeName)
		if !isType || typeName.IsAlias() {
			check(name, object.Type())
			continue
		}
		check(name, root.declared[typeName])
		named, ok := object.Type().(*types.Named)
		if !ok {
			continue
		}
		receiver := types.Type(named)
		if !types.IsInterface(named) {
			receiver = types.NewPointer(named)
		}
		for selection := range types.NewMethodSet(receiver).Methods() {
			if method := selection.Obj(); method.Exported() {
				check(name+"."+method.Name(), method.Type())
			}
		}
	}
	return violations
}

// foreignTypes lists the xsderrors and internal named types typ reaches. It
// stops at root-defined named types, whose own exports are checked by name,
// and at other packages' named types, which are not diagnostics.
func foreignTypes(root *types.Package, typ types.Type) []string {
	var found []string
	seen := map[types.Type]bool{}
	var walk func(types.Type)
	walk = func(typ types.Type) {
		if seen[typ] {
			return
		}
		seen[typ] = true
		switch typ := typ.(type) {
		case *types.Alias:
			walk(types.Unalias(typ))
		case *types.Named:
			owner := typ.Obj().Pkg()
			if owner == nil || owner == root {
				return
			}
			if owner.Path() == "github.com/jacoelho/xsd/xsderrors" || strings.Contains(owner.Path()+"/", "/internal/") {
				found = append(found, owner.Path()+"."+typ.Obj().Name())
			}
		case *types.Pointer:
			walk(typ.Elem())
		case *types.Slice:
			walk(typ.Elem())
		case *types.Array:
			walk(typ.Elem())
		case *types.Map:
			walk(typ.Key())
			walk(typ.Elem())
		case *types.Chan:
			walk(typ.Elem())
		case *types.Signature:
			for param := range typ.Params().Variables() {
				walk(param.Type())
			}
			for result := range typ.Results().Variables() {
				walk(result.Type())
			}
		case *types.Struct:
			for field := range typ.Fields() {
				switch {
				case field.Exported():
					walk(field.Type())
				case field.Embedded():
					embedded := types.Unalias(field.Type())
					if pointer, ok := embedded.(*types.Pointer); ok {
						embedded = pointer.Elem()
					}
					walk(embedded.Underlying())
				}
			}
		case *types.Interface:
			for method := range typ.Methods() {
				if method.Exported() {
					walk(method.Type())
				}
			}
		}
	}
	walk(typ)
	return found
}

func productionRootFiles(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read root: %v", err)
	}
	var files []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		files = append(files, filepath.Join(root, name))
	}
	return files
}

func importsPath(file *ast.File, path string) bool {
	for _, imp := range file.Imports {
		if imported, ok := goImportPath(imp); ok && imported == path {
			return true
		}
	}
	return false
}

func goImportPath(imp *ast.ImportSpec) (string, bool) {
	path, err := strconv.Unquote(imp.Path.Value)
	return path, err == nil
}

// receiverTypeName returns the name of fn's receiver type, without its pointer
// and type arguments, and "" for a function.
func receiverTypeName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return ""
	}
	recv := fn.Recv.List[0].Type
	if star, ok := recv.(*ast.StarExpr); ok {
		recv = star.X
	}
	switch r := recv.(type) {
	case *ast.IndexExpr:
		recv = r.X
	case *ast.IndexListExpr:
		recv = r.X
	}
	if id, ok := recv.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func engineMethodDeclaration(file *ast.File, name string) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name.Name == name && receiverTypeName(fn) == "Engine" {
			return fn
		}
	}
	return nil
}
