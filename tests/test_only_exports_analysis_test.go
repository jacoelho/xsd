package tests_test

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"iter"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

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

// checkLenient type-checks v, logging rather than failing on type errors,
// records the declarations and uses that still resolve, and returns the
// package.
func (u *exportUses) checkLenient(t *testing.T, fset *token.FileSet, imp types.Importer, v packageVariant) *types.Package {
	t.Helper()
	if len(v.files) == 0 {
		return nil
	}
	info := newExportUseInfo()
	files := parseVariant(t, fset, v)
	conf := types.Config{Importer: imp, Error: func(error) {}}
	pkg, err := conf.Check(v.importPath, fset, files, info)
	if err != nil {
		t.Logf("type-check %s leniently, first ignored error: %v", v.importPath, err)
	}
	u.record(fset, files, info, strings.TrimSuffix(v.importPath, "_test"))
	return pkg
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
			interfaceConversions(info, file, u.useAsInterface)
			assertedInterfaceTypes(info, file, func(t types.Type) { u.assert(t, user) })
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
		assertedInterfaceTypes(info, file, func(t types.Type) { u.assert(t, importPath) })
	}
}

// assertedInterfaceTypes calls use with every type that file asserts an
// interface value to by a type assertion or a type switch.
func assertedInterfaceTypes(info *types.Info, file *ast.File, use func(types.Type)) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.TypeAssertExpr:
			if n.Type != nil {
				use(info.TypeOf(n.Type))
			}
		case *ast.TypeSwitchStmt:
			for _, stmt := range n.Body.List {
				clause, ok := stmt.(*ast.CaseClause)
				if !ok {
					continue
				}
				for _, expr := range clause.List {
					use(info.TypeOf(expr))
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

// interfaceConversions calls use with the type of every value file converts
// to an interface type, and that type: a call argument, an assigned or
// declared value, a result, an element of a composite literal, a sent value,
// and a conversion.
func interfaceConversions(info *types.Info, file *ast.File, use func(from, to types.Type)) {
	ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			fun := info.Types[n.Fun]
			if fun.IsType() {
				if len(n.Args) == 1 {
					use(info.TypeOf(n.Args[0]), fun.Type)
				}
				break
			}
			if sig, ok := fun.Type.(*types.Signature); ok && !n.Ellipsis.IsValid() {
				eachConversion(info, n.Args, use, func(i int) types.Type { return parameterType(sig, i) })
			}
		case *ast.AssignStmt:
			eachConversion(info, n.Rhs, use, func(i int) types.Type {
				if i < len(n.Lhs) {
					return info.TypeOf(n.Lhs[i])
				}
				return nil
			})
		case *ast.ValueSpec:
			if n.Type != nil {
				declared := info.TypeOf(n.Type)
				eachConversion(info, n.Values, use, func(int) types.Type { return declared })
			}
		case *ast.ReturnStmt:
			if results := enclosingResults(info, stack); results != nil {
				eachConversion(info, n.Results, use, func(i int) types.Type {
					if i < results.Len() {
						return results.At(i).Type()
					}
					return nil
				})
			}
		case *ast.CompositeLit:
			elementConversions(info, n, use)
		case *ast.SendStmt:
			if ch, ok := underlyingOf[*types.Chan](info.TypeOf(n.Chan)); ok {
				use(info.TypeOf(n.Value), ch.Elem())
			}
		}
		return true
	})
}

// eachConversion calls use with each value's type and the type its position
// is assigned to; one value of several results is spread over the positions.
func eachConversion(info *types.Info, values []ast.Expr, use func(from, to types.Type), to func(int) types.Type) {
	if len(values) == 1 {
		if tuple, ok := info.TypeOf(values[0]).(*types.Tuple); ok {
			for i := range tuple.Len() {
				use(tuple.At(i).Type(), to(i))
			}
			return
		}
	}
	for i, value := range values {
		use(info.TypeOf(value), to(i))
	}
}

// elementConversions calls use with the type of each element of a composite
// literal and the field, element or key type it initialises.
func elementConversions(info *types.Info, lit *ast.CompositeLit, use func(from, to types.Type)) {
	t := info.TypeOf(lit)
	if t == nil {
		return
	}
	switch t := t.Underlying().(type) {
	case *types.Struct:
		for i, elt := range lit.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.Ident); ok && info.Uses[key] != nil {
					use(info.TypeOf(kv.Value), info.Uses[key].Type())
				}
			} else if i < t.NumFields() {
				use(info.TypeOf(elt), t.Field(i).Type())
			}
		}
	case *types.Slice:
		keyedElementConversions(info, lit, nil, t.Elem(), use)
	case *types.Array:
		keyedElementConversions(info, lit, nil, t.Elem(), use)
	case *types.Map:
		keyedElementConversions(info, lit, t.Key(), t.Elem(), use)
	}
}

func keyedElementConversions(info *types.Info, lit *ast.CompositeLit, key, elem types.Type, use func(from, to types.Type)) {
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			use(info.TypeOf(kv.Key), key)
			elt = kv.Value
		}
		use(info.TypeOf(elt), elem)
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
			fn, ok := calledObject(info, parent.Fun).(*types.Func)
			return ok && slices.Contains(parent.Args, expr) && fn.Pkg() != nil && fn.Pkg().Path() == pkg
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
var structEncoders = map[string]bool{"encoding/json": true, "encoding/json/v2": true, "encoding/xml": true}

// useEncodedStructs records the fields of every struct that a call hands to a
// struct encoder. The encoder is the consumer, and it sees only exported
// fields, so a call in the declaring package consumes them too. A call hands a
// struct over when the argument's static type holds it and the parameter is
// one of an encoder function, or one that a function of the calling package
// passes on to such a parameter.
func (u *exportUses) useEncodedStructs(fset *token.FileSet, info *types.Info, calls []siteCall) {
	relays := map[*types.Var]bool{}
	encodes := func(call *ast.CallExpr, arg int) bool {
		fn, ok := calledObject(info, call.Fun).(*types.Func)
		if !ok || fn.Pkg() == nil {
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

// unexportedSurfaceTypes reports each exported package-level declaration of
// pkg that names an unexported named type of pkg, so that another package
// holds values of a type it cannot name: the parameters, results and type
// parameter constraints of an exported function, the type of an exported
// variable or constant, the target of an exported alias, and, for an exported
// type definition, its underlying type with the exported fields of a struct,
// fields promoted through an unexported embedded field included, and the
// exported methods of its method set that it declares or promotes from an
// unexported type, interface methods included. Type arguments
// count. An unexported field and the members of an unexported type are not
// reached from another package, so they are not read.
func unexportedSurfaceTypes(fset *token.FileSet, pkg *types.Package) []string {
	if pkg == nil || pkg.Name() == "main" {
		return nil
	}
	var found []string
	report := func(member types.Object, label string, t types.Type) {
		for _, name := range unexportedTypesIn(pkg, t) {
			found = append(found, fmt.Sprintf("%s: %s.%s names unexported type %s.%s", fset.Position(member.Pos()), pkg.Path(), label, pkg.Path(), name))
		}
	}
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		obj := scope.Lookup(name)
		if !obj.Exported() {
			continue
		}
		switch obj := obj.(type) {
		case *types.Func:
			report(obj, name, obj.Type())
		case *types.Var, *types.Const:
			report(obj, name, obj.Type())
		case *types.TypeName:
			if alias, ok := obj.Type().(*types.Alias); ok {
				report(obj, name, alias.Rhs())
				continue
			}
			named, ok := obj.Type().(*types.Named)
			if !ok {
				continue
			}
			for tp := range named.TypeParams().TypeParams() {
				report(obj, name, constraintTypeSet(pkg, tp.Constraint()))
			}
			switch underlying := named.Underlying().(type) {
			case *types.Struct:
				for field := range promotedFields(underlying, map[*types.Struct]bool{}) {
					report(field, name+"."+field.Name(), field.Type())
				}
			case *types.Interface:
				for embedded := range underlying.EmbeddedTypes() {
					report(obj, name, embedded)
				}
			default:
				report(obj, name, underlying)
			}
			var receiver types.Type = types.NewPointer(named)
			if types.IsInterface(named) {
				receiver = named
			}
			for selection := range types.NewMethodSet(receiver).Methods() {
				if method, ok := selection.Obj().(*types.Func); ok && method.Exported() && declaredOn(method, named) {
					report(method, name+"."+method.Name(), method.Type())
				}
			}
		}
	}
	return found
}

// promotedFields yields the exported fields a value of st offers to another
// package: its own, and those promoted through an unexported embedded field.
// The fields an exported embedded field promotes are its type's to answer for.
func promotedFields(st *types.Struct, seen map[*types.Struct]bool) iter.Seq[*types.Var] {
	return func(yield func(*types.Var) bool) {
		if seen[st] {
			return
		}
		seen[st] = true
		for field := range st.Fields() {
			if field.Exported() && !yield(field) {
				return
			}
			if !field.Embedded() || field.Exported() {
				continue
			}
			if inner := structOf(field.Type()); inner != nil {
				for promoted := range promotedFields(inner, seen) {
					if !yield(promoted) {
						return
					}
				}
			}
		}
	}
}

// declaredOn reports whether method belongs to the surface of named: declared
// on it, or promoted from an unexported type, whose own declaration no check
// reads.
func declaredOn(method *types.Func, named *types.Named) bool {
	recv := types.Unalias(method.Signature().Recv().Type())
	if pointer, ok := recv.(*types.Pointer); ok {
		recv = types.Unalias(pointer.Elem())
	}
	owner, ok := recv.(*types.Named)
	if !ok {
		return true
	}
	return owner.Origin() == named.Origin() || !owner.Obj().Exported()
}

// constraintTypeSet returns the interface a type parameter constraint of pkg
// names when it is unexported: a constraint holds no value, so a caller holds
// only the types its type set admits and the methods it requires mention.
func constraintTypeSet(pkg *types.Package, constraint types.Type) types.Type {
	if named, ok := types.Unalias(constraint).(*types.Named); ok && named.Obj().Pkg() == pkg && !named.Obj().Exported() {
		return named.Underlying()
	}
	return constraint
}

// unexportedTypesIn returns the names of the unexported named types of pkg
// that t mentions without passing through the underlying type of another
// named type, which is that type's own declaration to answer for.
func unexportedTypesIn(pkg *types.Package, t types.Type) []string {
	var names []string
	var walk func(types.Type)
	walk = func(t types.Type) {
		switch t := types.Unalias(t).(type) {
		case *types.Named:
			if obj := t.Obj(); obj.Pkg() == pkg && !obj.Exported() {
				names = append(names, obj.Name())
				return
			}
			for arg := range t.TypeArgs().Types() {
				walk(arg)
			}
		case *types.Pointer:
			walk(t.Elem())
		case *types.Slice:
			walk(t.Elem())
		case *types.Array:
			walk(t.Elem())
		case *types.Chan:
			walk(t.Elem())
		case *types.Map:
			walk(t.Key())
			walk(t.Elem())
		case *types.Signature:
			for tp := range t.TypeParams().TypeParams() {
				walk(constraintTypeSet(pkg, tp.Constraint()))
			}
			for v := range t.Params().Variables() {
				walk(v.Type())
			}
			for v := range t.Results().Variables() {
				walk(v.Type())
			}
		case *types.Struct:
			for field := range promotedFields(t, map[*types.Struct]bool{}) {
				walk(field.Type())
			}
		case *types.Interface:
			for method := range t.ExplicitMethods() {
				if method.Exported() {
					walk(method.Type())
				}
			}
			for embedded := range t.EmbeddedTypes() {
				walk(embedded)
			}
		case *types.Union:
			for term := range t.Terms() {
				walk(term.Type())
			}
		}
	}
	walk(t)
	slices.Sort(names)
	return slices.Compact(names)
}
