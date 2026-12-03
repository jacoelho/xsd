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
	"maps"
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
	"github.com/jacoelho/xsd/internal/schema.Limits":             "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized compile limits",
	"github.com/jacoelho/xsd/internal/timeratio.WithinControls":  "the timing tests of internal/schema, internal/validate and internal/value bound a workload by its controls through one owner",
	"github.com/jacoelho/xsd/internal/schema.NormalizeOptions":   "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized compile limits",
	"github.com/jacoelho/xsd/internal/validate.Limits":           "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized validation limits",
	"github.com/jacoelho/xsd/internal/validate.NormalizeOptions": "resource_limits_doc_test.go compares docs/RESOURCE_LIMITS.md with the normalized validation limits",
	"github.com/jacoelho/xsd/internal/value.ErrFacet":            "internal/valuebench asserts that a benchmarked rejection is a facet failure, not a lexical one",
}

// constantBlockAllowlist lists the constants whose visibility differs on
// purpose from the other constants of their type in one declaration, with the
// reason.
var constantBlockAllowlist = map[string]string{
	"github.com/jacoelho/xsd/internal/value.varietyDiscarded": "marks a sealed type SealKeeping did not keep; no TypeSpec can carry it, so no consumer can hold or name it",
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
// such a type that share a declaration with a constant production code of
// another package names: a consumer that names one member of a set leaves the
// rest to a default, and a constant no consumer's set holds is its package's
// own. The types a method's signature mentions are consumed only when
// production code of another package calls it: a type that nothing else
// mentions is reported, and its fields are still checked, because another
// package can hold its values. A file of a command that testCommands lists is
// test code under any name.
//
// A method of an exported type is consumed when production code of another
// package names it, or when it satisfies an interface that code outside its
// package declares and production code uses its receiver as. An exported
// method of an unexported type or interface is checked too, because the
// unused lint counts an exported method of a used type as used whoever calls
// it. No other package can name its receiver, so production code of its own
// package consumes it by naming it, and a method only tests name fails; the
// interface rules below apply to it as to any other method. Production code
// of any package uses a type as an interface when it converts a value of the
// type to the interface: as a call argument, an assigned or declared value, a
// result, an element of a composite literal, a sent value, or by a conversion.
// The method then satisfies that interface when the interface has it and is
// declared outside the method's package; when its own package declares the
// interface, the method is consumed only if the interface's method is. A
// method also satisfies an interface that code outside its package asserts an
// interface value to, by a type assertion or a type switch, when production
// code converts the receiver type to any interface: that is how fmt reaches
// String and errors reaches Unwrap. The asserting code is production code of
// the module or a standard-library package it imports, whose function bodies
// are type-checked for this. For an exported receiver type, a use inside the
// method's package alone consumes nothing. A method of an interface is consumed when production code of
// another package calls it, or converts a type declared outside the
// interface's package to the interface.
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
// The constants of one type in one parenthesised declaration, in any package
// of the module that declares the type, are all exported or all unexported,
// apart from those constantBlockAllowlist names: a consumer that can name
// only part of a set handles the rest by elimination or reaches it another
// way. A set without a type of its own, constants of another package's type
// and a member moved to its own declaration are not seen.
//
// A field that another package declares with an enumeration type of an
// internal package must be read for itself by production code: compared,
// switched on, stored elsewhere or used as a receiver. A field whose every
// read is an argument to a function or method of the type's package carries a
// value only to hand it back, and that package can answer from what it
// already holds. An enumeration type has at least two constants and no value
// that production code converts from a value that is not a constant, which
// keeps out an ID type with a few well-known IDs: its values are handles, and
// handing one back is their purpose. A value copied to a variable first is not
// followed, which can only hide a field.
//
// The fields of a struct type written inside another type are not checked. A
// type that is used as an interface only as a type argument, a map key, a
// range variable or a comparison operand, an interface asserted by a
// standard-library package the module does not import directly or by
// reflection, an interface that only the method's own package asserts, and an
// asserted interface whose signatures hold function types with different
// parameter names, are not recognised, which can only report a method, never
// hide one. A struct that reaches an encoder through
// an interface-typed variable, field or result, a type parameter or a
// function of another package, a struct assigned to an unnamed struct type
// without a conversion, and a read by a map keyed on the struct or by
// reflection other than the two encoders, are not recognised, which can only
// report a field, never hide one.
func TestInternalExportsHaveProductionUses(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	commands := make([]string, len(testCommands))
	for i, dir := range testCommands {
		commands[i] = path.Join(module, dir)
	}
	uses := newExportUses(testPackageConsumers, commands)
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "source", nil)
	var imported []string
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
		// from the strict checks. A test package testPackageConsumers names
		// gives production uses, where an unresolved one would report a
		// false finding, so it is checked strictly.
		xtestImp := testVariantImporter{base: imp, path: importPath, pkg: underTest}
		xtest := packageVariant{importPath: importPath + "_test", dir: dir, files: host.XTestGoFiles}
		if slices.Contains(slices.Collect(maps.Values(testPackageConsumers)), importPath) {
			uses.checkStrict(t, fset, xtestImp, xtest)
		} else {
			uses.checkLenient(t, fset, xtestImp, xtest)
		}
		imported = append(imported, host.Imports...)
		for _, cross := range crossBuilds {
			context := build.Default
			context.GOOS, context.GOARCH = cross.goos, cross.goarch
			built, err := context.ImportDir(dir, 0)
			if err != nil || slices.Equal(built.GoFiles, host.GoFiles) {
				continue
			}
			// The source importer resolves imports for the host build, so an
			// import only another build has, such as syscall/js, does not
			// type-check; the uses it leaves resolvable still count.
			uses.checkLenient(t, fset, imp, packageVariant{importPath: importPath, dir: dir, files: built.GoFiles})
			imported = append(imported, built.Imports...)
		}
	}
	slices.Sort(imported)
	for _, importPath := range slices.Compact(imported) {
		uses.checkStandardAssertions(t, fset, imp, importPath)
	}
	for _, line := range uses.report(testOnlyExportAllowlist) {
		t.Error(line)
	}
	for _, line := range uses.reportHandedBackFields() {
		t.Error(line)
	}
	for _, line := range uses.reportMixedConstantBlocks(constantBlockAllowlist) {
		t.Error(line)
	}
}

func TestInternalExportUseClassification(t *testing.T) {
	t.Parallel()
	const encoder = `package json

type Marshaler interface{ MarshalJSON() ([]byte, error) }

func Marshal(v any) ([]byte, error) {
	if m, ok := v.(Marshaler); ok {
		return m.MarshalJSON()
	}
	return nil, nil
}
`
	const prod = `package p

import (
	"encoding/json"
	"fmt"
	"sort"
)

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

type Wrapped struct{}

func (Wrapped) Error() string { return "" }
func (Wrapped) Unwrap() error { return nil }
func (Wrapped) Detail() int   { return 0 }

func Fail() error { return Wrapped{} }

var _ = Wrapped{}.Detail()

type Plain struct{}

func (Plain) Unwrap() error { return nil }

type Label int

func (Label) String() string { return "" }

var _ = fmt.Sprint(Label(0))

type Ordered []int

func (Ordered) Len() int           { return 0 }
func (Ordered) Less(i, j int) bool { return false }
func (Ordered) Swap(i, j int)      {}

func init() { sort.Sort(Ordered{}) }

type Measured interface{ Size() int }

type Box struct{}

func (Box) Size() int { return 0 }

func Measure() Measured { return Box{} }

type Shaped interface{ Area() int }

type Square struct{}

func (Square) Area() int { return 0 }

func area(s Shaped) int { return s.Area() }

var _ = area(Square{})

type Source interface{ Next() int }

func Drain(s Source) int { return s.Next() }

func (hidden) OwnUsed() int { return 8 }

var _ = hidden{}.OwnUsed()

type failure struct{}

func (failure) Error() string { return "" }

func fail() error { return failure{} }

type sizer interface{ Width() int }

type cell struct{}

func (cell) Width() int { return 0 }

func width(s sizer) int { return s.Width() }

var _ = width(cell{})

type idler interface{ Rest() }

type napper struct{}

func (napper) Rest() {}

var _ idler = napper{}

type Mode int

const (
	ModeA Mode = iota
	ModeB
)

func Allowed(Mode) bool { return true }

type Token int

const TokenNone Token = 0

func Accept(Token) {}

type Handle int

const (
	HandleFirst Handle = iota
	HandleSecond
)

func Open(n int) Handle { return Handle(n) }

func Close(Handle) {}

type Shade int

const (
	ShadeLight Shade = iota
	shadeDark
	shadeUnset
	shades = 3
)

type Tone int

const (
	ToneA Tone = iota
	toneNone
)

type grain int

const (
	grainFine grain = iota
	GrainCoarse
)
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
	_ = p.Fail()
	_ p.Wrapped
	_ p.Plain
	_ p.Label
	_ p.Ordered
	_ p.Box
	_ = p.Measure().Size()
	_ p.Shaped
	_ p.Square
	_ = p.Drain(feed{})
)

type feed struct{}

func (feed) Next() int { return 0 }

type holder struct {
	relayed   p.Mode
	compared  p.Mode
	both      p.Mode
	handle    p.Token
	elsewhere p.Mode
	local     int
}

func relay(h holder, to func(p.Mode)) bool {
	p.Accept(h.handle)
	to(h.elsewhere)
	if p.Allowed(h.both) || h.both == p.ModeA {
		return h.compared == p.ModeA
	}
	return p.Allowed((h.relayed)) && h.local == int(p.TokenNone)
}

var _ = p.ShadeLight + p.Shade(p.ToneA) + p.Shade(p.GrainCoarse)

type mode = p.Mode

type aliased struct {
	relayed mode
	opened  p.Handle
}

func relayAliased(a aliased) bool {
	p.Close(a.opened)
	return p.Allowed(a.relayed) && p.Open(0) == p.HandleFirst
}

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

func CommandOnly() int { return 0 }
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
	const command = `package main

import "m/internal/c"

func main() { _ = c.CommandOnly() }
`
	fset := token.NewFileSet()
	parse := func(name, src string) *ast.File {
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	uses := newExportUses(map[string]string{"m/internal/c": "m/harness"}, []string{"m/internal/c/internal/command"})
	imports := fixtureImporter{fixtures: map[string]*types.Package{}, standard: importer.ForCompiler(fset, "source", nil)}
	check := func(importPath string, files ...*ast.File) {
		info := newExportUseInfo()
		pkg, err := (&types.Config{Importer: imports}).Check(importPath, fset, files, info)
		if err != nil {
			t.Fatal(err)
		}
		imports.fixtures[importPath] = pkg
		uses.record(fset, files, info, importPath)
	}
	for _, importPath := range []string{"errors", "fmt", "sort"} {
		uses.checkStandardAssertions(t, fset, imports.standard, importPath)
	}
	check("encoding/json", parse("json.go", encoder))
	check("m/internal/p", parse("p.go", prod), parse("p_test.go", test))
	check("m/q", parse("q.go", consumer))
	check("m/internal/c", parse("c.go", harnessed))
	check("m/harness", parse("harness_test.go", harness))
	check("m/other", parse("other_test.go", otherTest))
	check("m/internal/c/internal/command", parse("main.go", command))
	got := uses.report(map[string]string{"m/internal/p.Gone": "reason"})
	want := []string{
		"c.go:8:6: m/internal/c.CommandOnly is exported but used only by tests in m/internal/c/internal/command",
		"c.go:4:6: m/internal/c.OtherTestOnly is exported but used only by tests in m/other",
		"c.go:6:24: m/internal/c.Row.OtherTestRead is exported but used only by tests in m/other",
		"p.go:75:2: m/internal/p.Encoded.Omitted is exported but has no use",
		"p.go:46:2: m/internal/p.Fields.Assigned is exported but no production code reads it",
		"p.go:47:2: m/internal/p.Fields.Counted is exported but no production code reads it",
		"p.go:51:2: m/internal/p.Fields.OwnAndTest is exported but used only inside its package and by tests in m/internal/p",
		"p.go:50:2: m/internal/p.Fields.OwnOnly is exported but used only inside its package",
		"p.go:48:2: m/internal/p.Fields.Ranged is exported but no production code reads it",
		"p.go:45:2: m/internal/p.Fields.SetOnly is exported but no production code reads it",
		"p.go:49:2: m/internal/p.Fields.TestRead is exported but no production code reads it",
		"p.go:52:2: m/internal/p.Fields.Unused is exported but has no use",
		"p.go:105:6: m/internal/p.Grade is exported but used only inside its package",
		"p.go:107:7: m/internal/p.GradeA is exported but has no use",
		"p.go:23:6: m/internal/p.Hidden is exported but used only inside its package",
		"p.go:103:13: m/internal/p.Kind.Uncalled is exported but has no use",
		"p.go:21:7: m/internal/p.KindA is exported but has no use",
		"p.go:12:6: m/internal/p.OwnOnly is exported but used only inside its package",
		"p.go:131:14: m/internal/p.Plain.Unwrap is exported but has no use",
		"p.go:113:7: m/internal/p.RankA is exported but has no use",
		"p.go:115:24: m/internal/p.Reader.Uncalled is exported but has no use",
		"p.go:64:2: m/internal/p.Received.SetOnly is exported but no production code reads it",
		"p.go:81:26: m/internal/p.SelfEncoded.Raw is exported but has no use",
		"p.go:155:24: m/internal/p.Shaped.Area is exported but used only inside its package",
		"p.go:159:15: m/internal/p.Square.Area is exported but has no use",
		"p.go:25:16: m/internal/p.T.Field is exported but used only by tests in m/internal/p",
		"p.go:27:10: m/internal/p.T.TestOnlyMethod is exported but used only by tests in m/internal/p",
		"p.go:28:10: m/internal/p.T.UnusedMethod is exported but has no use",
		"p.go:87:26: m/internal/p.TestEncoded.Value is exported but used only by tests in m/internal/p",
		"p.go:10:6: m/internal/p.TestOnly is exported but used only by tests in m/internal/p",
		"p.go:89:6: m/internal/p.TestType is exported but used only by tests in m/internal/p",
		"p.go:11:6: m/internal/p.Unused is exported but has no use",
		"p.go:117:6: m/internal/p.Via is exported but used only inside its package",
		"p.go:123:16: m/internal/p.Wrapped.Detail is exported but used only inside its package",
		"p.go:40:22: m/internal/p.chained.Deep is exported but has no use",
		"p.go:32:15: m/internal/p.hidden.Method is exported but used only by tests in m/internal/p",
		"p.go:189:23: m/internal/p.idler.Rest is exported but has no use",
		"p.go:38:15: m/internal/p.leaked.Chain is exported but has no use",
		"p.go:34:27: m/internal/p.leaked.OwnOnly is exported but used only inside its package",
		"p.go:193:15: m/internal/p.napper.Rest is exported but has no use",
		"allowlist entry m/internal/p.Gone matches no export outside the consumed surface; remove it",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("report =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	got = uses.reportHandedBackFields()
	want = []string{
		"q.go:48:2: m/q.holder.relayed holds a m/internal/p.Mode that production code only passes back to m/internal/p",
		"q.go:70:2: m/q.aliased.relayed holds a m/internal/p.Mode that production code only passes back to m/internal/p",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("handed-back fields =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	got = uses.reportMixedConstantBlocks(map[string]string{
		"m/internal/p.shadeUnset": "reason",
		"m/internal/p.toneNone":   "reason",
		"m/internal/p.ModeB":      "reason",
		"m/internal/p.gone":       "reason",
	})
	want = []string{
		"p.go:225:1: the constants of m/internal/p.Shade in one declaration are exported (ShadeLight) and unexported (shadeDark)",
		"p.go:241:1: the constants of m/internal/p.grain in one declaration are exported (GrainCoarse) and unexported (grainFine)",
		"allowlist entry m/internal/p.ModeB names no constant whose visibility differs from its block's; remove it",
		"allowlist entry m/internal/p.gone names no constant whose visibility differs from its block's; remove it",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("mixed constant blocks =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// fixtureImporter imports the packages a fixture has type-checked, and every
// other path from the standard library.
type fixtureImporter struct {
	fixtures map[string]*types.Package
	standard types.Importer
}

func (i fixtureImporter) Import(importPath string) (*types.Package, error) {
	if pkg, ok := i.fixtures[importPath]; ok {
		return pkg, nil
	}
	return i.standard.Import(importPath)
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
// fields production code of any package reads. constDecls maps each checked
// constant to the declaration that holds it. consumers is
// testPackageConsumers, and commands holds the import paths of testCommands,
// whose files are test code under any name. satisfies maps a method to the
// methods of interfaces of its own package that it satisfies where production
// code converts its receiver to them; boxed holds the types production code
// converts to an interface, and asserted the interfaces that code asserts
// interface values to. enumConstants holds the constants of each type that
// its own package declares constants of, and constantBlocks those of one type
// in one parenthesised declaration; converted holds the types production code
// converts a value that is not a constant to. foreignFields maps the position of a
// field whose type another, internal package declares to the field; handedBack
// and inspected hold the positions of those production code reads as an
// argument to that package, and in any other way.
type exportUses struct {
	consumers  map[string]string
	commands   []string
	decls      map[string]string
	fields     map[string]string
	constTypes map[string]string
	constDecls map[string]string
	prod       map[string]bool
	own        map[string]bool
	testUsers  map[string]map[string]bool
	held       map[string]bool
	walked     map[typeWalk]bool
	read       map[string]bool
	satisfies  map[string][]string
	boxed      map[string]boxedType
	asserted   map[string]assertedInterface

	enumConstants  map[string]map[string]bool
	constantBlocks map[string]constantBlock
	converted      map[string]bool
	foreignFields  map[string]foreignField
	handedBack     map[string]bool
	inspected      map[string]bool
}

// constantBlock is the constants of one type in one parenthesised
// declaration: where the declaration stands, the type, and each constant's
// name.
type constantBlock struct {
	pos     string
	typeKey string
	names   map[string]bool
}

// foreignField is a struct field whose type is a named type of an internal
// package other than the one that declares the field.
type foreignField struct {
	name    string
	typeKey string
	owner   string
}

// boxedType is a type that production code converts to an interface: the
// shape of each exported method in its method set, and the export key and
// package of those the guard checks.
type boxedType struct {
	shapes map[string]string
	keys   map[string]string
	pkgs   map[string]string
}

// assertedInterface is an interface type that code of package user asserts an
// interface value to: the shape of each of its methods.
type assertedInterface struct {
	user    string
	methods map[string]string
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

func newExportUses(consumers map[string]string, commands []string) *exportUses {
	return &exportUses{
		consumers:  consumers,
		commands:   commands,
		decls:      map[string]string{},
		fields:     map[string]string{},
		constTypes: map[string]string{},
		constDecls: map[string]string{},
		prod:       map[string]bool{},
		own:        map[string]bool{},
		testUsers:  map[string]map[string]bool{},
		held:       map[string]bool{},
		walked:     map[typeWalk]bool{},
		read:       map[string]bool{},
		satisfies:  map[string][]string{},
		boxed:      map[string]boxedType{},
		asserted:   map[string]assertedInterface{},

		enumConstants:  map[string]map[string]bool{},
		constantBlocks: map[string]constantBlock{},
		converted:      map[string]bool{},
		foreignFields:  map[string]foreignField{},
		handedBack:     map[string]bool{},
		inspected:      map[string]bool{},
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
		site := u.siteFor(obj.Pkg().Path(), useSite{user: user, test: u.testCode(fset, id.Pos(), user)})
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
			u.use(key, obj.Pkg().Path(), methodOfUnexportedType(obj), site)
		}
	}
	var calls []siteCall
	for _, file := range files {
		site := useSite{user: user, test: u.testCode(fset, file.Package, user)}
		if !site.test {
			u.declareFields(fset, file, info)
			u.declareConstants(fset, file, info)
			u.declareForeignFields(fset, file, info)
			u.readForeignFields(fset, info, file, stored)
			u.useAsInterfaces(info, file)
			u.useAssertions(info, file, user)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				u.usePromotingFields(fset, info, n, site)
			case *ast.CompositeLit:
				u.useUnkeyedLiteral(fset, info, n, site)
			case *ast.CallExpr:
				u.useStructConversion(fset, info, n, site)
				u.useValueConversion(info, n, site)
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

// testCode reports whether the code of package user at pos is test code: a
// test file, or any file of a test command.
func (u *exportUses) testCode(fset *token.FileSet, pos token.Pos, user string) bool {
	return slices.Contains(u.commands, user) || strings.HasSuffix(fset.Position(pos).Filename, "_test.go")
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

// checkStandardAssertions type-checks the function bodies of the
// standard-library package importPath, ignoring type errors, and records the
// interfaces it asserts interface values to. A package outside the standard
// library is skipped.
func (u *exportUses) checkStandardAssertions(t *testing.T, fset *token.FileSet, imp types.Importer, importPath string) {
	t.Helper()
	pkg, err := build.Default.Import(importPath, "", 0)
	if err != nil || !pkg.Goroot || len(pkg.GoFiles) == 0 {
		return
	}
	files := parseVariant(t, fset, packageVariant{dir: pkg.Dir, files: pkg.GoFiles})
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Importer: imp, Error: func(error) {}, FakeImportC: true}
	if _, err := conf.Check(importPath, fset, files, info); err != nil {
		t.Logf("type-check %s leniently, first ignored error: %v", importPath, err)
	}
	for _, file := range files {
		u.useAssertions(info, file, importPath)
	}
}

// useAssertions records every interface type that file, of package user,
// asserts an interface value to by a type assertion or a type switch.
func (u *exportUses) useAssertions(info *types.Info, file *ast.File, user string) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.TypeAssertExpr:
			if n.Type != nil {
				u.assert(info.TypeOf(n.Type), user)
			}
		case *ast.TypeSwitchStmt:
			for _, stmt := range n.Body.List {
				clause, ok := stmt.(*ast.CaseClause)
				if !ok {
					continue
				}
				for _, expr := range clause.List {
					u.assert(info.TypeOf(expr), user)
				}
			}
		}
		return true
	})
}

// assert records that code of package user asserts an interface value to t,
// when t is an interface another package's type can implement.
func (u *exportUses) assert(t types.Type, user string) {
	if t == nil {
		return
	}
	if _, param := types.Unalias(t).(*types.TypeParam); param {
		return
	}
	iface, ok := t.Underlying().(*types.Interface)
	if !ok || iface.NumMethods() == 0 {
		return
	}
	methods := map[string]string{}
	id := user
	for method := range iface.Methods() {
		if !method.Exported() {
			return
		}
		methods[method.Name()] = methodShape(method)
		id += " " + method.Name() + methods[method.Name()]
	}
	u.asserted[id] = assertedInterface{user: user, methods: methods}
}

// methodShape writes the parameter and result types of a method without
// their names, so that two type-checks of one signature give one string.
func methodShape(method *types.Func) string {
	sig := method.Signature()
	var b strings.Builder
	b.WriteByte('(')
	for v := range sig.Params().Variables() {
		b.WriteString(types.TypeString(v.Type(), nil))
		b.WriteByte(',')
	}
	if sig.Variadic() {
		b.WriteString("...")
	}
	b.WriteByte(')')
	for v := range sig.Results().Variables() {
		b.WriteString(types.TypeString(v.Type(), nil))
		b.WriteByte(',')
	}
	return b.String()
}

// useAsInterfaces records every conversion of a value to an interface type
// that file makes: a call argument, an assigned or declared value, a result,
// an element of a composite literal, a sent value, and a conversion.
func (u *exportUses) useAsInterfaces(info *types.Info, file *ast.File) {
	ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			fun := info.Types[n.Fun]
			if fun.IsType() {
				if len(n.Args) == 1 {
					u.useAsInterface(info.TypeOf(n.Args[0]), fun.Type)
				}
				break
			}
			if sig, ok := fun.Type.(*types.Signature); ok && !n.Ellipsis.IsValid() {
				u.useEachAsInterface(info, n.Args, func(i int) types.Type { return parameterType(sig, i) })
			}
		case *ast.AssignStmt:
			u.useEachAsInterface(info, n.Rhs, func(i int) types.Type {
				if i < len(n.Lhs) {
					return info.TypeOf(n.Lhs[i])
				}
				return nil
			})
		case *ast.ValueSpec:
			if n.Type != nil {
				declared := info.TypeOf(n.Type)
				u.useEachAsInterface(info, n.Values, func(int) types.Type { return declared })
			}
		case *ast.ReturnStmt:
			if results := enclosingResults(info, stack); results != nil {
				u.useEachAsInterface(info, n.Results, func(i int) types.Type {
					if i < results.Len() {
						return results.At(i).Type()
					}
					return nil
				})
			}
		case *ast.CompositeLit:
			u.useElementsAsInterfaces(info, n)
		case *ast.SendStmt:
			if ch, ok := underlyingOf[*types.Chan](info.TypeOf(n.Chan)); ok {
				u.useAsInterface(info.TypeOf(n.Value), ch.Elem())
			}
		}
		return true
	})
}

// useEachAsInterface records the conversion of each value to the type its
// position is assigned to; one value of several results is spread over the
// positions.
func (u *exportUses) useEachAsInterface(info *types.Info, values []ast.Expr, to func(int) types.Type) {
	if len(values) == 1 {
		if tuple, ok := info.TypeOf(values[0]).(*types.Tuple); ok {
			for i := range tuple.Len() {
				u.useAsInterface(tuple.At(i).Type(), to(i))
			}
			return
		}
	}
	for i, value := range values {
		u.useAsInterface(info.TypeOf(value), to(i))
	}
}

// useElementsAsInterfaces records the conversion of each element of a
// composite literal to the field, element or key type it initialises.
func (u *exportUses) useElementsAsInterfaces(info *types.Info, lit *ast.CompositeLit) {
	t := info.TypeOf(lit)
	if t == nil {
		return
	}
	switch t := t.Underlying().(type) {
	case *types.Struct:
		for i, elt := range lit.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.Ident); ok && info.Uses[key] != nil {
					u.useAsInterface(info.TypeOf(kv.Value), info.Uses[key].Type())
				}
			} else if i < t.NumFields() {
				u.useAsInterface(info.TypeOf(elt), t.Field(i).Type())
			}
		}
	case *types.Slice:
		u.useKeyedElementsAsInterfaces(info, lit, nil, t.Elem())
	case *types.Array:
		u.useKeyedElementsAsInterfaces(info, lit, nil, t.Elem())
	case *types.Map:
		u.useKeyedElementsAsInterfaces(info, lit, t.Key(), t.Elem())
	}
}

func (u *exportUses) useKeyedElementsAsInterfaces(info *types.Info, lit *ast.CompositeLit, key, elem types.Type) {
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			u.useAsInterface(info.TypeOf(kv.Key), key)
			elt = kv.Value
		}
		u.useAsInterface(info.TypeOf(elt), elem)
	}
}

// underlyingOf returns the underlying type of t when it is a T.
func underlyingOf[T types.Type](t types.Type) (T, bool) {
	if t == nil {
		var zero T
		return zero, false
	}
	u, ok := t.Underlying().(T)
	return u, ok
}

// parameterType returns the type an argument at position i of a call of sig
// is assigned to.
func parameterType(sig *types.Signature, i int) types.Type {
	params := sig.Params()
	if sig.Variadic() && i >= params.Len()-1 {
		if variadic, ok := params.At(params.Len() - 1).Type().(*types.Slice); ok {
			return variadic.Elem()
		}
		return nil
	}
	if i < params.Len() {
		return params.At(i).Type()
	}
	return nil
}

// enclosingResults returns the results of the innermost function that
// encloses the node whose ancestors are stack.
func enclosingResults(info *types.Info, stack []ast.Node) *types.Tuple {
	for _, n := range slices.Backward(stack) {
		var t types.Type
		switch n := n.(type) {
		case *ast.FuncLit:
			t = info.TypeOf(n)
		case *ast.FuncDecl:
			if obj := info.Defs[n.Name]; obj != nil {
				t = obj.Type()
			}
		default:
			continue
		}
		if sig, ok := t.(*types.Signature); ok {
			return sig.Results()
		}
		return nil
	}
	return nil
}

// useAsInterface records that production code converts a value of type from
// to the interface type to. Each method of to is satisfied by a method of
// from: when the two are declared in different packages, each consumes the
// other; when one package declares both, the satisfying method is consumed
// only if the interface's method is.
func (u *exportUses) useAsInterface(from, to types.Type) {
	if from == nil || to == nil || types.IsInterface(from) {
		return
	}
	if _, param := types.Unalias(to).(*types.TypeParam); param {
		return
	}
	iface, ok := to.Underlying().(*types.Interface)
	if !ok {
		return
	}
	methods := types.NewMethodSet(from)
	u.box(from, methods)
	for required := range iface.Methods() {
		sel := methods.Lookup(required.Pkg(), required.Name())
		if sel == nil {
			continue
		}
		method, isFunc := sel.Obj().(*types.Func)
		if !isFunc {
			continue
		}
		key, checked := checkedExportKey(method)
		requiredKey, requiredChecked := checkedExportKey(required)
		elsewhere := method.Pkg() == nil || required.Pkg() == nil || method.Pkg().Path() != required.Pkg().Path()
		switch {
		case elsewhere:
			if checked {
				u.prod[key] = true
			}
			if requiredChecked {
				u.prod[requiredKey] = true
			}
		case checked && requiredChecked:
			u.satisfies[key] = append(u.satisfies[key], requiredKey)
		}
	}
}

// box records the method set of a type that production code converts to an
// interface, when the guard checks one of its methods.
func (u *exportUses) box(t types.Type, methods *types.MethodSet) {
	id := types.TypeString(t, nil)
	if _, ok := u.boxed[id]; ok {
		return
	}
	b := boxedType{shapes: map[string]string{}, keys: map[string]string{}, pkgs: map[string]string{}}
	for sel := range methods.Methods() {
		method, isFunc := sel.Obj().(*types.Func)
		if !isFunc || !method.Exported() {
			continue
		}
		b.shapes[method.Name()] = methodShape(method)
		if key, ok := checkedExportKey(method); ok {
			b.keys[method.Name()] = key
			b.pkgs[method.Name()] = method.Pkg().Path()
		}
	}
	if len(b.keys) > 0 {
		u.boxed[id] = b
	}
}

// consumeSatisfyingMethods consumes each method of a boxed type that an
// interface asserted outside its package has, when the type implements that
// interface, and each method that satisfies a consumed interface method of
// its own package.
func (u *exportUses) consumeSatisfyingMethods() {
	for _, b := range u.boxed {
		for _, a := range u.asserted {
			implements := true
			for name, shape := range a.methods {
				if b.shapes[name] != shape {
					implements = false
					break
				}
			}
			if !implements {
				continue
			}
			for name := range a.methods {
				if key, ok := b.keys[name]; ok && b.pkgs[name] != a.user {
					u.prod[key] = true
				}
			}
		}
	}
	for key, required := range u.satisfies {
		if slices.ContainsFunc(required, func(k string) bool { return u.prod[k] }) {
			u.prod[key] = true
		}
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

// declareConstants records the package-level constants file declares whose
// type is a named type of their own package, and the block of each one that a
// parenthesised declaration holds.
func (u *exportUses) declareConstants(fset *token.FileSet, file *ast.File, info *types.Info) {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			values, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, name := range values.Names {
				c, ok := info.Defs[name].(*types.Const)
				if !ok || name.Name == "_" {
					continue
				}
				named, ok := types.Unalias(c.Type()).(*types.Named)
				if !ok || named.Obj().Pkg() != c.Pkg() {
					continue
				}
				typeKey := c.Pkg().Path() + "." + named.Obj().Name()
				if u.enumConstants[typeKey] == nil {
					u.enumConstants[typeKey] = map[string]bool{}
				}
				u.enumConstants[typeKey][c.Name()] = true
				if key, checked := checkedExportKey(c); checked {
					u.constDecls[key] = fset.Position(gen.Pos()).String()
				}
				if !gen.Lparen.IsValid() {
					continue
				}
				pos := fset.Position(gen.Pos()).String()
				block, ok := u.constantBlocks[pos+" "+typeKey]
				if !ok {
					block = constantBlock{pos: pos, typeKey: typeKey, names: map[string]bool{}}
					u.constantBlocks[pos+" "+typeKey] = block
				}
				block.names[c.Name()] = true
			}
		}
	}
}

// declareForeignFields records the fields of every struct type file declares
// at package level whose type is a named type of another, internal package.
func (u *exportUses) declareForeignFields(fset *token.FileSet, file *ast.File, info *types.Info) {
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
			obj := info.Defs[ts.Name]
			if obj == nil {
				continue
			}
			st, ok := obj.Type().Underlying().(*types.Struct)
			if _, literal := ts.Type.(*ast.StructType); !ok || !literal {
				continue
			}
			for field := range st.Fields() {
				typeKey, owner, ok := foreignFieldType(field)
				if !ok {
					continue
				}
				u.foreignFields[fieldUseKey(fset, field)] = foreignField{
					name:    obj.Pkg().Path() + "." + obj.Name() + "." + field.Name(),
					typeKey: typeKey,
					owner:   owner,
				}
			}
		}
	}
}

// useValueConversion records the type that production code converts a value
// that is not a constant to.
func (u *exportUses) useValueConversion(info *types.Info, call *ast.CallExpr, site useSite) {
	if site.test || len(call.Args) != 1 || !info.Types[call.Fun].IsType() || info.Types[call.Args[0]].Value != nil {
		return
	}
	if key, ok := internalTypeKey(types.Unalias(info.Types[call.Fun].Type)); ok {
		u.converted[key] = true
	}
}

// foreignFieldType returns the key and the package of the type of field when
// an internal package other than the field's declares it.
func foreignFieldType(field *types.Var) (typeKey, owner string, ok bool) {
	typeKey, ok = internalTypeKey(types.Unalias(field.Type()))
	if !ok || field.Pkg() == nil {
		return "", "", false
	}
	owner = typeKey[:strings.LastIndexByte(typeKey, '.')]
	return typeKey, owner, owner != field.Pkg().Path()
}

// readForeignFields classifies every read file makes of a field whose type
// another, internal package declares: handed back when the read is an
// argument of a call to a function or method of that package, inspected
// otherwise.
func (u *exportUses) readForeignFields(fset *token.FileSet, info *types.Info, file *ast.File, stored map[*ast.Ident]bool) {
	ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || stored[sel.Sel] {
			return true
		}
		field, ok := info.Uses[sel.Sel].(*types.Var)
		if !ok || !field.IsField() {
			return true
		}
		_, owner, ok := foreignFieldType(field)
		if !ok {
			return true
		}
		if argumentTo(info, sel, stack, owner) {
			u.handedBack[fieldUseKey(fset, field)] = true
		} else {
			u.inspected[fieldUseKey(fset, field)] = true
		}
		return true
	})
}

// argumentTo reports whether expr, whose ancestors are stack, is an argument
// of a call to a function or method that package pkg declares.
func argumentTo(info *types.Info, expr ast.Expr, stack []ast.Node, pkg string) bool {
	for _, parent := range slices.Backward(stack) {
		switch parent := parent.(type) {
		case *ast.ParenExpr:
			expr = parent
			continue
		case *ast.CallExpr:
			fn := calledFunc(info, parent)
			return slices.Contains(parent.Args, expr) && fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == pkg
		}
		return false
	}
	return false
}

// reportHandedBackFields returns one line per field of an enumeration type of
// another package that production code reads only to pass it back to that
// package.
func (u *exportUses) reportHandedBackFields() []string {
	var lines []string
	for pos, field := range u.foreignFields {
		if len(u.enumConstants[field.typeKey]) < 2 || u.converted[field.typeKey] || !u.handedBack[pos] || u.inspected[pos] {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s: %s holds a %s that production code only passes back to %s", pos, field.name, field.typeKey, field.owner))
	}
	slices.Sort(lines)
	return lines
}

// reportMixedConstantBlocks returns one line per block that holds exported
// and unexported constants once those allow names are left out, and one per
// entry of allow that names no constant of a block holding both.
func (u *exportUses) reportMixedConstantBlocks(allow map[string]string) []string {
	var lines []string
	differs := map[string]bool{}
	for _, block := range u.constantBlocks {
		pkg := block.typeKey[:strings.LastIndexByte(block.typeKey, '.')]
		var exported, unexported, allowed []string
		for name := range block.names {
			switch _, ok := allow[pkg+"."+name]; {
			case ok:
				allowed = append(allowed, pkg+"."+name)
			case token.IsExported(name):
				exported = append(exported, name)
			default:
				unexported = append(unexported, name)
			}
		}
		for _, key := range allowed {
			name := key[len(pkg)+1:]
			if token.IsExported(name) && len(unexported) != 0 || !token.IsExported(name) && len(exported) != 0 {
				differs[key] = true
			}
		}
		if len(exported) == 0 || len(unexported) == 0 {
			continue
		}
		slices.Sort(exported)
		slices.Sort(unexported)
		lines = append(lines, fmt.Sprintf("%s: the constants of %s in one declaration are exported (%s) and unexported (%s)",
			block.pos, block.typeKey, strings.Join(exported, ", "), strings.Join(unexported, ", ")))
	}
	slices.Sort(lines)
	var stale []string
	for key := range allow {
		if !differs[key] {
			stale = append(stale, key)
		}
	}
	slices.Sort(stale)
	for _, key := range stale {
		lines = append(lines, fmt.Sprintf("allowlist entry %s names no constant whose visibility differs from its block's; remove it", key))
	}
	return lines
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
	u.consumeSatisfyingMethods()
	named := map[string]bool{}
	for key, decl := range u.constDecls {
		if u.prod[key] {
			named[decl+" "+u.constTypes[key]] = true
		}
	}
	var keys []string
	for key := range u.decls {
		if owner, field := u.fields[key]; field && !u.held[owner] {
			continue
		}
		consumed := u.prod[u.useKey(key)] || u.prod[u.constTypes[key]] && named[u.constDecls[key]+" "+u.constTypes[key]]
		if !consumed || u.unread(key) {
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
// exported method of a type, declared in an internal package.
func checkedExportKey(obj types.Object) (string, bool) {
	if obj == nil || obj.Pkg() == nil || !obj.Exported() || !internalPackage(obj.Pkg().Path()) {
		return "", false
	}
	pkg := obj.Pkg().Path()
	if f, ok := obj.(*types.Func); ok {
		if f.Signature().Recv() == nil {
			return pkg + "." + f.Name(), true
		}
		recv, named := receiverType(f)
		if !named {
			return "", false
		}
		return pkg + "." + recv.Name() + "." + f.Name(), true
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

// receiverType returns the declared type that the receiver of method f
// names, or false for a function or a receiver that names none.
func receiverType(f *types.Func) (*types.TypeName, bool) {
	recv := f.Signature().Recv()
	if recv == nil {
		return nil, false
	}
	t := recv.Type()
	if p, pointer := t.(*types.Pointer); pointer {
		t = p.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return nil, false
	}
	return named.Obj(), true
}

// methodOfUnexportedType reports whether obj is a method whose receiver is an
// unexported type, which only its own package can name.
func methodOfUnexportedType(obj types.Object) bool {
	f, ok := obj.(*types.Func)
	if !ok {
		return false
	}
	recv, named := receiverType(f)
	return named && !recv.Exported()
}

// moduleGoPackageDirs returns every directory of the module holding a Go
// package, outside the directories the go command ignores.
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
		if p != root && goCommandIgnores(entry.Name()) {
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
