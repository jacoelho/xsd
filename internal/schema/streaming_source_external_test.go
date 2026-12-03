package schema_test

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

type readRequestRecorder struct {
	reader  io.Reader
	largest int
}

func (r *readRequestRecorder) Read(p []byte) (int, error) {
	r.largest = max(r.largest, len(p))
	return r.reader.Read(p)
}

func TestCompileOpenSourceUsesBoundedReadRequests(t *testing.T) {
	t.Parallel()

	const (
		comments = 1 << 16
		maxRead  = 128 << 10
	)
	xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">` + strings.Repeat("<!-- padding -->", comments) + `</xs:schema>`
	recorder := &readRequestRecorder{reader: strings.NewReader(xsdText)}
	src := source.Opener("streaming.xsd", func() (io.ReadCloser, error) {
		return io.NopCloser(recorder), nil
	})

	if _, err := schema.Compile(schema.Options{}, []source.Source{src}); err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if recorder.largest == 0 {
		t.Fatal("source was never read")
	}
	if recorder.largest > maxRead {
		t.Fatalf("largest read request = %d bytes for a %d-byte source, want at most %d", recorder.largest, len(xsdText), maxRead)
	}
}

func TestCompileSourceAcquisitionErrorsPrecedeEarlyXMLParseErrors(t *testing.T) {
	t.Parallel()

	malformed := []byte(`<xs:schema><broken></xs:schema>`)
	readErr := errors.New("source read failed")
	closeErr := errors.New("source close failed")
	wrappedEOF := fmt.Errorf("closed: %w", io.EOF)
	complete := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	tests := []struct {
		name      string
		data      []byte // overrides the malformed document when set
		readErr   error
		closeErr  error
		wantCause error
		wantCode  xsderrors.Code
	}{
		{
			name:      "read error",
			readErr:   readErr,
			wantCause: readErr,
			wantCode:  xsderrors.CodeSchemaRead,
		},
		{
			name:      "close error",
			closeErr:  closeErr,
			wantCause: closeErr,
			wantCode:  xsderrors.CodeSchemaRead,
		},
		{
			// Characterisation row: source.Input applies the same identity rule
			// as the instance reader, so a wrapped EOF after a complete schema
			// is a read failure.
			name:      "wrapped EOF after complete schema",
			data:      complete,
			readErr:   wrappedEOF,
			wantCause: wrappedEOF,
			wantCode:  xsderrors.CodeSchemaRead,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			data := malformed
			if test.data != nil {
				data = test.data
			}
			reader := &stagedSchemaReadCloser{
				data:     data,
				readErr:  test.readErr,
				closeErr: test.closeErr,
			}
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Opener("broken.xsd", func() (io.ReadCloser, error) {
				return reader, nil
			})})

			if err == nil {
				t.Fatal("Compile() succeeded for malformed schema")
			}
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok {
				t.Fatalf("Compile() error = %v, want structured diagnostic", err)
			}
			if diagnostic.Code() != test.wantCode {
				t.Fatalf("Compile() code = %q, want %q; error = %v", diagnostic.Code(), test.wantCode, err)
			}
			if !errors.Is(err, test.wantCause) {
				t.Fatalf("Compile() error = %v, want cause %v", err, test.wantCause)
			}
			if !reader.closed {
				t.Fatal("Compile() did not close the source after the parser failed")
			}
		})
	}
}

func TestCompileSourceLimitPrecedesEarlyXMLParseError(t *testing.T) {
	t.Parallel()

	malformed := `<xs:schema><broken></xs:schema>`
	reader := &stagedSchemaReadCloser{
		data:    []byte(malformed + strings.Repeat("x", 1024)),
		readErr: io.EOF,
	}
	_, err := schema.Compile(schema.Options{MaxSchemaSourceBytes: int64(len(malformed))}, []source.Source{source.Opener("limited.xsd", func() (io.ReadCloser, error) { return reader, nil })})

	if err == nil {
		t.Fatal("Compile() succeeded beyond the source byte limit")
	}
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok {
		t.Fatalf("Compile() error = %v, want structured diagnostic", err)
	}
	if diagnostic.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("Compile() code = %q, want %q; error = %v", diagnostic.Code(), xsderrors.CodeSchemaLimit, err)
	}
	if !reader.closed {
		t.Fatal("Compile() did not close the limited source")
	}
}

func TestCompileRejectsDifferentRawContentForOneSourceIdentity(t *testing.T) {
	t.Parallel()

	const name = "shared.xsd"
	open := func(element string) source.Source {
		xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="` + element + `" type="xs:string"/></xs:schema>`
		return source.Opener(name, func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(xsdText)), nil
		})
	}

	_, err := schema.Compile(schema.Options{}, []source.Source{open("first"), open("other")})
	if err == nil {
		t.Fatal("Compile() accepted different raw content for one source identity")
	}
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok {
		t.Fatalf("Compile() error = %v, want structured diagnostic", err)
	}
	if diagnostic.Code() != xsderrors.CodeSchemaReference {
		t.Fatalf("Compile() code = %q, want %q; error = %v", diagnostic.Code(), xsderrors.CodeSchemaReference, err)
	}
	if !strings.Contains(err.Error(), "different document content") {
		t.Fatalf("Compile() error = %v, want identity-content conflict", err)
	}
}

func TestCompileAcceptsIdenticalSeparateStreamsForOneSourceIdentity(t *testing.T) {
	t.Parallel()

	const (
		name    = "shared.xsd"
		xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:string"/></xs:schema>`
	)
	openCalls := 0
	open := func() source.Source {
		return source.Opener(name, func() (io.ReadCloser, error) {
			openCalls++
			return io.NopCloser(strings.NewReader(xsdText)), nil
		})
	}

	if _, err := schema.Compile(schema.Options{}, []source.Source{open(), open()}); err != nil {
		t.Fatalf("Compile() rejected identical separate streams: %v", err)
	}
	if openCalls != 2 {
		t.Fatalf("source opener calls = %d, want 2", openCalls)
	}
}

type stagedSchemaReadCloser struct {
	data     []byte
	readErr  error
	closeErr error
	closed   bool
}

func (r *stagedSchemaReadCloser) Read(p []byte) (int, error) {
	if len(r.data) != 0 {
		n := copy(p, r.data)
		r.data = r.data[n:]
		return n, nil
	}
	if r.readErr == nil {
		return 0, io.EOF
	}
	return 0, r.readErr
}

func (r *stagedSchemaReadCloser) Close() error {
	r.closed = true
	return r.closeErr
}

type invalidCountReader struct {
	count  func(size int) int
	err    error
	buffer int
}

func (r *invalidCountReader) Read(p []byte) (int, error) {
	r.buffer = len(p)
	return r.count(len(p)), r.err
}

func TestCompileReportsInvalidSourceReadCountWithItsError(t *testing.T) {
	t.Parallel()

	beside := errors.New("reader failed beside the count")
	above := func(size int) int { return size + 1 }
	negative := func(int) int { return -1 }
	for _, test := range []struct {
		name    string
		count   func(size int) int
		readErr error
	}{
		{name: "count above buffer with error", count: above, readErr: beside},
		{name: "count above buffer without error", count: above},
		{name: "negative count with EOF", count: negative, readErr: io.EOF},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			reader := &invalidCountReader{count: test.count, err: test.readErr}
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Opener("count.xsd", func() (io.ReadCloser, error) {
				return io.NopCloser(reader), nil
			})})

			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || diagnostic.Code() != xsderrors.CodeSchemaRead {
				t.Fatalf("Compile() error = %v, want %q", err, xsderrors.CodeSchemaRead)
			}
			named := fmt.Sprintf("returned count %d for a buffer of %d bytes", test.count(reader.buffer), reader.buffer)
			if !strings.Contains(err.Error(), named) {
				t.Fatalf("Compile() error = %v, want it to say %q", err, named)
			}
			if test.readErr != nil && !errors.Is(err, test.readErr) {
				t.Fatalf("Compile() error = %v, want the reader's error %v", err, test.readErr)
			}
			if errors.Is(err, io.ErrShortBuffer) {
				t.Fatalf("Compile() error = %v, want no io.ErrShortBuffer", err)
			}
		})
	}
}

type panickingSchemaReadCloser struct {
	data       []byte
	readPanic  any
	closePanic any
	closes     int
}

func (r *panickingSchemaReadCloser) Read(p []byte) (int, error) {
	if len(r.data) != 0 {
		n := copy(p, r.data)
		r.data = r.data[n:]
		return n, nil
	}
	if r.readPanic != nil {
		panic(r.readPanic)
	}
	return 0, io.EOF
}

func (r *panickingSchemaReadCloser) Close() error {
	r.closes++
	if r.closePanic != nil {
		panic(r.closePanic)
	}
	return nil
}

func requireCompilePanic(t *testing.T, want string, sources ...source.Source) {
	t.Helper()
	defer func() {
		if got := recover(); got != want {
			t.Errorf("recovered %v, want the panic %q of the source", got, want)
		}
	}()
	_, err := schema.Compile(schema.Options{}, sources)
	t.Errorf("Compile() returned %v, want the panic of the source", err)
}

func TestCompileClosesASourceWhoseReaderPanics(t *testing.T) {
	t.Parallel()

	const (
		startTag = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`
		complete = startTag + `</xs:schema>`
		raised   = "source panic"
	)
	opener := func(name string, readers ...*panickingSchemaReadCloser) source.Source {
		opened := 0
		return source.Opener(name, func() (io.ReadCloser, error) {
			reader := readers[opened]
			opened++
			return reader, nil
		})
	}

	t.Run("while the parser reads", func(t *testing.T) {
		t.Parallel()
		reader := &panickingSchemaReadCloser{data: []byte(startTag), readPanic: raised}
		requireCompilePanic(t, raised, opener("root.xsd", reader))
		if reader.closes != 1 {
			t.Fatalf("closes = %d, want 1", reader.closes)
		}
	})

	t.Run("while a reopened source is read", func(t *testing.T) {
		t.Parallel()
		first := &panickingSchemaReadCloser{data: []byte(complete)}
		second := &panickingSchemaReadCloser{readPanic: raised}
		shared := opener("shared.xsd", first, second)
		root := source.Bytes("root.xsd", []byte(startTag+`<xs:include schemaLocation="a.xsd"/><xs:include schemaLocation="b.xsd"/></xs:schema>`)).
			WithResolver(func(string, string) (source.Source, error) { return shared, nil })
		requireCompilePanic(t, raised, root)
		if first.closes != 1 || second.closes != 1 {
			t.Fatalf("closes = %d and %d, want 1 and 1", first.closes, second.closes)
		}
	})

	t.Run("while the source is closed", func(t *testing.T) {
		t.Parallel()
		reader := &panickingSchemaReadCloser{data: []byte(complete), closePanic: raised}
		requireCompilePanic(t, raised, opener("root.xsd", reader))
		if reader.closes != 1 {
			t.Fatalf("closes = %d, want 1", reader.closes)
		}
	})
}
