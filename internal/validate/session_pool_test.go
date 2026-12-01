package validate

import (
	"errors"
	"io"
	"slices"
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
	retained := idleSessions(p)
	if len(retained) != 1 {
		t.Fatalf("idle sessions after one validation = %d, want 1", len(retained))
	}

	if err := p.Validate(strings.NewReader(`<root/>`), Options{MaxInstanceBytes: 1}); err == nil {
		t.Fatal("byte-limited validation succeeded")
	}
	if got := idleSessions(p); !slices.Equal(got, retained) {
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
	if got := len(idleSessions(p)); got != 1 {
		t.Fatalf("idle sessions after warm validation = %d, want 1", got)
	}
	validatePanicking(t, p)
	if got := idleSessions(p); len(got) != 0 {
		t.Fatalf("pool retained panicking session %p", got)
	}
	if err := p.Validate(strings.NewReader(`<root/>`), Options{}); err != nil {
		t.Fatalf("validation after panic: %v", err)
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
	if len(idleSessions(p)) == 0 {
		t.Fatal("pool retained no session after concurrent validation")
	}
}

func TestSessionPoolRetainsAtMostItsLimitAcrossOverlappingBursts(t *testing.T) {
	for _, width := range []int{1, idleSessionLimit, idleSessionLimit + 1, 4 * idleSessionLimit} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			p := NewSessionPool(compileRuntimeForTest(t, anyRootSchema))
			want := min(width, idleSessionLimit)
			for burst := range 4 {
				validateOverlapping(t, p, width)
				idle := idleSessions(p)
				if len(idle) != want {
					t.Fatalf("burst %d: idle sessions = %d, want %d", burst, len(idle), want)
				}
				if distinctSessions(idle) != want {
					t.Fatalf("burst %d: one session is idle in two slots", burst)
				}
			}
		})
	}
}

func TestSessionPoolReusesItsIdleSessionsForAnOverlappingBurst(t *testing.T) {
	p := NewSessionPool(compileRuntimeForTest(t, anyRootSchema))
	validateOverlapping(t, p, idleSessionLimit)
	retained := idleSessions(p)
	for burst := range 4 {
		validateOverlapping(t, p, idleSessionLimit)
		idle := idleSessions(p)
		if len(idle) != len(retained) || slices.ContainsFunc(idle, func(s *session) bool { return !slices.Contains(retained, s) }) {
			t.Fatalf("burst %d: idle sessions = %p, want the retained %p", burst, idle, retained)
		}
	}
}

func TestSessionPoolSequentialValidationAfterABurstAllocatesNothing(t *testing.T) {
	p := NewSessionPool(compileRuntimeForTest(t, anyRootSchema))
	validateOverlapping(t, p, 4*idleSessionLimit)
	reader := strings.NewReader(anyRootDocument)
	allocs := testing.AllocsPerRun(4*idleSessionLimit, func() {
		reader.Reset(anyRootDocument)
		if err := p.Validate(reader, Options{}); err != nil {
			t.Fatalf("validation after burst: %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("allocations per sequential validation after a burst = %.0f, want 0", allocs)
	}
}

func TestSessionPoolNestedOverlapAllocatesOnlyBeyondItsLimit(t *testing.T) {
	p := NewSessionPool(compileRuntimeForTest(t, anyRootSchema))
	readers := make([]nestedReader, idleSessionLimit+1)
	allocsAtDepth := func(depth int) float64 {
		return testing.AllocsPerRun(20, func() {
			if err := validateNested(p, readers[:depth]); err != nil {
				t.Fatalf("nested validation of depth %d: %v", depth, err)
			}
		})
	}
	if allocs := allocsAtDepth(idleSessionLimit); allocs != 0 {
		t.Fatalf("allocations per overlap of %d validations = %.0f, want 0", idleSessionLimit, allocs)
	}
	if allocs := allocsAtDepth(idleSessionLimit + 1); allocs == 0 {
		t.Fatalf("overlap of %d validations allocated nothing: the pool retained more than %d sessions", idleSessionLimit+1, idleSessionLimit)
	}
}

func TestSessionPoolExplicitSessionStaysOutOfTheIdleSet(t *testing.T) {
	p := NewSessionPool(compileRuntimeForTest(t, anyRootSchema))
	explicit, err := p.NewSession(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := explicit.Validate(strings.NewReader(anyRootDocument)); err != nil {
		t.Fatal(err)
	}
	if idle := idleSessions(p); len(idle) != 0 {
		t.Fatalf("idle sessions after an explicit session validated = %d, want 0", len(idle))
	}
	if err := p.Validate(strings.NewReader(anyRootDocument), Options{}); err != nil {
		t.Fatal(err)
	}
	if idle := idleSessions(p); len(idle) != 1 || idle[0] == &explicit.session {
		t.Fatalf("idle sessions = %p, want one that is not the explicit session %p", idle, &explicit.session)
	}
}

func TestSessionPoolPanicDuringOverlapDropsOnlyThePanickingSession(t *testing.T) {
	p := NewSessionPool(compileRuntimeForTest(t, anyRootSchema))
	validateOverlapping(t, p, idleSessionLimit)
	retained := idleSessions(p)

	validatePanicking(t, p)

	idle := idleSessions(p)
	if len(idle) != idleSessionLimit-1 {
		t.Fatalf("idle sessions after a panic = %d, want %d", len(idle), idleSessionLimit-1)
	}
	for _, s := range idle {
		if !slices.Contains(retained, s) {
			t.Fatalf("idle session %p was not idle before the panic", s)
		}
	}
	validateOverlapping(t, p, idleSessionLimit)
	if got := len(idleSessions(p)); got != idleSessionLimit {
		t.Fatalf("idle sessions after the burst that followed a panic = %d, want %d", got, idleSessionLimit)
	}
}

const (
	anyRootSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:anyType"/>
</xs:schema>`
	anyRootDocument = `<root/>`
)

func idleSessions(p *SessionPool) []*session {
	var idle []*session
	for i := range p.idle {
		if s := p.idle[i].Load(); s != nil {
			idle = append(idle, s)
		}
	}
	return idle
}

func distinctSessions(sessions []*session) int {
	distinct := make(map[*session]struct{}, len(sessions))
	for _, s := range sessions {
		distinct[s] = struct{}{}
	}
	return len(distinct)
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
