package validate_test

import (
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

const validationReaderTestSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r" type="xs:anyType"/></xs:schema>`

type dataAndErrorReader struct {
	data string
	err  error
	done bool
}

func (r *dataAndErrorReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, r.err
	}
	r.done = true
	return copy(p, r.data), r.err
}

func TestMaxInstanceBytesBoundaryAndSessionRecovery(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	doc := `<r/>`
	if validationErr := pool.Validate(strings.NewReader(doc), validate.Options{MaxInstanceBytes: math.MaxInt64}); validationErr != nil {
		t.Fatalf("Validate(MaxInt64 byte limit) error = %v", validationErr)
	}
	if validationErr := pool.Validate(strings.NewReader(doc), validate.Options{MaxInstanceBytes: int64(len(doc))}); validationErr != nil {
		t.Fatalf("Validate(exact byte limit) error = %v", validationErr)
	}
	err := pool.Validate(strings.NewReader(doc), validate.Options{MaxInstanceBytes: int64(len(doc) - 1)})
	expectValidationCode(t, err, xsderrors.CodeValidationLimit)

	session, err := pool.NewSession(validate.Options{MaxInstanceBytes: int64(len(doc))})
	if err != nil {
		t.Fatal(err)
	}
	err = session.Validate(strings.NewReader(`<r> </r>`))
	expectValidationCode(t, err, xsderrors.CodeValidationLimit)
	if err := session.Validate(strings.NewReader(doc)); err != nil {
		t.Fatalf("Session.Validate() after byte limit error = %v", err)
	}
}

func TestMaxInstanceBytesPreservesSimultaneousReaderError(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	sentinel := errors.New("read failed")
	doc := `<r/>`
	err := pool.Validate(&dataAndErrorReader{data: doc, err: sentinel}, validate.Options{MaxInstanceBytes: int64(len(doc) - 1)})
	expectValidationCode(t, err, xsderrors.CodeValidationLimit)
	if !errors.Is(err, sentinel) {
		t.Fatalf("Validate() error = %v, want reader cause", err)
	}
}

func TestMaxInstanceBytesRejectsLimitJoinedWithEOFAndSessionRecovers(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	doc := `<r/>`
	if validationErr := pool.Validate(&dataAndErrorReader{data: doc, err: io.EOF}, validate.Options{MaxInstanceBytes: int64(len(doc))}); validationErr != nil {
		t.Fatalf("Validate(exact data with EOF) error = %v", validationErr)
	}

	opts := validate.Options{MaxInstanceBytes: int64(len(doc))}
	session, err := pool.NewSession(opts)
	if err != nil {
		t.Fatal(err)
	}
	err = session.Validate(&dataAndErrorReader{data: doc + "X", err: io.EOF})
	expectValidationCode(t, err, xsderrors.CodeValidationLimit)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("Session.Validate() error = %v, want EOF reader cause", err)
	}
	if err := session.Validate(strings.NewReader(doc)); err != nil {
		t.Fatalf("Session.Validate() after joined limit/EOF error = %v", err)
	}
}

func TestValidationPreservesJoinedReaderErrorAfterBareCR(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("read failed")
	err = session.Validate(&dataAndErrorReader{data: "<r/>\r", err: errors.Join(io.EOF, sentinel)})
	expectValidationCode(t, err, xsderrors.CodeValidationRead)
	if !errors.Is(err, sentinel) {
		t.Fatalf("Session.Validate() error = %v, want reader cause", err)
	}
	if err := session.Validate(strings.NewReader(`<r/>`)); err != nil {
		t.Fatalf("Session.Validate() after reader error = %v", err)
	}
}

func TestValidationPreflightReaderErrorIsStructured(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	sentinel := errors.New("read failed")
	err := pool.Validate(&dataAndErrorReader{data: `<r`, err: errors.Join(io.EOF, sentinel)}, validate.Options{})
	expectValidationCode(t, err, xsderrors.CodeValidationRead)
	if !errors.Is(err, sentinel) || !errors.Is(err, io.EOF) {
		t.Fatalf("Validate() error = %v, want joined reader causes", err)
	}
}

func TestValidationParserErrorUsesFailurePosition(t *testing.T) {
	t.Parallel()
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	for _, test := range []struct {
		name      string
		xml       string
		line, col int64
	}{
		{name: "end tag", xml: "<r>\n</r x>", line: 2, col: 5},
		{name: "buffered character data", xml: "<r>\nabcdefgh\x01</r>", line: 2, col: 9},
		{name: "bare CR", xml: "<r>a\rb\x01</r>", line: 2, col: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := pool.Validate(strings.NewReader(test.xml), validate.Options{})
			var xerr *xsderrors.Error
			if !errors.As(err, &xerr) {
				t.Fatalf("Validate() error = %T %v, want *xsderrors.Error", err, err)
			}
			if xerr.Code() != xsderrors.CodeValidationXML || xerr.Line() != test.line || xerr.Column() != test.col {
				t.Fatalf("Validate() diagnostic = %s at %d:%d, want %s at %d:%d", xerr.Code(), xerr.Line(), xerr.Column(), xsderrors.CodeValidationXML, test.line, test.col)
			}
		})
	}
}

type requestRecordingReader struct {
	src      io.Reader
	requests []int
}

func (r *requestRecordingReader) Read(p []byte) (int, error) {
	r.requests = append(r.requests, len(p))
	return r.src.Read(p)
}

// Validation reads the caller's reader in non-empty requests of at most 65536
// bytes, reached by a larger document, and never asks for more than
// MaxInstanceBytes+1.
func TestValidateReadRequestsAreBounded(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	doc := "<r>" + strings.Repeat("a", 70000) + "</r>"
	for _, limit := range []int64{0, int64(len(doc)), 100} {
		recorder := &requestRecordingReader{src: strings.NewReader(doc)}
		validationErr := pool.Validate(recorder, validate.Options{MaxInstanceBytes: limit})
		if (limit == 100) != (validationErr != nil) {
			t.Fatalf("MaxInstanceBytes=%d error = %v", limit, validationErr)
		}
		for i, n := range recorder.requests {
			if n <= 0 || n > 65536 || (limit > 0 && int64(n) > limit+1) {
				t.Fatalf("MaxInstanceBytes=%d request %d length = %d", limit, i, n)
			}
		}
		if got := slices.Max(recorder.requests); limit != 100 && got != 65536 {
			t.Fatalf("MaxInstanceBytes=%d largest request = %d, want 65536", limit, got)
		}
	}
}

func TestUndeclaredRootTypeRecovery(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	const namespaces = ` xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`
	selections := []struct {
		name, element, attrs string
		code                 xsderrors.Code
	}{
		{name: "unknown unprefixed", element: "u", attrs: ` xsi:type="Missing"`, code: xsderrors.CodeValidationType},
		{name: "unknown prefixed", element: "u", attrs: ` xsi:type="xs:Missing"`, code: xsderrors.CodeValidationType},
		{name: "malformed QName", element: "u", attrs: ` xsi:type="xs:string:extra"`, code: xsderrors.CodeValidationType},
		{name: "unbound prefix", element: "u", attrs: ` xsi:type="p:string"`, code: xsderrors.CodeValidationType},
		{name: "empty", element: "u", attrs: ` xsi:type=""`, code: xsderrors.CodeValidationType},
		{name: "whitespace", element: "u", attrs: ` xsi:type=" &#x9;&#xA;&#xD; "`, code: xsderrors.CodeValidationType},
		{name: "known type", element: "u", attrs: ` xsi:type="xs:string"`},
		{name: "declared root", element: "r", attrs: ` xsi:type="xs:Missing"`, code: xsderrors.CodeValidationType},
		{name: "no type", element: "u", code: xsderrors.CodeValidationRoot},
	}
	for _, maxErrors := range []int{0, 1} {
		name := "default error budget"
		if maxErrors == 1 {
			name = "one error budget"
		}
		t.Run(name, func(t *testing.T) {
			for _, selection := range selections {
				t.Run(selection.name, func(t *testing.T) {
					for _, ending := range []struct {
						name, text string
						malformed  bool
					}{
						{name: "complete", text: "</" + selection.element + ">"},
						{name: "mismatched", text: "</wrong>", malformed: true},
						{name: "truncated", malformed: true},
					} {
						t.Run(ending.name, func(t *testing.T) {
							session, err := pool.NewSession(validate.Options{MaxErrors: maxErrors})
							if err != nil {
								t.Fatal(err)
							}
							doc := "<" + selection.element + namespaces + selection.attrs + ">text" + ending.text
							err = session.Validate(strings.NewReader(doc))
							code := selection.code
							if ending.malformed {
								code = xsderrors.CodeValidationXML
							}
							if code == "" {
								if err != nil {
									t.Fatalf("Validate() error = %v", err)
								}
							} else {
								expectValidationCode(t, err, code)
								if got := xsderrors.IsConclusiveValidation(err); got == ending.malformed {
									t.Fatalf("IsConclusiveValidation() = %t, malformed document = %t: %v", got, ending.malformed, err)
								}
							}
							if err := session.Validate(strings.NewReader(`<r/>`)); err != nil {
								t.Fatalf("Session.Validate() after previous document = %v", err)
							}
						})
					}
				})
			}
		})
	}
}

func TestUndeclaredRootTypeRecoveryPreservesFatalErrors(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	const start = `<u xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:type="xs:Missing">`
	const tokenLimit = 1024
	byteLimit := int64(len(start) + 8)
	sentinel := errors.New("read failed after root start")
	for _, maxErrors := range []int{0, 1} {
		name := "default error budget"
		if maxErrors == 1 {
			name = "one error budget"
		}
		t.Run(name, func(t *testing.T) {
			for _, test := range []struct {
				name     string
				tail     string
				readErr  error
				opts     validate.Options
				code     xsderrors.Code
				boundary string
			}{
				{name: "reader error", readErr: sentinel, code: xsderrors.CodeValidationRead},
				{name: "data with reader error", tail: "text</u>", readErr: sentinel, code: xsderrors.CodeValidationRead},
				{name: "data with joined EOF and reader error", tail: "text</u>", readErr: errors.Join(io.EOF, sentinel), code: xsderrors.CodeValidationRead},
				{
					name: "byte limit", tail: "more text</u>", opts: validate.Options{MaxInstanceBytes: byteLimit}, code: xsderrors.CodeValidationLimit,
					boundary: "<r>" + strings.Repeat("x", int(byteLimit)-len("<r></r>")) + "</r>",
				},
				{
					name: "token limit", tail: strings.Repeat("x", tokenLimit+1) + "</u>", opts: validate.Options{MaxInstanceTokenBytes: tokenLimit}, code: xsderrors.CodeValidationLimit,
					boundary: "<r>" + strings.Repeat("x", tokenLimit) + "</r>",
				},
				{
					name: "depth limit", tail: "<a><b/></a></u>", opts: validate.Options{MaxInstanceDepth: 2}, code: xsderrors.CodeValidationLimit,
					boundary: "<r><child/></r>",
				},
			} {
				t.Run(test.name, func(t *testing.T) {
					test.opts.MaxErrors = maxErrors
					session, err := pool.NewSession(test.opts)
					if err != nil {
						t.Fatal(err)
					}
					var tail io.Reader = strings.NewReader(test.tail)
					if test.readErr != nil {
						tail = &dataAndErrorReader{data: test.tail, err: test.readErr}
					}
					// A read boundary after the complete start keeps the fatal condition
					// later than type selection instead of failing during tokenization.
					err = session.Validate(io.MultiReader(strings.NewReader(start), tail))
					expectValidationCode(t, err, test.code)
					if xsderrors.IsConclusiveValidation(err) {
						t.Fatalf("fatal failure is conclusive: %v", err)
					}
					if test.readErr != nil && !errors.Is(err, sentinel) {
						t.Fatalf("Validate() error = %v, want reader cause", err)
					}
					if errors.Is(test.readErr, io.EOF) && !errors.Is(err, io.EOF) {
						t.Fatalf("Validate() error = %v, want joined EOF cause", err)
					}
					if test.boundary != "" {
						if err := session.Validate(strings.NewReader(test.boundary)); err != nil {
							t.Fatalf("Session.Validate() at limit after failure = %v", err)
						}
					}
					if err := session.Validate(strings.NewReader(`<r/>`)); err != nil {
						t.Fatalf("Session.Validate() after fatal failure = %v", err)
					}
				})
			}
		})
	}
}

// failAfterReader yields data and then fails every further Read with err.
type failAfterReader struct {
	data string
	err  error
}

func (r *failAfterReader) Read(p []byte) (int, error) {
	if r.data == "" {
		return 0, r.err
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

type zeroReader struct{}

func (zeroReader) Read([]byte) (int, error) { return 0, nil }

// miscountingReader yields data, then answers each Read with count(len(p))
// and err, storing nothing.
type miscountingReader struct {
	data     string
	count    func(buffer int) int
	err      error
	reported int
}

func (r *miscountingReader) Read(p []byte) (int, error) {
	if r.data != "" {
		n := copy(p, r.data)
		r.data = r.data[n:]
		return n, nil
	}
	r.reported = r.count(len(p))
	return r.reported, r.err
}

func TestCallerReaderReturningAnInvalidCountIsAReadFailure(t *testing.T) {
	t.Parallel()
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	counts := []struct {
		name  string
		count func(buffer int) int
	}{
		{"one above the buffer", func(buffer int) int { return buffer + 1 }},
		{"largest int", func(int) int { return math.MaxInt }},
		{"minus one", func(int) int { return -1 }},
		{"smallest int", func(int) int { return math.MinInt }},
	}
	documents := []struct{ name, read string }{
		{"on the first read", ""},
		{"after part of the document", "<r><a/>"},
	}
	for _, count := range counts {
		for _, document := range documents {
			t.Run(count.name+"/"+document.name, func(t *testing.T) {
				t.Parallel()
				session, err := pool.NewSession(validate.Options{})
				if err != nil {
					t.Fatal(err)
				}
				reader := &miscountingReader{data: document.read, count: count.count}
				verr := func() error {
					defer func() {
						if recovered := recover(); recovered != nil {
							t.Fatalf("Validate() panicked: %v", recovered)
						}
					}()
					return session.Validate(reader)
				}()
				expectValidationCode(t, verr, xsderrors.CodeValidationRead)
				if xsderrors.IsConclusiveValidation(verr) {
					t.Fatalf("read failure is conclusive: %v", verr)
				}
				if !strings.Contains(verr.Error(), strconv.Itoa(reader.reported)) {
					t.Fatalf("Validate() = %v, want it to name the count %d", verr, reader.reported)
				}
				if verr := session.Validate(strings.NewReader("<r/>")); verr != nil {
					t.Fatalf("session after failure: %v", verr)
				}
			})
		}
	}
	t.Run("beside a reader error", func(t *testing.T) {
		t.Parallel()
		sentinel := errors.New("transport failed")
		reader := &miscountingReader{count: func(buffer int) int { return buffer + 1 }, err: sentinel}
		verr := pool.Validate(reader, validate.Options{})
		expectValidationCode(t, verr, xsderrors.CodeValidationRead)
		if !strings.Contains(verr.Error(), strconv.Itoa(reader.reported)) || !errors.Is(verr, sentinel) {
			t.Fatalf("Validate() = %v, want the count %d and the reader's error", verr, reader.reported)
		}
	})
}

func TestCallerReaderFailuresAreValidationRead(t *testing.T) {
	t.Parallel()
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	sentinel := errors.New("transport failed")
	type row struct {
		name   string
		reader func() io.Reader
		code   xsderrors.Code // empty means the validation succeeds
		cause  error
		line   bool
	}
	wrapped := fmt.Errorf("closed: %w", io.EOF)
	joined := errors.Join(io.EOF)
	joined2 := errors.Join(io.EOF, io.EOF)
	rows := []row{
		{name: "first read", reader: func() io.Reader { return &failAfterReader{err: sentinel} }, code: xsderrors.CodeValidationRead, cause: sentinel},
		{name: "mid-document", reader: func() io.Reader { return &failAfterReader{data: "<r><a/>", err: sentinel} }, code: xsderrors.CodeValidationRead, cause: sentinel, line: true},
		{name: "truncation by EOF", reader: func() io.Reader { return strings.NewReader("<r><a>") }, code: xsderrors.CodeValidationXML},
		{name: "no progress", reader: func() io.Reader { return zeroReader{} }, code: xsderrors.CodeValidationRead, cause: io.ErrNoProgress},
		{name: "joined EOF after complete document", reader: func() io.Reader {
			return &failAfterReader{data: "<r/>", err: errors.Join(io.EOF, sentinel)}
		}, code: xsderrors.CodeValidationRead, cause: sentinel},
		{name: "unexpected EOF mid-document", reader: func() io.Reader {
			return &failAfterReader{data: "<r><a>", err: io.ErrUnexpectedEOF}
		}, code: xsderrors.CodeValidationRead, cause: io.ErrUnexpectedEOF},
		{name: "data and error in one read", reader: func() io.Reader {
			return &dataAndErrorReader{data: "<r/>", err: sentinel}
		}, code: xsderrors.CodeValidationRead, cause: sentinel},
		{name: "wrapped EOF at end", reader: func() io.Reader {
			return &failAfterReader{data: "<r/>", err: wrapped}
		}, code: xsderrors.CodeValidationRead, cause: wrapped},
		{name: "wrapped EOF mid-document", reader: func() io.Reader {
			return &failAfterReader{data: "<r><a>", err: wrapped}
		}, code: xsderrors.CodeValidationRead, cause: wrapped, line: true},
		{name: "wrapped EOF on first read", reader: func() io.Reader {
			return &failAfterReader{err: wrapped}
		}, code: xsderrors.CodeValidationRead, cause: wrapped},
		{name: "wrapped EOF with data in one read", reader: func() io.Reader {
			return &dataAndErrorReader{data: "<r/>", err: wrapped}
		}, code: xsderrors.CodeValidationRead, cause: wrapped},
		{name: "joined only-EOF after complete document", reader: func() io.Reader {
			return &failAfterReader{data: "<r/>", err: joined}
		}, code: xsderrors.CodeValidationRead, cause: joined},
		{name: "joined only-EOF mid-document", reader: func() io.Reader {
			return &failAfterReader{data: "<r><a>", err: joined2}
		}, code: xsderrors.CodeValidationRead, cause: joined2, line: true},
	}
	for _, test := range rows {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			session, newErr := pool.NewSession(validate.Options{})
			if newErr != nil {
				t.Fatal(newErr)
			}
			verr := session.Validate(test.reader())
			if test.code == "" {
				if verr != nil {
					t.Fatalf("Validate() = %v, want nil", verr)
				}
			} else {
				expectValidationCode(t, verr, test.code)
				if test.code == xsderrors.CodeValidationRead && xsderrors.IsConclusiveValidation(verr) {
					t.Fatalf("read failure is conclusive: %v", verr)
				}
				if test.cause != nil && !errors.Is(verr, test.cause) {
					t.Fatalf("Validate() = %v, want cause %v", verr, test.cause)
				}
				if x, _ := errors.AsType[*xsderrors.Error](verr); test.line && x.Line() == 0 {
					t.Fatalf("Line() = 0, want a mid-document position: %v", verr)
				}
			}
			if verr := session.Validate(strings.NewReader("<r/>")); verr != nil {
				t.Fatalf("session after failure: %v", verr)
			}
		})
	}

	// An error the caller's reader returns is never this session's own
	// failure, even when its chain carries a reader limit or an unsupported
	// feature from another validation.
	innerKinds := []struct {
		name string
		opts validate.Options
		doc  string
	}{
		{"instance bytes", validate.Options{MaxInstanceBytes: 10}, "\n\n<r>" + strings.Repeat("x", 100) + "</r>"},
		{"token bytes", validate.Options{MaxInstanceTokenBytes: 1024}, "\n\n" + `<r a="` + strings.Repeat("x", 4096) + `"/>`},
		{"depth", validate.Options{MaxInstanceDepth: 2}, "\n\n<r><r><r/></r></r>"},
		{"dtd", validate.Options{}, "\n\n<!DOCTYPE r><r/>"},
		{"utf-16", validate.Options{}, "\xff\xfe<\x00r\x00/\x00>\x00"},
		{"entity", validate.Options{}, "\n\n<r>&e;</r>"},
		{"xml version", validate.Options{}, `<?xml version="1.1"?><r/>`},
	}
	const previewData = "<r>"
	longData := previewData + strings.Repeat("a", 200000)
	controlSession, err := pool.NewSession(validate.Options{})
	if err != nil {
		t.Fatal(err)
	}
	controlErr := controlSession.Validate(&failAfterReader{data: longData, err: errors.New("plain")})
	expectValidationCode(t, controlErr, xsderrors.CodeValidationRead)
	control, ok := errors.AsType[*xsderrors.Error](controlErr)
	if !ok || control.Column() <= int64(len(previewData)) {
		t.Fatalf("control = %v, want a read failure past the reset preview", controlErr)
	}
	for _, kind := range innerKinds {
		inner := func() error {
			session, err := pool.NewSession(kind.opts)
			if err != nil {
				t.Fatal(err)
			}
			err = session.Validate(strings.NewReader(kind.doc))
			if err == nil {
				t.Fatalf("%s: inner document validated", kind.name)
			}
			return err
		}()
		for _, wrapped := range []bool{false, true} {
			for _, position := range []string{"first read", "after root start", "after reset preview"} {
				name := fmt.Sprintf("inner %s/wrapped=%v/%s", kind.name, wrapped, position)
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					failure := inner
					if wrapped {
						failure = fmt.Errorf("transport: %w", inner)
					}
					data := ""
					if position == "after root start" {
						data = "<r>"
					}
					if position == "after reset preview" {
						data = longData
					}
					session, err := pool.NewSession(validate.Options{})
					if err != nil {
						t.Fatal(err)
					}
					err = session.Validate(&failAfterReader{data: data, err: failure})
					expectValidationCode(t, err, xsderrors.CodeValidationRead)
					if xsderrors.IsConclusiveValidation(err) {
						t.Fatalf("read failure is conclusive: %v", err)
					}
					if !errors.Is(err, inner) {
						t.Fatalf("Validate() = %v, want cause %v", err, inner)
					}
					if n := len(xsderrors.Flatten(err)); n != 1 {
						t.Fatalf("Validate() reported %d diagnostics, want 1: %v", n, err)
					}
					if position == "after reset preview" {
						x, ok := errors.AsType[*xsderrors.Error](err)
						if !ok || x.Line() != control.Line() || x.Column() != control.Column() {
							t.Fatalf("Validate() = %v, want position %d:%d of a plain read error", err, control.Line(), control.Column())
						}
					}
					for _, defaulted := range []string{"=67108864", "=4194304", "=256 exceeded"} {
						if strings.Contains(err.Error(), defaulted) {
							t.Fatalf("Validate() = %v, mentions the session limit %s", err, defaulted)
						}
					}
					if err := session.Validate(strings.NewReader("<r/>")); err != nil {
						t.Fatalf("session after failure: %v", err)
					}
				})
			}
		}
	}
}

func TestNilInstanceReaderIsValidationRead(t *testing.T) {
	t.Parallel()
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	expectValidationCode(t, pool.Validate(nil, validate.Options{}), xsderrors.CodeValidationRead)
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		t.Fatal(err)
	}
	expectValidationCode(t, session.Validate(nil), xsderrors.CodeValidationRead)
	if err := session.Validate(strings.NewReader("<r/>")); err != nil {
		t.Fatalf("session after nil reader: %v", err)
	}
}

// TestPrologueFailureHasKnownColumn requires a failure before the first byte
// to report column 1: column 0 means unknown.
func TestPrologueFailureHasKnownColumn(t *testing.T) {
	t.Parallel()

	pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r"/></xs:schema>`))
	for _, document := range []string{"", `<?xml version="1.1"?><r/>`} {
		err := pool.Validate(strings.NewReader(document), validate.Options{})
		diagnostic, ok := errors.AsType[*xsderrors.Error](err)
		if !ok {
			t.Fatalf("Validate(%q) error = %v, want diagnostic", document, err)
		}
		if diagnostic.Path() != "/" || diagnostic.Line() != 1 || diagnostic.Column() < 1 {
			t.Errorf("Validate(%q) located at %q %d:%d, want / 1:>=1", document, diagnostic.Path(), diagnostic.Line(), diagnostic.Column())
		}
	}
}
