package value

import (
	"math"
	"testing"
)

func TestParseFloatValueRoundsToTheNearestValueOfItsWidth(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		input string
		bits  uint32
	}{
		{"1", 0x3f800000},
		{"1.5", 0x3fc00000},
		{"0.1", 0x3dcccccd},
		{"-0.25", 0xbe800000},
		{"1e-45", 1},
		{"3.4028235e38", 0x7f7fffff},
		{"1e39", 0x7f800000},
		{"-1e39", 0xff800000},
		{"1e-50", 0},
		{"-1e-50", 0x80000000},
		{"0", 0},
		{"-0", 0x80000000},
		{"INF", 0x7f800000},
		{"-INF", 0xff800000},
	} {
		checkParsedFloatBits(t, PrimitiveFloat, tt.input, float64(math.Float32frombits(tt.bits)))
	}
	for _, tt := range []struct {
		input string
		bits  uint64
	}{
		{"1", 0x3ff0000000000000},
		{"1.5", 0x3ff8000000000000},
		{"0.1", 0x3fb999999999999a},
		{"-0.25", 0xbfd0000000000000},
		{"5e-324", 1},
		{"1.7976931348623157e308", 0x7fefffffffffffff},
		{"1e9999", 0x7ff0000000000000},
		{"-1e9999", 0xfff0000000000000},
		{"1e-9999", 0},
		{"-1e-9999", 0x8000000000000000},
		{"0", 0},
		{"-0", 0x8000000000000000},
		{"INF", 0x7ff0000000000000},
		{"-INF", 0xfff0000000000000},
	} {
		checkParsedFloatBits(t, PrimitiveDouble, tt.input, math.Float64frombits(tt.bits))
	}
	for _, kind := range []PrimitiveKind{PrimitiveFloat, PrimitiveDouble} {
		parsed, err := parseFloatValue(kind, "NaN", 0)
		if err != nil || !math.IsNaN(parsed.Value) {
			t.Errorf("parseFloatValue(%v, NaN) = %v, %v, want NaN", kind, parsed.Value, err)
		}
	}
}

func checkParsedFloatBits(t *testing.T, kind PrimitiveKind, input string, want float64) {
	t.Helper()
	parsed, err := parseFloatValue(kind, input, 0)
	if err != nil {
		t.Errorf("parseFloatValue(%v, %q): %v", kind, input, err)
		return
	}
	if math.Float64bits(parsed.Value) != math.Float64bits(want) {
		t.Errorf("parseFloatValue(%v, %q) = %x, want %x", kind, input, math.Float64bits(parsed.Value), math.Float64bits(want))
	}
}

func TestValidateFloatLexicalAcceptsNamedByteTypes(t *testing.T) {
	t.Parallel()
	type floatBytes []byte
	if err := validateFloatLexical(floatBytes("1.25e2"), 64); err != nil {
		t.Fatalf("named float bytes: %v", err)
	}
}
