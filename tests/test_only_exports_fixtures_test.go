package tests_test

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"
)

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

func TestUnexportedSurfaceTypeClassification(t *testing.T) {
	t.Parallel()
	const src = `package p

type ElementFrameRead struct {
	Content contentState
	width   widthState
}

type contentState int

type widthState int

func (ElementFrameRead) State() methodState { return 0 }

type methodState int

type Outer struct {
	promoted
	Named
}

type promoted struct{ Inner innerState }

func (promoted) Via() viaState { return 0 }

type innerState int

type viaState int

type Named struct{ Own int }

func New() result { return 0 }

type result int

func Take(argument) {}

type argument int

var Default varState

type varState int

const Typed constState = 1

type constState int

type Alias = aliased

type aliased int

type Defined []element

type element int

type Reader interface{ Read() readState }

type readState int

type Generic[T any] struct{ Value T }

func Wrap() Generic[typeArgument] { return Generic[typeArgument]{} }

type typeArgument int

type Pair map[string]*[]chan pairState

type pairState int

type Sealed interface{ sealed() sealedState }

type sealedState int

func (hiddenReceiver) Exposed() hiddenResult { return 0 }

type hiddenReceiver struct{ Field hiddenField }

type hiddenResult int

type hiddenField int

func Text[T byteText](T) bool { return false }

type byteText interface{ ~string | ~[]byte }

func Admits[T admitted](T) {}

type admitted interface{ ~string | admittedState }

type admittedState int

func internal() result { return 0 }

func Body() int {
	var r result
	return int(r)
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := (&types.Config{}).Check("m/internal/p", fset, []*ast.File{file}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := unexportedSurfaceTypes(fset, pkg)
	want := []string{
		"p.go:85:6: m/internal/p.Admits names unexported type m/internal/p.admittedState",
		"p.go:47:6: m/internal/p.Alias names unexported type m/internal/p.aliased",
		"p.go:39:5: m/internal/p.Default names unexported type m/internal/p.varState",
		"p.go:51:6: m/internal/p.Defined names unexported type m/internal/p.element",
		"p.go:4:2: m/internal/p.ElementFrameRead.Content names unexported type m/internal/p.contentState",
		"p.go:12:25: m/internal/p.ElementFrameRead.State names unexported type m/internal/p.methodState",
		"p.go:31:6: m/internal/p.New names unexported type m/internal/p.result",
		"p.go:21:23: m/internal/p.Outer.Inner names unexported type m/internal/p.innerState",
		"p.go:23:17: m/internal/p.Outer.Via names unexported type m/internal/p.viaState",
		"p.go:65:6: m/internal/p.Pair names unexported type m/internal/p.pairState",
		"p.go:55:24: m/internal/p.Reader.Read names unexported type m/internal/p.readState",
		"p.go:35:6: m/internal/p.Take names unexported type m/internal/p.argument",
		"p.go:43:7: m/internal/p.Typed names unexported type m/internal/p.constState",
		"p.go:61:6: m/internal/p.Wrap names unexported type m/internal/p.typeArgument",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("report =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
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
