package value

import (
	"testing"
	"unsafe"
)

func TestValueAndParsedValueKeepTheirMeasuredSizesOn64BitPlatforms(t *testing.T) {
	t.Parallel()
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the sizes the Go docs of valueFacts and parsedValue state are measured on 64-bit platforms")
	}
	if got := unsafe.Sizeof(Value{}); got != 72 {
		t.Errorf("Value is %d bytes, want 72", got)
	}
	if got := unsafe.Sizeof(parsedValue{}); got%16 != 8 {
		t.Errorf("parsedValue is %d bytes, %d over a multiple of 16, want 8 over", got, got%16)
	}
}

func TestIdentityTextBytesSaturatesAtTheLengthItsWordHolds(t *testing.T) {
	t.Parallel()
	if unsafe.Sizeof(0) < 8 {
		t.Skip("an int of a 32-bit platform holds no length near the saturation point")
	}
	widthOfLength := 48
	saturated := 1<<widthOfLength - 1
	for _, test := range []struct {
		length int
		want   int
	}{
		{length: saturated - 1, want: saturated - 1},
		{length: saturated, want: saturated},
		{length: saturated + 1, want: saturated},
		{length: 1 << (widthOfLength + 14), want: saturated},
	} {
		facts := valueFacts(valueList).withIdentity(primitiveQName, test.length)
		v := Value{facts: facts}
		if got := v.IdentityTextBytes(); got != test.want {
			t.Errorf("IdentityTextBytes() of a %d-byte text = %d, want %d", test.length, got, test.want)
		}
		if got := facts.identityKind(); got != primitiveQName {
			t.Errorf("identity kind beside a %d-byte text = %d, want %d", test.length, got, primitiveQName)
		}
		if !v.HasIdentity() || !facts.has(valueList) || v.HasQualifiedNames() {
			t.Errorf("flags beside a %d-byte text = %#x, want the identity and list flags alone", test.length, uint64(facts)&0xff)
		}
	}
}
