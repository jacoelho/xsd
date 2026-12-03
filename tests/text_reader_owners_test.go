package tests_test

import (
	"bytes"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/printer"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"testing"
)

// textReaderPackages are the packages that hold namespace names: the schema
// compiler and its published tables, the validator and the XML reader.
var textReaderPackages = []string{"internal/schema", "internal/validate", "internal/xmlstream"}

// textReaderOwners names every declaration of textReaderPackages that hashes
// or compares text, with the text it reads and what bounds the reads. A
// namespace name has no length limit below the token limit and any number of
// names share it, so a declaration that reads one for each item it handles
// does work no limit charges. A declaration that reads namespace names says
// what bounds the number of reads.
var textReaderOwners = map[string]string{
	"internal/schema: schemaSyntaxNode.attr":                     textLocalNames,
	"internal/schema: isXSDName":                                 textLocalNames,
	"internal/schema: matchChildLocal":                           textLocalNames,
	"internal/schema: misplacedLocalAttribute":                   textLocalNames,
	"internal/schema: schemaNode.firstXS":                        textLocalNames,
	"internal/schema: compareContentExpectation":                 textLocalNames,
	"internal/schema: compareExpandedName":                       textLocalNames,
	"internal/schema: nameTable.validateLocalIndex":              textLocalNames,
	"internal/schema: schemaIDs":                                 "id attribute values, each hashed once for the attribute that spells it",
	"internal/schema: schemaIDs.declare":                         "id attribute values, each hashed once for the attribute that spells it",
	"internal/schema: compilerBuildState":                        "identity-constraint local names beside the ID of their namespace (declaredIdentityName)",
	"internal/schema: compiler.reserveIdentity":                  "identity-constraint local names beside the ID of their namespace (declaredIdentityName)",
	"internal/schema: dfaBuilder":                                textEncodedSets,
	"internal/schema: contentModelCompiler.compileContentModel":  textEncodedSets,
	"internal/schema: deterministicModelCompilation":             textEncodedSets,
	"internal/schema: newDeterministicModelCompilation":          textEncodedSets,
	"internal/schema: dfaCounterVectors":                         textEncodedSets,
	"internal/schema: newDFACounterVectors":                      textEncodedSets,
	"internal/schema: followTable":                               textEncodedSets,
	"internal/schema: newFollowTable":                            textEncodedSets,
	"internal/schema: shareEqualUnionMemberSets":                 textEncodedSets,
	"internal/schema: compareUPAParticles":                       "the rendered text of the two wildcards of the one Unique Particle Attribution diagnostic of a compilation",
	"internal/schema: nameTable":                                 textNameIndex,
	"internal/schema: newBoundedNameTable":                       textNameIndex,
	"internal/schema: nameReadView":                              textPublishedIndex,
	"internal/schema: nameTable.validateNamespaceIndex":          "namespace names, each once when the name table is validated for publication",
	"internal/schema: nameTable.validateRequiredNamespaces":      "namespace names, each once when the name table is validated for publication",
	"internal/schema: compareNamespaceURI":                       "namespace names: the one definition of their order, which sorts read up to a logarithmic factor for each name sorted (the substitution members, the published namespace ranks, sortedQNames) and the diagnostics of a failed compilation read once",
	"internal/schema: occurrenceCount.digitsLess":                "the digits of two occurrence bounds",
	"internal/schema: schemaPatterns":                            "pattern sources, each hashed once for the facet that spells it",
	"internal/schema: schemaPatterns.admit":                      "pattern sources, each hashed once for the facet that spells it",
	"internal/schema: loadedSchemaGraph":                         textDocumentKeys,
	"internal/schema: schemaSetLoader":                           textDocumentKeys,
	"internal/schema: loadSchemaGraphOwned":                      textDocumentKeys,
	"internal/schema: schemaSetLoader.deferReferenceBinding":     textDocumentKeys,
	"internal/schema: sortSchemaSources":                         textDocumentKeys,
	"internal/schema: loadedSchemaContainsSource":                textDocumentKeys,
	"internal/schema: schemaSetLoader.resolveReference":          textDocumentKeys,
	"internal/schema: schemaSetLoader.bindUnopenedReference":     textDocumentKeys,
	"internal/schema: schemaSetLoader.bindPendingReferences":     textDocumentKeys,
	"internal/schema: declaredTargets":                           textTargetNames,
	"internal/schema: declaredTargets.find":                      textTargetNames,
	"internal/schema: declaredTargets.declare":                   textTargetNames,
	"internal/schema: schemaSetDocument":                         textImportNames,
	"internal/schema: schemaDocumentImports":                     textImportNames,
	"internal/schema: checkReferenceNamespace":                   textImportNames,
	"internal/schema: fixedValueEqual":                           textValueText,
	"internal/schema: validateValueConstraintShape":              textValueText,
	"internal/schema: valueNamespaces.equal":                     textPrefixes,
	"internal/schema: valueNamespaces.lookup":                    textPrefixes,
	"internal/schema: distinctValuePrefixes":                     textPrefixes,
	"internal/validate: identityState":                           textIdentityKeys,
	"internal/validate: identityFieldStaging":                    textIdentityKeys,
	"internal/validate: identityScope":                           textIdentityKeys,
	"internal/validate: identityState.openTable":                 textIdentityKeys,
	"internal/validate: identityState.retainTable":               textIdentityKeys,
	"internal/validate: mergeIdentityTable":                      textIdentityKeys,
	"internal/validate: identityEvaluation.stageIdentityIDs":     textIdentityKeys,
	"internal/validate: identityEvaluation.commitIdentityFields": textIdentityKeys,
	"internal/validate: attributeValuePlan.fixedMismatch":        textValueText,
	"internal/validate: session.validateNonSimpleFixedContent":   textValueText,
	"internal/validate: xmlDocument.encodeOrReuseSibling":        "encoded path segments, which hold local names and the positions of their namespaces",
	"internal/xmlstream: stringBytesEqual":                       textNameSpellings,
	"internal/xmlstream: trimSpelling":                           textNameSpellings,
	"internal/xmlstream: cacheState":                             textNameSpellings,
	"internal/xmlstream: cache.cacheState":                       textNameSpellings,
	"internal/xmlstream: symbolTable":                            textNameSpellings,
	"internal/xmlstream: nameCache.promote":                      textNameSpellings,
	"internal/xmlstream: stack":                                  "prefixes in scope, and the local names of the attributes of a wide start tag beside the number of their namespace (wideAttribute)",
	"internal/xmlstream: stack.appendBinding":                    "prefixes in scope, and the local names of the attributes of a wide start tag beside the number of their namespace (wideAttribute)",
	"internal/xmlstream: stack.resolveWideAttributes":            "the local names of the attributes of a wide start tag beside the number of their namespace (wideAttribute)",
	"internal/xmlstream: stack.resolveAttributes":                textLocalNames,
	"internal/xmlstream: scopedNamespaces":                       textScopedNames,
	"internal/xmlstream: scopedNamespaces.number":                textScopedNames,
	"internal/xmlstream: stack.matchClosingName":                 "the lexical name of an end tag and of its start tag",
}

// TestDeclarationsThatHashOrCompareTextAreNamed type-checks
// textReaderPackages for the host platform and fails when a declaration that
// textReaderOwners does not name declares a map type whose key holds a
// string, compares two operands that hold strings and are not constants
// (with an operator, in a switch, or through an ordering or search function
// of cmp, strings or slices), or when textReaderOwners names a declaration
// that does none of these. It does not see text that a declaration hands to
// another package, nor a comparison of two interface values or of a type
// parameter.
func TestDeclarationsThatHashOrCompareTextAreNamed(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "source", nil)
	found := make(map[string]bool)
	for _, dir := range textReaderPackages {
		importPath, files := parsePackage(t, fset, root, filepath.Join(root, dir))
		info := &types.Info{Types: make(map[ast.Expr]types.TypeAndValue), Uses: make(map[*ast.Ident]types.Object)}
		conf := types.Config{Importer: imp}
		if _, err := conf.Check(importPath, fset, files, info); err != nil {
			t.Fatal(err)
		}
		for _, reader := range textReaders(fset, info, files) {
			owner := dir + ": " + reader.owner
			found[owner] = true
			if _, named := textReaderOwners[owner]; !named {
				t.Errorf("%s: %s %s, and textReaderOwners does not name %q; name it with the text it reads and what bounds the reads, or use a number that identifies the text",
					reader.position, reader.owner, reader.reads, owner)
			}
		}
	}
	for _, owner := range slices.Sorted(maps.Keys(textReaderOwners)) {
		if !found[owner] {
			t.Errorf("textReaderOwners names %q, which hashes and compares no text", owner)
		}
	}
}

func TestTextReaderLintFixtures(t *testing.T) {
	t.Parallel()
	const header = `package fixture

import (
	"cmp"
	"slices"
	"strings"
)

var _, _, _ = cmp.Compare[int], slices.Contains[[]int], strings.Compare

type name struct{ space, local string }

type id uint32

`
	tests := []struct {
		name  string
		body  string
		owner string
	}{
		{"map keyed by a number", `type table struct{ byID map[id]string }`, ""},
		{"comparison with a constant", `func f(n name) bool { return n.space == "urn:x" }`, ""},
		{"switch on constants", `func f(n name) bool { switch n.space { case "", "urn:x": return true }; return false }`, ""},
		{"comparison of numbers", `func f(a, b id) bool { return a == b }`, ""},
		{"search for a constant", `func f(list []string) bool { return slices.Contains(list, "urn:x") }`, ""},
		{"map keyed by text", `type table struct{ byNamespace map[string]id }`, "table"},
		{"map keyed by a struct that holds text", `func f() int { return len(make(map[name]id)) }`, "f"},
		{"comparison of text", `func f(a, b name) bool { return a.space == b.space }`, "f"},
		{"comparison of structs that hold text", `type table struct{}; func (t *table) has(a, b name) bool { return a != b }`, "table.has"},
		{"order of text", `func f(a, b string) bool { return a < b }`, "f"},
		{"switch on text", `func f(a, b string) bool { switch a { case b: return true }; return false }`, "f"},
		{"compare function", `func f(a, b name) int { return cmp.Compare(a.space, b.space) }`, "f"},
		{"strings compare", `func f(a, b string) int { return strings.Compare(a, b) }`, "f"},
		{"search of text", `func f(list []string, s string) bool { return slices.Contains(list, s) }`, "f"},
		{"comparison in a closure", `var same = func(a, b string) bool { return a == b }`, "same"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "fixture.go", header+tt.body, 0)
			if err != nil {
				t.Fatal(err)
			}
			info := &types.Info{Types: make(map[ast.Expr]types.TypeAndValue), Uses: make(map[*ast.Ident]types.Object)}
			conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
			if _, err := conf.Check("fixture", fset, []*ast.File{file}, info); err != nil {
				t.Fatal(err)
			}
			var owners []string
			for _, reader := range textReaders(fset, info, []*ast.File{file}) {
				owners = append(owners, reader.owner)
			}
			var want []string
			if tt.owner != "" {
				want = []string{tt.owner}
			}
			if !slices.Equal(slices.Compact(owners), want) {
				t.Fatalf("owners = %q, want %q", owners, want)
			}
		})
	}
}

const (
	textDocumentKeys   = "document keys and source names, which a resolver or the caller chooses"
	textEncodedSets    = "content-model sets encoded as bytes, which hold no name"
	textIdentityKeys   = "ID values and identity keys, which MaxIdentityTupleBytes bounds with the namespace names in them"
	textLocalNames     = "local names, each spelled by the item the comparison is made for"
	textNameSpellings  = "spellings of prefixes and local names the reader interns"
	textPrefixes       = "namespace prefixes"
	textValueText      = "the text of a value that holds no namespace name"
	textNameIndex      = "namespace names and local names of the name table: nameInterner charges each lookup of a namespace name of the sources to MaxSchemaDependencySteps"
	textPublishedIndex = "namespace names and local names of a published schema: a document's reader looks a namespace name up once for each declaration of it (Schema.NamespaceSymbol), and a session looks up the XSI names"
	textTargetNames    = "target namespace names of a schema set: numberSourceNamespaces reads each targetNamespace and each import's namespace once"
	textImportNames    = "namespace names of the imports of a document: hashed once for each import, and looked up for a reference after referenceQName has charged the name"
	textScopedNames    = "namespace names in scope: hashed once when a binding is first numbered and once when it goes out of scope"
)

// textReader is one place a declaration hashes or compares text.
type textReader struct {
	owner    string
	position string
	reads    string
}

var textComparisonOperators = map[token.Token]bool{
	token.EQL: true, token.NEQ: true, token.LSS: true, token.LEQ: true, token.GTR: true, token.GEQ: true,
}

// textCompareFunctions are the functions of cmp, strings and slices that
// compare their operands.
var textCompareFunctions = map[string]bool{
	"cmp.Compare": true, "cmp.Less": true,
	"strings.Compare": true, "strings.EqualFold": true,
	"slices.BinarySearch": true, "slices.Compact": true, "slices.Compare": true, "slices.Contains": true,
	"slices.Equal": true, "slices.Index": true, "slices.IsSorted": true, "slices.Max": true, "slices.Min": true, "slices.Sort": true,
}

func textReaders(fset *token.FileSet, info *types.Info, files []*ast.File) []textReader {
	var readers []textReader
	source := func(n ast.Node) string {
		var text bytes.Buffer
		if err := printer.Fprint(&text, fset, n); err != nil {
			return err.Error()
		}
		return text.String()
	}
	variable := func(e ast.Expr) bool {
		operand, known := info.Types[e]
		if !known || operand.Value != nil || operand.IsNil() || types.IsInterface(operand.Type) {
			return false
		}
		return holdsText(operand.Type)
	}
	inspect := func(owner string, root ast.Node) {
		report := func(n ast.Node, reads string) {
			readers = append(readers, textReader{owner: owner, position: fset.Position(n.Pos()).String(), reads: reads + " " + source(n)})
		}
		ast.Inspect(root, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.MapType:
				if key, known := info.Types[node.Key]; known && holdsText(key.Type) {
					report(node, "keys a map by text in")
				}
			case *ast.BinaryExpr:
				if textComparisonOperators[node.Op] && variable(node.X) && variable(node.Y) {
					report(node, "compares text in")
				}
			case *ast.SwitchStmt:
				if node.Tag == nil || !variable(node.Tag) {
					return true
				}
				for _, statement := range node.Body.List {
					if clause, ok := statement.(*ast.CaseClause); ok && slices.ContainsFunc(clause.List, variable) {
						report(node.Tag, "switches on text in")
						break
					}
				}
			case *ast.CallExpr:
				if textCompareFunctions[packageFunction(info, node.Fun)] && !slices.ContainsFunc(node.Args, func(arg ast.Expr) bool { return !variable(arg) }) {
					report(node, "compares text in")
				}
			}
			return true
		})
	}
	for _, file := range files {
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				owner := decl.Name.Name
				if receiver := receiverTypeName(decl); receiver != "" {
					owner = receiver + "." + owner
				}
				inspect(owner, decl)
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						inspect(spec.Name.Name, spec)
					case *ast.ValueSpec:
						inspect(spec.Names[0].Name, spec)
					}
				}
			}
		}
	}
	return readers
}

// holdsText reports whether a value of type t holds a string that comparing
// or hashing the value reads. An interface may hold one, and the functions
// of slices read the elements of a slice.
func holdsText(t types.Type) bool {
	if _, parameter := types.Unalias(t).(*types.TypeParam); parameter {
		return false
	}
	switch underlying := t.Underlying().(type) {
	case *types.Basic:
		return underlying.Info()&types.IsString != 0
	case *types.Struct:
		for field := range underlying.Fields() {
			if holdsText(field.Type()) {
				return true
			}
		}
	case *types.Array:
		return holdsText(underlying.Elem())
	case *types.Slice:
		return holdsText(underlying.Elem())
	case *types.Interface:
		return true
	}
	return false
}

func packageFunction(info *types.Info, fun ast.Expr) string {
	if index, ok := fun.(*ast.IndexExpr); ok {
		fun = index.X
	}
	selector, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	qualifier, ok := selector.X.(*ast.Ident)
	if !ok {
		return ""
	}
	name, ok := info.Uses[qualifier].(*types.PkgName)
	if !ok {
		return ""
	}
	return name.Imported().Path() + "." + selector.Sel.Name
}
