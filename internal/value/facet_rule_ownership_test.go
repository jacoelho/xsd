package value_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xsdregex"
)

// valueDecidedFacetRejections names every facetError the package declares
// with the Datatypes (XSD 1.0 Second Edition) rule that only internal/value
// decides, because deciding it needs a value, an inherited facet or the base.
var valueDecidedFacetRejections = map[string]string{
	"errLengthFacet":                    "Length Valid, minLength Valid, maxLength Valid (§4.3.1.3, §4.3.2.3, §4.3.3.3)",
	"errPatternFacet":                   "pattern valid (§4.3.4.3)",
	"errEnumerationFacet":               "enumeration valid (§4.3.5.3)",
	"errUpperBoundFacet":                "maxInclusive Valid, maxExclusive Valid (§4.3.7.3, §4.3.8.3)",
	"errLowerBoundFacet":                "minExclusive Valid, minInclusive Valid (§4.3.9.3, §4.3.10.3)",
	"errDigitFacet":                     "totalDigits Valid, fractionDigits Valid (§4.3.11.3, §4.3.12.3)",
	"errWhitespaceLoosensBase":          "whiteSpace valid restriction (§4.3.6.4)",
	"errLengthBelowMinLength":           "length and minLength or maxLength, clause 1.1 (§4.3.1.4)",
	"errLengthAboveMaxLength":           "length and minLength or maxLength, clause 2.1 (§4.3.1.4)",
	"errLengthRequiresBaseMinLength":    "length and minLength or maxLength, clause 1.2 (§4.3.1.4)",
	"errLengthRequiresBaseMaxLength":    "length and minLength or maxLength, clause 2.2 (§4.3.1.4)",
	"errLengthChangesBase":              "length valid restriction (§4.3.1.4)",
	"errMinLengthAboveMaxLength":        "minLength <= maxLength (§4.3.2.4)",
	"errMinLengthLoosensBase":           "minLength valid restriction (§4.3.2.4)",
	"errMaxLengthLoosensBase":           "maxLength valid restriction (§4.3.3.4)",
	"errUpperBoundLoosensBase":          "maxInclusive valid restriction, maxExclusive valid restriction (§4.3.7.4, §4.3.8.4)",
	"errLowerBoundLoosensBase":          "minExclusive valid restriction, minInclusive valid restriction (§4.3.9.4, §4.3.10.4)",
	"errInvalidOrderedBounds":           "minInclusive <= maxInclusive and the other lower-upper pairs (§4.3.7.4 to §4.3.10.4)",
	"errTotalDigitsLoosensBase":         "totalDigits valid restriction (§4.3.11.4)",
	"errFractionDigitsAboveTotalDigits": "fractionDigits less than or equal to totalDigits (§4.3.12.4)",
	"errFractionDigitsLoosensBase":      "fractionDigits valid restriction (§4.3.12.4)",
	"errFixedWhitespaceChanges":         "whiteSpace {fixed} (§4.3.6.1)",
	"errFixedCardinalityChanges":        "length, minLength, maxLength, totalDigits, fractionDigits {fixed} (§4.3.1.1 to §4.3.3.1, §4.3.11.1, §4.3.12.1)",
	"errFixedOrderedChanges":            "maxInclusive, maxExclusive, minExclusive, minInclusive {fixed} (§4.3.7.1 to §4.3.10.1)",
}

func TestEveryFacetErrorNamesTheRuleValueDecides(t *testing.T) {
	t.Parallel()
	declared := declaredFacetErrors(t)
	for name := range declared {
		if _, ok := valueDecidedFacetRejections[name]; !ok {
			t.Errorf("facetError %s has no row: name the rule it decides, or return ErrMetadata if internal/schema decides it first", name)
		}
	}
	for name := range valueDecidedFacetRejections {
		if !declared[name] {
			t.Errorf("row %s names no declared facetError", name)
		}
	}
}

func TestSchemaDecidedFacetRulesFailAsMetadata(t *testing.T) {
	t.Parallel()
	schemaFuncs := schemaFunctions(t)
	pattern, err := xsdregex.Compile("x")
	if err != nil {
		t.Fatal(err)
	}
	present := func(n uint32) value.CardinalityFacet { return value.CardinalityFacet{Value: n, Present: true} }
	complete := func(b *value.Builder, spec value.TypeSpec) error {
		id, err := b.Reserve()
		if err != nil {
			return err
		}
		return b.Complete(id, spec)
	}
	bound := func(t *testing.T, b *value.Builder, facet value.FacetMask, lexical string) value.BoundLiteral {
		t.Helper()
		literal, err := b.AdmitBound(value.BuiltinDecimal, facet, lexical)
		if err != nil {
			t.Fatal(err)
		}
		return literal
	}
	enumeration := func(t *testing.T, b *value.Builder, base value.TypeID, lexical string) []value.EnumerationLiteral {
		t.Helper()
		literal, err := b.AdmitEnumeration(base, lexical, value.Resolver{})
		if err != nil {
			t.Fatal(err)
		}
		return []value.EnumerationLiteral{literal}
	}
	for _, test := range []struct {
		rule    string
		decider string
		violate func(*testing.T, *value.Builder) error
	}{
		{"a decimal restriction declares length", "validateFacetSource", func(_ *testing.T, b *value.Builder) error {
			return complete(b, restriction(value.BuiltinDecimal, value.FacetSpec{Length: present(1)}))
		}},
		{"a string restriction declares totalDigits", "validateFacetSource", func(_ *testing.T, b *value.Builder) error {
			return complete(b, restriction(value.BuiltinString, value.FacetSpec{TotalDigits: present(1)}))
		}},
		{"a list restriction declares fractionDigits", "validateFacetSource", func(_ *testing.T, b *value.Builder) error {
			return complete(b, restriction(value.BuiltinNMTOKENS, value.FacetSpec{FractionDigits: present(1)}))
		}},
		{"a boolean restriction declares enumeration", "validateFacetSource", func(t *testing.T, b *value.Builder) error {
			t.Helper()
			return complete(b, restriction(value.BuiltinBoolean, value.FacetSpec{Enumeration: enumeration(t, b, value.BuiltinBoolean, "true")}))
		}},
		{"a union restriction declares whiteSpace", "validateFacetSource", func(t *testing.T, b *value.Builder) error {
			t.Helper()
			union := completeNew(t, b, value.TypeSpec{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinString}})
			return complete(b, restriction(union, value.FacetSpec{Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true}}))
		}},
		{"a union declares length", "validateFacetSource", func(_ *testing.T, b *value.Builder) error {
			return complete(b, value.TypeSpec{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinString}, Facets: value.FacetSpec{Length: present(1)}})
		}},
		{"a bound is admitted against a string", "validateFacetSource", func(_ *testing.T, b *value.Builder) error {
			_, err := b.AdmitBound(value.BuiltinString, value.FacetMinInclusive, "x")
			return err
		}},
		{"a bound is admitted against a list of decimal", "validateFacetSource", func(t *testing.T, b *value.Builder) error {
			t.Helper()
			list := completeNew(t, b, value.TypeSpec{Base: value.NoType, ListItem: value.BuiltinDecimal})
			_, err := b.AdmitBound(list, value.FacetMinInclusive, "1")
			return err
		}},
		{"a pattern is fixed", "allowedSchemaAttributes", func(_ *testing.T, b *value.Builder) error {
			return complete(b, restriction(value.BuiltinString, value.FacetSpec{Patterns: []*value.Pattern{pattern}, Fixed: value.FacetPattern}))
		}},
		{"an enumeration is fixed", "allowedSchemaAttributes", func(t *testing.T, b *value.Builder) error {
			t.Helper()
			return complete(b, restriction(value.BuiltinString, value.FacetSpec{Enumeration: enumeration(t, b, value.BuiltinString, "x"), Fixed: value.FacetEnumeration}))
		}},
		{"totalDigits is zero", "parseSizeFacetValue", func(_ *testing.T, b *value.Builder) error {
			return complete(b, restriction(value.BuiltinDecimal, value.FacetSpec{TotalDigits: present(0)}))
		}},
		{"a step declares minInclusive and minExclusive", "childOrderState.acceptFacet", func(t *testing.T, b *value.Builder) error {
			t.Helper()
			return complete(b, restriction(value.BuiltinDecimal, value.FacetSpec{MinInclusive: bound(t, b, value.FacetMinInclusive, "1"), MinExclusive: bound(t, b, value.FacetMinExclusive, "0")}))
		}},
		{"a step declares maxInclusive and maxExclusive", "childOrderState.acceptFacet", func(t *testing.T, b *value.Builder) error {
			t.Helper()
			return complete(b, restriction(value.BuiltinDecimal, value.FacetSpec{MaxInclusive: bound(t, b, value.FacetMaxInclusive, "0"), MaxExclusive: bound(t, b, value.FacetMaxExclusive, "1")}))
		}},
	} {
		t.Run(test.rule, func(t *testing.T) {
			t.Parallel()
			if !schemaFuncs[test.decider] {
				t.Fatalf("internal/schema declares no %s to decide the rule", test.decider)
			}
			if err := test.violate(t, literalBuilder()); !errors.Is(err, value.ErrMetadata) {
				t.Fatalf("error = %v, want ErrMetadata: %s rejects the rule before value sees it", err, test.decider)
			}
		})
	}
}

func declaredFacetErrors(t *testing.T) map[string]bool {
	t.Helper()
	declared := make(map[string]bool)
	for _, file := range parsePackage(t, ".") {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				constant, ok := spec.(*ast.ValueSpec)
				if typ, isIdent := constant.Type.(*ast.Ident); ok && isIdent && typ.Name == "facetError" {
					for _, name := range constant.Names {
						declared[name.Name] = true
					}
				}
			}
		}
	}
	if len(declared) == 0 {
		t.Fatal("found no facetError constant")
	}
	return declared
}

func schemaFunctions(t *testing.T) map[string]bool {
	t.Helper()
	names := make(map[string]bool)
	for _, file := range parsePackage(t, filepath.Join("..", "schema")) {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			name := fn.Name.Name
			if fn.Recv != nil {
				recv := fn.Recv.List[0].Type
				if star, isStar := recv.(*ast.StarExpr); isStar {
					recv = star.X
				}
				if ident, isIdent := recv.(*ast.Ident); isIdent {
					name = ident.Name + "." + name
				}
			}
			names[name] = true
		}
	}
	return names
}

func parsePackage(t *testing.T, dir string) []*ast.File {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	return files
}
