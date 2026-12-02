package schema_test

import (
	"go/types"
	"testing"
)

func TestSchemaHasNoExportedField(t *testing.T) {
	t.Parallel()
	schema, ok := loadSchemaPackage(t).pkg.Scope().Lookup("Schema").Type().Underlying().(*types.Struct)
	if !ok {
		t.Fatal("schema.Schema is not a struct")
	}
	for field := range schema.Fields() {
		if field.Exported() {
			t.Errorf("schema.Schema exports field %s; a published schema is read only through its package's functions", field.Name())
		}
	}
}
