package tests_test

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// namespaceTextFlow follows text from the places that first hold a namespace
// name (its seeds) through the packages it is given, and records every place
// the text is read instead of moved. It is flow-insensitive and identifies a
// struct field by its declaration, whichever value holds it: a place that
// receives the text once holds it for good, and a slice, map or pointer of
// text shares what is stored through any copy of it.
//
// A move is what copies the string header and reads no byte: an assignment,
// a composite literal, an argument of a function of the analyzed packages, a
// result, a selection, an element of a container, a substring, a conversion
// between types that hold text, len and cap, and a comparison with a
// constant, which reads at most the constant's length. Every other use is a
// read, so a form of expression the analysis does not know is reported and
// not passed.
//
// The analysis stops following text where a read copies it: into bytes, into
// a concatenation, into an error, and into a package it does not analyze,
// where the hand-off is the read. The node of a map holds its keys and its
// values alike. A call of an interface method reaches the methods of the
// analyzed types that implement the interface, generic types excepted.
type namespaceTextFlow struct {
	fset *token.FileSet
	info *types.Info
	// module is the import path of the module the analyzed packages belong
	// to.
	module string
	// dirs holds the directory of each analyzed package.
	dirs map[*types.Package]string
	// callerPaid holds the functions whose reads their callers pay for: a
	// call of one is a read by the caller.
	callerPaid map[string]bool
	copies     map[string]string
	movers     map[string]string
	// constructors and formatters hold the functions the rules list, each
	// under the name the rules give it.
	constructors map[*types.Func]string
	formatters   map[*types.Func]string
	carriers     map[*types.Func]string
	// unbuilt is namespaceTextAnalysis.unbuilt.
	unbuilt []string
	// declared holds every function the analyzed packages declare.
	declared map[string]bool

	nodes    []textFlowNode
	objects  map[types.Object]int
	exprs    map[textFlowExpr]int
	reached  map[types.Type]int
	compared map[types.Type]int
	holds    map[types.Type]bool
	reads    []namespaceTextRead
	// uses holds, for each analyzed function, the declarations that name it.
	uses map[string]map[string]bool
	// values holds the signature of every function literal and of every
	// analyzed function used as a value: what a call of a function value or
	// a callback of another package can reach.
	values     []*types.Signature
	dynamic    []textFlowDynamicCall
	dispatched []textFlowDispatch
	named      []*types.TypeName
	places     map[string]types.Object

	owner     string
	enclosing []*types.Signature
}

type textFlowNode struct {
	next []int
	// from is the node the text came from, itself for a seed.
	from    int
	tainted bool
}

type textFlowExpr struct {
	expr   ast.Expr
	result int
}

// namespaceTextRead is one read of text by the declaration owner. node is
// the operand whose text is read, or -1 for a read that has no operand.
type namespaceTextRead struct {
	owner    string
	position string
	// line is the file and line of position.
	line  string
	reads string
	// path is how the text reaches the read from a seed.
	path string
	node int
	// written names the functions that write what the read yields into a
	// diagnostic and hand the diagnostic on: the formatters it passes
	// through, the constructor, then the constructors and carriers the
	// diagnostic is an argument of. It is nil for a read that builds no
	// diagnostic.
	written []string
}

// textFlowDynamicCall is a call whose callee is a function value: a call of
// a variable, or a callback that code outside the analyzed packages makes
// with the text it was handed (sources).
type textFlowDynamicCall struct {
	sig *types.Signature
	// target is the function a callback names where it is passed, nil when
	// it is passed as a variable.
	target   *types.Signature
	owner    string
	call     *ast.CallExpr
	args     []int
	sources  []textFlowSource
	callback bool
}

// textFlowSource is a value a call hands over beside a callback.
type textFlowSource struct {
	t    types.Type
	node int
}

// textFlowDispatch is a call of an interface method.
type textFlowDispatch struct {
	receiver types.Type
	method   *types.Func
	call     *ast.CallExpr
	owner    string
	recv     int
	args     []int
	// written is namespaceTextRead.written of a read the call makes.
	written []string
}

type textFlowCallee struct {
	fn      *types.Func
	lit     *ast.FuncLit
	sig     *types.Signature
	recv    ast.Expr
	builtin string
	args    []ast.Expr
}

// textFlowPackage is a type-checked package of an analysis.
type textFlowPackage struct {
	pkg   *types.Package
	dir   string
	files []*ast.File
}

func newTextFlowInfo() *types.Info {
	return &types.Info{
		Defs: make(map[*ast.Ident]types.Object), Uses: make(map[*ast.Ident]types.Object),
		Selections: make(map[*ast.SelectorExpr]*types.Selection), Types: make(map[ast.Expr]types.TypeAndValue),
		Implicits: make(map[ast.Node]types.Object),
	}
}

// namespaceTextRules is what an analysis is told of the code it follows.
type namespaceTextRules struct {
	// module is the import path of the module of the analyzed packages.
	module string
	// seeds name the places that first hold the text: a field as
	// "dir: Type.field", a package variable as "dir: name" and a parameter
	// as "dir: function(parameter)".
	seeds []string
	// callerPaid holds the functions whose reads their callers pay for.
	callerPaid map[string]bool
	// copies holds the analyzed functions that return their argument, or a
	// copy or a part of it, and nothing else, and store nothing through a
	// slice they are given: the result of a call holds what that call was
	// given, whatever other calls were, and a slice passed to one shares
	// nothing with the slices other calls pass. The analysis trusts each.
	copies map[string]string
	// movers holds the functions outside the analyzed packages that move
	// the text they are handed without reading it.
	movers map[string]string
	// constructors holds the functions, analyzed or not, that return a
	// diagnostic built from their arguments whenever they are called. A read
	// builds a diagnostic, and an entry does not count it, when what it
	// yields is an argument of a call of one: the arguments are evaluated
	// once for each diagnostic. One that an analyzed package declares
	// returns a call or a literal from every return, so it returns neither
	// nil nor an error it was given; the analysis trusts what that call
	// returns, and every constructor declared elsewhere.
	constructors map[string]string
	// formatters holds the functions that return text made of the text
	// they are handed: an argument of a call of one goes where the call
	// goes.
	formatters map[string]string
	// carriers holds the functions, analyzed or not, that return an error
	// whenever they are handed one: a diagnostic that is an argument of a
	// call of one goes where the call goes. A diagnostic that is an
	// argument of any other call can be dropped by it, so the reads that
	// built it are counted. One that an analyzed package declares never
	// returns nil; the analysis trusts the rest.
	carriers map[string]string
}

// namespaceTextAnalysis is what an analysis found.
type namespaceTextAnalysis struct {
	reads []namespaceTextRead
	// uses holds, for each function, the declarations that name it.
	uses map[string]map[string]bool
	// declared holds every function the analyzed packages declare.
	declared map[string]bool
	// missing holds the seeds that name no place.
	missing []string
	// unbuilt names each return of a listed constructor that is no call and
	// no literal, with the constructor.
	unbuilt []string
}

// analyzeNamespaceText follows the text of the seeds of rules through
// packages, which share info and the objects of the packages they import.
func analyzeNamespaceText(fset *token.FileSet, info *types.Info, packages []textFlowPackage, rules namespaceTextRules) namespaceTextAnalysis {
	var reads []namespaceTextRead
	var missing []string
	f := &namespaceTextFlow{
		fset: fset, info: info, module: rules.module, dirs: make(map[*types.Package]string),
		callerPaid: rules.callerPaid, copies: rules.copies, movers: rules.movers, declared: make(map[string]bool),
		objects: make(map[types.Object]int), exprs: make(map[textFlowExpr]int),
		reached: make(map[types.Type]int), compared: make(map[types.Type]int), holds: make(map[types.Type]bool),
		uses: make(map[string]map[string]bool), places: make(map[string]types.Object),
	}
	for _, p := range packages {
		f.dirs[p.pkg] = p.dir
	}
	for _, p := range packages {
		f.declare(p)
		for _, dep := range p.pkg.Imports() {
			if dir, ok := strings.CutPrefix(dep.Path(), rules.module+"/"); ok && f.dirs[dep] == "" {
				f.declare(textFlowPackage{pkg: dep, dir: dir})
			}
		}
	}
	f.constructors, f.formatters, f.carriers = f.listed(rules.constructors), f.listed(rules.formatters), f.listed(rules.carriers)
	for _, p := range packages {
		for _, file := range p.files {
			f.file(p.dir, file)
		}
	}
	f.link()
	var queue []int
	for _, seed := range rules.seeds {
		object, declared := f.places[seed]
		if !declared {
			missing = append(missing, seed)
			continue
		}
		queue = append(queue, f.object(object))
	}
	for _, id := range queue {
		f.nodes[id].tainted, f.nodes[id].from = true, id
	}
	for next := 0; next < len(queue); next++ {
		for _, target := range f.nodes[queue[next]].next {
			if !f.nodes[target].tainted {
				f.nodes[target].tainted, f.nodes[target].from = true, queue[next]
				queue = append(queue, target)
			}
		}
	}
	for _, read := range f.reads {
		switch {
		case read.node < 0:
			reads = append(reads, read)
		case f.nodes[read.node].tainted:
			read.path = f.path(read.node)
			reads = append(reads, read)
		}
	}
	return namespaceTextAnalysis{reads: reads, uses: f.uses, declared: f.declared, missing: missing, unbuilt: f.unbuilt}
}

// listed returns the functions that names holds, each under its name there.
// A call is matched by the declaration of its callee, whatever the call
// site looks like.
func (f *namespaceTextFlow) listed(names map[string]string) map[*types.Func]string {
	listed := make(map[*types.Func]string)
	if len(names) == 0 {
		return listed
	}
	for _, objects := range []map[*ast.Ident]types.Object{f.info.Defs, f.info.Uses} {
		for _, object := range objects {
			fn, ok := object.(*types.Func)
			if !ok {
				continue
			}
			name := f.outside(f.functionKey(fn.Origin()))
			if _, named := names[name]; named {
				listed[fn.Origin()] = name
			}
		}
	}
	return listed
}

// declare records the fields of the struct types and the variables that p
// declares at package level, by the name a seed gives them, and the types an
// interface method call can dispatch to.
func (f *namespaceTextFlow) declare(p textFlowPackage) {
	scope := p.pkg.Scope()
	for _, name := range scope.Names() {
		switch object := scope.Lookup(name).(type) {
		case *types.Var:
			f.places[p.dir+": "+name] = object
		case *types.TypeName:
			if structure, ok := object.Type().Underlying().(*types.Struct); ok {
				for field := range structure.Fields() {
					f.places[p.dir+": "+name+"."+field.Name()] = field
				}
			}
		}
	}
	for _, file := range p.files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.TypeSpec:
				if name, ok := f.info.Defs[n.Name].(*types.TypeName); ok {
					f.named = append(f.named, name)
				}
			case *ast.FuncDecl:
				if fn, ok := f.info.Defs[n.Name].(*types.Func); ok {
					f.declared[f.functionKey(fn)] = true
					for param := range fn.Signature().Params().Variables() {
						f.places[f.functionKey(fn)+"("+param.Name()+")"] = param
					}
				}
			}
			return true
		})
	}
}

func (f *namespaceTextFlow) file(dir string, file *ast.File) {
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			fn, ok := f.info.Defs[decl.Name].(*types.Func)
			if !ok {
				continue
			}
			if name, listed := f.constructors[fn]; listed {
				f.requireBuiltReturns(name, decl)
			}
			if name, listed := f.carriers[fn]; listed {
				f.requireNoNilReturn(name, decl)
			}
			f.declaration(f.functionKey(fn), decl, fn.Signature())
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				if spec, ok := spec.(*ast.ValueSpec); ok {
					f.declaration(dir+": "+spec.Names[0].Name, spec, nil)
				}
			}
		}
	}
}

// requireBuiltReturns records in unbuilt every return of the constructor
// decl, listed as name, whose result is no call and no literal: nil, a
// variable or a named result, which can be no diagnostic or one the
// constructor was given.
func (f *namespaceTextFlow) requireBuiltReturns(name string, decl *ast.FuncDecl) {
	if decl.Body == nil {
		return
	}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			at := f.fset.Position(n.Pos()).String()
			if len(n.Results) == 0 {
				f.unbuilt = append(f.unbuilt, name+" is named as a constructor and returns its named results: "+at)
			}
			for _, result := range n.Results {
				if !f.builds(result) {
					f.unbuilt = append(f.unbuilt, name+" is named as a constructor and returns "+types.ExprString(result)+", which it does not build there: "+at)
				}
			}
		}
		return true
	})
}

// requireNoNilReturn records in unbuilt every return of nil by the carrier
// decl, listed as name: there it drops the error it was handed.
func (f *namespaceTextFlow) requireNoNilReturn(name string, decl *ast.FuncDecl) {
	if decl.Body == nil {
		return
	}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			for _, result := range n.Results {
				if f.info.Types[result].IsNil() {
					f.unbuilt = append(f.unbuilt, name+" is named as a carrier and returns nil: "+f.fset.Position(n.Pos()).String())
				}
			}
		}
		return true
	})
}

// builds reports whether e is a call of a function or a literal.
func (f *namespaceTextFlow) builds(e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.CallExpr:
		return !f.info.Types[ast.Unparen(e.Fun)].IsType()
	case *ast.CompositeLit:
		return true
	case *ast.UnaryExpr:
		_, literal := ast.Unparen(e.X).(*ast.CompositeLit)
		return e.Op == token.AND && literal
	}
	return false
}

func (f *namespaceTextFlow) declaration(owner string, root ast.Node, signature *types.Signature) {
	f.owner = owner
	f.enclosing = f.enclosing[:0]
	if signature != nil {
		f.enclosing = append(f.enclosing, signature)
	}
	var stack []ast.Node
	ast.Inspect(root, func(n ast.Node) bool {
		if n == nil {
			if _, literal := stack[len(stack)-1].(*ast.FuncLit); literal {
				f.enclosing = f.enclosing[:len(f.enclosing)-1]
			}
			stack = stack[:len(stack)-1]
			return true
		}
		f.visit(n, stack)
		if literal, ok := n.(*ast.FuncLit); ok {
			signature := signatureOf(f.info.TypeOf(literal))
			f.enclosing = append(f.enclosing, signature)
			f.values = append(f.values, signature)
		}
		stack = append(stack, n)
		return true
	})
}

// path names the variables and fields that carry text to node from its
// seed.
func (f *namespaceTextFlow) path(node int) string {
	names := make(map[int]string, len(f.objects))
	for object, id := range f.objects {
		names[id] = object.Name() + " (" + f.fset.Position(object.Pos()).String() + ")"
	}
	var steps []string
	for {
		if name, named := names[node]; named {
			steps = append(steps, name)
		}
		if f.nodes[node].from == node {
			break
		}
		node = f.nodes[node].from
	}
	slices.Reverse(steps)
	return strings.Join(steps, " -> ")
}

func (f *namespaceTextFlow) node() int {
	f.nodes = append(f.nodes, textFlowNode{})
	return len(f.nodes) - 1
}

func (f *namespaceTextFlow) edge(from, to int) {
	f.nodes[from].next = append(f.nodes[from].next, to)
}

// move makes what from holds reach to, a place of type t. A slice, map,
// pointer or channel of text shares its elements with every copy, so text
// stored through to is also held by from.
func (f *namespaceTextFlow) move(from, to int, t types.Type) {
	f.edge(from, to)
	if sharesText(t) {
		f.edge(to, from)
	}
}

// read records a read by the declaration being visited that builds no
// diagnostic.
func (f *namespaceTextFlow) read(node int, pos token.Pos, reads string) {
	f.record(f.owner, node, pos, reads, nil)
}

func (f *namespaceTextFlow) record(owner string, node int, pos token.Pos, reads string, written []string) {
	position := f.fset.Position(pos)
	f.reads = append(f.reads, namespaceTextRead{
		owner: owner, position: position.String(), line: position.Filename + ":" + strconv.Itoa(position.Line),
		reads: reads, node: node, written: written,
	})
}

// outside names a function or a package that the analysis does not follow,
// without the path of the module.
func (f *namespaceTextFlow) outside(name string) string {
	return strings.TrimPrefix(name, f.module+"/")
}

// written follows the value of e, a child of the last of ancestors, to the
// diagnostic it becomes part of and that diagnostic to the statement that
// returns or assigns it, and returns the functions on the way: the
// formatters the value is an argument of, the constructor, then the
// constructors and carriers the diagnostic is an argument of. The value must
// get to the constructor within one expression, as an operand of a
// concatenation or an argument of a formatter, so that it is evaluated only
// when the constructor is called, and the diagnostic must be the result of a
// return or the value of an assignment, so that no call it is handed to
// drops it. It returns nil for a value or a diagnostic that goes anywhere
// else, whatever the calls around it return.
func (f *namespaceTextFlow) written(e ast.Expr, ancestors []ast.Node) []string {
	var through []string
	built := false
	for _, parent := range slices.Backward(ancestors) {
		switch parent := parent.(type) {
		case *ast.ParenExpr:
			e = parent
		case *ast.BinaryExpr:
			if built || parent.Op != token.ADD || !isString(f.info.TypeOf(parent)) {
				return nil
			}
			e = parent
		case *ast.CallExpr:
			if !slices.Contains(parent.Args, e) || f.info.Types[ast.Unparen(parent.Fun)].IsType() {
				return nil
			}
			fn := f.callee(parent).fn
			if fn == nil {
				return nil
			}
			constructor, constructs := f.constructors[fn.Origin()]
			formatter, formats := f.formatters[fn.Origin()]
			carrier, carries := f.carriers[fn.Origin()]
			switch {
			case constructs:
				through, built = append(through, constructor), true
			case formats && !built:
				through = append(through, formatter)
			case carries && built:
				through = append(through, carrier)
			default:
				return nil
			}
			e = parent
		case *ast.ReturnStmt, *ast.AssignStmt, *ast.ValueSpec:
			if built {
				return through
			}
			return nil
		default:
			return nil
		}
	}
	return nil
}

func isString(t types.Type) bool {
	if t == nil {
		return false
	}
	basic, ok := t.Underlying().(*types.Basic)
	return ok && basic.Info()&types.IsString != 0
}

func signatureOf(t types.Type) *types.Signature {
	signature, ok := t.(*types.Signature)
	if !ok {
		return nil
	}
	return signature
}

func (f *namespaceTextFlow) object(object types.Object) int {
	switch o := object.(type) {
	case *types.Var:
		object = o.Origin()
	case *types.Func:
		object = o.Origin()
	}
	if id, ok := f.objects[object]; ok {
		return id
	}
	id := f.node()
	f.objects[object] = id
	return id
}

func (f *namespaceTextFlow) functionKey(fn *types.Func) string {
	name := fn.Name()
	if signature, ok := fn.Type().(*types.Signature); ok && signature.Recv() != nil {
		receiver := signature.Recv().Type()
		if pointer, ok := types.Unalias(receiver).(*types.Pointer); ok {
			receiver = pointer.Elem()
		}
		if named, ok := types.Unalias(receiver).(*types.Named); ok {
			name = named.Obj().Name() + "." + name
		}
	}
	if fn.Pkg() == nil {
		return name
	}
	if dir, analyzed := f.dirs[fn.Pkg()]; analyzed {
		return dir + ": " + name
	}
	return fn.Pkg().Path() + "." + name
}

var textFlowError = types.Universe.Lookup("error").Type()

// holdsText reports whether a value of type t can hold text or lead to it.
// An error does not: the text of a diagnostic is followed to the function
// that writes it and no further.
func (f *namespaceTextFlow) holdsText(t types.Type) bool {
	if t == nil {
		return false
	}
	if held, known := f.holds[t]; known {
		return held
	}
	held := holdsTextWithin(t, make(map[types.Type]bool))
	f.holds[t] = held
	return held
}

func holdsTextWithin(t types.Type, seen map[types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	if _, parameter := types.Unalias(t).(*types.TypeParam); parameter {
		return true
	}
	switch underlying := t.Underlying().(type) {
	case *types.Basic:
		return underlying.Info()&types.IsString != 0
	case *types.Struct:
		for field := range underlying.Fields() {
			if holdsTextWithin(field.Type(), seen) {
				return true
			}
		}
	case *types.Pointer:
		return holdsTextWithin(underlying.Elem(), seen)
	case *types.Slice:
		return holdsTextWithin(underlying.Elem(), seen)
	case *types.Array:
		return holdsTextWithin(underlying.Elem(), seen)
	case *types.Chan:
		return holdsTextWithin(underlying.Elem(), seen)
	case *types.Map:
		return holdsTextWithin(underlying.Key(), seen) || holdsTextWithin(underlying.Elem(), seen)
	case *types.Interface:
		return !types.Identical(t, textFlowError)
	case *types.Signature:
		for _, tuple := range []*types.Tuple{underlying.Params(), underlying.Results()} {
			for variable := range tuple.Variables() {
				if holdsTextWithin(variable.Type(), seen) {
					return true
				}
			}
		}
	}
	return false
}

// sharesText reports whether a copy of a value of type t shares text
// storage with the original outside any struct field: a slice, map, pointer
// or channel of strings or of interface values.
func sharesText(t types.Type) bool {
	if t == nil {
		return false
	}
	switch underlying := t.Underlying().(type) {
	case *types.Pointer:
		return bareText(underlying.Elem())
	case *types.Slice:
		return bareText(underlying.Elem())
	case *types.Chan:
		return bareText(underlying.Elem())
	case *types.Map:
		return bareText(underlying.Key()) || bareText(underlying.Elem())
	}
	return false
}

func bareText(t types.Type) bool {
	if _, parameter := types.Unalias(t).(*types.TypeParam); parameter {
		return true
	}
	switch underlying := t.Underlying().(type) {
	case *types.Basic:
		return underlying.Info()&types.IsString != 0
	case *types.Interface:
		return !types.Identical(t, textFlowError)
	case *types.Array:
		return bareText(underlying.Elem())
	}
	return sharesText(t)
}

// comparesText reports whether comparing or hashing a value of type t reads
// text: a pointer, slice, map, channel or function compares by identity.
func comparesText(t types.Type) bool {
	if t == nil {
		return false
	}
	if _, parameter := types.Unalias(t).(*types.TypeParam); parameter {
		return true
	}
	switch underlying := t.Underlying().(type) {
	case *types.Basic:
		return underlying.Info()&types.IsString != 0
	case *types.Interface:
		return !types.Identical(t, textFlowError)
	case *types.Array:
		return comparesText(underlying.Elem())
	case *types.Struct:
		for field := range underlying.Fields() {
			if comparesText(field.Type()) {
				return true
			}
		}
	}
	return false
}

// reach returns the node of everything a value of type t leads to: its
// fields, and those of what it points to or contains.
func (f *namespaceTextFlow) reach(t types.Type) int {
	if id, ok := f.reached[t]; ok {
		return id
	}
	id := f.node()
	f.reached[t] = id
	from := func(element types.Type) {
		if f.holdsText(element) {
			f.edge(f.reach(element), id)
		}
	}
	switch underlying := t.Underlying().(type) {
	case *types.Struct:
		for field := range underlying.Fields() {
			if f.holdsText(field.Type()) {
				f.edge(f.object(field), id)
				from(field.Type())
			}
		}
	case *types.Pointer:
		from(underlying.Elem())
	case *types.Slice:
		from(underlying.Elem())
	case *types.Array:
		from(underlying.Elem())
	case *types.Chan:
		from(underlying.Elem())
	case *types.Map:
		from(underlying.Key())
		from(underlying.Elem())
	}
	return id
}

// comparison returns the node of the text that comparing or hashing e
// reads: e itself, or for a struct or an array the fields compared with it.
func (f *namespaceTextFlow) comparison(e ast.Expr) int {
	t := f.info.TypeOf(e)
	switch t.Underlying().(type) {
	case *types.Struct, *types.Array:
		return f.comparedFields(t)
	}
	return f.expr(e, 0)
}

func (f *namespaceTextFlow) comparedFields(t types.Type) int {
	if id, ok := f.compared[t]; ok {
		return id
	}
	id := f.node()
	f.compared[t] = id
	switch underlying := t.Underlying().(type) {
	case *types.Struct:
		for field := range underlying.Fields() {
			if comparesText(field.Type()) {
				f.edge(f.object(field), id)
				f.edge(f.comparedFields(field.Type()), id)
			}
		}
	case *types.Array:
		f.edge(f.comparedFields(underlying.Elem()), id)
	}
	return id
}

func (f *namespaceTextFlow) resultType(e ast.Expr, result int) types.Type {
	t := f.info.TypeOf(e)
	if tuple, ok := t.(*types.Tuple); ok {
		if result >= tuple.Len() {
			return nil
		}
		return tuple.At(result).Type()
	}
	if result != 0 {
		return nil
	}
	return t
}

func (f *namespaceTextFlow) variable(e ast.Expr) (types.Object, bool) {
	switch e := e.(type) {
	case *ast.Ident:
		v, ok := f.info.ObjectOf(e).(*types.Var)
		return v, ok
	case *ast.SelectorExpr:
		v, ok := f.info.ObjectOf(e.Sel).(*types.Var)
		return v, ok
	}
	return nil, false
}

// expr returns the node of result of e, which the places e reads reach.
func (f *namespaceTextFlow) expr(e ast.Expr, result int) int {
	key := textFlowExpr{e, result}
	if id, ok := f.exprs[key]; ok {
		return id
	}
	id := f.node()
	f.exprs[key] = id
	t := f.resultType(e, result)
	if !f.holdsText(t) {
		return id
	}
	f.edge(f.reach(t), id)
	switch e := e.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if object, ok := f.variable(e); ok {
			f.move(f.object(object), id, t)
		}
		if fn, ok := f.function(e); ok {
			f.yields(fn.Origin().Type(), id)
		}
	case *ast.FuncLit:
		f.yields(t, id)
	case *ast.ParenExpr:
		f.move(f.expr(e.X, result), id, t)
	case *ast.IndexExpr:
		f.move(f.expr(e.X, 0), id, t)
	case *ast.SliceExpr:
		f.move(f.expr(e.X, 0), id, t)
	case *ast.StarExpr:
		f.move(f.expr(e.X, 0), id, t)
	case *ast.TypeAssertExpr:
		f.move(f.expr(e.X, 0), id, t)
	case *ast.UnaryExpr:
		f.edge(f.expr(e.X, 0), id)
		if e.Op == token.AND {
			if place, ok := f.place(e.X); ok && place >= 0 {
				f.edge(id, place)
			}
		}
	case *ast.CompositeLit:
		for _, element := range e.Elts {
			if pair, ok := element.(*ast.KeyValueExpr); ok {
				if _, isMap := t.Underlying().(*types.Map); isMap {
					f.edge(f.expr(pair.Key, 0), id)
				}
				element = pair.Value
			}
			f.edge(f.expr(element, 0), id)
		}
	case *ast.CallExpr:
		f.callResult(e, result, id)
	}
	return id
}

func (f *namespaceTextFlow) function(e ast.Expr) (*types.Func, bool) {
	switch e := e.(type) {
	case *ast.Ident:
		fn, ok := f.info.Uses[e].(*types.Func)
		return fn, ok
	case *ast.SelectorExpr:
		fn, ok := f.info.Uses[e.Sel].(*types.Func)
		return fn, ok
	}
	return nil, false
}

// yields makes what a function passes to the functions it is given reach
// id, the node of the function as a value: a loop over an iterator receives
// what the iterator yields.
func (f *namespaceTextFlow) yields(function types.Type, id int) {
	signature, ok := function.(*types.Signature)
	if !ok {
		return
	}
	for param := range signature.Params().Variables() {
		if _, callable := param.Type().Underlying().(*types.Signature); callable {
			f.edge(f.object(param), id)
		}
	}
}

// place returns the node of the variable or field that a store to e
// writes, -1 for the blank identifier.
func (f *namespaceTextFlow) place(e ast.Expr) (int, bool) {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		if e.Name == "_" {
			return -1, true
		}
		if object, ok := f.variable(e); ok {
			return f.object(object), true
		}
	case *ast.SelectorExpr:
		if object, ok := f.variable(e); ok {
			return f.object(object), true
		}
	case *ast.IndexExpr:
		return f.place(e.X)
	case *ast.SliceExpr:
		return f.place(e.X)
	case *ast.StarExpr:
		return f.place(e.X)
	}
	return 0, false
}

func (f *namespaceTextFlow) store(destination ast.Expr, source int) {
	place, ok := f.place(destination)
	if !ok {
		f.read(source, destination.Pos(), "stores text where the analysis does not follow it")
		return
	}
	if place < 0 {
		return
	}
	if t := f.info.TypeOf(destination); f.holdsText(t) {
		f.move(source, place, t)
		if selector, ok := ast.Unparen(destination).(*ast.SelectorExpr); ok {
			if field, ok := f.info.ObjectOf(selector.Sel).(*types.Var); ok {
				f.leaves(field, source, destination.Pos())
			}
		}
	}
}

// leaves records as a read a store of text in a field of a struct type that
// a package of the module declares and the analysis does not hold: that
// package reads its own fields.
func (f *namespaceTextFlow) leaves(field *types.Var, source int, pos token.Pos) {
	if !field.IsField() || field.Pkg() == nil || !strings.HasPrefix(field.Pkg().Path(), f.module) {
		return
	}
	if _, analyzed := f.dirs[field.Pkg()]; !analyzed {
		f.read(source, pos, "stores text in a field of "+f.outside(field.Pkg().Path()))
	}
}

func (f *namespaceTextFlow) source(values []ast.Expr, index int) int {
	if len(values) == 1 {
		return f.expr(values[0], index)
	}
	return f.expr(values[index], 0)
}

func (f *namespaceTextFlow) visit(n ast.Node, stack []ast.Node) {
	switch n := n.(type) {
	case *ast.AssignStmt:
		if n.Tok != token.ASSIGN && n.Tok != token.DEFINE {
			return
		}
		for i, destination := range n.Lhs {
			f.store(destination, f.source(n.Rhs, i))
			if index, ok := ast.Unparen(destination).(*ast.IndexExpr); ok {
				if place, placed := f.place(index.X); placed && place >= 0 {
					f.edge(f.expr(index.Index, 0), place)
				}
			}
		}
	case *ast.ValueSpec:
		for i, name := range n.Names {
			if len(n.Values) != 0 {
				f.store(name, f.source(n.Values, i))
			}
		}
	case *ast.ReturnStmt:
		if len(n.Results) == 0 || len(f.enclosing) == 0 {
			return
		}
		results := f.enclosing[len(f.enclosing)-1].Results()
		for i := range results.Len() {
			f.move(f.source(n.Results, i), f.object(results.At(i)), results.At(i).Type())
		}
	case *ast.RangeStmt:
		for _, destination := range []ast.Expr{n.Key, n.Value} {
			if destination != nil {
				f.store(destination, f.expr(n.X, 0))
			}
		}
	case *ast.TypeSwitchStmt:
		assignment, ok := n.Assign.(*ast.AssignStmt)
		if !ok {
			return
		}
		assertion, ok := assignment.Rhs[0].(*ast.TypeAssertExpr)
		if !ok {
			return
		}
		for _, clause := range n.Body.List {
			if object := f.info.Implicits[clause]; object != nil {
				f.move(f.expr(assertion.X, 0), f.object(object), object.Type())
			}
		}
	case *ast.CompositeLit:
		f.literal(n)
	case *ast.CallExpr:
		f.call(n, stack)
	case *ast.Ident:
		f.reference(n, stack)
	}
	if e, ok := n.(ast.Expr); ok {
		f.use(e, stack)
	}
}

// literal stores the elements of a struct literal in its fields.
func (f *namespaceTextFlow) literal(n *ast.CompositeLit) {
	structure, ok := f.info.TypeOf(n).Underlying().(*types.Struct)
	if !ok {
		return
	}
	for i, element := range n.Elts {
		if pair, ok := element.(*ast.KeyValueExpr); ok {
			if key, ok := pair.Key.(*ast.Ident); ok {
				if field, ok := f.info.ObjectOf(key).(*types.Var); ok {
					f.move(f.expr(pair.Value, 0), f.object(field), field.Type())
					f.leaves(field, f.expr(pair.Value, 0), pair.Value.Pos())
				}
			}
			continue
		}
		field := structure.Field(i)
		f.move(f.expr(element, 0), f.object(field), field.Type())
		f.leaves(field, f.expr(element, 0), element.Pos())
	}
}

// reference records a use of a function by name. A function that is not
// called where it is named is a value that a call of a function value can
// reach.
func (f *namespaceTextFlow) reference(name *ast.Ident, stack []ast.Node) {
	fn, ok := f.info.Uses[name].(*types.Func)
	if !ok {
		return
	}
	fn = fn.Origin()
	signature := fn.Signature()
	_, analyzed := f.dirs[fn.Pkg()]
	if !analyzed || interfaceMethod(signature) {
		return
	}
	key := f.functionKey(fn)
	f.used(key, f.owner)
	var expression ast.Expr = name
	at := len(stack) - 1
	if selector, ok := stack[at].(*ast.SelectorExpr); ok && selector.Sel == name {
		expression = selector
		at--
	}
	for ; at >= 0; at-- {
		switch parent := stack[at].(type) {
		case *ast.ParenExpr:
			expression = parent
			continue
		case *ast.IndexExpr:
			if parent.X == expression {
				expression = parent
				continue
			}
		case *ast.IndexListExpr:
			if parent.X == expression {
				expression = parent
				continue
			}
		case *ast.CallExpr:
			if parent.Fun == expression {
				return
			}
		}
		break
	}
	f.values = append(f.values, signature)
	if selector, ok := ast.Unparen(expression).(*ast.SelectorExpr); ok && signature.Recv() != nil {
		if selection := f.info.Selections[selector]; selection != nil && selection.Kind() == types.MethodVal {
			f.move(f.expr(selector.X, 0), f.object(signature.Recv()), signature.Recv().Type())
		}
	}
	if f.callerPaid[key] {
		f.read(-1, name.Pos(), "takes as a value "+key)
	}
}

func (f *namespaceTextFlow) used(function, by string) {
	if f.uses[function] == nil {
		f.uses[function] = make(map[string]bool)
	}
	f.uses[function][by] = true
}

func interfaceMethod(signature *types.Signature) bool {
	return signature.Recv() != nil && types.IsInterface(signature.Recv().Type())
}

// text reports whether e is a value that holds text and is no constant.
func (f *namespaceTextFlow) text(e ast.Expr) bool {
	operand, known := f.info.Types[e]
	return known && operand.IsValue() && operand.Value == nil && !operand.IsNil() && f.holdsText(operand.Type)
}

func (f *namespaceTextFlow) constant(e ast.Expr) bool {
	operand, known := f.info.Types[e]
	return known && (operand.Value != nil || operand.IsNil())
}

// use records the read that the place of e in its parent makes, if any.
func (f *namespaceTextFlow) use(e ast.Expr, stack []ast.Node) {
	if !f.text(e) || len(stack) == 0 {
		return
	}
	switch parent := stack[len(stack)-1].(type) {
	case *ast.BinaryExpr:
		other := parent.X
		if other == e {
			other = parent.Y
		}
		if parent.Op == token.EQL || parent.Op == token.NEQ {
			if !f.constant(other) && comparesText(f.info.TypeOf(e)) {
				f.read(f.comparison(e), e.Pos(), "compares text")
			}
			return
		}
		if parent.Op == token.ADD {
			f.record(f.owner, f.expr(e, 0), e.Pos(), "concatenates text", f.written(e, stack))
			return
		}
		f.read(f.expr(e, 0), e.Pos(), "orders text")
	case *ast.SwitchStmt:
		if parent.Tag != e {
			return
		}
		for _, statement := range parent.Body.List {
			if clause, ok := statement.(*ast.CaseClause); ok && !f.allConstant(clause.List) {
				f.read(f.comparison(e), e.Pos(), "switches on text")
				return
			}
		}
	case *ast.CaseClause:
		if statement, ok := stack[len(stack)-3].(*ast.SwitchStmt); ok && statement.Tag != nil && comparesText(f.info.TypeOf(e)) {
			f.read(f.comparison(e), e.Pos(), "compares text in a case")
		}
	case *ast.IndexExpr:
		switch {
		case parent.Index == e:
			if _, isMap := f.info.TypeOf(parent.X).Underlying().(*types.Map); isMap && comparesText(f.info.TypeOf(e)) {
				f.read(f.comparison(e), e.Pos(), "hashes text")
				f.hashKeys(parent.X, e.Pos())
			}
		case isString(f.info.TypeOf(e)):
			f.read(f.expr(e, 0), e.Pos(), "reads the bytes of text")
		}
	case *ast.RangeStmt:
		if parent.X == e && isString(f.info.TypeOf(e)) {
			f.read(f.expr(e, 0), e.Pos(), "reads the bytes of text")
		}
	case *ast.KeyValueExpr:
		if parent.Key != e {
			return
		}
		if literal, ok := stack[len(stack)-2].(*ast.CompositeLit); ok {
			if _, isMap := f.info.TypeOf(literal).Underlying().(*types.Map); isMap && comparesText(f.info.TypeOf(e)) {
				f.read(f.comparison(e), e.Pos(), "hashes text")
			}
		}
	case *ast.AssignStmt:
		if parent.Tok != token.ASSIGN && parent.Tok != token.DEFINE {
			f.read(f.expr(e, 0), e.Pos(), "concatenates text")
		}
	case *ast.SendStmt:
		if parent.Value == e {
			f.read(f.expr(e, 0), e.Pos(), "sends text on a channel")
		}
	case *ast.SelectorExpr:
		if selection := f.info.Selections[parent]; selection != nil && selection.Kind() != types.FieldVal {
			fn, ok := selection.Obj().(*types.Func)
			if !ok {
				return
			}
			if _, analyzed := f.dirs[fn.Pkg()]; !analyzed || interfaceMethod(fn.Signature()) {
				if !calledAt(stack) {
					f.read(f.expr(e, 0), e.Pos(), "takes as a value a method of text that the analysis does not follow")
				}
			}
		}
	case *ast.CallExpr, *ast.ParenExpr, *ast.StarExpr, *ast.UnaryExpr, *ast.TypeAssertExpr, *ast.SliceExpr,
		*ast.CompositeLit, *ast.ReturnStmt, *ast.ValueSpec, *ast.ExprStmt, *ast.TypeSwitchStmt,
		*ast.GoStmt, *ast.DeferStmt, *ast.IncDecStmt:
	default:
		f.read(f.expr(e, 0), e.Pos(), "uses text in a form the analysis does not follow")
	}
}

// hashKeys records the read of the keys of a map that a lookup in it
// compares with the key looked up. The node of a map holds its keys and its
// values alike, so the keys are known to hold the text only where the values
// hold none.
func (f *namespaceTextFlow) hashKeys(m ast.Expr, pos token.Pos) {
	if table, ok := f.info.TypeOf(m).Underlying().(*types.Map); ok && !f.holdsText(table.Elem()) {
		f.read(f.expr(m, 0), pos, "hashes text")
	}
}

// calledAt reports whether the selector at the top of stack is the function
// of a call.
func calledAt(stack []ast.Node) bool {
	expression := stack[len(stack)-1]
	for at := len(stack) - 2; at >= 0; at-- {
		switch parent := stack[at].(type) {
		case *ast.ParenExpr:
			expression = parent
			continue
		case *ast.CallExpr:
			return parent.Fun == expression
		}
		break
	}
	return false
}

func (f *namespaceTextFlow) allConstant(list []ast.Expr) bool {
	return !slices.ContainsFunc(list, func(e ast.Expr) bool { return !f.constant(e) })
}

func (f *namespaceTextFlow) callee(call *ast.CallExpr) textFlowCallee {
	c := textFlowCallee{args: call.Args}
	c.sig = signatureOf(f.info.TypeOf(call.Fun).Underlying())
	fun := ast.Unparen(call.Fun)
	switch instance := fun.(type) {
	case *ast.IndexExpr:
		if f.info.Types[instance.Index].IsType() {
			fun = instance.X
		}
	case *ast.IndexListExpr:
		fun = instance.X
	}
	switch fun := fun.(type) {
	case *ast.Ident:
		switch object := f.info.Uses[fun].(type) {
		case *types.Builtin:
			c.builtin = object.Name()
		case *types.Func:
			c.fn = object
		}
	case *ast.SelectorExpr:
		if fn, ok := f.info.Uses[fun.Sel].(*types.Func); ok {
			c.fn = fn
			if selection := f.info.Selections[fun]; selection != nil {
				switch selection.Kind() {
				case types.MethodVal:
					c.recv = fun.X
				case types.MethodExpr:
					c.recv, c.args = call.Args[0], call.Args[1:]
				case types.FieldVal:
				}
			}
		}
	case *ast.FuncLit:
		c.lit = fun
	}
	return c
}

// analyzed returns the declared signature of the callee when the analysis
// holds its body: a function or method of an analyzed package, or a function
// literal called where it is written.
func (f *namespaceTextFlow) analyzed(c textFlowCallee) (*types.Signature, bool) {
	if c.lit != nil {
		signature, ok := f.info.TypeOf(c.lit).(*types.Signature)
		return signature, ok
	}
	if c.fn == nil {
		return nil, false
	}
	signature, ok := c.fn.Origin().Type().(*types.Signature)
	if _, analyzed := f.dirs[c.fn.Pkg()]; !ok || !analyzed || interfaceMethod(signature) {
		return nil, false
	}
	return signature, true
}

// operands returns the node of each value a call passes, receiver first.
func (f *namespaceTextFlow) operands(c textFlowCallee) (recv int, args []int) {
	recv = -1
	if c.recv != nil {
		recv = f.expr(c.recv, 0)
	}
	if len(c.args) == 1 {
		if tuple, ok := f.info.TypeOf(c.args[0]).(*types.Tuple); ok {
			for i := range tuple.Len() {
				args = append(args, f.expr(c.args[0], i))
			}
			return recv, args
		}
	}
	for _, arg := range c.args {
		args = append(args, f.expr(arg, 0))
	}
	return recv, args
}

// textOperands returns the operands of a call that hold text.
func (f *namespaceTextFlow) textOperands(c textFlowCallee) []ast.Expr {
	var operands []ast.Expr
	if c.recv != nil && f.text(c.recv) {
		operands = append(operands, c.recv)
	}
	for _, arg := range c.args {
		if tuple, ok := f.info.TypeOf(arg).(*types.Tuple); ok {
			if slices.ContainsFunc(slices.Collect(tuple.Variables()), func(v *types.Var) bool { return f.holdsText(v.Type()) }) {
				operands = append(operands, arg)
			}
			continue
		}
		if f.text(arg) {
			operands = append(operands, arg)
		}
	}
	return operands
}

func (f *namespaceTextFlow) operandNodes(e ast.Expr) []int {
	if tuple, ok := f.info.TypeOf(e).(*types.Tuple); ok {
		nodes := make([]int, tuple.Len())
		for i := range nodes {
			nodes[i] = f.expr(e, i)
		}
		return nodes
	}
	return []int{f.expr(e, 0)}
}

func (f *namespaceTextFlow) bind(signature *types.Signature, recv int, args []int) {
	if recv >= 0 && signature.Recv() != nil {
		f.move(recv, f.object(signature.Recv()), signature.Recv().Type())
	}
	params := signature.Params()
	if params.Len() == 0 {
		return
	}
	for i, arg := range args {
		param := params.At(min(i, params.Len()-1))
		f.move(arg, f.object(param), param.Type())
	}
}

// bindValues passes to a function of copies the arguments that share no
// storage with the caller.
func (f *namespaceTextFlow) bindValues(signature *types.Signature, args []int) {
	params := signature.Params()
	for i, arg := range args {
		if param := params.At(min(i, params.Len()-1)); !sharesText(param.Type()) {
			f.edge(arg, f.object(param))
		}
	}
}

func (f *namespaceTextFlow) call(call *ast.CallExpr, stack []ast.Node) {
	if f.info.Types[ast.Unparen(call.Fun)].IsType() {
		f.conversion(call)
		return
	}
	c := f.callee(call)
	if c.builtin != "" {
		f.builtin(call, c.builtin)
		return
	}
	recv, args := f.operands(c)
	if signature, ok := f.analyzed(c); ok {
		key := ""
		if c.fn != nil {
			key = f.functionKey(c.fn.Origin())
		}
		if _, copies := f.copies[key]; copies {
			f.bindValues(signature, args)
			return
		}
		f.bind(signature, recv, args)
		if f.callerPaid[key] {
			f.callerPaidCall(f.owner, signature, key, call.Pos(), args, f.written(call, stack))
		}
		return
	}
	if c.fn != nil && c.recv != nil {
		if _, declared := f.dirs[c.fn.Pkg()]; declared {
			f.dispatched = append(f.dispatched, textFlowDispatch{
				receiver: f.info.TypeOf(c.recv), method: c.fn, call: call, owner: f.owner, recv: recv, args: args,
				written: f.written(call, stack),
			})
			return
		}
	}
	name := "a function value"
	if c.fn != nil {
		name = f.functionKey(c.fn)
	}
	if _, moves := f.movers[name]; moves {
		f.used(name, f.owner)
	} else {
		within := append(slices.Clip(stack), call)
		for _, operand := range f.textOperands(c) {
			if c.fn == nil && !textual(f.info.TypeOf(operand)) {
				continue
			}
			if c.fn != nil && !readsOperand(c, operand) {
				continue
			}
			for _, node := range f.operandNodes(operand) {
				f.record(f.owner, node, operand.Pos(), "hands text to "+f.outside(name), f.written(operand, within))
			}
		}
	}
	if c.recv != nil {
		if place, ok := f.place(c.recv); ok && place >= 0 {
			for _, arg := range args {
				f.edge(arg, place)
			}
		}
	}
	for i, arg := range c.args {
		signature, ok := f.info.TypeOf(arg).Underlying().(*types.Signature)
		if !ok {
			continue
		}
		var sources []textFlowSource
		for j, other := range c.args {
			if j != i {
				sources = append(sources, textFlowSource{t: f.info.TypeOf(other), node: f.expr(other, 0)})
			}
		}
		if c.recv != nil {
			sources = append(sources, textFlowSource{t: f.info.TypeOf(c.recv), node: recv})
		}
		d := textFlowDynamicCall{sig: signature, owner: f.owner, call: call, sources: sources, callback: true}
		switch arg := ast.Unparen(arg).(type) {
		case *ast.FuncLit:
			d.target = signatureOf(f.info.TypeOf(arg))
		case *ast.Ident, *ast.SelectorExpr:
			if fn, ok := f.function(arg); ok {
				if declared, analyzed := fn.Origin().Type().(*types.Signature); analyzed && !interfaceMethod(declared) {
					if _, analyzed := f.dirs[fn.Pkg()]; analyzed {
						d.target = declared
					}
				}
			}
		}
		f.dynamic = append(f.dynamic, d)
	}
	if c.fn == nil && c.sig != nil {
		f.dynamic = append(f.dynamic, textFlowDynamicCall{sig: c.sig, call: call, args: args})
		if place, ok := f.place(call.Fun); ok && place >= 0 {
			for _, arg := range args {
				f.edge(arg, place)
			}
		}
	}
}

// readsOperand reports whether a function outside the analyzed packages can
// read the text of operand. A generic function can only move a value whose
// type it knows through a type parameter of no constraint, or hand it to a
// callback, which the analysis follows.
func readsOperand(c textFlowCallee, operand ast.Expr) bool {
	signature, ok := c.fn.Origin().Type().(*types.Signature)
	if !ok {
		return true
	}
	if operand == c.recv {
		return signature.Recv() == nil || readsType(signature.Recv().Type(), 0)
	}
	params := signature.Params()
	at := slices.Index(c.args, operand)
	if at < 0 || params.Len() == 0 {
		return true
	}
	param := params.At(min(at, params.Len()-1)).Type()
	if signature.Variadic() && at >= params.Len()-1 {
		if slice, ok := param.(*types.Slice); ok {
			param = slice.Elem()
		}
	}
	return readsType(param, 0)
}

// readsType reports whether code that knows a value by the declared type t
// can read text in it.
func readsType(t types.Type, depth int) bool {
	if depth > 8 {
		return true
	}
	if parameter, ok := types.Unalias(t).(*types.TypeParam); ok {
		constraint, ok := parameter.Constraint().Underlying().(*types.Interface)
		if !ok || constraint.IsComparable() || constraint.NumMethods() != 0 {
			return true
		}
		for embedded := range constraint.EmbeddedTypes() {
			terms := []types.Type{embedded}
			if union, ok := embedded.(*types.Union); ok {
				terms = terms[:0]
				for term := range union.Terms() {
					terms = append(terms, term.Type())
				}
			}
			for _, term := range terms {
				if readsType(term, depth+1) {
					return true
				}
			}
		}
		return false
	}
	switch t := t.(type) {
	case *types.Slice:
		return readsType(t.Elem(), depth+1)
	case *types.Array:
		return readsType(t.Elem(), depth+1)
	case *types.Pointer:
		return readsType(t.Elem(), depth+1)
	case *types.Chan:
		return readsType(t.Elem(), depth+1)
	case *types.Map:
		return readsType(t.Key(), depth+1) || readsType(t.Elem(), depth+1)
	case *types.Signature:
		return false
	case *types.Named:
		arguments := t.TypeArgs()
		if arguments.Len() == 0 {
			return true
		}
		for argument := range arguments.Types() {
			if readsType(argument, depth+1) {
				return true
			}
		}
		return false
	}
	return true
}

// yields reports whether code handed a value of type source can call a
// callback with it or with one of its elements as a parameter of type
// param. A struct field is followed by its declaration and needs no edge.
func yields(source, param types.Type, depth int) bool {
	if source == nil || depth > 8 {
		return false
	}
	if types.Identical(source, param) || types.IsInterface(param) || types.IsInterface(source) {
		return true
	}
	switch underlying := source.Underlying().(type) {
	case *types.Slice:
		return yields(underlying.Elem(), param, depth+1)
	case *types.Array:
		return yields(underlying.Elem(), param, depth+1)
	case *types.Pointer:
		return yields(underlying.Elem(), param, depth+1)
	case *types.Chan:
		return yields(underlying.Elem(), param, depth+1)
	case *types.Map:
		return yields(underlying.Key(), param, depth+1) || yields(underlying.Elem(), param, depth+1)
	case *types.Signature:
		for _, tuple := range []*types.Tuple{underlying.Params(), underlying.Results()} {
			for variable := range tuple.Variables() {
				if yields(variable.Type(), param, depth+1) {
					return true
				}
			}
		}
	}
	return false
}

// textual reports whether a value of type t is text or holds it outside any
// struct field.
func textual(t types.Type) bool {
	if tuple, ok := t.(*types.Tuple); ok {
		for variable := range tuple.Variables() {
			if textual(variable.Type()) {
				return true
			}
		}
		return false
	}
	return bareText(t)
}

// callerPaidCall records the read a call by owner of a function makes when
// its callers pay for its reads. A function that takes text reads what it is
// given, so the call is a read of the text among args; one that takes none
// reads what it finds by a number, and every call is a read.
func (f *namespaceTextFlow) callerPaidCall(owner string, signature *types.Signature, name string, pos token.Pos, args []int, written []string) {
	params := signature.Params()
	takesText := false
	for i, arg := range args {
		if params.Len() == 0 {
			break
		}
		if textual(params.At(min(i, params.Len()-1)).Type()) {
			takesText = true
			f.record(owner, arg, pos, "calls "+name, written)
		}
	}
	if !takesText {
		f.record(owner, -1, pos, "calls "+name, written)
	}
}

// callResult makes what a call returns reach id, the node of its result.
func (f *namespaceTextFlow) callResult(call *ast.CallExpr, result, id int) {
	if f.info.Types[ast.Unparen(call.Fun)].IsType() {
		f.edge(f.expr(call.Args[0], 0), id)
		return
	}
	c := f.callee(call)
	if c.builtin != "" {
		switch c.builtin {
		case "append", "min", "max":
			for _, arg := range c.args {
				f.move(f.expr(arg, 0), id, f.resultType(call, result))
			}
		}
		return
	}
	if signature, ok := f.analyzed(c); ok {
		if c.fn != nil {
			if _, copies := f.copies[f.functionKey(c.fn.Origin())]; copies {
				for _, arg := range c.args {
					f.edge(f.expr(arg, 0), id)
				}
				return
			}
		}
		if result < signature.Results().Len() {
			variable := signature.Results().At(result)
			f.move(f.object(variable), id, variable.Type())
		}
		return
	}
	if c.fn != nil && c.recv != nil {
		if _, declared := f.dirs[c.fn.Pkg()]; declared {
			return
		}
	}
	recv, args := f.operands(c)
	for _, arg := range args {
		f.edge(arg, id)
	}
	if recv >= 0 {
		f.edge(recv, id)
		if place, ok := f.place(c.recv); ok && place >= 0 {
			f.edge(place, id)
		}
	}
}

func (f *namespaceTextFlow) conversion(call *ast.CallExpr) {
	arg := call.Args[0]
	target := f.info.TypeOf(call)
	if !f.text(arg) {
		return
	}
	if !f.holdsText(target) {
		f.read(f.expr(arg, 0), arg.Pos(), "converts text to a type that holds none")
		return
	}
	from, fromStruct := f.info.TypeOf(arg).Underlying().(*types.Struct)
	to, toStruct := target.Underlying().(*types.Struct)
	if fromStruct && toStruct && from != to {
		for i := range from.NumFields() {
			f.move(f.object(from.Field(i)), f.object(to.Field(i)), to.Field(i).Type())
		}
	}
}

func (f *namespaceTextFlow) builtin(call *ast.CallExpr, name string) {
	switch name {
	case "len", "cap", "clear", "close", "new", "make":
	case "append":
		if f.holdsText(f.info.TypeOf(call)) {
			return
		}
		for _, arg := range call.Args[1:] {
			if f.text(arg) {
				f.read(f.expr(arg, 0), arg.Pos(), "copies text to bytes")
			}
		}
	case "copy":
		source := call.Args[1]
		if !f.text(source) {
			return
		}
		if place, ok := f.place(call.Args[0]); ok && place >= 0 && f.holdsText(f.info.TypeOf(call.Args[0])) {
			f.edge(f.expr(source, 0), place)
			return
		}
		f.read(f.expr(source, 0), source.Pos(), "copies text to bytes")
	case "delete":
		if key := call.Args[1]; f.text(key) && comparesText(f.info.TypeOf(key)) {
			f.read(f.comparison(key), key.Pos(), "hashes text")
			f.hashKeys(call.Args[0], key.Pos())
		}
	case "min", "max":
		for _, arg := range call.Args {
			if f.text(arg) {
				f.read(f.expr(arg, 0), arg.Pos(), "orders text")
			}
		}
	default:
		for _, arg := range call.Args {
			if f.text(arg) {
				f.read(f.expr(arg, 0), arg.Pos(), "hands text to "+name)
			}
		}
	}
}

// link joins each call of a function value with the functions used as
// values that have its signature, and each call of an interface method with
// the methods of the analyzed types that implement the interface.
func (f *namespaceTextFlow) link() {
	results := func(call *ast.CallExpr) []int {
		return f.operandNodes(call)
	}
	for _, d := range f.dynamic {
		candidates := f.values
		if d.target != nil {
			candidates = []*types.Signature{d.target}
		}
		for _, signature := range candidates {
			if signature == nil || (d.target == nil && !types.Identical(d.sig, signature)) {
				continue
			}
			if d.callback {
				for param := range signature.Params().Variables() {
					for _, source := range d.sources {
						if yields(source.t, param.Type(), 0) {
							f.edge(source.node, f.object(param))
						}
					}
				}
				for variable := range signature.Results().Variables() {
					for _, result := range results(d.call) {
						f.edge(f.object(variable), result)
					}
					if f.holdsText(variable.Type()) {
						f.record(d.owner, f.object(variable), d.call.Pos(), "hands to another package what a callback returns", nil)
					}
				}
				continue
			}
			f.bind(signature, -1, d.args)
			for i, result := range results(d.call) {
				if i < signature.Results().Len() {
					f.edge(f.object(signature.Results().At(i)), result)
				}
			}
		}
	}
	type dispatch struct {
		receiver types.Type
		method   *types.Func
	}
	implementations := make(map[dispatch][]*types.Func)
	for _, d := range f.dispatched {
		key := dispatch{d.receiver, d.method}
		signatures, known := implementations[key]
		if !known {
			signatures = f.implementations(d.receiver, d.method)
			implementations[key] = signatures
		}
		if len(signatures) == 0 {
			for _, node := range append([]int{d.recv}, d.args...) {
				if node >= 0 {
					f.record(d.owner, node, d.call.Pos(), "hands text to "+d.method.Name()+", which no analyzed type implements", nil)
				}
			}
		}
		for _, implementation := range signatures {
			signature := implementation.Signature()
			f.bind(signature, d.recv, d.args)
			for i, result := range results(d.call) {
				if i < signature.Results().Len() {
					f.edge(f.object(signature.Results().At(i)), result)
				}
			}
			key := f.functionKey(implementation)
			f.used(key, d.owner)
			if f.callerPaid[key] {
				f.callerPaidCall(d.owner, signature, key, d.call.Pos(), d.args, d.written)
			}
		}
	}
}

// implementations returns the declaration of method on each analyzed type
// that implements the interface receiver.
func (f *namespaceTextFlow) implementations(receiver types.Type, method *types.Func) []*types.Func {
	target, ok := receiver.Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	var methods []*types.Func
	for _, name := range f.named {
		named, ok := name.Type().(*types.Named)
		if !ok || named.TypeParams().Len() != 0 || types.IsInterface(named) {
			continue
		}
		pointer := types.NewPointer(named)
		if !types.Implements(pointer, target) {
			continue
		}
		object, _, _ := types.LookupFieldOrMethod(pointer, true, method.Pkg(), method.Name())
		implementation, ok := object.(*types.Func)
		if !ok {
			continue
		}
		if _, analyzed := f.dirs[implementation.Pkg()]; !analyzed {
			continue
		}
		methods = append(methods, implementation.Origin())
	}
	return methods
}
