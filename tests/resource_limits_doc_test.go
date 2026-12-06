package tests_test

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/internal/limitsdoc"
)

// xmlSpace is the XML lexical whitespace set.
const xmlSpace = " \t\r\n"

func TestResourceLimitsDocListsEveryPublicOption(t *testing.T) {
	module := os.DirFS(repoRoot(t))
	for _, test := range []struct {
		heading string
		options reflect.Type
	}{
		{"Compilation", reflect.TypeFor[xsd.CompileOptions]()},
		{"Validation", reflect.TypeFor[xsd.ValidateOptions]()},
	} {
		t.Run(test.heading, func(t *testing.T) {
			documented, err := limitsdoc.Defaults(module, test.heading)
			if err != nil {
				t.Fatal(err)
			}
			for field := range test.options.Fields() {
				if _, ok := documented[field.Name]; !ok {
					t.Errorf("public option %s is not documented", field.Name)
				}
			}
			for name := range documented {
				if _, ok := test.options.FieldByName(name); !ok {
					t.Errorf("documented option %s is not a public option", name)
				}
			}
		})
	}
}

func TestOptionDocCommentsLinkResourceLimits(t *testing.T) {
	module := os.DirFS(repoRoot(t))
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "RESOURCE_LIMITS.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	const linkPrefix = "docs/RESOURCE_LIMITS.md#"
	fset := token.NewFileSet()
	for _, entry := range []struct{ file, typeName string }{
		{"compile.go", "CompileOptions"},
		{"session.go", "ValidateOptions"},
	} {
		file, err := parser.ParseFile(fset, filepath.Join(repoRoot(t), entry.file), nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		var fields *ast.FieldList
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name.Name != entry.typeName {
					continue
				}
				if st, ok := ts.Type.(*ast.StructType); ok {
					fields = st.Fields
				}
			}
		}
		if fields == nil {
			t.Fatalf("%s: type %s not found", entry.file, entry.typeName)
		}
		for _, field := range fields.List {
			for _, name := range field.Names {
				if !name.IsExported() {
					continue
				}
				label := entry.typeName + "." + name.Name
				if field.Doc == nil {
					t.Errorf("%s has no doc comment", label)
					continue
				}
				text := field.Doc.Text()
				_, after, ok := strings.Cut(text, linkPrefix)
				if !ok {
					t.Errorf("%s doc does not link %s<anchor>", label, linkPrefix)
					continue
				}
				anchor := after
				if end := strings.IndexAny(after, xmlSpace+".,;)"); end >= 0 {
					anchor = after[:end]
				}
				if anchor == "" {
					t.Errorf("%s links %s with no anchor", label, linkPrefix)
					continue
				}
				if !strings.Contains(doc, "\n## "+strings.ToUpper(anchor[:1])+anchor[1:]+"\n") {
					t.Errorf("%s links #%s, which is not a level-two heading of docs/RESOURCE_LIMITS.md", label, anchor)
					continue
				}
				documented, err := limitsdoc.Defaults(module, strings.ToUpper(anchor[:1])+anchor[1:])
				if err != nil {
					t.Error(err)
					continue
				}
				if _, ok := documented[name.Name]; !ok {
					t.Errorf("%s has no table row under #%s", label, anchor)
				}
				if !strings.HasPrefix(text, name.Name+" ") {
					t.Errorf("%s doc must start with the field name", label)
				}
				if lines := len(field.Doc.List); lines > 3 {
					t.Errorf("%s doc is %d lines; keep a summary, the zero rule and the link", label, lines)
				}
			}
		}
	}
}

const sessionRetentionLink = "RESOURCE_LIMITS.md#session-retention"

var (
	idleSessionCountClaim = regexp.MustCompile("an `Engine` keeps at most (\\w+) idle sessions?")
	idleSessionBoundClaim = regexp.MustCompile(`under (\d+) MiB for one session and under (\d+) MiB for the idle sessions? of one engine`)
	idleSessionCount      = regexp.MustCompile(`(?i)\b(one|two|three|four|five|six|seven|eight|nine|ten|\d+) (bounded )?idle sessions?\b`)
	countWords            = map[string]int64{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10}
)

func TestResourceLimitsDocStatesTheIdleSessionLimitOnce(t *testing.T) {
	root := repoRoot(t)
	poolFile := filepath.Join(root, "internal", "validate", "session_pool.go")
	limit := idleSessionCapacity(t, poolFile)
	retentionTest := filepath.Join(root, "internal", "validate", "session_retention_test.go")
	asserted := intConstant(t, retentionTest, "publishedSessionRetentionBytes")

	resourceLimits := readWords(t, filepath.Join(root, "docs", "RESOURCE_LIMITS.md"))
	_, section, ok := strings.Cut(resourceLimits, "### Session retention ")
	if !ok {
		t.Fatal("docs/RESOURCE_LIMITS.md has no Session retention section")
	}
	if end := strings.Index(section, " #"); end >= 0 {
		section = section[:end]
	}
	count := idleSessionCountClaim.FindStringSubmatch(section)
	if count == nil {
		t.Fatalf("docs/RESOURCE_LIMITS.md#session-retention does not state %q", idleSessionCountClaim)
	}
	stated, err := strconv.ParseInt(count[1], 10, 64)
	if word, isWord := countWords[count[1]]; isWord {
		stated, err = word, nil
	}
	if err != nil || stated != limit {
		t.Errorf("docs/RESOURCE_LIMITS.md#session-retention states %q idle sessions, the idle field of SessionPool in %s holds %d", count[1], poolFile, limit)
	}
	bound := idleSessionBoundClaim.FindStringSubmatch(section)
	if bound == nil {
		t.Fatalf("docs/RESOURCE_LIMITS.md#session-retention does not state %q", idleSessionBoundClaim)
	}
	perSession, perSessionErr := strconv.ParseInt(bound[1], 10, 64)
	perEngine, perEngineErr := strconv.ParseInt(bound[2], 10, 64)
	if perSessionErr != nil || perEngineErr != nil || perEngine != limit*perSession {
		t.Errorf("docs/RESOURCE_LIMITS.md#session-retention bounds the idle sessions of one engine at %s MiB, want the idle-session capacity of SessionPool (%d) times the %s MiB of one session", bound[2], limit, bound[1])
	}
	if perSessionErr != nil || perSession<<20 != asserted {
		t.Errorf("docs/RESOURCE_LIMITS.md#session-retention bounds one session at %s MiB, %s asserts publishedSessionRetentionBytes = %d bytes", bound[1], retentionTest, asserted)
	}
	if counts := idleSessionCount.FindAllString(resourceLimits, -1); len(counts) != 1 {
		t.Errorf("docs/RESOURCE_LIMITS.md states the idle-session count %d times (%q), want once, in #session-retention", len(counts), counts)
	}

	for _, doc := range []string{"README.md", "ARCHITECTURE.md", filepath.Join("docs", "BENCHMARKS.md")} {
		text := readWords(t, filepath.Join(root, doc))
		if restated := idleSessionCount.FindString(text); restated != "" {
			t.Errorf("%s restates the idle-session count (%q); link docs/%s instead", doc, restated, sessionRetentionLink)
		}
		if !strings.Contains(text, sessionRetentionLink) {
			t.Errorf("%s does not link docs/%s", doc, sessionRetentionLink)
		}
	}
}

var inheritedAttributeUseClaim = regexp.MustCompile(`an inherited attribute use retains at most (\d+) bytes per step`)

func TestResourceLimitsDocStatesTheAssertedAttributeUseBytesPerStep(t *testing.T) {
	root := repoRoot(t)
	retentionTest := filepath.Join(root, "internal", "schema", "attribute_use_retention_external_test.go")
	asserted := intConstant(t, retentionTest, "publishedAttributeUseBytesPerStep")
	claims := inheritedAttributeUseClaim.FindAllStringSubmatch(readWords(t, filepath.Join(root, "docs", "RESOURCE_LIMITS.md")), -1)
	if len(claims) != 1 {
		t.Fatalf("docs/RESOURCE_LIMITS.md states %q %d times, want once", inheritedAttributeUseClaim, len(claims))
	}
	if stated, err := strconv.ParseInt(claims[0][1], 10, 64); err != nil || stated != asserted {
		t.Errorf("docs/RESOURCE_LIMITS.md bounds an inherited attribute use at %s bytes per step, %s asserts publishedAttributeUseBytesPerStep = %d", claims[0][1], retentionTest, asserted)
	}
}

// idleSessionCapacity reads how many sessions the idle field of SessionPool
// can hold from its declared type: one atomic.Pointer holds one, and an array
// [N]atomic.Pointer holds N.
func idleSessionCapacity(t *testing.T, path string) int64 {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "SessionPool" {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				t.Fatalf("%s: SessionPool is not a struct", path)
			}
			for _, field := range st.Fields.List {
				if len(field.Names) != 1 || field.Names[0].Name != "idle" {
					continue
				}
				capacity := int64(1)
				typ := field.Type
				if array, ok := typ.(*ast.ArrayType); ok && array.Len != nil {
					length, err := types.Eval(fset, nil, token.NoPos, types.ExprString(array.Len))
					if err != nil {
						t.Fatalf("%s: evaluate the length of SessionPool.idle: %v", path, err)
					}
					n, exact := constant.Int64Val(constant.ToInt(length.Value))
					if !exact {
						t.Fatalf("%s: SessionPool.idle length %s is not an integer", path, length.Value)
					}
					capacity, typ = n, array.Elt
				}
				if !isAtomicPointer(typ) {
					t.Fatalf("%s: SessionPool.idle is %s, want atomic.Pointer or an array of them", path, types.ExprString(field.Type))
				}
				return capacity
			}
			t.Fatalf("%s: SessionPool has no idle field", path)
		}
	}
	t.Fatalf("%s declares no SessionPool type", path)
	return 0
}

func isAtomicPointer(typ ast.Expr) bool {
	index, ok := typ.(*ast.IndexExpr)
	if !ok {
		return false
	}
	selector, ok := index.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := selector.X.(*ast.Ident)
	return ok && pkg.Name == "atomic" && selector.Sel.Name == "Pointer"
}

func intConstant(t *testing.T, path, name string) int64 {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok || len(value.Names) != 1 || value.Names[0].Name != name || len(value.Values) != 1 {
				continue
			}
			typed, err := types.Eval(fset, nil, token.NoPos, types.ExprString(value.Values[0]))
			if err != nil {
				t.Fatalf("%s: evaluate %s: %v", path, name, err)
			}
			limit, exact := constant.Int64Val(constant.ToInt(typed.Value))
			if !exact {
				t.Fatalf("%s: %s %s is not an integer", path, name, typed.Value)
			}
			return limit
		}
	}
	t.Fatalf("%s declares no %s constant with one value", path, name)
	return 0
}

func readWords(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // The path names a document of this repository.
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.FieldsFunc(string(data), func(r rune) bool { return strings.ContainsRune(xmlSpace, r) }), " ")
}
