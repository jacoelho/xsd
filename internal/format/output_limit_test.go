package format

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

type shortNilWriter struct{}

func (shortNilWriter) Write(p []byte) (int, error) {
	return len(p) - 1, nil
}

type formatWriterFunc func([]byte) (int, error)

func (f formatWriterFunc) Write(p []byte) (int, error) {
	return f(p)
}

type formatDualWriter struct {
	write       func([]byte) (int, error)
	writeString func(string) (int, error)
	writes      int
	strings     int
}

func (w *formatDualWriter) Write(p []byte) (int, error) {
	w.writes++
	return w.write(p)
}

func (w *formatDualWriter) WriteString(s string) (int, error) {
	w.strings++
	return w.writeString(s)
}

func outputLimitText(limit int64) string {
	return fmt.Sprintf("MaxOutputBytes=%d exceeded: XML formatted output byte limit exceeded", limit)
}

func TestMaxBytesWriterWriteAndWriteStringShareSemantics(t *testing.T) {
	t.Parallel()

	writeErr := errors.New("write")
	tests := []struct {
		name        string
		max         int64
		input       string
		delegateN   int
		delegate    error
		wantN       int
		wantErr     error
		wantCause   error
		wantLimit   bool
		wantCounted int64
	}{
		{name: "exact", max: 3, input: "abc", delegateN: 3, wantN: 3, wantCounted: 3},
		{name: "crossed limit", max: 2, input: "€x", delegateN: 2, wantN: 2, wantLimit: true, wantCounted: 2},
		{name: "crossed limit with writer error", max: 2, input: "abc", delegateN: 2, delegate: writeErr, wantN: 2, wantErr: writeErr, wantCounted: 2},
		{name: "negative count", max: 3, input: "abc", delegateN: -1, wantErr: io.ErrShortWrite},
		{name: "negative count with cause", max: 3, input: "abc", delegateN: -1, delegate: writeErr, wantErr: io.ErrShortWrite, wantCause: writeErr},
		{name: "oversized count", max: 3, input: "abc", delegateN: 4, wantErr: io.ErrShortWrite},
		{name: "oversized count with cause", max: 3, input: "abc", delegateN: 4, delegate: writeErr, wantErr: io.ErrShortWrite, wantCause: writeErr},
		{name: "short nil", max: 3, input: "abc", delegateN: 2, wantN: 2, wantErr: io.ErrShortWrite, wantCounted: 2},
		{name: "partial with cause", max: 3, input: "abc", delegateN: 2, delegate: writeErr, wantN: 2, wantErr: writeErr, wantCounted: 2},
		{name: "complete with cause", max: 3, input: "abc", delegateN: 3, delegate: writeErr, wantN: 3, wantErr: writeErr, wantCounted: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, method := range []string{"Write", "WriteString"} {
				t.Run(method, func(t *testing.T) {
					t.Parallel()
					var delegated string
					acceptAll := false
					delegate := func(s string) (int, error) {
						delegated = s
						if acceptAll {
							return len(s), nil
						}
						return tt.delegateN, tt.delegate
					}
					underlying := &formatDualWriter{
						write:       func(p []byte) (int, error) { return delegate(string(p)) },
						writeString: delegate,
					}
					bounded := newMaxBytesWriter(underlying, tt.max)
					var n int
					var err error
					if method == "Write" {
						n, err = bounded.Write([]byte(tt.input))
						if underlying.writes != 1 || underlying.strings != 0 {
							t.Fatalf("delegate calls = Write %d, WriteString %d", underlying.writes, underlying.strings)
						}
					} else {
						n, err = bounded.WriteString(tt.input)
						if underlying.writes != 0 || underlying.strings != 1 {
							t.Fatalf("delegate calls = Write %d, WriteString %d", underlying.writes, underlying.strings)
						}
					}
					if gotLimit := err != nil && err.Error() == outputLimitText(tt.max); gotLimit != tt.wantLimit {
						t.Fatalf("result error = %v, output limit failure = %t, want %t", err, gotLimit, tt.wantLimit)
					}
					if n != tt.wantN || (!tt.wantLimit && !errors.Is(err, tt.wantErr)) || (tt.wantCause != nil && !errors.Is(err, tt.wantCause)) {
						t.Fatalf("result = %d, %v; want %d, %v with cause %v", n, err, tt.wantN, tt.wantErr, tt.wantCause)
					}
					wantDelegated := tt.input
					if int64(len(wantDelegated)) > tt.max {
						wantDelegated = wantDelegated[:tt.max]
					}
					if delegated != wantDelegated {
						t.Fatalf("delegated %q, want byte prefix %q", delegated, wantDelegated)
					}
					acceptAll = true
					delegated = ""
					if _, err := bounded.WriteString(strings.Repeat("p", int(tt.max)+1)); err == nil || err.Error() != outputLimitText(tt.max) {
						t.Fatalf("a write past the limit = %v, want %q", err, outputLimitText(tt.max))
					}
					if left := tt.max - tt.wantCounted; int64(len(delegated)) != left {
						t.Fatalf("a later write delegated %d bytes, want the %d left under the limit", len(delegated), left)
					}
				})
			}
		})
	}
}

func TestMaxBytesWriterExhaustionAndEmptyWrites(t *testing.T) {
	t.Parallel()

	var out strings.Builder
	w := newMaxBytesWriter(&out, 1)
	if n, err := w.WriteString("a"); n != 1 || err != nil {
		t.Fatalf("first WriteString() = %d, %v", n, err)
	}
	if n, err := w.WriteString("b"); n != 0 || err == nil || err.Error() != outputLimitText(1) {
		t.Fatalf("exhausted WriteString() = %d, %v", n, err)
	}
	if n, err := w.Write(nil); n != 0 || err != nil {
		t.Fatalf("empty Write() = %d, %v", n, err)
	}
	if n, err := w.WriteString(""); n != 0 || err != nil {
		t.Fatalf("empty WriteString() = %d, %v", n, err)
	}
	if out.String() != "a" {
		t.Fatalf("writer = %q, want a", out.String())
	}
}

func TestMaxBytesWriterWritesStringsToAWriterWithoutWriteString(t *testing.T) {
	t.Parallel()

	var out strings.Builder
	w := newMaxBytesWriter(formatWriterFunc(out.Write), 3)
	if n, err := w.WriteString("abc"); n != 3 || err != nil {
		t.Fatalf("WriteString() = %d, %v", n, err)
	}
	if out.String() != "abc" {
		t.Fatalf("output = %q, want abc", out.String())
	}
}

func TestMaxBytesWriterAccountsActualBytesBeforeNextLimit(t *testing.T) {
	t.Parallel()

	calls := 0
	writer := formatWriterFunc(func(p []byte) (int, error) {
		calls++
		if calls == 1 {
			return 1, errors.New("first write")
		}
		return len(p), nil
	})
	w := newMaxBytesWriter(writer, 2)
	if n, err := w.Write([]byte("ab")); n != 1 || err == nil {
		t.Fatalf("first Write() = %d, %v", n, err)
	}
	if n, err := io.WriteString(w, "cd"); n != 1 || err == nil || err.Error() != outputLimitText(2) {
		t.Fatalf("second io.WriteString() = %d, %v", n, err)
	}
}

func TestFormatRejectsOutputBytesAfterPartialWrite(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root><item/></root>`, Options{MaxOutputBytes: 8})
	if err == nil || err.Error() != outputLimitText(8) {
		t.Fatalf("XML() error = %v, want %q", err, outputLimitText(8))
	}
	if out.Len() > 8 {
		t.Fatalf("output len = %d, want <= 8", out.Len())
	}
}

func TestFormatXMLReportsTheOutputLimitWhereverOutputIsCut(t *testing.T) {
	t.Parallel()

	const input = "<?pi data?>\n<root a=\"x &amp; y\">\n  <item>text &#x263A;</item>\n  <!-- c -->\n</root>"
	var full strings.Builder
	if err := XML(&full, input, Options{}); err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	for limit := int64(1); limit < int64(full.Len()); limit++ {
		var out strings.Builder
		want := outputLimitText(limit)
		if err := XML(&out, input, Options{MaxOutputBytes: limit}); err == nil || err.Error() != want {
			t.Fatalf("MaxOutputBytes=%d: error = %v, want %q", limit, err, want)
		}
	}
}

func TestFormatXMLRejectsShortWriteWithoutWriterError(t *testing.T) {
	err := XML(shortNilWriter{}, `<root/>`, Options{})
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("XML() error = %v, want %v", err, io.ErrShortWrite)
	}
}

func TestFormatXMLRejectsInvalidWriterCounts(t *testing.T) {
	writeErr := errors.New("write failed")
	tests := []struct {
		name      string
		write     formatWriterFunc
		wantCause bool
	}{
		{
			name:  "negative",
			write: func([]byte) (int, error) { return -1, nil },
		},
		{
			name:  "oversized",
			write: func(p []byte) (int, error) { return len(p) + 1, nil },
		},
		{
			name:      "negative with error",
			write:     func([]byte) (int, error) { return -1, writeErr },
			wantCause: true,
		},
		{
			name:      "oversized with error",
			write:     func(p []byte) (int, error) { return len(p) + 1, writeErr },
			wantCause: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := XML(test.write, `<root/>`, Options{})
			if !errors.Is(err, io.ErrShortWrite) {
				t.Fatalf("XML() error = %v, want %v", err, io.ErrShortWrite)
			}
			if errors.Is(err, writeErr) != test.wantCause {
				t.Fatalf("XML() error = %v, write cause present = %t, want %t", err, errors.Is(err, writeErr), test.wantCause)
			}
		})
	}
}

type failAtWriter struct {
	failAt int
	calls  int
	err    error
}

func (w *failAtWriter) accept(n int) (int, error) {
	w.calls++
	if w.calls == w.failAt {
		return 0, w.err
	}
	return n, nil
}

func (w *failAtWriter) Write(p []byte) (int, error) {
	return w.accept(len(p))
}

type failAtStringWriter struct {
	failAtWriter
}

func (w *failAtStringWriter) WriteString(s string) (int, error) {
	return w.accept(len(s))
}

func TestFormatXMLReturnsEveryWriterFailureUnchanged(t *testing.T) {
	t.Parallel()

	const input = "<?pi data?>\n<!-- head -->\n" +
		"<root a=\"x &amp; y\" b='a&#x41;b'>\n" +
		"  <item>text &lt; more &#x263A;</item>\n" +
		"  <data><![CDATA[a\nb]]></data>\n" +
		"  <empty/>\n" +
		"  <!-- inner -->\n" +
		"  <?inner pi?>\n" +
		"</root>\n<!-- tail -->"
	writeErr := errors.New("write failed")
	shapes := []struct {
		name   string
		writer func(failAt int) (io.Writer, *failAtWriter)
	}{
		{name: "Write only", writer: func(failAt int) (io.Writer, *failAtWriter) {
			w := &failAtWriter{failAt: failAt, err: writeErr}
			return w, w
		}},
		{name: "WriteString", writer: func(failAt int) (io.Writer, *failAtWriter) {
			w := &failAtStringWriter{failAtWriter{failAt: failAt, err: writeErr}}
			return w, &w.failAtWriter
		}},
	}
	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			t.Parallel()

			w, counter := shape.writer(0)
			if err := XML(w, input, Options{}); err != nil {
				t.Fatalf("XML() error = %v", err)
			}
			for n := 1; n <= counter.calls; n++ {
				w, _ := shape.writer(n)
				err := XML(w, input, Options{})
				if err != writeErr { //nolint:errorlint // The contract is the writer's error itself, not a wrapper of it.
					t.Fatalf("XML() failing write %d of %d: error = %v, want %v itself", n, counter.calls, err, writeErr)
				}
			}
		})
	}
}

func TestFormatRejectsANegativeOutputLimit(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root/>`, Options{MaxOutputBytes: -1})
	if err == nil || err.Error() != "MaxOutputBytes cannot be negative" {
		t.Fatalf("XML() error = %v, want %q", err, "MaxOutputBytes cannot be negative")
	}
	if out.Len() != 0 {
		t.Fatalf("XML() wrote %q under a rejected option", out.String())
	}
}
