package validate

import (
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func durationValueForTest(t *testing.T, lexical string, needs value.Needs) value.Value {
	t.Helper()
	b := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.Validate(value.BuiltinType(value.PrimitiveDuration), lexical, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFixedValueEqualUsesValueSpace(t *testing.T) {
	t.Parallel()
	const withIdentity = value.NeedCanonical | value.NeedIdentity
	fixed := durationValueForTest(t, "P1Y", withIdentity)
	for _, tc := range []struct {
		name         string
		actual       value.Value
		equal, valid bool
	}{
		{"equal in value space", durationValueForTest(t, "P12M", withIdentity), true, true},
		{"different value", durationValueForTest(t, "P13M", withIdentity), false, true},
		{"missing identity", durationValueForTest(t, "P12M", value.NeedCanonical), false, false},
	} {
		equal, valid := fixedValueEqual(tc.actual, fixed)
		if equal != tc.equal || valid != tc.valid {
			t.Fatalf("%s: got %v, %v want %v, %v", tc.name, equal, valid, tc.equal, tc.valid)
		}
	}
}
