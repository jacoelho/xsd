package tests_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// testOnlyExportAllowlist lists exported identifiers of internal packages that
// only tests use on purpose, with the reason.
var testOnlyExportAllowlist = map[string]string{
	"github.com/jacoelho/xsd/internal/corpus.Inventory.ShardPaths": "the corpus inventory's consumer is the tests harness, which is test code",
	"github.com/jacoelho/xsd/internal/corpus.Verdict.Expectation":  "the corpus inventory's consumer is the tests harness, which is test code",
	"github.com/jacoelho/xsd/internal/corpus.IndexPath":            "tests of the measure tool write an inventory tree and name its index file through the owner",
	"github.com/jacoelho/xsd/internal/corpus.SourceProject":        "tests of the measure tool build cases and name their expected source through the owner",
	"github.com/jacoelho/xsd/internal/corpus.SourceW3C":            "tests of the measure tool build cases and name their expected source through the owner",
	"github.com/jacoelho/xsd/internal/schema.Limits":               "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized compile limits",
	"github.com/jacoelho/xsd/internal/schema.NormalizeOptions":     "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized compile limits",
	"github.com/jacoelho/xsd/internal/validate.Limits":             "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized validation limits",
	"github.com/jacoelho/xsd/internal/validate.NormalizeOptions":   "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized validation limits",
	"github.com/jacoelho/xsd/internal/value.ErrFacet":              "internal/valuebench asserts that a benchmarked rejection is a facet failure, not a lexical one",
}

// TestInternalExportsHaveProductionUses fails when an exported package-level
// identifier of an internal package is not part of the surface another package
// consumes: one only tests use lets tests reach past the module's real
// surface, and one only its own package uses is surface no consumer asked for.
// The consumed surface is every identifier production code of another package
// names, in the host build or the js/wasm build, and every type that the
// signature, fields or methods of a consumed identifier mention, with the
// constants of such a type. A method needs a production use in any package,
// and is reported only when tests use it, because an interface can reach a
// method with no static use. Struct fields and methods of unexported types are
// not checked, because other packages cannot name them.
func TestInternalExportsHaveProductionUses(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	uses := newExportUses()
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "source", nil)
	wasm := build.Default
	wasm.GOOS, wasm.GOARCH = "js", "wasm"
	for _, dir := range moduleGoPackageDirs(t, root) {
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			t.Fatal(err)
		}
		importPath := path.Join("github.com/jacoelho/xsd", filepath.ToSlash(rel))
		host, err := build.Default.ImportDir(dir, 0)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		uses.checkStrict(t, fset, imp, packageVariant{importPath: importPath, dir: dir, files: host.GoFiles})
		underTest := uses.checkStrict(t, fset, imp, packageVariant{importPath: importPath, dir: dir, files: slices.Concat(host.GoFiles, host.TestGoFiles)})
		// An external test package sees the helpers of the package's own test
		// files (export_test.go), so it imports that variant. Packages it
		// imports still see the plain variant, so their types do not match
		// and errors are ignored; a use left unresolved can only hide a
		// test-only export, never report one, because production uses come
		// from the strict checks.
		xtestImp := testVariantImporter{base: imp, path: importPath, pkg: underTest}
		uses.checkLenient(t, fset, xtestImp, packageVariant{importPath: importPath + "_test", dir: dir, files: host.XTestGoFiles})
		if js, err := wasm.ImportDir(dir, 0); err == nil {
			// The source importer resolves imports for the host build, so a
			// js/wasm-only import such as syscall/js does not type-check; the
			// uses it leaves resolvable still count.
			uses.checkLenient(t, fset, imp, packageVariant{importPath: importPath, dir: dir, files: js.GoFiles})
		}
	}
	for _, line := range uses.report(testOnlyExportAllowlist) {
		t.Error(line)
	}
}

func TestInternalExportUseClassification(t *testing.T) {
	t.Parallel()
	const prod = `package p

func Used() Result { return Result{} }
func TestOnly() int { return 2 }
func Unused() int { return 3 }
func OwnOnly() int { return 7 }

type Result struct {
	Class  Kind
	hidden Hidden
}

type Kind int

const KindA Kind = 1

type Hidden struct{}

type T struct{ Field int }

func (T) TestOnlyMethod() int { return 4 }
func (T) UnusedMethod() int   { return 6 }

type hidden struct{}

func (hidden) Method() int { return 5 }

var _ = OwnOnly()
`
	const test = `package p

var _ = TestOnly() + T{}.TestOnlyMethod() + T{}.Field + hidden{}.Method()
`
	const consumer = `package q

import "m/internal/p"

var (
	_ = p.Used()
	_ p.T
)
`
	fset := token.NewFileSet()
	parse := func(name, src string) *ast.File {
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	uses := newExportUses()
	info := newExportUseInfo()
	p, err := (&types.Config{}).Check("m/internal/p", fset, []*ast.File{parse("p.go", prod), parse("p_test.go", test)}, info)
	if err != nil {
		t.Fatal(err)
	}
	uses.record(fset, info, "m/internal/p")
	info = newExportUseInfo()
	if _, err := (&types.Config{Importer: testVariantImporter{path: "m/internal/p", pkg: p}}).Check("m/q", fset, []*ast.File{parse("q.go", consumer)}, info); err != nil {
		t.Fatal(err)
	}
	uses.record(fset, info, "m/q")
	got := uses.report(map[string]string{"m/internal/p.Gone": "reason"})
	want := []string{
		"p.go:17:6: m/internal/p.Hidden is exported but used only inside its package",
		"p.go:6:6: m/internal/p.OwnOnly is exported but used only inside its package",
		"p.go:21:10: m/internal/p.T.TestOnlyMethod is exported but used only by tests in m/internal/p",
		"p.go:4:6: m/internal/p.TestOnly is exported but used only by tests in m/internal/p",
		"p.go:5:6: m/internal/p.Unused is exported but has no use",
		"allowlist entry m/internal/p.Gone matches no export outside the consumed surface; remove it",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("report =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// exportUses records, per checked export, where it is declared and who uses
// it. prod holds the consumed exports: a method with a production use in any
// package, a package-level identifier that production code of another package
// names, and a type or constant the consumed surface reaches. own holds the
// package-level identifiers with a production use inside their package.
type exportUses struct {
	decls      map[string]string
	methods    map[string]bool
	constTypes map[string]string
	prod       map[string]bool
	own        map[string]bool
	testUsers  map[string]map[string]bool
	walked     map[types.Type]bool
}

func newExportUses() *exportUses {
	return &exportUses{
		decls:      map[string]string{},
		methods:    map[string]bool{},
		constTypes: map[string]string{},
		prod:       map[string]bool{},
		own:        map[string]bool{},
		testUsers:  map[string]map[string]bool{},
		walked:     map[types.Type]bool{},
	}
}

// packageVariant is one set of a directory's files type-checked as one package.
type packageVariant struct {
	importPath string
	dir        string
	files      []string
}

// checkStrict type-checks v, failing the test on a type error, and records its
// declarations and uses.
func (u *exportUses) checkStrict(t *testing.T, fset *token.FileSet, imp types.Importer, v packageVariant) *types.Package {
	t.Helper()
	if len(v.files) == 0 {
		return nil
	}
	info := newExportUseInfo()
	pkg, err := (&types.Config{Importer: imp}).Check(v.importPath, fset, parseVariant(t, fset, v), info)
	if err != nil {
		t.Fatalf("type-check %s: %v", v.importPath, err)
	}
	u.record(fset, info, strings.TrimSuffix(v.importPath, "_test"))
	return pkg
}

// checkLenient type-checks v, logging rather than failing on type errors, and
// records the declarations and uses that still resolve.
func (u *exportUses) checkLenient(t *testing.T, fset *token.FileSet, imp types.Importer, v packageVariant) {
	t.Helper()
	if len(v.files) == 0 {
		return
	}
	info := newExportUseInfo()
	conf := types.Config{Importer: imp, Error: func(error) {}}
	if _, err := conf.Check(v.importPath, fset, parseVariant(t, fset, v), info); err != nil {
		t.Logf("type-check %s leniently, first ignored error: %v", v.importPath, err)
	}
	u.record(fset, info, strings.TrimSuffix(v.importPath, "_test"))
}

func parseVariant(t *testing.T, fset *token.FileSet, v packageVariant) []*ast.File {
	t.Helper()
	files := make([]*ast.File, 0, len(v.files))
	for _, name := range v.files {
		file, err := parser.ParseFile(fset, filepath.Join(v.dir, name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	return files
}

func newExportUseInfo() *types.Info {
	return &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
}

// testVariantImporter imports path as pkg, the package compiled with its own
// test files, and every other import path through base.
type testVariantImporter struct {
	base types.Importer
	path string
	pkg  *types.Package
}

func (i testVariantImporter) Import(importPath string) (*types.Package, error) {
	if importPath == i.path && i.pkg != nil {
		return i.pkg, nil
	}
	return i.base.Import(importPath)
}

func (u *exportUses) record(fset *token.FileSet, info *types.Info, user string) {
	for _, obj := range info.Defs {
		key, ok := checkedExportKey(obj)
		if !ok {
			continue
		}
		if pos := fset.Position(obj.Pos()); !strings.HasSuffix(pos.Filename, "_test.go") {
			u.decls[key] = pos.String()
			if isMethod(obj) {
				u.methods[key] = true
			}
			if c, ok := obj.(*types.Const); ok {
				if typeKey, ok := internalTypeKey(c.Type()); ok {
					u.constTypes[key] = typeKey
				}
			}
		}
	}
	for id, obj := range info.Uses {
		if obj == nil || obj.Pkg() == nil || !internalPackage(obj.Pkg().Path()) {
			continue
		}
		test := strings.HasSuffix(fset.Position(id.Pos()).Filename, "_test.go")
		if !test && user != obj.Pkg().Path() {
			u.consume(obj.Type())
		}
		key, ok := checkedExportKey(obj)
		if !ok {
			continue
		}
		switch {
		case !test && (isMethod(obj) || user != obj.Pkg().Path()):
			u.prod[key] = true
		case !test:
			u.own[key] = true
		default:
			if u.testUsers[key] == nil {
				u.testUsers[key] = map[string]bool{}
			}
			u.testUsers[key][user] = true
		}
	}
}

// consume marks every exported type of an internal package that t mentions as
// consumed, with the types its exported fields and exported methods mention.
func (u *exportUses) consume(t types.Type) {
	if t == nil || u.walked[t] {
		return
	}
	u.walked[t] = true
	switch t := t.(type) {
	case *types.Alias:
		if key, ok := internalTypeKey(t); ok {
			u.prod[key] = true
		}
		u.consume(types.Unalias(t))
	case *types.Named:
		if key, ok := internalTypeKey(t); ok {
			u.prod[key] = true
			for method := range t.Methods() {
				if method.Exported() {
					u.consume(method.Type())
				}
			}
		}
		for arg := range t.TypeArgs().Types() {
			u.consume(arg)
		}
		u.consume(t.Underlying())
	case *types.Pointer:
		u.consume(t.Elem())
	case *types.Slice:
		u.consume(t.Elem())
	case *types.Array:
		u.consume(t.Elem())
	case *types.Chan:
		u.consume(t.Elem())
	case *types.Map:
		u.consume(t.Key())
		u.consume(t.Elem())
	case *types.Signature:
		u.consume(t.Params())
		u.consume(t.Results())
	case *types.Tuple:
		for v := range t.Variables() {
			u.consume(v.Type())
		}
	case *types.Struct:
		for field := range t.Fields() {
			if field.Exported() {
				u.consume(field.Type())
			}
		}
	case *types.Interface:
		for method := range t.Methods() {
			if method.Exported() {
				u.consume(method.Type())
			}
		}
	}
}

// report returns one line per export outside the consumed surface that the
// allowlist does not name and one per allowlist entry that names none, so the
// allowlist cannot go stale.
func (u *exportUses) report(allow map[string]string) []string {
	var keys []string
	for key := range u.decls {
		consumed := u.prod[key] || u.prod[u.constTypes[key]]
		if !consumed && (len(u.testUsers[key]) > 0 || !u.methods[key]) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	var lines []string
	for _, key := range keys {
		if _, ok := allow[key]; ok {
			continue
		}
		if len(u.testUsers[key]) == 0 {
			reason := "has no use"
			if u.own[key] {
				reason = "used only inside its package"
			}
			lines = append(lines, fmt.Sprintf("%s: %s is exported but %s", u.decls[key], key, reason))
			continue
		}
		users := make([]string, 0, len(u.testUsers[key]))
		for user := range u.testUsers[key] {
			users = append(users, user)
		}
		slices.Sort(users)
		lines = append(lines, fmt.Sprintf("%s: %s is exported but used only by tests in %s", u.decls[key], key, strings.Join(users, ", ")))
	}
	var stale []string
	for key := range allow {
		if _, ok := slices.BinarySearch(keys, key); !ok {
			stale = append(stale, key)
		}
	}
	slices.Sort(stale)
	for _, key := range stale {
		lines = append(lines, fmt.Sprintf("allowlist entry %s matches no export outside the consumed surface; remove it", key))
	}
	return lines
}

func isMethod(obj types.Object) bool {
	f, ok := obj.(*types.Func)
	return ok && f.Signature().Recv() != nil
}

func internalPackage(importPath string) bool {
	return strings.Contains(importPath+"/", "/internal/")
}

// internalTypeKey identifies an exported named type or alias declared at
// package level in an internal package.
func internalTypeKey(t types.Type) (string, bool) {
	var obj *types.TypeName
	switch t := t.(type) {
	case *types.Alias:
		obj = t.Obj()
	case *types.Named:
		obj = t.Obj()
	default:
		return "", false
	}
	if obj.Pkg() == nil || !obj.Exported() || !internalPackage(obj.Pkg().Path()) || obj.Parent() != obj.Pkg().Scope() {
		return "", false
	}
	return obj.Pkg().Path() + "." + obj.Name(), true
}

// checkedExportKey identifies an exported package-level identifier, or an
// exported method of an exported type, declared in an internal package.
func checkedExportKey(obj types.Object) (string, bool) {
	if obj == nil || obj.Pkg() == nil || !obj.Exported() || !internalPackage(obj.Pkg().Path()) {
		return "", false
	}
	pkg := obj.Pkg().Path()
	if f, ok := obj.(*types.Func); ok {
		recv := f.Signature().Recv()
		if recv == nil {
			return pkg + "." + f.Name(), true
		}
		t := recv.Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		named, ok := types.Unalias(t).(*types.Named)
		if !ok || !named.Obj().Exported() {
			return "", false
		}
		return pkg + "." + named.Obj().Name() + "." + f.Name(), true
	}
	if obj.Parent() != obj.Pkg().Scope() {
		return "", false
	}
	switch obj.(type) {
	case *types.TypeName, *types.Const, *types.Var:
		return pkg + "." + obj.Name(), true
	}
	return "", false
}

// moduleGoPackageDirs returns every directory of the module holding a Go
// package, skipping hidden directories, testdata and node_modules.
func moduleGoPackageDirs(t *testing.T, root string) []string {
	t.Helper()
	var dirs []string
	err := filepath.WalkDir(root, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		if p != root && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "testdata" || entry.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if _, err := build.ImportDir(p, 0); err != nil {
			if _, ok := errors.AsType[*build.NoGoError](err); ok {
				return nil
			}
			return err
		}
		dirs = append(dirs, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}
