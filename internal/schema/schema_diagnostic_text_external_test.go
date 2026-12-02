package schema_test

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"sort"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

const (
	diagnosticTextImport = "github.com/jacoelho/xsd/internal/diagnostictext"
	xsderrorsImport      = "github.com/jacoelho/xsd/xsderrors"
)

// TestSchemaDiagnosticsQuoteSchemaText is a lint, not a proof. Schema text
// reaches diagnostics unbounded and unescaped unless it passes through
// internal/diagnostictext, so every non-constant string operand of a schema
// diagnostic message must come from an allowlisted callee, a constant, or a
// local variable whose every assignment is itself allowlisted. A function
// parameter that feeds a message makes the function a sink, so its callers are
// checked instead.
//
// A schema diagnostic is an xsderrors.New call unless its code is a constant
// the catalog files under another category. A code parameter is read at the
// function's callers, and only the messages built under that parameter depend
// on it.
//
// The lint has known gaps: it follows only direct data flow, trusts
// error.Error() and the allowlisted label renderers, and cannot see messages
// built through func values or struct fields. The hostile-value table test
// (schema_diagnostic_bound_external_test.go) is the contract proof; this guard
// only keeps new call sites from bypassing the quoting helpers by accident.
func TestSchemaDiagnosticsQuoteSchemaText(t *testing.T) {
	t.Parallel()
	violations, unused := lintSchemaDiagnostics(loadSchemaPackage(t))
	for _, v := range violations {
		t.Error(v)
	}
	for _, entry := range unused {
		t.Errorf("allowlist entry %s matches no message operand in internal/schema", entry)
	}
}

func TestSchemaDiagnosticLintFixtures(t *testing.T) {
	t.Parallel()
	const header = `package schema

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/xsderrors"
)

var _, _, _, _ = fmt.Sprint, strconv.Itoa, strings.TrimSpace, diagnostictext.ExpandedName

type node struct{ name string; items []string }

func (n node) label() string { return "" }

func schemaParseAt(line, col int, code xsderrors.Code, msg string, cause error) error {
	return xsderrors.New(code, msg, cause)
}

func formatName(s string) string { return diagnostictext.Quote(s) }

`
	tests := []struct {
		name string
		body string
		bad  bool
	}{
		{"constant", `func f() error { return xsderrors.New("schema.xml", "fixed" + "text", nil) }`, false},
		{"quoted", `func f(raw string) error { return xsderrors.New("schema.xml", "bad "+diagnostictext.Quote(raw), nil) }`, false},
		{"int", `func f(n int) error { return xsderrors.New("schema.xml", "bad "+strconv.Itoa(n), nil) }`, false},
		{"error text", `func f(err error) error { return xsderrors.New("schema.xml", err.Error(), nil) }`, false},
		{"label method", `func f(n node) error { return xsderrors.New("schema.xml", "bad "+n.label(), nil) }`, false},
		{"allowlisted local", `func f(raw string) error { l := formatName(raw); return xsderrors.New("schema.xml", "bad "+l, nil) }`, false},
		{"allowlisted sprintf", `func f(raw string, n int) error { return xsderrors.New("schema.xml", fmt.Sprintf("bad %s %d", diagnostictext.Quote(raw), n), nil) }`, false},
		{"parse sink quoted", `func f(raw string) error { return schemaParseAt(1, 1, "schema.xml", "bad "+diagnostictext.Quote(raw), nil) }`, false},
		{"wrapper caller quoted", `func wrap(m string) error { return xsderrors.New("schema.xml", m, nil) }
func f(raw string) error { return wrap(diagnostictext.Quote(raw)) }`, false},
		{"raw identifier", `func f(id string) error { return xsderrors.New("schema.xml", "a"+id, nil) }
func g(n node) error { return f(n.name) }`, true},
		{"raw field", `func f(n node) error { return xsderrors.New("schema.xml", "a"+n.name, nil) }`, true},
		{"raw sprintf", `func f(n node) error { return xsderrors.New("schema.xml", fmt.Sprintf("bad %s", n.name), nil) }`, true},
		{"raw errorf", `func f(n node) error { return fmt.Errorf("bad %s", n.name) }`, true},
		{"variable built", `func f(n node) error { msg := "bad " + n.name; return xsderrors.New("schema.xml", msg, nil) }`, true},
		{"reassigned local", `func f(n node) error { l := formatName(n.name); l += n.name; return xsderrors.New("schema.xml", l, nil) }`, true},
		{"trim bypass", `func f(n node) error { return xsderrors.New("schema.xml", "bad "+strings.TrimSpace(n.name), nil) }`, true},
		{"conversion bypass", `func f(b []byte) error { return xsderrors.New("schema.xml", string(b), nil) }`, true},
		{"wrapper caller raw", `func wrap(m string) error { return xsderrors.New("schema.xml", m, nil) }
func f(n node) error { return wrap("bad " + n.name) }`, true},
		{"raw parse at", `func f(n node) error { return schemaParseAt(1, 1, "schema.xml", "bad "+n.name, nil) }`, true},
		{"unsupported code", `func f(n node) error { return xsderrors.New(xsderrors.CodeUnsupportedXSD11, "bad "+n.name, nil) }`, false},
		{"wrapper given an unsupported code", `func wrap(code xsderrors.Code, m string) error { return xsderrors.New(code, m, nil) }
func f(n node) error { return wrap(xsderrors.CodeUnsupportedXSD11, "bad " + n.name) }`, false},
		{"wrapper given a schema code", `func wrap(code xsderrors.Code, m string) error { return xsderrors.New(code, m, nil) }
func f(n node) error { return wrap(xsderrors.CodeSchemaXML, "bad " + n.name) }`, true},
		{"nested wrapper given a schema code", `func wrap(code xsderrors.Code, m string) error { return xsderrors.New(code, m, nil) }
func outer(m string, code xsderrors.Code) error { return wrap(code, m) }
func f(n node) error { return outer("bad " + n.name, xsderrors.CodeSchemaXML) }`, true},
		{"nested wrapper given an unsupported code", `func wrap(code xsderrors.Code, m string) error { return xsderrors.New(code, m, nil) }
func outer(m string, code xsderrors.Code) error { return wrap(code, m) }
func f(n node) error { return outer("bad " + n.name, xsderrors.CodeUnsupportedXSD11) }`, false},
		{"unlisted code", `func f(n node) error { return xsderrors.New("schema.unlisted", "bad "+n.name, nil) }`, true},
		{"wrapper that also builds a schema diagnostic, given an unsupported code", `func wrap(code xsderrors.Code, m string, limit bool) error {
	if limit { return xsderrors.New(xsderrors.CodeSchemaLimit, m, nil) }
	return xsderrors.New(code, m, nil)
}
func f(n node) error { return wrap(xsderrors.CodeUnsupportedXSD11, "bad " + n.name, false) }`, true},
		{"code the lint cannot read", `func f(n node, codes []xsderrors.Code) error { return xsderrors.New(codes[0], "bad "+n.name, nil) }`, true},
		{"wrapper caller quoted by local", `func wrap(m string) error { return xsderrors.New("schema.xml", m, nil) }
func f(n node) error { q := diagnostictext.Quote(n.name); return wrap("bad " + q) }`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, _ := lintSchemaDiagnostics(checkFixture(t, schemaImportPath, header+tt.body))
			if tt.bad && len(got) == 0 {
				t.Fatal("expected a violation, got none")
			}
			if !tt.bad && len(got) != 0 {
				t.Fatalf("unexpected violations: %v", got)
			}
		})
	}
}

// schemaDiagnosticLabelFuncs render names or enum labels that never carry
// unbounded schema text; formatName delegates to diagnostictext.
var schemaDiagnosticLabelFuncs = map[string]bool{
	"formatName": true, "label": true,
	"missingLabel": true, "facetLabel": true,
}

// schemaDiagnosticFields are struct fields populated from vocabulary constants
// or already-quoted text at construction. The lint does not check the
// constructors, which is one of its known gaps.
var schemaDiagnosticFields = map[string]bool{
	"childOrder.Label":                        true,
	"childRule.ForbiddenMsg":                  true,
	"childRule.OrderMsg":                      true,
	"childRule.DupMsg":                        true,
	"childRule.PrecedingMsg":                  true,
	"childRule.MissingMsg":                    true,
	"childRule.ConflictMsg":                   true,
	"elementAttributeRequirement.message":     true,
	"derivationSetParser.label":               true,
	"substitutionMembershipLabels.MemberName": true,
	"substitutionMembershipLabels.MemberType": true,
	"substitutionMembershipLabels.HeadName":   true,
	"substitutionMembershipLabels.HeadType":   true,
}

var schemaDiagnosticStrconv = map[string]bool{
	"Itoa": true, "FormatInt": true, "FormatUint": true, "Quote": true,
}

type diagnosticLint struct {
	fset    *token.FileSet
	pkg     *types.Package
	info    *types.Info
	assigns map[types.Object][]ast.Expr // nil entry: assignment the lint cannot follow
	params  map[types.Object]paramSlot
	decls   map[*types.Func]*ast.FuncDecl
	sinks   map[*types.Func]map[int]bool
	// codeParams holds, for a function that passes a parameter on as the
	// diagnostic code, the index of that parameter.
	codeParams map[*types.Func]int
	// codeSinks holds the message parameters that reach only diagnostics built
	// under the function's code parameter.
	codeSinks map[*types.Func]map[int]bool
	// underCodeParam is set while the operands of such a diagnostic are checked.
	underCodeParam bool
	changed        bool
	report         bool
	problems       map[string]bool
	// used records the allowlist entries that admitted an operand.
	used map[string]bool
}

type paramSlot struct {
	fn    *types.Func
	index int
}

// lintSchemaDiagnostics returns the violations found in schema and the
// label-function and field allowlist entries that admitted no operand.
func lintSchemaDiagnostics(schema modulePackage) (violations, unused []string) {
	files := schema.files
	l := &diagnosticLint{
		fset: schema.fset, pkg: schema.pkg, info: schema.info,
		assigns:    make(map[types.Object][]ast.Expr),
		params:     make(map[types.Object]paramSlot),
		decls:      make(map[*types.Func]*ast.FuncDecl),
		sinks:      make(map[*types.Func]map[int]bool),
		codeParams: make(map[*types.Func]int),
		codeSinks:  make(map[*types.Func]map[int]bool),
		problems:   make(map[string]bool),
		used:       make(map[string]bool),
	}
	l.collect(files)
	l.collectCodeParams(files)
	// Parameters that feed messages turn their functions into sinks; iterate
	// until the set is stable, then report.
	for {
		l.changed = false
		l.walk(files)
		if !l.changed {
			break
		}
	}
	l.report = true
	l.walk(files)
	for p := range l.problems {
		violations = append(violations, p)
	}
	sort.Strings(violations)
	for name := range schemaDiagnosticLabelFuncs {
		if !l.used[name] {
			unused = append(unused, name)
		}
	}
	for field := range schemaDiagnosticFields {
		if !l.used[field] {
			unused = append(unused, field)
		}
	}
	sort.Strings(unused)
	return violations, unused
}

func (l *diagnosticLint) obj(id *ast.Ident) types.Object {
	if o := l.info.Defs[id]; o != nil {
		return o
	}
	return l.info.Uses[id]
}

func (l *diagnosticLint) collect(files []*ast.File) {
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				fn, ok := l.info.Defs[n.Name].(*types.Func)
				if !ok {
					return true
				}
				l.decls[fn] = n
				index := 0
				for _, field := range n.Type.Params.List {
					if len(field.Names) == 0 {
						index++
					}
					for _, name := range field.Names {
						if o := l.info.Defs[name]; o != nil {
							l.params[o] = paramSlot{fn, index}
						}
						index++
					}
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					id, ok := lhs.(*ast.Ident)
					if !ok {
						continue
					}
					o := l.obj(id)
					if o == nil {
						continue
					}
					if (n.Tok == token.ASSIGN || n.Tok == token.DEFINE) && len(n.Lhs) == len(n.Rhs) {
						l.assigns[o] = append(l.assigns[o], n.Rhs[i])
					} else {
						l.assigns[o] = append(l.assigns[o], nil)
					}
				}
			case *ast.ValueSpec:
				for i, id := range n.Names {
					o := l.info.Defs[id]
					if o == nil {
						continue
					}
					if len(n.Values) == len(n.Names) {
						l.assigns[o] = append(l.assigns[o], n.Values[i])
					} else if len(n.Values) > 0 {
						l.assigns[o] = append(l.assigns[o], nil)
					}
				}
			case *ast.RangeStmt:
				for _, e := range []ast.Expr{n.Key, n.Value} {
					if id, ok := e.(*ast.Ident); ok {
						if o := l.obj(id); o != nil {
							l.assigns[o] = append(l.assigns[o], nil)
						}
					}
				}
			case *ast.IncDecStmt:
				if id, ok := n.X.(*ast.Ident); ok {
					if o := l.obj(id); o != nil {
						l.assigns[o] = append(l.assigns[o], nil)
					}
				}
			}
			return true
		})
	}
}

func (l *diagnosticLint) callee(call *ast.CallExpr) *types.Func {
	var id *ast.Ident
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return nil
	}
	fn, ok := l.info.Uses[id].(*types.Func)
	if !ok {
		return nil
	}
	return fn
}

// sinkArgs returns the argument indexes of call that carry message text:
// always, and when the code argument of call may be a schema code.
func (l *diagnosticLint) sinkArgs(call *ast.CallExpr) (always, underCode map[int]bool) {
	fn := l.callee(call)
	if fn == nil || fn.Pkg() == nil {
		return nil, nil
	}
	path, name := fn.Pkg().Path(), fn.Name()
	switch {
	case path == xsderrorsImport && name == "New":
		return nil, map[int]bool{1: true}
	case path == "fmt" && name == "Errorf":
		out := make(map[int]bool)
		for i := range call.Args {
			out[i] = true
		}
		return out, nil
	case path == l.pkg.Path() && name == "schemaParseAt":
		return nil, map[int]bool{3: true}
	case path == l.pkg.Path() && name == "schemaCompileAt":
		return nil, map[int]bool{2: true}
	}
	return l.sinks[fn], l.codeSinks[fn]
}

// codeArg returns the index of the argument of call that carries the
// diagnostic code, when call builds a diagnostic or passes a code on to one.
func (l *diagnosticLint) codeArg(call *ast.CallExpr) (int, bool) {
	fn := l.callee(call)
	if fn == nil || fn.Pkg() == nil {
		return 0, false
	}
	index, ok := l.codeParams[fn]
	if fn.Pkg().Path() == xsderrorsImport && fn.Name() == "New" {
		index, ok = 0, true
	}
	return index, ok && index < len(call.Args)
}

// collectCodeParams runs before the sinks are walked, so that no call is
// judged before the lint knows which of its arguments is a code.
func (l *diagnosticLint) collectCodeParams(files []*ast.File) {
	for changed := true; changed; {
		changed = false
		for _, file := range files {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				index, ok := l.codeArg(call)
				if !ok {
					return true
				}
				id, ok := ast.Unparen(call.Args[index]).(*ast.Ident)
				if !ok {
					return true
				}
				slot, ok := l.params[l.obj(id)]
				if !ok {
					return true
				}
				if _, known := l.codeParams[slot.fn]; !known {
					l.codeParams[slot.fn] = slot.index
					changed = true
				}
				return true
			})
		}
	}
}

// schemaCode reports whether call may carry a schema-category code: only a
// constant code the catalog files under another category rules it out.
func (l *diagnosticLint) schemaCode(call *ast.CallExpr) bool {
	index, ok := l.codeArg(call)
	if !ok {
		return true
	}
	value := l.info.Types[call.Args[index]].Value
	if value == nil || value.Kind() != constant.String {
		return true
	}
	category := xsderrors.Code(constant.StringVal(value)).Category()
	return category == xsderrors.CategorySchema || category == ""
}

// forwardsCodeParam reports whether the code argument of call is a parameter
// of the enclosing function.
func (l *diagnosticLint) forwardsCodeParam(call *ast.CallExpr) bool {
	index, ok := l.codeArg(call)
	if !ok {
		return false
	}
	id, ok := ast.Unparen(call.Args[index]).(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = l.params[l.obj(id)]
	return ok
}

func (l *diagnosticLint) walk(files []*ast.File) {
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			always, underCode := l.sinkArgs(call)
			l.checkArgs(call, always)
			if l.schemaCode(call) {
				l.underCodeParam = l.forwardsCodeParam(call)
				l.checkArgs(call, underCode)
				l.underCodeParam = false
			}
			return true
		})
	}
}

func (l *diagnosticLint) checkArgs(call *ast.CallExpr, indexes map[int]bool) {
	for i := range indexes {
		if i < len(call.Args) {
			l.checkOperand(call.Args[i], 0)
		}
	}
}

func (l *diagnosticLint) flag(e ast.Expr, why string) {
	if l.report {
		l.problems[l.fset.Position(e.Pos()).String()+": "+why] = true
	}
}

func isErrorOrNumeric(t types.Type) bool {
	if t == nil {
		return false
	}
	if types.Identical(t, types.Universe.Lookup("error").Type()) {
		return true
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&(types.IsNumeric|types.IsBoolean) != 0
}

func (l *diagnosticLint) checkOperand(e ast.Expr, depth int) {
	e = ast.Unparen(e)
	tv := l.info.Types[e]
	if tv.Value != nil || isErrorOrNumeric(tv.Type) {
		return
	}
	if depth > 8 {
		l.flag(e, "operand nests too deeply to follow")
		return
	}
	switch e := e.(type) {
	case *ast.BinaryExpr:
		l.checkOperand(e.X, depth+1)
		l.checkOperand(e.Y, depth+1)
	case *ast.CallExpr:
		l.checkCall(e, depth)
	case *ast.Ident:
		l.checkIdent(e, depth)
	case *ast.SelectorExpr:
		if !l.allowedField(e) {
			l.flag(e, "field is not an allowlisted quoted value")
		}
	default:
		l.flag(e, "operand is not quoted through internal/diagnostictext")
	}
}

func (l *diagnosticLint) checkCall(call *ast.CallExpr, depth int) {
	fn := l.callee(call)
	if fn == nil {
		l.flag(call, "call is not an allowlisted quoting callee")
		return
	}
	path, name := "", fn.Name()
	if fn.Pkg() != nil {
		path = fn.Pkg().Path()
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok {
		l.flag(call, "callee has no signature")
		return
	}
	switch {
	case path == diagnosticTextImport:
	case path == "strconv" && schemaDiagnosticStrconv[name]:
	case path == "fmt" && (name == "Sprintf" || name == "Errorf"):
		for _, arg := range call.Args {
			l.checkOperand(arg, depth+1)
		}
	case name == "Error" && sig.Recv() != nil && sig.Params().Len() == 0:
	case path == l.pkg.Path() && schemaDiagnosticLabelFuncs[name]:
		l.used[name] = true
	default:
		decl := l.decls[fn]
		if decl == nil || decl.Body == nil || sig.Results().Len() != 1 {
			l.flag(call, "call to "+path+"."+name+" is not an allowlisted quoting callee")
			return
		}
		// A same-package string function is as safe as everything it returns.
		ast.Inspect(decl.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.ReturnStmt:
				for _, result := range n.Results {
					l.checkOperand(result, depth+1)
				}
			}
			return true
		})
	}
}

func (l *diagnosticLint) checkIdent(id *ast.Ident, depth int) {
	o := l.obj(id)
	if o == nil {
		l.flag(id, "unresolved identifier")
		return
	}
	if slot, ok := l.params[o]; ok {
		sinks := l.sinks
		if l.underCodeParam {
			sinks = l.codeSinks
		}
		if sinks[slot.fn] == nil {
			sinks[slot.fn] = make(map[int]bool)
		}
		if !sinks[slot.fn][slot.index] {
			sinks[slot.fn][slot.index] = true
			l.changed = true
		}
		return
	}
	rhs := l.assigns[o]
	if len(rhs) == 0 {
		l.flag(id, "variable "+id.Name+" has no allowlisted assignment")
		return
	}
	for _, expr := range rhs {
		if expr == nil {
			l.flag(id, "variable "+id.Name+" has an assignment the lint cannot follow")
			return
		}
		l.checkOperand(expr, depth+1)
	}
}

func (l *diagnosticLint) allowedField(sel *ast.SelectorExpr) bool {
	selection := l.info.Selections[sel]
	if selection == nil || selection.Kind() != types.FieldVal {
		return false
	}
	recv := selection.Recv()
	if ptr, ok := recv.(*types.Pointer); ok {
		recv = ptr.Elem()
	}
	named, ok := types.Unalias(recv).(*types.Named)
	if !ok {
		return false
	}
	field := named.Obj().Name() + "." + selection.Obj().Name()
	if !schemaDiagnosticFields[field] {
		return false
	}
	l.used[field] = true
	return true
}
