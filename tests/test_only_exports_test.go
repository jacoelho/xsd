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

// testOnlyExportAllowlist lists exported identifiers and struct fields of
// internal packages that only tests use on purpose, with the reason.
var testOnlyExportAllowlist = map[string]string{
	"github.com/jacoelho/xsd/internal/corpus.IndexPath":          "tests of the measure tool write an inventory tree and name its index file through the owner",
	"github.com/jacoelho/xsd/internal/corpus.SourceProject":      "tests of the measure tool build cases and name their expected source through the owner",
	"github.com/jacoelho/xsd/internal/corpus.SourceW3C":          "tests of the measure tool build cases and name their expected source through the owner",
	"github.com/jacoelho/xsd/internal/schema.Limits":             "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized compile limits",
	"github.com/jacoelho/xsd/internal/schema.NormalizeOptions":   "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized compile limits",
	"github.com/jacoelho/xsd/internal/validate.Limits":           "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized validation limits",
	"github.com/jacoelho/xsd/internal/validate.NormalizeOptions": "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized validation limits",
	"github.com/jacoelho/xsd/internal/value.ErrFacet":            "internal/valuebench asserts that a benchmarked rejection is a facet failure, not a lexical one",
}

// testPackageConsumers names, for an internal package that exists for a test
// package, that package: its tests are production code of another package to
// the exports of the internal one, and test code to every other export.
// internal/corpus is the file layout and grammar of the conformance corpus,
// which the harness in tests reads.
var testPackageConsumers = map[string]string{
	"github.com/jacoelho/xsd/internal/corpus": "github.com/jacoelho/xsd/tests",
}

// TestInternalExportsHaveProductionUses fails when an exported package-level
// identifier of an internal package, or an exported field of a struct type
// one declares, is not part of the surface another package consumes: one only
// tests use lets tests reach past the module's real surface, and one only its
// own package uses is surface no consumer asked for.
// The consumed surface is every identifier production code of another package
// names, in the host build or the js/wasm build, or that a test of the package
// testPackageConsumers gives for its package names, and every type that the
// signature or fields of a consumed identifier mention, with the constants of
// such a type. A method needs a production use in any package, and is reported
// only when tests use it, because an interface can reach a method with no
// static use. The types its signature mentions are consumed only when
// production code of another package calls it: a type that nothing else
// mentions is reported, and its fields are still checked, because another
// package can hold its values.
//
// Production code of another package consumes a field when it selects the
// field, selects a promoted field or method through it, keys it in a
// composite literal, writes a literal of its struct without keys, or converts
// between its struct and another struct type, which compiles only while both
// declare the same fields. Production code of any package consumes a field
// when it hands the struct to encoding/json or encoding/xml, which read and
// set exported fields only: the static type of the argument holds the struct,
// the field is not tagged "-", and the struct has no Marshal or Unmarshal
// method of its own. A parameter that a function passes on to an encoder is
// followed through the calls of that function's package. A struct tag
// consumes nothing. A field of a struct type the consumed surface does not
// mention is not reported on its own, because no other package holds a value
// to select it from: an exported type is reported itself, and an unexported
// one is its package's own. A field of an unexported struct type that the
// consumed surface does mention, as a result, a field, an alias or a method,
// is checked like any other.
//
// A consumed field must also be read by production code of some package, its
// own included, wherever the value came from: by a selector that is not only
// stored to, by a conversion from its struct, by a comparison of its struct
// with == or !=, or by an encoder. A composite literal, an assignment, an
// increment, a range clause and a conversion to its struct only store to it,
// so a field that another package sets and nothing reads fails.
//
// Methods of unexported types are not checked, nor are the fields of a struct
// type written inside another type. A struct that reaches an encoder through
// an interface-typed variable, field or result, a type parameter or a
// function of another package, a struct assigned to an unnamed struct type
// without a conversion, and a read by a map keyed on the struct or by
// reflection other than the two encoders, are not recognised, which can only
// report a field, never hide one.
func TestInternalExportsHaveProductionUses(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	uses := newExportUses(testPackageConsumers)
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
	const encoder = `package json

func Marshal(v any) ([]byte, error) { return nil, nil }
`
	const prod = `package p

import "encoding/json"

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

type hidden struct{ Exported int }

func (hidden) Method() int { return 5 }

type leaked struct{ Read, OwnOnly int }

func Leak() leaked { return leaked{} }

func (leaked) Chain() chained { return chained{} }

type chained struct{ Deep int }

type Fields struct {
	Selected   int
	Keyed      int
	SetOnly    int
	Assigned   int
	Counted    int
	Ranged     int
	TestRead   int
	OwnOnly    int
	OwnAndTest int
	Unused     int
}

type Positional struct{ First, Second int }

type Converted struct {
	A int
	B string
}

type Received struct {
	Read    int
	SetOnly string
}

type Compared struct{ Key int }

type Embedded struct{ Promoted int }

type Outer struct{ Embedded }

type Encoded struct {
	Name    string "json:\"name\""
	Omitted int    "json:\"-\""
	Nested  []Nested
}

type Nested struct{ Value int }

type SelfEncoded struct{ Raw int }

func (SelfEncoded) MarshalJSON() ([]byte, error) { return nil, nil }

type Relayed struct{ Value int }

type TestEncoded struct{ Value int }

type TestType struct{ Value int }

func encode() {
	_, _ = json.Marshal(&Encoded{})
	_, _ = json.Marshal(SelfEncoded{})
	relay(Relayed{})
}

func relay(v any) { relayOn(v) }

func relayOn(v any) { _, _ = json.Marshal(v) }

var _ = OwnOnly() + Fields{}.OwnOnly + Fields{}.OwnAndTest + Fields{}.Keyed + Positional{}.First + Positional{}.Second + Received{}.Read + leaked{}.OwnOnly

func (Kind) Uncalled() Grade { return 0 }

type Grade int

const GradeA Grade = 1

func (Kind) Called() Rank { return 0 }

type Rank int

const RankA Rank = 1

type Reader interface{ Uncalled() Via }

type Via int
`
	const test = `package p

import "encoding/json"

var _ = TestOnly() + T{}.TestOnlyMethod() + T{}.Field + hidden{}.Method() + hidden{}.Exported + Fields{}.OwnAndTest + Fields{}.TestRead

var _, _ = json.Marshal(TestEncoded{})

var _ = TestType{}.Value
`
	const consumer = `package q

import "m/internal/p"

type local struct {
	A int
	B string
}

type sent struct {
	Read    int
	SetOnly string
}

var (
	_ = p.Used().Class
	_ = p.Used().Class.Called()
	_ p.T
	_ = p.Fields{Keyed: 1, SetOnly: 2, TestRead: 3}.Selected
	_ = p.Positional{1, 2}
	_ = local(p.Converted{})
	_ = p.Received(sent{})
	_ = p.Compared{Key: 1} == p.Compared{}
	_ = p.Outer{}.Promoted
	_ = p.Leak().Read
	_ p.Encoded
	_ p.SelfEncoded
	_ p.Relayed
	_ p.TestEncoded
	_ p.Reader
)

func store(f *p.Fields) {
	f.Assigned = 1
	f.Counted++
	for f.Ranged = range 3 {
	}
}
`
	const harnessed = `package c

func HarnessOnly() Row { return Row{} }
func OtherTestOnly() int { return 0 }

type Row struct{ Read, OtherTestRead int }
`
	const harness = `package harness

import (
	"m/internal/c"
	"m/internal/p"
)

var _ = c.HarnessOnly().Read + p.Fields{}.TestRead
`
	const otherTest = `package other

import "m/internal/c"

var _ = c.OtherTestOnly() + c.Row{}.OtherTestRead
`
	fset := token.NewFileSet()
	parse := func(name, src string) *ast.File {
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	uses := newExportUses(map[string]string{"m/internal/c": "m/harness"})
	imports := fixtureImporter{}
	check := func(importPath string, files ...*ast.File) {
		info := newExportUseInfo()
		pkg, err := (&types.Config{Importer: imports}).Check(importPath, fset, files, info)
		if err != nil {
			t.Fatal(err)
		}
		imports[importPath] = pkg
		uses.record(fset, files, info, importPath)
	}
	check("encoding/json", parse("json.go", encoder))
	check("m/internal/p", parse("p.go", prod), parse("p_test.go", test))
	check("m/q", parse("q.go", consumer))
	check("m/internal/c", parse("c.go", harnessed))
	check("m/harness", parse("harness_test.go", harness))
	check("m/other", parse("other_test.go", otherTest))
	got := uses.report(map[string]string{"m/internal/p.Gone": "reason"})
	want := []string{
		"c.go:4:6: m/internal/c.OtherTestOnly is exported but used only by tests in m/other",
		"c.go:6:24: m/internal/c.Row.OtherTestRead is exported but used only by tests in m/other",
		"p.go:71:2: m/internal/p.Encoded.Omitted is exported but has no use",
		"p.go:42:2: m/internal/p.Fields.Assigned is exported but no production code reads it",
		"p.go:43:2: m/internal/p.Fields.Counted is exported but no production code reads it",
		"p.go:47:2: m/internal/p.Fields.OwnAndTest is exported but used only inside its package and by tests in m/internal/p",
		"p.go:46:2: m/internal/p.Fields.OwnOnly is exported but used only inside its package",
		"p.go:44:2: m/internal/p.Fields.Ranged is exported but no production code reads it",
		"p.go:41:2: m/internal/p.Fields.SetOnly is exported but no production code reads it",
		"p.go:45:2: m/internal/p.Fields.TestRead is exported but no production code reads it",
		"p.go:48:2: m/internal/p.Fields.Unused is exported but has no use",
		"p.go:101:6: m/internal/p.Grade is exported but used only inside its package",
		"p.go:103:7: m/internal/p.GradeA is exported but has no use",
		"p.go:19:6: m/internal/p.Hidden is exported but used only inside its package",
		"p.go:8:6: m/internal/p.OwnOnly is exported but used only inside its package",
		"p.go:60:2: m/internal/p.Received.SetOnly is exported but no production code reads it",
		"p.go:77:26: m/internal/p.SelfEncoded.Raw is exported but has no use",
		"p.go:21:16: m/internal/p.T.Field is exported but used only by tests in m/internal/p",
		"p.go:23:10: m/internal/p.T.TestOnlyMethod is exported but used only by tests in m/internal/p",
		"p.go:83:26: m/internal/p.TestEncoded.Value is exported but used only by tests in m/internal/p",
		"p.go:6:6: m/internal/p.TestOnly is exported but used only by tests in m/internal/p",
		"p.go:85:6: m/internal/p.TestType is exported but used only by tests in m/internal/p",
		"p.go:7:6: m/internal/p.Unused is exported but has no use",
		"p.go:113:6: m/internal/p.Via is exported but used only inside its package",
		"p.go:36:22: m/internal/p.chained.Deep is exported but has no use",
		"p.go:30:27: m/internal/p.leaked.OwnOnly is exported but used only inside its package",
		"allowlist entry m/internal/p.Gone matches no export outside the consumed surface; remove it",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("report =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// fixtureImporter imports the packages a fixture has type-checked.
type fixtureImporter map[string]*types.Package

func (i fixtureImporter) Import(importPath string) (*types.Package, error) {
	pkg, ok := i[importPath]
	if !ok {
		return nil, fmt.Errorf("fixture declares no package %s", importPath)
	}
	return pkg, nil
}

// exportUses records, per checked export, where it is declared and who uses
// it. prod holds the consumed exports: a method with a production use in any
// package, a package-level identifier or field that production code of
// another package names, a field an encoder reads, and a type or constant the
// consumed surface reaches. own holds the exports with a production use
// inside their package. held holds the types another package can hold a value
// of: the consumed types and those an exported method of a held type mentions.
// fields maps each checked field to its struct type;
// its uses are recorded under its declaration position, and read holds the
// fields production code of any package reads. consumers is
// testPackageConsumers.
type exportUses struct {
	consumers  map[string]string
	decls      map[string]string
	fields     map[string]string
	methods    map[string]bool
	constTypes map[string]string
	prod       map[string]bool
	own        map[string]bool
	testUsers  map[string]map[string]bool
	held       map[string]bool
	walked     map[typeWalk]bool
	read       map[string]bool
}

// typeUse is what a walk records of the types it visits: that another package
// can hold their values, or that one consumes them as well.
type typeUse int

const (
	typeHeld typeUse = iota
	typeConsumed
)

// typeWalk is one visit of a type by exportUses.walk.
type typeWalk struct {
	t   types.Type
	use typeUse
}

func newExportUses(consumers map[string]string) *exportUses {
	return &exportUses{
		consumers:  consumers,
		decls:      map[string]string{},
		fields:     map[string]string{},
		methods:    map[string]bool{},
		constTypes: map[string]string{},
		prod:       map[string]bool{},
		own:        map[string]bool{},
		testUsers:  map[string]map[string]bool{},
		held:       map[string]bool{},
		walked:     map[typeWalk]bool{},
		read:       map[string]bool{},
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
	files := parseVariant(t, fset, v)
	pkg, err := (&types.Config{Importer: imp}).Check(v.importPath, fset, files, info)
	if err != nil {
		t.Fatalf("type-check %s: %v", v.importPath, err)
	}
	u.record(fset, files, info, strings.TrimSuffix(v.importPath, "_test"))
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
	files := parseVariant(t, fset, v)
	conf := types.Config{Importer: imp, Error: func(error) {}}
	if _, err := conf.Check(v.importPath, fset, files, info); err != nil {
		t.Logf("type-check %s leniently, first ignored error: %v", v.importPath, err)
	}
	u.record(fset, files, info, strings.TrimSuffix(v.importPath, "_test"))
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
	return &types.Info{
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Types:      map[ast.Expr]types.TypeAndValue{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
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

func (u *exportUses) record(fset *token.FileSet, files []*ast.File, info *types.Info, user string) {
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
	stored := storedFieldNames(files)
	for id, obj := range info.Uses {
		if obj == nil || obj.Pkg() == nil || !internalPackage(obj.Pkg().Path()) {
			continue
		}
		site := u.siteFor(obj.Pkg().Path(), useSite{user: user, test: strings.HasSuffix(fset.Position(id.Pos()).Filename, "_test.go")})
		if !site.test && user != obj.Pkg().Path() {
			u.consume(obj.Type())
		}
		if field, ok := obj.(*types.Var); ok && field.IsField() {
			u.useField(fset, field, false, site)
			if !stored[id] {
				u.readField(fset, field, site)
			}
			continue
		}
		if key, ok := checkedExportKey(obj); ok {
			u.use(key, obj.Pkg().Path(), isMethod(obj), site)
		}
	}
	var calls []siteCall
	for _, file := range files {
		site := useSite{user: user, test: strings.HasSuffix(fset.Position(file.Package).Filename, "_test.go")}
		if !site.test {
			u.declareFields(fset, file, info)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				u.usePromotingFields(fset, info, n, site)
			case *ast.CompositeLit:
				u.useUnkeyedLiteral(fset, info, n, site)
			case *ast.CallExpr:
				u.useStructConversion(fset, info, n, site)
				calls = append(calls, siteCall{call: n, site: site})
			case *ast.BinaryExpr:
				if n.Op == token.EQL || n.Op == token.NEQ {
					u.readCompared(fset, info.Types[n.X].Type, site)
					u.readCompared(fset, info.Types[n.Y].Type, site)
				}
			}
			return true
		})
	}
	u.useEncodedStructs(fset, info, calls)
}

// useSite is where a use stands: the package that makes it, and whether a
// test file does.
type useSite struct {
	user string
	test bool
}

// siteCall is a call expression and where it stands.
type siteCall struct {
	call *ast.CallExpr
	site useSite
}

// siteFor returns site as an export of package pkg sees it: a test of the
// package that consumers gives for pkg is production code.
func (u *exportUses) siteFor(pkg string, site useSite) useSite {
	if site.test && u.consumers[pkg] == site.user {
		site.test = false
	}
	return site
}

// use records one use of the export key, declared in package pkg. A
// production use from another package consumes it; with anyPackage, one from
// its own package does too.
func (u *exportUses) use(key, pkg string, anyPackage bool, site useSite) {
	site = u.siteFor(pkg, site)
	switch {
	case site.test:
		if u.testUsers[key] == nil {
			u.testUsers[key] = map[string]bool{}
		}
		u.testUsers[key][site.user] = true
	case anyPackage || site.user != pkg:
		u.prod[key] = true
	default:
		u.own[key] = true
	}
}

// declareFields records the exported fields of every struct type that file
// declares at package level.
func (u *exportUses) declareFields(fset *token.FileSet, file *ast.File, info *types.Info) {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			if _, literal := ts.Type.(*ast.StructType); !literal {
				continue
			}
			obj := info.Defs[ts.Name]
			if obj == nil || !internalPackage(obj.Pkg().Path()) {
				continue
			}
			st, ok := obj.Type().Underlying().(*types.Struct)
			if !ok {
				continue
			}
			for field := range st.Fields() {
				if field.Exported() {
					owner := obj.Pkg().Path() + "." + obj.Name()
					key := owner + "." + field.Name()
					u.decls[key] = fieldUseKey(fset, field)
					u.fields[key] = owner
				}
			}
		}
	}
}

// fieldUseKey is the key the uses of a struct field are recorded under: its
// declaration position, because a field object does not name its struct and
// every type-check of a package makes new objects from the same source.
func fieldUseKey(fset *token.FileSet, field *types.Var) string {
	return fset.Position(field.Pos()).String()
}

// useKey returns the key the uses of the declared export key are recorded
// under.
func (u *exportUses) useKey(key string) string {
	if _, field := u.fields[key]; field {
		return u.decls[key]
	}
	return key
}

// unread reports whether key is a field that another package consumes and
// no production code reads.
func (u *exportUses) unread(key string) bool {
	_, field := u.fields[key]
	return field && u.prod[u.decls[key]] && !u.read[u.decls[key]]
}

func (u *exportUses) useField(fset *token.FileSet, field *types.Var, anyPackage bool, site useSite) {
	if field.Exported() && field.Pkg() != nil && internalPackage(field.Pkg().Path()) {
		u.use(fieldUseKey(fset, field), field.Pkg().Path(), anyPackage, site)
	}
}

func (u *exportUses) useFields(fset *token.FileSet, st *types.Struct, site useSite) {
	for field := range st.Fields() {
		u.useField(fset, field, false, site)
	}
}

// readField records that production code reads field.
func (u *exportUses) readField(fset *token.FileSet, field *types.Var, site useSite) {
	if field.Pkg() != nil && !u.siteFor(field.Pkg().Path(), site).test {
		u.read[fieldUseKey(fset, field)] = true
	}
}

// readCompared records a read of every field that == or != compares in a
// value of type t.
func (u *exportUses) readCompared(fset *token.FileSet, t types.Type, site useSite) {
	if t == nil {
		return
	}
	switch t := t.Underlying().(type) {
	case *types.Struct:
		for field := range t.Fields() {
			u.readField(fset, field, site)
			u.readCompared(fset, field.Type(), site)
		}
	case *types.Array:
		u.readCompared(fset, t.Elem(), site)
	}
}

// storedFieldNames returns the identifiers that only store to the field they
// name: the key of a composite literal, and the selector an assignment, an
// increment or a range clause stores to.
func storedFieldNames(files []*ast.File) map[*ast.Ident]bool {
	stored := map[*ast.Ident]bool{}
	target := func(e ast.Expr) {
		if e == nil {
			return
		}
		if sel, ok := ast.Unparen(e).(*ast.SelectorExpr); ok {
			stored[sel.Sel] = true
		}
	}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for _, lhs := range n.Lhs {
					target(lhs)
				}
			case *ast.IncDecStmt:
				target(n.X)
			case *ast.RangeStmt:
				target(n.Key)
				target(n.Value)
			case *ast.KeyValueExpr:
				if id, ok := n.Key.(*ast.Ident); ok {
					stored[id] = true
				}
			}
			return true
		})
	}
	return stored
}

// usePromotingFields records the embedded fields a selector passes through
// to reach a promoted field or method: x.F is shorthand for x.E.F.
func (u *exportUses) usePromotingFields(fset *token.FileSet, info *types.Info, expr *ast.SelectorExpr, site useSite) {
	sel := info.Selections[expr]
	if sel == nil {
		return
	}
	t := sel.Recv()
	for _, i := range sel.Index()[:len(sel.Index())-1] {
		st := structOf(t)
		if st == nil {
			return
		}
		u.useField(fset, st.Field(i), false, site)
		u.readField(fset, st.Field(i), site)
		t = st.Field(i).Type()
	}
}

// useUnkeyedLiteral records every field of a struct that a composite literal
// sets by position.
func (u *exportUses) useUnkeyedLiteral(fset *token.FileSet, info *types.Info, lit *ast.CompositeLit, site useSite) {
	if len(lit.Elts) == 0 {
		return
	}
	if _, keyed := lit.Elts[0].(*ast.KeyValueExpr); keyed {
		return
	}
	if st := structOf(info.Types[lit].Type); st != nil {
		u.useFields(fset, st, site)
	}
}

// useStructConversion records every field of both structs of a conversion
// between two struct types, which compiles only while the two declare the
// same fields in the same order. It reads the fields of the struct it
// converts from.
func (u *exportUses) useStructConversion(fset *token.FileSet, info *types.Info, call *ast.CallExpr, site useSite) {
	if len(call.Args) != 1 || !info.Types[call.Fun].IsType() {
		return
	}
	to, from := structOf(info.Types[call.Fun].Type), structOf(info.Types[call.Args[0]].Type)
	if to == nil || from == nil || to == from {
		return
	}
	u.useFields(fset, to, site)
	u.useFields(fset, from, site)
	for field := range from.Fields() {
		u.readField(fset, field, site)
	}
}

// structEncoders are the standard encoders that read and set the exported
// fields of a struct by reflection, leave out a field tagged "-", and call a
// type's own Marshal or Unmarshal method instead of reading its fields.
var structEncoders = map[string]bool{"encoding/json": true, "encoding/xml": true}

// useEncodedStructs records the fields of every struct that a call hands to a
// struct encoder. The encoder is the consumer, and it sees only exported
// fields, so a call in the declaring package consumes them too. A call hands a
// struct over when the argument's static type holds it and the parameter is
// one of an encoder function, or one that a function of the calling package
// passes on to such a parameter.
func (u *exportUses) useEncodedStructs(fset *token.FileSet, info *types.Info, calls []siteCall) {
	relays := map[*types.Var]bool{}
	encodes := func(call *ast.CallExpr, arg int) bool {
		fn := calledFunc(info, call)
		if fn == nil || fn.Pkg() == nil {
			return false
		}
		params := fn.Origin().Signature().Params()
		if params.Len() == 0 {
			return false
		}
		return structEncoders[fn.Pkg().Path()] || relays[params.At(min(arg, params.Len()-1))]
	}
	for grew := true; grew; {
		grew = false
		for _, c := range calls {
			for i, arg := range c.call.Args {
				id, ok := ast.Unparen(arg).(*ast.Ident)
				if !ok || !encodes(c.call, i) {
					continue
				}
				if v, ok := info.Uses[id].(*types.Var); ok && !relays[v] {
					relays[v] = true
					grew = true
				}
			}
		}
	}
	for _, c := range calls {
		for i, arg := range c.call.Args {
			if encodes(c.call, i) {
				u.useEncodedFields(fset, info.Types[arg].Type, c.site, map[types.Type]bool{})
			}
		}
	}
}

// useEncodedFields records the fields a struct encoder reaches from a value
// of type t.
func (u *exportUses) useEncodedFields(fset *token.FileSet, t types.Type, site useSite, seen map[types.Type]bool) {
	if t == nil || seen[t] {
		return
	}
	seen[t] = true
	switch t := t.(type) {
	case *types.Alias:
		u.useEncodedFields(fset, types.Unalias(t), site, seen)
	case *types.Named:
		if !encodesItself(t) {
			u.useEncodedFields(fset, t.Underlying(), site, seen)
		}
	case *types.Pointer:
		u.useEncodedFields(fset, t.Elem(), site, seen)
	case *types.Slice:
		u.useEncodedFields(fset, t.Elem(), site, seen)
	case *types.Array:
		u.useEncodedFields(fset, t.Elem(), site, seen)
	case *types.Map:
		u.useEncodedFields(fset, t.Key(), site, seen)
		u.useEncodedFields(fset, t.Elem(), site, seen)
	case *types.Struct:
		for i := range t.NumFields() {
			field := t.Field(i)
			if !field.Exported() || strings.Contains(t.Tag(i), `:"-"`) {
				continue
			}
			u.useField(fset, field, true, site)
			u.readField(fset, field, site)
			u.useEncodedFields(fset, field.Type(), site, seen)
		}
	}
}

// encodesItself reports whether t has a Marshal or Unmarshal method, which a
// struct encoder calls instead of reading the fields of t.
func encodesItself(t *types.Named) bool {
	for method := range types.NewMethodSet(types.NewPointer(t)).Methods() {
		if name := method.Obj().Name(); strings.HasPrefix(name, "Marshal") || strings.HasPrefix(name, "Unmarshal") {
			return true
		}
	}
	return false
}

// calledFunc returns the declared function or method a call names, or nil.
func calledFunc(info *types.Info, call *ast.CallExpr) *types.Func {
	var id *ast.Ident
	switch fun := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		id = fun
	case *ast.SelectorExpr:
		id = fun.Sel
	default:
		return nil
	}
	if fn, ok := info.Uses[id].(*types.Func); ok {
		return fn
	}
	return nil
}

// structOf returns the struct type that t, or the type t points to, is
// declared as, or nil.
func structOf(t types.Type) *types.Struct {
	if t == nil {
		return nil
	}
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	if st, ok := t.Underlying().(*types.Struct); ok {
		return st
	}
	return nil
}

// consume marks every type of an internal package that t mentions as
// consumed, with the types its exported fields mention. An unexported type is
// marked too: another package cannot name it, but holds its values and
// reaches its exported fields and methods.
func (u *exportUses) consume(t types.Type) {
	u.walk(t, typeConsumed)
}

// walk marks every type of an internal package that t mentions as held, and
// as consumed when use says so. The types that an exported method of a
// held type mentions are held and not consumed: another package can obtain
// their values through the method, so their fields are checked, but only a
// production call from another package, whose signature record consumes, shows
// that a consumer asked for them.
func (u *exportUses) walk(t types.Type, use typeUse) {
	if t == nil || u.walked[typeWalk{t, use}] {
		return
	}
	u.walked[typeWalk{t, use}] = true
	switch t := t.(type) {
	case *types.Alias:
		if key, ok := internalTypeKey(t); ok {
			u.hold(key, use)
		}
		u.walk(types.Unalias(t), use)
	case *types.Named:
		if key, ok := packageTypeKey(t.Obj()); ok {
			u.hold(key, use)
			for method := range t.Methods() {
				if method.Exported() {
					u.walk(method.Type(), typeHeld)
				}
			}
		}
		for arg := range t.TypeArgs().Types() {
			u.walk(arg, use)
		}
		u.walk(t.Underlying(), use)
	case *types.Pointer:
		u.walk(t.Elem(), use)
	case *types.Slice:
		u.walk(t.Elem(), use)
	case *types.Array:
		u.walk(t.Elem(), use)
	case *types.Chan:
		u.walk(t.Elem(), use)
	case *types.Map:
		u.walk(t.Key(), use)
		u.walk(t.Elem(), use)
	case *types.Signature:
		u.walk(t.Params(), use)
		u.walk(t.Results(), use)
	case *types.Tuple:
		for v := range t.Variables() {
			u.walk(v.Type(), use)
		}
	case *types.Struct:
		for field := range t.Fields() {
			if field.Exported() {
				u.walk(field.Type(), use)
			}
		}
	case *types.Interface:
		for method := range t.Methods() {
			if method.Exported() {
				u.walk(method.Type(), typeHeld)
			}
		}
	}
}

func (u *exportUses) hold(typeKey string, use typeUse) {
	u.held[typeKey] = true
	if use == typeConsumed {
		u.prod[typeKey] = true
	}
}

// report returns one line per export outside the consumed surface that the
// allowlist does not name and one per allowlist entry that names none, so the
// allowlist cannot go stale.
func (u *exportUses) report(allow map[string]string) []string {
	var keys []string
	for key := range u.decls {
		if owner, field := u.fields[key]; field && !u.held[owner] {
			continue
		}
		consumed := u.prod[u.useKey(key)] || u.prod[u.constTypes[key]]
		if !consumed && (len(u.testUsers[u.useKey(key)]) > 0 || !u.methods[key]) || u.unread(key) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	var lines []string
	for _, key := range keys {
		if _, ok := allow[key]; ok {
			continue
		}
		if u.unread(key) {
			lines = append(lines, fmt.Sprintf("%s: %s is exported but no production code reads it", u.decls[key], key))
			continue
		}
		testUsers, own := u.testUsers[u.useKey(key)], u.own[u.useKey(key)]
		if len(testUsers) == 0 {
			reason := "has no use"
			if own {
				reason = "used only inside its package"
			}
			lines = append(lines, fmt.Sprintf("%s: %s is exported but %s", u.decls[key], key, reason))
			continue
		}
		users := make([]string, 0, len(testUsers))
		for user := range testUsers {
			users = append(users, user)
		}
		slices.Sort(users)
		reason := "used only by tests in "
		if own {
			reason = "used only inside its package and by tests in "
		}
		lines = append(lines, fmt.Sprintf("%s: %s is exported but %s%s", u.decls[key], key, reason, strings.Join(users, ", ")))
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
	if !obj.Exported() {
		return "", false
	}
	return packageTypeKey(obj)
}

// packageTypeKey identifies a type declared at package level in an internal
// package, exported or not.
func packageTypeKey(obj *types.TypeName) (string, bool) {
	if obj.Pkg() == nil || !internalPackage(obj.Pkg().Path()) || obj.Parent() != obj.Pkg().Scope() {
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
