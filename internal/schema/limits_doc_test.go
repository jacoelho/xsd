package schema

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/limitsdoc"
)

func TestResourceLimitsDocStatesTheDefaultOfEveryOption(t *testing.T) {
	documented, err := limitsdoc.Defaults(os.DirFS(filepath.Join("..", "..")), "Compilation")
	if err != nil {
		t.Fatal(err)
	}
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	normalized := reflect.ValueOf(limits)
	for option := range reflect.TypeFor[Options]().Fields() {
		want, ok := documented[option.Name]
		if !ok {
			t.Errorf("%s is not documented under Compilation", option.Name)
			continue
		}
		field := normalized.FieldByName(option.Name)
		if !field.IsValid() {
			t.Errorf("%s: no normalized limit field %s", option.Name, option.Name)
			continue
		}
		var got uint64
		if field.CanInt() {
			got = uint64(max(field.Int(), 0))
		} else {
			got = field.Uint()
		}
		if got != want {
			t.Errorf("%s: doc default %d, code default %d", option.Name, want, got)
		}
	}
	for name := range documented {
		if _, ok := reflect.TypeFor[Options]().FieldByName(name); !ok {
			t.Errorf("%s is documented under Compilation but is not an option", name)
		}
	}
	for _, name := range []string{"MaxSchemaNames", "MaxFiniteOccurs"} {
		if documented[name] != 0 {
			t.Errorf("%s: doc default %d, want 0, which has a special meaning", name, documented[name])
		}
	}
}

func TestMaxSchemaNamesDocsStateTheBuiltinNameCount(t *testing.T) {
	least, err := BuiltinNameCountForTest()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..")
	for _, doc := range []struct{ path, want string }{
		{filepath.Join(root, "docs", "RESOURCE_LIMITS.md"), "a positive value below `" + strconv.Itoa(least) + "` is rejected"},
		{filepath.Join(root, "compile.go"), "a positive value below " + strconv.Itoa(least) + " is rejected"},
	} {
		text, err := os.ReadFile(doc.path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(text), doc.want) {
			t.Errorf("%s does not state %q, the built-in name count", doc.path, doc.want)
		}
	}
}
