package format

import (
	"errors"
	"fmt"
	"io"
)

// maxBytesWriter is the single owner of output accounting and of the output
// limit failure. It reports every incomplete delegated write as an error,
// including one whose writer returned a nil error, so formatter success
// implies complete output.
type maxBytesWriter struct {
	w   io.Writer
	max int64
	n   int64
}

func newMaxBytesWriter(w io.Writer, maxBytes int64) *maxBytesWriter {
	return &maxBytesWriter{w: w, max: maxBytes}
}

func (w *maxBytesWriter) WriteByte(value byte) error {
	_, err := w.Write([]byte{value})
	return err
}

func (w *maxBytesWriter) Write(p []byte) (int, error) {
	allowed, limitErr := w.admit(len(p))
	if allowed == 0 && limitErr != nil {
		return 0, limitErr
	}
	n, err := w.w.Write(p[:allowed])
	return w.record(allowed, n, err, limitErr)
}

func (w *maxBytesWriter) WriteString(s string) (int, error) {
	allowed, limitErr := w.admit(len(s))
	if allowed == 0 && limitErr != nil {
		return 0, limitErr
	}
	n, err := io.WriteString(w.w, s[:allowed])
	return w.record(allowed, n, err, limitErr)
}

// admit returns how many of want bytes fit under the limit, and the limit
// error when not all of them do.
func (w *maxBytesWriter) admit(want int) (int, error) {
	remaining := w.max - w.n
	if int64(want) <= remaining {
		return want, nil
	}
	return int(remaining), fmt.Errorf("MaxOutputBytes=%d exceeded: XML formatted output byte limit exceeded", w.max)
}

// record accounts the n bytes a delegated write of want bytes reported. The
// delegate's own failure takes precedence over limitErr.
func (w *maxBytesWriter) record(want, n int, err, limitErr error) (int, error) {
	if n < 0 || n > want {
		if err != nil {
			return 0, errors.Join(io.ErrShortWrite, err)
		}
		return 0, io.ErrShortWrite
	}
	w.n += int64(n)
	if n != want && err == nil {
		return n, io.ErrShortWrite
	}
	if err != nil {
		return n, err
	}
	return n, limitErr
}
