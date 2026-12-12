package schema

import (
	"go/ast"
	goparser "go/parser"
	"go/token"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestMissingSimpleType(t *testing.T) {
	t.Parallel()

	name := QName{namespace: 1, local: 2}
	got := missingSimpleType(name)
	if got.decl != (simpleType{Name: name, Missing: true}) {
		t.Fatalf("missingSimpleType().decl = %+v", got.decl)
	}
	if got.spec.Facets.Whitespace != (value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true}) ||
		got.spec.Base != value.BuiltinString || got.spec.ListItem != value.NoType {
		t.Fatalf("missingSimpleType().spec = %+v", got.spec)
	}
	if missingSimpleTypeLocalName != "missing" {
		t.Fatalf("MissingSimpleTypeLocalName() = %q", missingSimpleTypeLocalName)
	}
}

// The build stores only simpleType, so a declaration field of a type from
// internal/value would give schema a second copy of value-owned structure
// that compiler code could read after Builder.Complete.
func TestSimpleTypeDeclarationHoldsNoValueStructure(t *testing.T) {
	t.Parallel()

	file, err := goparser.ParseFile(token.NewFileSet(), "simple_type.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var fields *ast.FieldList
	ast.Inspect(file, func(n ast.Node) bool {
		if ts, ok := n.(*ast.TypeSpec); ok && ts.Name.Name == "simpleType" {
			if st, ok := ts.Type.(*ast.StructType); ok {
				fields = st.Fields
			}
		}
		return fields == nil
	})
	if fields == nil {
		t.Fatal("simple_type.go declares no simpleType struct")
	}
	for _, field := range fields.List {
		ast.Inspect(field.Type, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if pkg, ok := n.X.(*ast.Ident); ok && pkg.Name == "value" {
					t.Errorf("simpleType field %s has type from internal/value: value.%s", fieldNames(field), n.Sel.Name)
				}
			case *ast.Ident:
				if n.Name == "SimpleTypeID" {
					t.Errorf("simpleType field %s references SimpleTypeID, a value.TypeID alias", fieldNames(field))
				}
			}
			return true
		})
	}
}

func fieldNames(field *ast.Field) string {
	if len(field.Names) == 0 {
		return "(embedded)"
	}
	return field.Names[0].Name
}

func TestSimpleTypeByID(t *testing.T) {
	t.Parallel()

	types := []simpleType{
		{Name: QName{local: 1}},
		{Name: QName{local: 2}},
	}
	got, ok := simpleTypeByID(types, 1)
	if !ok || got.Name != types[1].Name {
		t.Fatalf("SimpleTypeByID(valid) = %+v, %v; want type 1, true", got, ok)
	}
	for _, id := range []SimpleTypeID{NoSimpleType, 2} {
		got, ok := simpleTypeByID(types, id)
		if ok || got != nil {
			t.Fatalf("SimpleTypeByID(%d) = %+v, %v; want nil, false", id, got, ok)
		}
	}
}

func TestSimpleTypeFinalAllows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		wantErr    string
		want       bool
		final      DerivationMask
		derivation DerivationMask
	}{
		{
			name:       "restriction allowed",
			derivation: DerivationRestriction,
			want:       true,
		},
		{
			name:       "list allowed",
			derivation: derivationList,
			want:       true,
		},
		{
			name:       "union allowed",
			derivation: derivationUnion,
			want:       true,
		},
		{
			name:       "restriction blocked",
			final:      DerivationRestriction,
			derivation: DerivationRestriction,
		},
		{
			name:       "list blocked",
			final:      derivationList | derivationUnion,
			derivation: derivationList,
		},
		{
			name:       "union blocked",
			final:      derivationUnion,
			derivation: derivationUnion,
		},
		{
			name:       "invalid final mask",
			final:      DerivationExtension,
			derivation: DerivationRestriction,
			wantErr:    "simple type final mask is invalid",
		},
		{
			name:       "invalid derivation",
			derivation: DerivationExtension,
			wantErr:    "simple type final derivation is invalid",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := simpleTypeFinalAllows(tt.final, tt.derivation)
			if tt.wantErr == "" {
				if err != nil || got != tt.want {
					t.Fatalf("simpleTypeFinalAllows() = %v, %v; want %v", got, err, tt.want)
				}
				return
			}
			if got || err == nil || err.Error() != tt.wantErr {
				t.Fatalf("simpleTypeFinalAllows() = %v, %v; want error %q", got, err, tt.wantErr)
			}
		})
	}
}
