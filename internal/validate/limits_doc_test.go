package validate

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jacoelho/xsd/internal/limitsdoc"
)

func TestResourceLimitsDocStatesTheDefaultOfEveryOption(t *testing.T) {
	documented, err := limitsdoc.Defaults(os.DirFS(filepath.Join("..", "..")), "Validation")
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
			t.Errorf("%s is not documented under Validation", option.Name)
			continue
		}
		field := normalized.FieldByIndex(option.Index)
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
			t.Errorf("%s is documented under Validation but is not an option", name)
		}
	}
}
