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

const namespaceTextFixtureTable = `
type table struct {
	names []string
	index map[string]int
}

func (t *table) name(id int) string { return t.names[id] }
`

// namespaceTextFixtureDispatch reads through an interface method whose
// implementation leaves its reads to its callers. A fixture appends the last
// declaration of the file, which must not change what the read is.
const namespaceTextFixtureDispatch = `
type orderer interface{ before(a, b string) bool }

type byText struct{}

func (byText) before(a, b string) bool { return a < b }

func dispatches(t *table, o orderer) bool { return o.before(t.name(0), t.name(1)) }

func use(t *table) bool { return dispatches(t, byText{}) }
`

var namespaceTextFixtureDispatchReaders = map[string]namespaceTextReader{
	"p: byText.before": {reads: map[string]int{"orders text": 1}, callerPays: true},
	"p: dispatches":    {reads: map[string]int{"calls p: byText.before": 1}, callers: []string{"p: use"}, paid: "a bound"},
}

// TestNamespaceTextFixtures holds what the analysis reports as a read, what
// it passes as a move, which reads build an error, and what an entry of the
// readers must get right. Each
// want is a part of exactly one failure, and there are no other failures.
func TestNamespaceTextFixtures(t *testing.T) {
	fset := token.NewFileSet()
	standard := importer.ForCompiler(fset, "source", nil)
	unnamed := func(owners ...string) []string {
		for i, owner := range owners {
			owners[i] = "p: " + owner + " reads namespace text and is not named"
		}
		return owners
	}
	paid := func(reads map[string]int, callers ...string) namespaceTextReader {
		return namespaceTextReader{reads: reads, callers: callers, paid: "a bound"}
	}
	callerPays := func(reads map[string]int) namespaceTextReader {
		return namespaceTextReader{reads: reads, callerPays: true}
	}
	for _, fixture := range []struct {
		name    string
		imports string
		source  string
		seeds   []string
		readers map[string]namespaceTextReader
		copies  map[string]string
		movers  map[string]string
		// constructors and formatters are namespaceTextRules.constructors
		// and namespaceTextRules.formatters.
		constructors map[string]string
		formatters   map[string]string
		carriers     map[string]string
		want         []string
	}{
		{
			name: "copying, selecting, slicing and measuring text reads none",
			source: `
type pair struct {
	namespace string
	id        int
}

func moves(t *table) (pair, int, bool) {
	name := t.name(0)
	held := pair{namespace: name}
	copied := append([]string(nil), t.names...)
	part := copied[0][:1]
	var boxed any = held
	_ = boxed
	return held, len(part), name == ""
}
`,
		},
		{
			name:    "every use that is not a move is a read",
			imports: `"cmp"; "sort"; "strings"`,
			source: `
func build(t *table) {
	for id, name := range t.names {
		t.index[name] = id
	}
}

func compares(t *table, a, b int) bool { return t.name(a) == t.name(b) }

func orders(t *table, a, b int) bool { return t.name(a) < t.name(b) }

func switches(t *table, a int, other string) bool {
	switch t.name(a) {
	case other:
		return true
	}
	return false
}

func hashes(t *table, a int) int { return t.index[t.name(a)] }

func looksUp(t *table, uris []string) int {
	found := 0
	for _, uri := range uris {
		if _, ok := t.index[uri]; ok {
			found++
		}
	}
	return found
}

func forgets(t *table, uri string) { delete(t.index, uri) }

func concatenates(t *table, a int) string { return "{" + t.name(a) + "}" }

func readsBytes(t *table, a int) byte { return t.name(a)[0] }

func ranges(t *table, a int) int {
	n := 0
	for range t.name(a) {
		n++
	}
	return n
}

func converts(t *table, a int) []byte { return []byte(t.name(a)) }

func sharesPrefix(t *table, a, b int) bool {
	return strings.HasPrefix(t.name(a), t.name(b)) || strings.Contains(t.name(a), t.name(b))
}

func sorts(t *table) []string {
	sorted := append([]string(nil), t.names...)
	sort.Strings(sorted)
	return sorted
}

func ordersBy(t *table, a, b int) int { return cmp.Compare(t.name(a), t.name(b)) }

func sends(t *table, out chan string) { out <- t.name(0) }

func calls(t *table, less func(a, b string) bool) bool { return less(t.name(0), t.name(1)) }
`,
			want: unnamed("build", "compares", "orders", "switches", "hashes", "looksUp", "forgets", "concatenates", "readsBytes",
				"ranges", "converts", "sharesPrefix", "sorts", "ordersBy", "sends", "calls"),
		},
		{
			name:    "text is followed through a field, a type parameter, an interface and a callback",
			imports: `"slices"; "strings"`,
			source: `
type carried struct{ namespace string }

func carry(t *table) carried { return carried{namespace: t.name(0)} }

func readsCarried(c carried, other string) bool { return c.namespace == other }

func pick[T any](values []T) T { return values[0] }

func readsPicked(t *table, other string) bool { return pick(t.names) == other }

type reader interface{ read(s string) bool }

type first struct{}

func (first) read(s string) bool { return s[0] == 'a' }

func dispatches(t *table, r reader) bool { return r.read(t.name(0)) }

func sortsBy(t *table, ids []int) {
	slices.SortFunc(ids, func(a, b int) int { return strings.Compare(t.name(a), t.name(b)) })
}

var _ = []any{carry, first{}}
`,
			want: unnamed("readsCarried", "readsPicked", "first.read", "sortsBy"),
		},
		{
			name:    "a call of a function whose callers pay is a read by the caller",
			imports: `"cmp"; "slices"`,
			source: `
func compareText(a, b string) int { return cmp.Compare(a, b) }

func compareIDs(t *table, a, b int) int { return compareText(t.name(a), t.name(b)) }

func sorted(t *table, a, b int) bool { return compareIDs(t, a, b) < 0 }

func use(t *table) bool { return sorted(t, 0, 1) }

func insertionIndex(t *table, ids []int, id int) int {
	for i, other := range ids {
		if compareIDs(t, id, other) < 0 {
			return i
		}
	}
	return len(ids)
}

func compareExpectations(t *table, a, b int) int { return cmp.Or(compareText(t.name(a), t.name(b)), cmp.Compare(a, b)) }

func sortsWith(t *table, ids []int) {
	slices.SortFunc(ids, func(a, b int) int { return compareIDs(t, a, b) })
}

var order = compareText
`,
			readers: map[string]namespaceTextReader{
				"p: compareText": callerPays(map[string]int{"hands text to cmp.Compare": 1}),
				"p: compareIDs":  callerPays(map[string]int{"calls p: compareText": 1}),
				"p: sorted":      paid(map[string]int{"calls p: compareIDs": 1}, "p: use"),
			},
			want: unnamed("insertionIndex", "compareExpectations", "sortsWith", "order"),
		},
		{
			name: "a named reader that makes another read fails",
			source: `
func lookupBySymbol(t *table, symbol int, name string) int {
	if symbol != 0 {
		return symbol
	}
	return t.index[name]
}

func lookupByName(t *table, name string) int { return t.index[name] }

func start(t *table, symbol int) int { return lookupByName(t, t.name(symbol)) }

func attribute(t *table, symbol int) int {
	first := lookupBySymbol(t, symbol, t.name(0))
	return first + lookupBySymbol(t, symbol, t.name(1))
}

func run(t *table) int { return start(t, 1) + attribute(t, 1) }
`,
			readers: map[string]namespaceTextReader{
				"p: lookupBySymbol": callerPays(map[string]int{"hashes text": 1}),
				"p: lookupByName":   callerPays(map[string]int{"hashes text": 1}),
				"p: start":          paid(map[string]int{"calls p: lookupBySymbol": 1}, "p: run"),
				"p: attribute":      paid(map[string]int{"calls p: lookupBySymbol": 1}, "p: run"),
			},
			want: []string{
				"p: start makes the reads map[calls p: lookupByName:1]",
				"p: attribute makes the reads map[calls p: lookupBySymbol:2]",
			},
		},
		{
			name:  "a charge the declaration does not call and a user its entry does not name fail",
			seeds: []string{"p: intern(uri)", "p: internUncharged(uri)", "p: find(uri)"},
			source: `
func charge(uri string) bool { return len(uri) < 4096 }

func intern(t *table, uri string) int {
	if !charge(uri) {
		return 0
	}
	return t.index[uri]
}

func internUncharged(t *table, uri string) int { return t.index[uri] }

func find(t *table, uri string) int { return t.index[uri] }

func once(t *table) int { return find(t, "") }

func forEach(t *table, items []string) {
	for range items {
		find(t, "")
	}
}

var _ = []any{intern, internUncharged, once, forEach}
`,
			readers: map[string]namespaceTextReader{
				"p: intern":          {reads: map[string]int{"hashes text": 1}, charge: "p: charge", paid: "a charge"},
				"p: internUncharged": {reads: map[string]int{"hashes text": 1}, charge: "p: charge", paid: "a charge"},
				"p: find":            paid(map[string]int{"hashes text": 1}, "p: once"),
			},
			want: []string{
				"p: internUncharged does not call p: charge",
				`p: find is used by ["p: forEach" "p: once"] and its entry names ["p: once"]`,
			},
		},
		{
			name:    "a declaration that reads only to build an error is named and counts no read",
			imports: `"errors"; "fmt"`,
			source: `
func refuse(t *table, id int) error { return errors.New("no declaration in " + t.name(id)) }

func refuseUnnamed(t *table, id int) error { return errors.New("no declaration in " + t.name(id)) }

func refusePaid(t *table, id int) error { return errors.New("no declaration in " + t.name(id)) }

func located(err error) error { return err }

func refuseFormatted(t *table, id int) error {
	return located(errors.New(fmt.Sprintf("no declaration in %s", (t.name(id)))))
}

func quoted(name string) string { return "'" + name + "'" }

func refusal(label string) error { return errors.New("no declaration in " + label) }

func refuseQuoted(t *table, id int) error { return located(refusal("namespace " + quoted(t.name(id)))) }

type labeler interface{ label(name string) string }

type quoting struct{}

func (quoting) label(name string) string { return "'" + name + "'" }

func refuseLabeled(t *table, l labeler, id int) error {
	return errors.New("no declaration in " + l.label(t.name(id)))
}

func label(t *table, id int) string { return "no declaration in " + t.name(id) }

var _ = label
`,
			readers: map[string]namespaceTextReader{
				"p: quoting.label":   callerPays(map[string]int{"concatenates text": 1}),
				"p: refuseLabeled":   {},
				"p: refuse":          {},
				"p: refusePaid":      {paid: "a bound"},
				"p: refuseFormatted": {},
				"p: quoted":          callerPays(map[string]int{"concatenates text": 1}),
				"p: refuseQuoted":    {},
			},
			constructors: map[string]string{"errors.New": "an error of its text", "p: refusal": "an error that names its label"},
			formatters:   map[string]string{"fmt.Sprintf": "formats its operands"},
			carriers:     map[string]string{"p: located": "the error it is given"},
			want:         append(unnamed("refuseUnnamed", "label"), "p: refusePaid reads only to build an error and names a payment"),
		},
		{
			name:    "a read builds an error only as an argument of a constructor or of a formatter in one, within one expression",
			imports: `"errors"; "fmt"; "strings"`,
			source: `
func early(t *table, id int) error {
	message := "no declaration in " + t.name(id)
	if id == 0 {
		return nil
	}
	return errors.New(message)
}

func hashed(t *table, id int) error { return errors.New(fmt.Sprintf("%d", t.index[t.name(id)])) }

func describe(equal bool) string {
	if equal {
		return "equal"
	}
	return "different"
}

func compared(t *table, id int) error { return errors.New(describe(t.name(id) == t.name(0))) }

func unlisted(t *table, id int) error { return errors.New(strings.ToUpper(t.name(id))) }

func deferred(t *table, id int) error {
	return errors.New(func() string { return "no declaration in " + t.name(id) }())
}

func quoted(name string) string { return "'" + name + "'" }

func measured(t *table, id int) error { return errors.New(fmt.Sprintf("%d", len(quoted(t.name(id))))) }

var _ = []any{early, hashed, compared, unlisted, deferred, measured}
`,
			readers: map[string]namespaceTextReader{
				"p: early":    paid(nil, "p: _"),
				"p: hashed":   paid(nil, "p: _"),
				"p: compared": paid(nil, "p: _"),
				"p: unlisted": paid(nil, "p: _"),
				"p: deferred": paid(nil, "p: _"),
				"p: quoted":   callerPays(map[string]int{"concatenates text": 1}),
				"p: measured": paid(nil, "p: _"),
			},
			constructors: map[string]string{"errors.New": "an error of its text"},
			formatters:   map[string]string{"fmt.Sprintf": "formats its operands"},
			want: []string{
				"p: early makes the reads map[concatenates text:1]",
				"p: hashed makes the reads map[hashes text:1]",
				"p: compared makes the reads map[compares text:1]",
				"p: unlisted makes the reads map[hands text to strings.ToUpper:1]",
				"p: deferred makes the reads map[concatenates text:1]",
				"p: measured makes the reads map[calls p: quoted:1]",
				"fmt.Sprintf is named as a formatter and no read of namespace text builds an error through it",
			},
		},
		{
			name:    "a constructor that returns nil, a variable, a conversion or its named results fails",
			imports: `"errors"; "fmt"`,
			source: `
type refused struct{ label string }

func (r *refused) Error() string { return r.label }

func refusal(label string) error { return &refused{label: label} }

func optional(label string) error {
	if label == "" {
		return nil
	}
	return errors.New("no declaration in " + label)
}

func wrapped(err error, label string) error {
	if label == "" {
		return (err)
	}
	return fmt.Errorf("%s: %w", label, err)
}

func named(label string) (err error) {
	err = errors.New(label)
	return
}

func converted(label string) error {
	if label == "" {
		return error(nil)
	}
	return errors.New(label)
}

func refuse(t *table) error { return refusal("in " + t.name(0)) }

func refuseOptional(t *table) error { return optional("in " + t.name(0)) }

func refuseWrapped(t *table, err error) error { return wrapped(err, "in "+t.name(0)) }

func refuseNamed(t *table) error { return named("in " + t.name(0)) }

func refuseConverted(t *table) error { return converted("in " + t.name(0)) }
`,
			readers: map[string]namespaceTextReader{
				"p: refuse": {}, "p: refuseOptional": {}, "p: refuseWrapped": {}, "p: refuseNamed": {}, "p: refuseConverted": {},
			},
			constructors: map[string]string{
				"p: refusal": "an error of its label", "p: optional": "nothing for no label", "p: wrapped": "the error it is given for no label",
				"p: named": "an error of its label", "p: converted": "nothing for no label",
			},
			want: []string{
				"p: optional is named as a constructor and returns nil, which it does not build there: p.go:",
				"p: wrapped is named as a constructor and returns (err), which it does not build there: p.go:",
				"p: named is named as a constructor and returns its named results: p.go:",
				"p: converted is named as a constructor and returns error(nil), which it does not build there: p.go:",
			},
		},
		{
			name:    "a read in an argument of a call that returns an error and builds none is counted",
			imports: `"errors"`,
			source: `
func check(found int) error {
	if found == 0 {
		return errors.New("none")
	}
	return nil
}

func wrap(err error) error { return err }

func reject(found int, err error) error {
	if found == 0 {
		return err
	}
	return nil
}

func lookup(t *table, name string) int { return t.index[name] }

func nested(t *table) error { return wrap(check(t.index[t.name(0)])) }

func beside(t *table) error { return wrap(reject(lookup(t, t.name(0)), errors.New("rejected"))) }

func attribute(t *table) error {
	first := lookup(t, t.name(0))
	return wrap(reject(first+lookup(t, t.name(1)), errors.New("rejected")))
}

func run(t *table) error { return errors.Join(nested(t), beside(t), attribute(t)) }
`,
			readers: map[string]namespaceTextReader{
				"p: lookup":    callerPays(map[string]int{"hashes text": 1}),
				"p: nested":    paid(nil, "p: run"),
				"p: beside":    paid(nil, "p: run"),
				"p: attribute": paid(map[string]int{"calls p: lookup": 1}, "p: run"),
			},
			want: []string{
				"p: nested makes the reads map[hashes text:1]",
				"p: beside makes the reads map[calls p: lookup:1]",
				"p: attribute makes the reads map[calls p: lookup:2]",
			},
		},
		{
			name:    "a read that builds an error is counted unless the error is returned or assigned, through constructors and carriers alone",
			imports: `"errors"; "fmt"`,
			source: `
func reject(found int, err error) error {
	if found == 0 {
		return err
	}
	return nil
}

func located(err error) error { return err }

func dropped(found int, err error) error {
	if found == 0 {
		return err
	}
	return nil
}

func eager(t *table, ids []int) error {
	for _, id := range ids {
		if err := reject(id, errors.New("no declaration in " + t.name(id))); err != nil {
			return err
		}
	}
	return nil
}

func eagerLocated(t *table, ids []int) error {
	for _, id := range ids {
		if err := reject(id, located(errors.New("no declaration in " + t.name(id)))); err != nil {
			return err
		}
	}
	return nil
}

func described(t *table, id int) string { return errors.New("no declaration in " + t.name(id)).Error() }

func printed(t *table, id int) string { return fmt.Sprint(errors.New("no declaration in " + t.name(id))) }

func listed(t *table, id int) error { return dropped(id, errors.New("no declaration in " + t.name(id))) }

func carried(t *table, id int) error { return (located(errors.New("no declaration in " + t.name(id)))) }

func wrapped(t *table, id int) error {
	return fmt.Errorf("refused: %w", located(errors.New("no declaration in " + t.name(id))))
}

func held(t *table, id int) error {
	err := located(errors.New("no declaration in " + t.name(id)))
	return err
}

var _ = []any{eager, eagerLocated, described, printed, listed, carried, wrapped, held}
`,
			readers: map[string]namespaceTextReader{
				"p: eager":        paid(nil, "p: _"),
				"p: eagerLocated": paid(nil, "p: _"),
				"p: described":    paid(nil, "p: _"),
				"p: printed":      paid(nil, "p: _"),
				"p: listed":       {},
				"p: carried":      {},
				"p: wrapped":      {},
				"p: held":         {},
			},
			constructors: map[string]string{"errors.New": "an error of its text", "fmt.Errorf": "an error of its format and operands"},
			formatters:   map[string]string{"fmt.Sprint": "formats its operands"},
			carriers:     map[string]string{"p: located": "the error it is given", "p: dropped": "the error it is given for nothing found"},
			want: []string{
				"p: eager makes the reads map[concatenates text:1]",
				"p: eagerLocated makes the reads map[concatenates text:1]",
				"p: described makes the reads map[concatenates text:1]",
				"p: printed makes the reads map[concatenates text:1]",
				"p: dropped is named as a carrier and returns nil: p.go:",
				"fmt.Sprint is named as a formatter and no read of namespace text builds an error through it",
			},
		},
		{
			name:    "a call of a function that returns an error and whose callers pay is a read by the caller",
			imports: `"errors"`,
			source: `
func requireOrdered(a, b string) error {
	if a >= b {
		return errors.New("out of order")
	}
	return nil
}

func insertionIndex(t *table, ids []int, id int) int {
	for i, other := range ids {
		if requireOrdered(t.name(id), t.name(other)) == nil {
			return i
		}
	}
	return len(ids)
}

func insertionIndexUnpaid(t *table, ids []int, id int) int {
	for i, other := range ids {
		if requireOrdered(t.name(id), t.name(other)) == nil {
			return i
		}
	}
	return len(ids)
}

func use(t *table) int { return insertionIndex(t, nil, 0) + insertionIndexUnpaid(t, nil, 0) }
`,
			readers: map[string]namespaceTextReader{
				"p: requireOrdered":       callerPays(map[string]int{"orders text": 1}),
				"p: insertionIndex":       paid(map[string]int{"calls p: requireOrdered": 1}, "p: use"),
				"p: insertionIndexUnpaid": {},
			},
			want: []string{
				"p: insertionIndexUnpaid makes the reads map[calls p: requireOrdered:1]",
				"p: insertionIndexUnpaid names 0 of charge, callers and callerPays",
			},
		},
		{
			name:    "a read through an interface method is decided where it is called, before a declaration that builds an error",
			imports: `"errors"`,
			source: namespaceTextFixtureDispatch + `
func last(a string) error { return errors.New("x" + a) }
`,
			readers: namespaceTextFixtureDispatchReaders,
		},
		{
			name: "a read through an interface method is decided where it is called, before a declaration that builds none",
			source: namespaceTextFixtureDispatch + `
func last(a string) int { return len(a) }
`,
			readers: namespaceTextFixtureDispatchReaders,
		},
		{
			name:    "an entry, a seed, a copy, a mover, a constructor, a formatter and a carrier that match nothing fail",
			imports: `"maps"; "slices"`,
			seeds:   []string{"p: table.names", "p: table.missing"},
			source: `
func own(name string) string { return name[:len(name)] }

func keep(t *table, name string) { t.names = append(t.names, own(name)) }

func compares(t *table) bool { return t.name(0) == t.name(1) }

func hashes(t *table) int { return t.index[t.name(0)] }

func orders(t *table) bool { return t.name(0) < t.name(1) }

func idle() {}

func keys(t *table) []string { return slices.Collect(maps.Keys(t.index)) }

var _ = []any{compares, hashes, orders, idle, keep, keys}
`,
			readers: map[string]namespaceTextReader{
				"p: compares": {reads: map[string]int{"compares text": 1}, callers: []string{"p: _"}, callerPays: true},
				"p: hashes":   {reads: map[string]int{"hashes text": 1}, callers: []string{"p: _"}},
				"p: orders":   callerPays(map[string]int{"orders text": 1}),
				"p: idle":     paid(map[string]int{"compares text": 1}),
			},
			copies:       map[string]string{"p: own": "returns the name it is given", "p: gone": "nothing"},
			movers:       map[string]string{"maps.Keys": "yields keys", "maps.Values": "yields values"},
			constructors: map[string]string{"p: keep": "nothing"},
			formatters:   map[string]string{"slices.Collect": "nothing"},
			carriers:     map[string]string{"p: idle": "nothing"},
			want: []string{
				"seed p: table.missing names no field",
				"p: compares names 2 of charge, callers and callerPays",
				"p: hashes does not say what pays for its reads",
				"p: idle is named in namespaceTextReaders and reads no namespace text",
				"p: _ reads namespace text and is not named",
				"p: gone is named as a copy and is no function",
				"maps.Values is named as a mover and nothing calls it",
				"p: keep is named as a constructor",
				"slices.Collect is named as a formatter",
				"p: idle is named as a carrier",
			},
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			source := "package p\n"
			if fixture.imports != "" {
				source += "import (" + fixture.imports + ")\n"
			}
			file, err := parser.ParseFile(fset, "p.go", source+namespaceTextFixtureTable+fixture.source, 0)
			if err != nil {
				t.Fatal(err)
			}
			info := newTextFlowInfo()
			pkg, err := (&types.Config{Importer: standard}).Check("example.test/p", fset, []*ast.File{file}, info)
			if err != nil {
				t.Fatal(err)
			}
			seeds := fixture.seeds
			if seeds == nil {
				seeds = []string{"p: table.names"}
			}
			rules := namespaceTextRules{
				module: "example.test", seeds: seeds, copies: fixture.copies, movers: fixture.movers,
				constructors: fixture.constructors, formatters: fixture.formatters, carriers: fixture.carriers,
			}
			failures := namespaceTextFailures(fset, info, []textFlowPackage{{pkg: pkg, dir: "p", files: []*ast.File{file}}}, rules, fixture.readers)
			for _, want := range fixture.want {
				at := slices.IndexFunc(failures, func(failure string) bool { return strings.Contains(failure, want) })
				if at < 0 {
					t.Errorf("no failure holds %q", want)
					continue
				}
				failures = slices.Delete(failures, at, at+1)
			}
			for _, failure := range failures {
				t.Errorf("unexpected failure: %s", failure)
			}
		})
	}
}
