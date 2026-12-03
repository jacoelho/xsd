package tests_test

import (
	"fmt"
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
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/validate"
)

// xmlSpace is the XML lexical whitespace set.
const xmlSpace = " \t\r\n"

// parseDocDefault parses a RESOURCE_LIMITS.md default cell such as `4 MiB`,
// `64 KiB`, `16_384` or `0`.
func parseDocDefault(cell string) (uint64, error) {
	text := strings.Trim(cell, xmlSpace)
	if len(text) < 3 || text[0] != '`' || text[len(text)-1] != '`' {
		return 0, fmt.Errorf("default %q is not a code span", cell)
	}
	text = text[1 : len(text)-1]
	multiplier := uint64(1)
	for suffix, m := range map[string]uint64{" KiB": 1 << 10, " MiB": 1 << 20} {
		if trimmed, ok := strings.CutSuffix(text, suffix); ok {
			text, multiplier = trimmed, m
		}
	}
	if text == "" || strings.HasPrefix(text, "_") || strings.HasSuffix(text, "_") || strings.Contains(text, "__") {
		return 0, fmt.Errorf("default %q is malformed", cell)
	}
	n, err := strconv.ParseUint(strings.ReplaceAll(text, "_", ""), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("default %q: %w", cell, err)
	}
	return n * multiplier, nil
}

func TestParseDocDefault(t *testing.T) {
	for _, test := range []struct {
		cell    string
		want    uint64
		wantErr bool
	}{
		{cell: "`4 MiB`", want: 4 << 20},
		{cell: " `64 KiB` ", want: 64 << 10},
		{cell: "`16_384`", want: 16384},
		{cell: "`0`", want: 0},
		{cell: "4 MiB", wantErr: true},
		{cell: "`4 GiB`", wantErr: true},
		{cell: "`1__0`", wantErr: true},
		{cell: "``", wantErr: true},
	} {
		got, err := parseDocDefault(test.cell)
		if (err != nil) != test.wantErr || got != test.want {
			t.Errorf("parseDocDefault(%q) = %d, %v; want %d, error=%v", test.cell, got, err, test.want, test.wantErr)
		}
	}
}

// docOptionTable returns option name to default cell for the table under the
// given level-two heading.
func docOptionTable(t *testing.T, doc, heading string) map[string]string {
	t.Helper()
	_, rest, ok := strings.Cut(doc, "\n## "+heading+"\n")
	if !ok {
		t.Fatalf("heading %q not found", heading)
	}
	if section, _, more := strings.Cut(rest, "\n## "); more {
		rest = section
	}
	rows := map[string]string{}
	for line := range strings.SplitSeq(rest, "\n") {
		cells := strings.Split(line, "|")
		if len(cells) < 4 || !strings.HasPrefix(strings.Trim(cells[1], xmlSpace), "`Max") {
			continue
		}
		name := strings.Trim(strings.Trim(cells[1], xmlSpace), "`")
		if _, dup := rows[name]; dup {
			t.Fatalf("%s: option %s documented twice", heading, name)
		}
		rows[name] = cells[2]
	}
	return rows
}

func TestResourceLimitsDocMatchesCodeDefaults(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "RESOURCE_LIMITS.md"))
	if err != nil {
		t.Fatalf("read doc: %v", err)
	}
	doc := string(data)

	validateLimits, err := validate.NormalizeOptions(validate.Options(xsd.ValidateOptions{}))
	if err != nil {
		t.Fatalf("validate.NormalizeOptions: %v", err)
	}
	compileLimits, err := schema.NormalizeOptions(schema.Options(xsd.CompileOptions{}))
	if err != nil {
		t.Fatalf("schema.NormalizeOptions: %v", err)
	}

	tests := []struct {
		heading string
		options reflect.Type
		limits  reflect.Value
		// limitField maps a public option name to its normalized Limits field.
		limitField func(string) string
	}{
		{"Compilation", reflect.TypeFor[xsd.CompileOptions](), reflect.ValueOf(compileLimits), func(name string) string { return name }},
		{"Validation", reflect.TypeFor[xsd.ValidateOptions](), reflect.ValueOf(validateLimits), func(name string) string { return strings.TrimPrefix(name, "Max") }},
	}
	for _, test := range tests {
		t.Run(test.heading, func(t *testing.T) {
			rows := docOptionTable(t, doc, test.heading)
			for field := range test.options.Fields() {
				name := field.Name
				if _, ok := rows[name]; !ok {
					t.Errorf("public option %s is not documented", name)
				}
			}
			for name, cell := range rows {
				if _, ok := test.options.FieldByName(name); !ok {
					t.Errorf("documented option %s is not a public option", name)
					continue
				}
				documented, err := parseDocDefault(cell)
				if err != nil {
					t.Errorf("%s: %v", name, err)
					continue
				}
				field := test.limits.FieldByName(test.limitField(name))
				if !field.IsValid() {
					t.Errorf("%s: no normalized limit field %s", name, test.limitField(name))
					continue
				}
				var actual uint64
				if field.CanInt() {
					actual = uint64(max(field.Int(), 0))
				} else {
					actual = field.Uint()
				}
				if actual != documented {
					t.Errorf("%s: doc default %d, code default %d", name, documented, actual)
				}
			}
			if test.heading == "Compilation" {
				for _, name := range []string{"MaxSchemaNames", "MaxFiniteOccurs"} {
					if got, err := parseDocDefault(rows[name]); err != nil || got != 0 {
						t.Errorf("%s: doc default must be `0` (special meaning), got %q", name, rows[name])
					}
				}
			}
		})
	}
}

func TestOptionDocCommentsLinkResourceLimits(t *testing.T) {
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
				if _, ok := docOptionTable(t, doc, strings.ToUpper(anchor[:1])+anchor[1:])[name.Name]; !ok {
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
