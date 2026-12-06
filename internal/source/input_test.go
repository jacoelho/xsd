package source

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestBytesInputFinishCompletesIdentityAfterPartialRead(t *testing.T) {
	t.Parallel()

	input, opened := Bytes("schema.xsd", []byte("schema")).OpenInput(100)
	if input == nil || opened.Err != nil {
		t.Fatalf("OpenInput() = input %v, result %+v", input != nil, opened)
	}
	buf := make([]byte, 2)
	if n, err := input.Read(buf); n != 2 || err != nil {
		t.Fatalf("Input.Read() = %d, %v; want 2, nil", n, err)
	}
	result := input.Finish()
	if result.Err != nil || result.Bytes != 6 || result.Digest != sha256.Sum256([]byte("schema")) {
		t.Fatalf("Finish() = %+v, want complete immutable source identity", result)
	}
}

func TestBytesInputStatesItsUnreadLength(t *testing.T) {
	t.Parallel()

	statedLength := func(t *testing.T, input *Input) int {
		t.Helper()
		sized, ok := io.Reader(input).(interface{ Len() int })
		if !ok {
			t.Fatal("Input states no length")
		}
		return sized.Len()
	}

	inMemory, opened := Bytes("schema.xsd", []byte("schema")).OpenInput(100)
	if inMemory == nil || opened.Err != nil {
		t.Fatalf("OpenInput() = input %v, result %+v", inMemory != nil, opened)
	}
	if got := statedLength(t, inMemory); got != 6 {
		t.Fatalf("Len() before reading = %d, want 6", got)
	}
	if n, err := inMemory.Read(make([]byte, 2)); n != 2 || err != nil {
		t.Fatalf("Input.Read() = %d, %v; want 2, nil", n, err)
	}
	if got := statedLength(t, inMemory); got != 4 {
		t.Fatalf("Len() after reading 2 of 6 bytes = %d, want 4", got)
	}

	streamed, opened := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("schema")), nil
	}).OpenInput(100)
	if streamed == nil || opened.Err != nil {
		t.Fatalf("OpenInput() = input %v, result %+v", streamed != nil, opened)
	}
	if got := statedLength(t, streamed); got >= 0 {
		t.Fatalf("Len() of an opener's input = %d, want a negative length", got)
	}
}

func TestSourceReadLimit(t *testing.T) {
	t.Parallel()
	input, result := Bytes("schema.xsd", []byte("1234")).OpenInput(3)
	if input != nil || !result.LimitExceeded || result.Bytes != 0 || result.Err != nil {
		t.Fatalf("OpenInput() = %v, %+v; want no input, the limit exceeded, no bytes read and no source error", input, result)
	}
}

func TestInputBeyondItsLimitReportsOnlyTheSourceFailure(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, result ReadResult, cause error) {
		t.Helper()
		if !result.LimitExceeded || result.Err != cause { //nolint:errorlint // The result holds the source's error itself.
			t.Fatalf("Finish() = %+v, want the limit exceeded and exactly the cause %v", result, cause)
		}
	}

	t.Run("read error", func(t *testing.T) {
		t.Parallel()
		readErr := errors.New("read failed at limit")
		result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
			return &dataErrorReader{data: []byte("ab"), err: readErr}, nil
		}), 1)
		check(t, result, readErr)
	})

	t.Run("close error", func(t *testing.T) {
		t.Parallel()
		closeErr := errors.New("close failed at limit")
		result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
			return &trackingReadCloser{Reader: strings.NewReader("ab"), closeErr: closeErr}, nil
		}), 1)
		check(t, result, closeErr)
	})
}

func TestSourceReadWithZeroLimitDistinguishesEmptyAndOversize(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		source   Source
		wantData string
		wantOver bool
	}{
		{name: "empty bytes", source: Bytes("empty.xsd", nil)},
		{name: "empty opener", source: Opener("empty.xsd", func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("")), nil
		})},
		{name: "non-empty bytes", source: Bytes("schema.xsd", []byte("x")), wantOver: true},
		{name: "non-empty opener", source: Opener("schema.xsd", func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("x")), nil
		}), wantOver: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := finishSource(t, tt.source, 0)
			if result.LimitExceeded != tt.wantOver {
				t.Fatalf("OpenInput().Finish() exceeded = %v, want %v", result.LimitExceeded, tt.wantOver)
			}
			if tt.wantOver {
				if result.Err != nil {
					t.Fatalf("OpenInput().Finish() error = %v, want no source error", result.Err)
				}
				return
			}
			if result.Err != nil || result.Bytes != int64(len(tt.wantData)) {
				t.Fatalf("OpenInput().Finish() = %+v; want %q, nil", result, tt.wantData)
			}
		})
	}
}

func TestSourceInputPreservesBytesBeforeReadError(t *testing.T) {
	t.Parallel()

	want := errors.New("read failed")
	s := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return &dataErrorReader{data: []byte("schema"), err: want}, nil
	})
	result := finishSource(t, s, 100)
	if result.LimitExceeded || !errors.Is(result.Err, want) || result.Bytes != int64(len("schema")) || result.Digest != sha256.Sum256([]byte("schema")) {
		t.Fatalf("OpenInput().Finish() = %+v", result)
	}
}

func TestSourceInputPreservesReadErrorAtByteLimit(t *testing.T) {
	t.Parallel()

	readErr := errors.New("read failed at limit")
	result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
		return &dataErrorReader{data: []byte("ab"), err: readErr}, nil
	}), 1)

	if !result.LimitExceeded || !errors.Is(result.Err, readErr) {
		t.Fatalf("OpenInput().Finish() = %+v, want byte limit joined with read error", result)
	}
}

func TestSourceInputRejectsRepeatedEmptyReadsAndCloses(t *testing.T) {
	t.Parallel()

	reader := &emptyReadCloser{terminal: errors.New("unbounded empty reads")}
	result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
		return reader, nil
	}), 1)

	if !errors.Is(result.Err, io.ErrNoProgress) {
		t.Fatalf("OpenInput().Finish() = %+v, want io.ErrNoProgress", result)
	}
	if reader.reads != maxConsecutiveEmptySchemaReads || !reader.closed {
		t.Fatalf("reader = %d reads, closed %v; want %d, true", reader.reads, reader.closed, maxConsecutiveEmptySchemaReads)
	}
}

func TestSourceInputIgnoresReaderReturnedWithOpenError(t *testing.T) {
	t.Parallel()
	openErr := errors.New("open failed")
	closeErr := errors.New("close failed")
	reader := &trackingReadCloser{Reader: strings.NewReader("schema"), closeErr: closeErr}
	_, result := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return reader, openErr //nolint:nilnil // A reader returned with an open error must be ignored.
	}).OpenInput(100)

	if !errors.Is(result.Err, openErr) || errors.Is(result.Err, closeErr) || result.OpenNotFound {
		t.Fatalf("OpenInput() = %+v, want open error only", result)
	}
	if reader.closes != 0 {
		t.Fatalf("OpenInput() closed reader returned with open error %d times, want 0", reader.closes)
	}
}

func TestSourceInputClassifiesOnlyPureOpenAbsence(t *testing.T) {
	t.Parallel()

	_, pure := Opener("missing.xsd", func() (io.ReadCloser, error) {
		return nil, fmt.Errorf("open missing schema: %w", os.ErrNotExist)
	}).OpenInput(100)

	if !pure.OpenNotFound {
		t.Fatalf("OpenInput(pure absence) = %+v, want OpenNotFound", pure)
	}

	closeErr := errors.New("close failed")
	reader := &trackingReadCloser{Reader: strings.NewReader("schema"), closeErr: closeErr}
	_, withReader := Opener("missing.xsd", func() (io.ReadCloser, error) {
		return reader, os.ErrNotExist //nolint:nilnil // A reader returned with an open error must be ignored.
	}).OpenInput(100)

	if !withReader.OpenNotFound || errors.Is(withReader.Err, closeErr) || reader.closes != 0 {
		t.Fatalf("OpenInput(reader with not-exist error) = %+v, closes %d; want OpenNotFound and reader ignored", withReader, reader.closes)
	}

	other := errors.New("permission check failed")
	_, mixed := Opener("missing.xsd", func() (io.ReadCloser, error) {
		return nil, errors.Join(os.ErrNotExist, other)
	}).OpenInput(100)

	if mixed.OpenNotFound || !errors.Is(mixed.Err, other) {
		t.Fatalf("OpenInput(not-exist joined with other error) = %+v, want unsuppressible error", mixed)
	}
}

func TestMissingFileSourceReturnsPureOpenAbsence(t *testing.T) {
	t.Parallel()
	_, result := File(filepath.Join(t.TempDir(), "missing.xsd")).OpenInput(100)
	if !result.OpenNotFound || !errors.Is(result.Err, os.ErrNotExist) {
		t.Fatalf("OpenInput(missing file) = %+v, want pure open absence", result)
	}
}

func TestOpenerReturningStdlibOpenFailureIsPureAbsence(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "missing.xsd")
	_, result := Opener(missing, func() (io.ReadCloser, error) {
		return os.Open(missing) //nolint:gosec // Test path is contained by t.TempDir.
	}).OpenInput(100)

	if !result.OpenNotFound || !errors.Is(result.Err, os.ErrNotExist) {
		t.Fatalf("OpenInput(os.Open failure) = %+v, want pure open absence", result)
	}
	if errors.Is(result.Err, os.ErrInvalid) {
		t.Fatalf("OpenInput(os.Open failure) error = %v, contains cleanup error", result.Err)
	}
}

func TestSourceInputReportsOpenError(t *testing.T) {
	t.Parallel()
	openErr := errors.New("open failed")
	_, result := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return nil, openErr
	}).OpenInput(10)

	if !errors.Is(result.Err, openErr) {
		t.Fatalf("OpenInput() = %+v, want open error", result)
	}
}

func TestSourceInputRejectsNilReaderWithoutError(t *testing.T) {
	t.Parallel()
	_, result := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return nil, nil //nolint:nilnil // The opener contract rejects a nil reader without an error.
	}).OpenInput(10)

	if result.OpenNotFound {
		t.Fatalf("OpenInput() = %+v, want open error without absence", result)
	}
	assertSourceFailureWithoutDiagnostic(t, result.Err)
}

func TestSourceInputRejectsSourcesWithoutContentWithoutDiagnostic(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]Source{
		"zero source": {},
		"nil opener":  Opener("schema.xsd", nil),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			input, result := src.OpenInput(10)
			if input != nil {
				t.Fatalf("OpenInput() input = %v, want nil", input)
			}
			assertSourceFailureWithoutDiagnostic(t, result.Err)
		})
	}
}

// assertSourceFailureWithoutDiagnostic fails unless err is a failure without
// a diagnostic code, which the schema loader gives a read failure once.
func assertSourceFailureWithoutDiagnostic(t *testing.T, err error) {
	t.Helper()
	var diagnostic *xsderrors.Error
	if err == nil || errors.As(err, &diagnostic) {
		t.Fatalf("error = %v, want a failure without a diagnostic code", err)
	}
}

type closeErrorReader struct {
	io.Reader

	err error
}

func (r closeErrorReader) Close() error { return r.err }

type trackingReadCloser struct {
	io.Reader

	closeErr error
	closed   bool
	closes   int
}

func (r *trackingReadCloser) Close() error {
	r.closed = true
	r.closes++
	return r.closeErr
}

type dataErrorReader struct {
	data []byte
	err  error
	done bool
}

func (r *dataErrorReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, r.err
	}
	r.done = true
	return copy(p, r.data), r.err
}

func (*dataErrorReader) Close() error { return nil }

type emptyReadCloser struct {
	terminal error
	reads    int
	closed   bool
}

func (r *emptyReadCloser) Read([]byte) (int, error) {
	if r.reads > maxConsecutiveEmptySchemaReads {
		return 0, r.terminal
	}
	r.reads++
	return 0, nil
}

func (r *emptyReadCloser) Close() error {
	r.closed = true
	return nil
}

func TestOpenerReturnsCloseErrorAfterSuccessfulRead(t *testing.T) {
	t.Parallel()
	want := errors.New("close failed")
	s := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return closeErrorReader{Reader: strings.NewReader("schema"), err: want}, nil
	})
	if err := finishSource(t, s, 100).Err; !errors.Is(err, want) {
		t.Fatalf("Read() error = %v, want %v", err, want)
	}
}

func TestSourceInputPreservesReadAndCloseErrors(t *testing.T) {
	t.Parallel()
	readErr := errors.New("read failed")
	closeErr := errors.New("close failed")
	reader := &trackingReadCloser{Reader: &dataErrorReader{data: []byte("schema"), err: readErr}, closeErr: closeErr}
	result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
		return reader, nil
	}), 100)

	if !errors.Is(result.Err, readErr) || !errors.Is(result.Err, closeErr) {
		t.Fatalf("OpenInput().Finish() = %+v, want joined read and close errors", result)
	}
	if !reader.closed {
		t.Fatal("OpenInput().Finish() did not close reader after read error")
	}
}

func TestInputFinishDrainsDetachesAndIsStable(t *testing.T) {
	t.Parallel()

	reader := &trackingReadCloser{Reader: strings.NewReader("schema")}
	input, opened := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return reader, nil
	}).OpenInput(100)
	if input == nil || opened.Err != nil {
		t.Fatalf("OpenInput() = input %v, result %+v", input != nil, opened)
	}

	buf := make([]byte, 2)
	n, err := input.Read(buf)
	if n != 2 || err != nil || string(buf) != "sc" {
		t.Fatalf("Input.Read() = %d, %v, %q; want 2, nil, sc", n, err, buf)
	}
	first := input.Finish()
	second := input.Finish()
	if first != second {
		t.Fatalf("Finish() changed on repeat: first %+v, second %+v", first, second)
	}
	if first.Bytes != int64(len("schema")) || first.Digest != sha256.Sum256([]byte("schema")) || first.Err != nil {
		t.Fatalf("Finish() = %+v, want complete schema", first)
	}
	if reader.closes != 1 {
		t.Fatalf("reader closes = %d, want 1", reader.closes)
	}
	if n, err := input.Read(buf); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("Read() after Finish() = %d, %v; want EOF", n, err)
	}
}

func TestInputDiscardClosesOnceWithoutReading(t *testing.T) {
	t.Parallel()
	open := func(t *testing.T, r *trackingReadCloser) *Input {
		t.Helper()
		input, opened := Opener("schema.xsd", func() (io.ReadCloser, error) { return r, nil }).OpenInput(100)
		if input == nil || opened.Err != nil {
			t.Fatalf("OpenInput() = input %v, result %+v", input != nil, opened)
		}
		return input
	}

	t.Run("unread input closes once and returns the close error", func(t *testing.T) {
		t.Parallel()
		closeErr := errors.New("close failed")
		reader := &trackingReadCloser{Reader: strings.NewReader("schema"), closeErr: closeErr}
		input := open(t, reader)
		if err := input.Discard(); !errors.Is(err, closeErr) {
			t.Fatalf("Discard() = %v, want %v", err, closeErr)
		}
		if err := input.Discard(); err != nil {
			t.Fatalf("second Discard() = %v, want nil", err)
		}
		if result := input.Finish(); !errors.Is(result.Err, closeErr) {
			t.Fatalf("Finish() after Discard() = %+v, want the close error", result)
		}
		if reader.closes != 1 {
			t.Fatalf("closes = %d, want 1", reader.closes)
		}
		if n, err := input.Read(make([]byte, 4)); n != 0 || !errors.Is(err, io.EOF) {
			t.Fatalf("Read() after Discard() = %d, %v; want EOF", n, err)
		}
	})
	t.Run("after Finish returns nil without a second close", func(t *testing.T) {
		t.Parallel()
		reader := &trackingReadCloser{Reader: strings.NewReader("schema")}
		input := open(t, reader)
		input.Finish()
		if err := input.Discard(); err != nil {
			t.Fatalf("Discard() after Finish() = %v, want nil", err)
		}
		if reader.closes != 1 {
			t.Fatalf("closes = %d, want 1", reader.closes)
		}
	})
	t.Run("after a failed read keeps both errors", func(t *testing.T) {
		t.Parallel()
		readErr := errors.New("read failed")
		closeErr := errors.New("close failed")
		reader := &trackingReadCloser{Reader: &dataErrorReader{data: []byte("schema"), err: readErr}, closeErr: closeErr}
		input := open(t, reader)
		if _, err := io.ReadAll(input); !errors.Is(err, readErr) {
			t.Fatalf("ReadAll() = %v, want %v", err, readErr)
		}
		if err := input.Discard(); !errors.Is(err, closeErr) {
			t.Fatalf("Discard() = %v, want %v", err, closeErr)
		}
		result := input.Finish()
		if !errors.Is(result.Err, readErr) || !errors.Is(result.Err, closeErr) {
			t.Fatalf("Finish() = %+v, want joined read and close errors", result)
		}
	})
}

func TestZeroInputReturnsActionableStableError(t *testing.T) {
	t.Parallel()

	var input Input
	first := input.Finish()
	second := input.Finish()
	assertSourceFailureWithoutDiagnostic(t, first.Err)
	if first.Err != second.Err || //nolint:errorlint // The repeated result must retain the exact stable error.
		first.Bytes != second.Bytes || first.Digest != second.Digest {
		t.Fatalf("zero Input Finish() changed: first %+v, second %+v", first, second)
	}
	if n, err := input.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("zero Input Read() after Finish() = %d, %v; want EOF", n, err)
	}
}

func TestInputFinishProbesOnlyOneByteBeyondLimit(t *testing.T) {
	t.Parallel()

	reader := &countingReadCloser{Reader: strings.NewReader("abcdef")}
	result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
		return reader, nil
	}), 3)
	if !result.LimitExceeded || result.Bytes != 4 || result.Err != nil {
		t.Fatalf("Finish() = %+v, want four bytes, the limit exceeded and no source error", result)
	}
	if reader.bytes != 4 {
		t.Fatalf("underlying bytes read = %d, want max+1 = 4", reader.bytes)
	}
}

type countingReadCloser struct {
	io.Reader

	bytes  int
	closed bool
}

func (r *countingReadCloser) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.bytes += n
	return n, err
}

func (r *countingReadCloser) Close() error {
	r.closed = true
	return nil
}

func finishSource(t *testing.T, s Source, maxBytes int64) ReadResult {
	t.Helper()
	input, result := s.OpenInput(maxBytes)
	if input != nil {
		result = input.Finish()
	}
	return result
}
