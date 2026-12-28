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
	normalized := map[string]uint64{}
	for field, limit := range reflect.ValueOf(Options(limits)).Fields() {
		normalized[field.Name] = limit.Convert(reflect.TypeFor[uint64]()).Uint()
	}
	limitsdoc.CheckDefaults(t, documented, normalized)
}
