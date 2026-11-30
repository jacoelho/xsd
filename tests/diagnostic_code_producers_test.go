package tests_test

import (
	"go/ast"
	"go/build"
	"go/importer"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestEveryDiagnosticCodeIsProducedBehindTheFacade fails when a constant of
// type xsderrors.Code is named by no production code of a package the root
// facade depends on, xsderrors itself excluded: such a code is one no public
// operation can return, either dead or the vocabulary of a package the facade
// does not reach. It checks only that a code is named, type-checked for the
// host platform, so a code that is compared and never built passes.
func TestEveryDiagnosticCodeIsProducedBehindTheFacade(t *testing.T) {
	t.Parallel()
	const module = "github.com/jacoelho/xsd"
	const catalog = module + "/xsderrors"
	root := repoRoot(t)
	facade, ok := listPackages(t, ".")[module]
	if !ok {
		t.Fatalf("go list . did not report %s", module)
	}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "source", nil)

	catalogPackage, err := imp.Import(catalog)
	if err != nil {
		t.Fatalf("import %s: %v", catalog, err)
	}
	codes := map[string]string{}
	for _, name := range catalogPackage.Scope().Names() {
		if code, ok := diagnosticCodeConstant(catalogPackage.Scope().Lookup(name), catalog); ok {
			codes[name] = code.Val().ExactString()
		}
	}
	if len(codes) == 0 {
		t.Fatalf("%s declares no Code constant", catalog)
	}

	named := map[string]bool{}
	for _, importPath := range append([]string{module}, facade.Deps...) {
		if importPath == catalog || (importPath != module && !strings.HasPrefix(importPath, module+"/")) {
			continue
		}
		dir := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(importPath, module)))
		pkg, err := build.Default.ImportDir(dir, 0)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		info := &types.Info{Uses: map[*ast.Ident]types.Object{}}
		files := parseVariant(t, fset, packageVariant{importPath: importPath, dir: dir, files: pkg.GoFiles})
		if _, err := (&types.Config{Importer: imp}).Check(importPath, fset, files, info); err != nil {
			t.Fatalf("type-check %s: %v", importPath, err)
		}
		for _, obj := range info.Uses {
			if code, ok := diagnosticCodeConstant(obj, catalog); ok {
				named[code.Name()] = true
			}
		}
	}

	for _, name := range slices.Sorted(maps.Keys(codes)) {
		if !named[name] {
			t.Errorf("xsderrors.%s (%s) is named by no production code behind the facade; delete it or move it to the package that reports it", name, codes[name])
		}
	}
}

func diagnosticCodeConstant(obj types.Object, catalog string) (*types.Const, bool) {
	constant, ok := obj.(*types.Const)
	if !ok || constant.Pkg() == nil || constant.Pkg().Path() != catalog {
		return nil, false
	}
	named, ok := constant.Type().(*types.Named)
	return constant, ok && named.Obj().Name() == "Code" && named.Obj().Pkg() == constant.Pkg()
}
