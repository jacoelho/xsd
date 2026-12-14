package xmlstream

import (
	"math"
	"strings"
	"testing"
)

func TestPositionsContinuePastThe32BitRange(t *testing.T) {
	t.Parallel()
	var stream byteStream
	stream.reset(strings.NewReader("xy\nz"), 0)
	stream.admittedBytes = math.MaxInt32
	stream.line = math.MaxInt32
	for _, want := range []struct {
		next         byte
		line, column int64
	}{
		{'x', 2147483647, 2147483648},
		{'y', 2147483647, 2147483649},
		{'\n', 2147483647, 2147483650},
		{'z', 2147483648, 1},
	} {
		line, column := stream.nextBytePos()
		next, err := stream.readByte()
		if err != nil || next != want.next || line != want.line || column != want.column {
			t.Fatalf("byte %q at %d:%d, error %v, want %q at %d:%d", next, line, column, err, want.next, want.line, want.column)
		}
	}
	if got := stream.offset(); got != 2147483651 {
		t.Fatalf("offset = %d, want 2147483651", got)
	}
}
