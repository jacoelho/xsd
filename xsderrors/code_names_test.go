package xsderrors_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// codeNameExceptions lists the Code constants whose name does not spell
// their wire code, with the reason.
var codeNameExceptions = map[string]string{
	"CodeUnsupportedRedefine": "the wire code names the element with its xs prefix",
}

func TestCodeConstantsSpellTheirWireCodes(t *testing.T) {
	parsed, err := parser.ParseFile(token.NewFileSet(), "errors.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse errors.go: %v", err)
	}
	separators := strings.NewReplacer(".", "", "_", "")
	checked := 0
	for _, decl := range parsed.Decls {
		constants, ok := decl.(*ast.GenDecl)
		if !ok || constants.Tok != token.CONST {
			continue
		}
		for _, spec := range constants.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok || len(value.Names) != 1 || len(value.Values) != 1 {
				continue
			}
			typ, ok := value.Type.(*ast.Ident)
			literal, isLiteral := value.Values[0].(*ast.BasicLit)
			if !ok || typ.Name != "Code" || !isLiteral {
				continue
			}
			wire, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatalf("%s: %v", value.Names[0].Name, err)
			}
			checked++
			name := value.Names[0].Name
			spelled := strings.EqualFold(name, "Code"+separators.Replace(wire))
			_, excepted := codeNameExceptions[name]
			switch {
			case !spelled && !excepted:
				t.Errorf("%s does not spell its wire code %q", name, wire)
			case spelled && excepted:
				t.Errorf("exception %s spells its wire code %q; remove it", name, wire)
			}
		}
	}
	if checked == 0 {
		t.Fatal("errors.go declares no Code constant with a literal wire code")
	}
}
