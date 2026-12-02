package validate

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestSessionPoolReusesOneSessionAndUpdatesLimits(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:anyType"/>
</xs:schema>`)
	p := NewSessionPool(rt)
	if err := p.Validate(strings.NewReader(`<root/>`), Options{}); err != nil {
		t.Fatalf("first validation: %v", err)
	}
	retained := p.idle.Load()
	if retained == nil {
		t.Fatal("pool retained no session after one validation")
	}

	if err := p.Validate(strings.NewReader(`<root/>`), Options{MaxInstanceBytes: 1}); err == nil {
		t.Fatal("byte-limited validation succeeded")
	}
	if got := p.idle.Load(); got != retained {
		t.Fatalf("pool replaced reusable session: got %p, want %p", got, retained)
	}
	if err := p.Validate(strings.NewReader(`<root/>`), Options{}); err != nil {
		t.Fatalf("validation after limit update: %v", err)
	}
}

func TestSessionPoolPreservesErrorAndResetsQNameState(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:one" xmlns:t="urn:one">
  <xs:element name="root" type="xs:anyType"/>
</xs:schema>`)
	p := NewSessionPool(rt)
	bad := p.Validate(strings.NewReader(`<t:root xmlns:t="urn:wrong"/>`), Options{})
	if bad == nil {
		t.Fatal("invalid namespace validation succeeded")
	}
	expectXSDCode(t, bad, xsderrors.CodeValidationRoot)
	if err := p.Validate(strings.NewReader(`<t:root xmlns:t="urn:one"/>`), Options{}); err != nil {
		t.Fatalf("validation after namespace error: %v", err)
	}
}

func TestSessionPoolDropsPanickingSession(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:anyType"/>
</xs:schema>`)
	p := NewSessionPool(rt)
	if err := p.Validate(strings.NewReader(`<root/>`), Options{}); err != nil {
		t.Fatalf("warm validation: %v", err)
	}
	if p.idle.Load() == nil {
		t.Fatal("pool retained no session after warm validation")
	}
	validatePanicking(t, p)
	if got := p.idle.Load(); got != nil {
		t.Fatalf("pool retained panicking session %p", got)
	}
	if err := p.Validate(strings.NewReader(`<root/>`), Options{}); err != nil {
		t.Fatalf("validation after panic: %v", err)
	}
	if p.idle.Load() == nil {
		t.Fatal("pool retained no session after the validation that followed a panic")
	}
}

func TestSessionIsResetAndReleasedWhenItsReaderPanics(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="row" maxOccurs="unbounded">
          <xs:complexType>
            <xs:attribute name="id" type="xs:ID"/>
            <xs:attribute name="k" type="xs:string"/>
          </xs:complexType>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
    <xs:key name="rows"><xs:selector xpath="row"/><xs:field xpath="@k"/></xs:key>
  </xs:element>
</xs:schema>`)
	session, err := NewSessionPool(rt).NewSession(Options{})
	if err != nil {
		t.Fatal(err)
	}
	const interrupted = "reader panic after a recorded row"
	func() {
		defer func() {
			if got := recover(); got != interrupted {
				t.Fatalf("recovered %v, want the reader's panic %q", got, interrupted)
			}
		}()
		err := session.Validate(&panicAfterReader{
			source: strings.NewReader(`<root><row id="a" k="1"/><row `),
			panic:  interrupted,
		})
		t.Fatalf("validation of a panicking reader returned %v", err)
	}()
	if err := session.Validate(strings.NewReader(`<root><row id="a" k="1"/></root>`)); err != nil {
		t.Fatalf("document repeating the interrupted document's ID and key: %v", err)
	}
}

func TestSessionPoolConcurrentMissesDoNotBlock(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:anyType"/>
</xs:schema>`)
	p := NewSessionPool(rt)
	first := &blockingReader{
		started: make(chan struct{}),
		release: make(chan struct{}),
		data:    []byte(`<root/>`),
	}
	t.Cleanup(first.Release)
	firstDone := make(chan error, 1)
	go func() { firstDone <- p.Validate(first, Options{}) }()
	select {
	case <-first.started:
	case <-time.After(2 * time.Second):
		t.Fatal("first validation did not reach blocked reader")
	}

	secondDone := make(chan error, 1)
	go func() { secondDone <- p.Validate(strings.NewReader(`<root/>`), Options{}) }()
	var secondErr error
	select {
	case secondErr = <-secondDone:
	case <-time.After(2 * time.Second):
		secondErr = errors.New("second validation did not complete while first session was blocked")
	}
	first.Release()
	var firstErr error
	select {
	case firstErr = <-firstDone:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked validation did not finish after release")
	}
	if err := firstErr; err != nil {
		t.Fatalf("blocked validation: %v", err)
	}
	if secondErr != nil {
		t.Fatal(secondErr)
	}
	if p.idle.Load() == nil {
		t.Fatal("pool retained no session after concurrent validation")
	}
}

func TestSessionPoolRetainsOneSessionAfterOverlappingBursts(t *testing.T) {
	for _, width := range []int{1, 2, 4, 16} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			p := NewSessionPool(compileRuntimeForTest(t, anyRootSchema))
			for burst := range 4 {
				validateOverlapping(t, p, width)
				if p.idle.Load() == nil {
					t.Fatalf("burst %d: pool retained no session", burst)
				}
			}
		})
	}
}

func TestSessionPoolSequentialValidationAfterABurstAllocatesNothing(t *testing.T) {
	p := NewSessionPool(compileRuntimeForTest(t, anyRootSchema))
	validateOverlapping(t, p, 4)
	reader := strings.NewReader(anyRootDocument)
	allocs := testing.AllocsPerRun(4, func() {
		reader.Reset(anyRootDocument)
		if err := p.Validate(reader, Options{}); err != nil {
			t.Fatalf("validation after burst: %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("allocations per sequential validation after a burst = %.0f, want 0", allocs)
	}
}

func TestSessionPoolNestedOverlapAllocatesOnlyBeyondOneSession(t *testing.T) {
	p := NewSessionPool(compileRuntimeForTest(t, anyRootSchema))
	readers := make([]nestedReader, 2)
	allocsAtDepth := func(depth int) float64 {
		return testing.AllocsPerRun(20, func() {
			if err := validateNested(p, readers[:depth]); err != nil {
				t.Fatalf("nested validation of depth %d: %v", depth, err)
			}
		})
	}
	if allocs := allocsAtDepth(1); allocs != 0 {
		t.Fatalf("allocations per validation without overlap = %.0f, want 0", allocs)
	}
	if allocs := allocsAtDepth(2); allocs == 0 {
		t.Fatal("overlap of two validations allocated nothing: the pool retained more than one session")
	}
}

func TestSessionPoolExplicitSessionNeverBecomesIdle(t *testing.T) {
	p := NewSessionPool(compileRuntimeForTest(t, anyRootSchema))
	explicit, err := p.NewSession(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := explicit.Validate(strings.NewReader(anyRootDocument)); err != nil {
		t.Fatal(err)
	}
	if idle := p.idle.Load(); idle != nil {
		t.Fatalf("pool holds %p after only an explicit session validated, want none", idle)
	}
	if err := p.Validate(strings.NewReader(anyRootDocument), Options{}); err != nil {
		t.Fatal(err)
	}
	if idle := p.idle.Load(); idle == nil || idle == &explicit.session {
		t.Fatalf("idle session = %p, want one that is not the explicit session %p", idle, &explicit.session)
	}
}

func TestSessionPoolReadsADocumentThatStatesItsLengthInOneRead(t *testing.T) {
	document := "<root>" + strings.Repeat("x", 16*1024) + "</root>"
	for _, test := range []struct {
		name   string
		source lengthStatingReader
	}{
		{"strings.Reader", strings.NewReader(document)},
		{"bytes.Reader", bytes.NewReader([]byte(document))},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := &readCountingReader{source: test.source}
			if err := NewSessionPool(compileRuntimeForTest(t, anyRootSchema)).Validate(reader, Options{}); err != nil {
				t.Fatal(err)
			}
			if reader.readsWithBytes != 1 {
				t.Fatalf("a %d-byte document stating its length arrived in %d reads, want 1", len(document), reader.readsWithBytes)
			}
		})
	}
}

const (
	anyRootSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:anyType"/>
</xs:schema>`
	anyRootDocument = `<root/>`
)

type lengthStatingReader interface {
	io.Reader
	Len() int
}

type readCountingReader struct {
	source         lengthStatingReader
	readsWithBytes int
}

func (r *readCountingReader) Len() int {
	return r.source.Len()
}

func (r *readCountingReader) Read(dst []byte) (int, error) {
	n, err := r.source.Read(dst)
	if n > 0 {
		r.readsWithBytes++
	}
	return n, err
}

func validatePanicking(t *testing.T, p *SessionPool) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("panic reader did not panic")
		}
	}()
	if err := p.Validate(panicReader{}, Options{}); err != nil {
		t.Errorf("panic reader returned error: %v", err)
	}
}

// validateOverlapping runs width validations that all hold a session at the
// same time: each blocks in its first Read until every one has arrived there,
// so the overlap does not depend on scheduling.
func validateOverlapping(t *testing.T, p *SessionPool, width int) {
	t.Helper()
	var arrived, done sync.WaitGroup
	release := make(chan struct{})
	errs := make([]error, width)
	arrived.Add(width)
	for i := range width {
		done.Go(func() {
			errs[i] = p.Validate(&overlapReader{
				source:  strings.NewReader(anyRootDocument),
				arrived: &arrived,
				release: release,
			}, Options{})
		})
	}
	arrived.Wait()
	close(release)
	done.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("overlapping validation %d of %d: %v", i, width, err)
		}
	}
}

type overlapReader struct {
	source  *strings.Reader
	arrived *sync.WaitGroup
	release <-chan struct{}
	waited  bool
}

func (r *overlapReader) Read(dst []byte) (int, error) {
	if !r.waited {
		r.waited = true
		r.arrived.Done()
		<-r.release
	}
	return r.source.Read(dst)
}

// nestedReader validates the reader after it through the same pool before it
// yields its own document, which overlaps validations on one goroutine.
type nestedReader struct {
	source  strings.Reader
	pool    *SessionPool
	inner   *nestedReader
	err     error
	entered bool
}

func (r *nestedReader) Read(dst []byte) (int, error) {
	if !r.entered {
		r.entered = true
		if r.inner != nil {
			r.err = r.pool.Validate(r.inner, Options{})
		}
	}
	return r.source.Read(dst)
}

func validateNested(p *SessionPool, readers []nestedReader) error {
	for i := range readers {
		readers[i].source.Reset(anyRootDocument)
		readers[i].pool = p
		readers[i].inner = nil
		readers[i].err = nil
		readers[i].entered = false
		if i+1 < len(readers) {
			readers[i].inner = &readers[i+1]
		}
	}
	err := p.Validate(&readers[0], Options{})
	for i := range readers {
		err = errors.Join(err, readers[i].err)
	}
	return err
}

// panicAfterReader panics once source is exhausted.
type panicAfterReader struct {
	source *strings.Reader
	panic  string
}

func (r *panicAfterReader) Read(dst []byte) (int, error) {
	if r.source.Len() == 0 {
		panic(r.panic)
	}
	return r.source.Read(dst)
}

type panicReader struct{}

func (panicReader) Read([]byte) (int, error) {
	panic("session pool test panic")
}

type blockingReader struct {
	started     chan struct{}
	release     chan struct{}
	once        sync.Once
	releaseOnce sync.Once
	data        []byte
}

func (r *blockingReader) Release() {
	r.releaseOnce.Do(func() { close(r.release) })
}

func (r *blockingReader) Read(dst []byte) (int, error) {
	r.once.Do(func() { close(r.started) })
	<-r.release
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(dst, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestSessionPoolWithoutSchemaIsAnInternalInvariant(t *testing.T) {
	p := NewSessionPool(nil)
	requireCode(t, p.Validate(strings.NewReader(`<root/>`), Options{}), xsderrors.CodeInternalInvariant)
	session, err := p.NewSession(Options{})
	if session != nil {
		t.Fatal("NewSession() returned a session from a pool without a schema")
	}
	requireCode(t, err, xsderrors.CodeInternalInvariant)
}
