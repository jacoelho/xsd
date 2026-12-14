package xmlstream

import (
	"math"
	"strings"
	"testing"
)

func TestSourcePositionLimit(t *testing.T) {
	for _, maxBytes := range []int64{0, math.MaxInt - 1, math.MaxInt} {
		var stream byteStream
		stream.reset(strings.NewReader("x\n"), maxBytes)
		stream.admittedBytes = math.MaxInt - 2
		if b, err := stream.readByte(); b != 'x' || err != nil {
			t.Fatalf("last representable byte = %q, %v", b, err)
		}
		if _, col := stream.nextBytePos(); col != math.MaxInt {
			t.Fatalf("last column = %d", col)
		}
		want := LimitPosition
		if maxBytes == math.MaxInt-1 {
			want = LimitInputBytes
		}
		_, err := stream.readByte()
		if got, ok := LimitOf(err); !ok || got != want || stream.offset() != math.MaxInt-1 {
			t.Fatalf("limit %d: offset %d, error %v, want limit %v", maxBytes, stream.offset(), err, want)
		}
	}
}
