package validate

import (
	"io"
	"sync/atomic"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

// idleSessionLimit is the number of reset sessions one pool keeps for reuse.
// Each is within the session retention policy of session_runtime.go, so a pool
// pins at most this many times what one reused Session can.
const idleSessionLimit = 1

// SessionPool owns automatic validation scratch reuse for one immutable schema.
// It retains at most idleSessionLimit idle raw sessions; a caller that finds
// none allocates private scratch and never waits for another validation.
//
// Rejected: splitting out only the parser's inline buffer for reuse, because
// the remaining reusable session state would still be allocated per call.
type SessionPool struct {
	rt   *schema.Schema
	idle [idleSessionLimit]atomic.Pointer[session]
}

// NewSessionPool creates an automatic validation-session owner for the
// compiled schema rt.
func NewSessionPool(rt *schema.Schema) *SessionPool {
	return &SessionPool{rt: rt}
}

// Validate validates one document with options and returns ordinary-call
// scratch to an empty idle slot after reset. Options are normalized before
// the pool or idle-session state is inspected, so a nil pool, which only a
// zero or nil public Engine produces, reports an option error first and
// otherwise [xsderrors.CodeValidationSession]. A panic skips reset and
// publication, so poisoned scratch is never reused; when every slot is
// full the reset scratch is dropped.
func (p *SessionPool) Validate(r io.Reader, opts Options) error {
	limits, err := NormalizeOptions(opts)
	if err != nil {
		return err
	}
	if p == nil || p.rt == nil {
		return p.unusable()
	}

	scratch := p.idle[0].Swap(nil)
	if scratch == nil {
		scratch = p.takeBeyondFirst()
	}
	if scratch == nil {
		scratch = new(session)
		initializeSession(scratch, p.rt, limits)
	} else {
		scratch.setLimits(limits)
	}

	err = scratch.validate(r)
	scratch.reset()
	if !p.idle[0].CompareAndSwap(nil, scratch) {
		p.keepBeyondFirst(scratch)
	}
	return err
}

// takeBeyondFirst checks out an idle session from a slot after the first, or
// returns nil when it finds none. Sequential callers are served by the first
// slot alone; the others absorb overlapping calls.
func (p *SessionPool) takeBeyondFirst() *session {
	for i := 1; i < len(p.idle); i++ {
		if scratch := p.idle[i].Swap(nil); scratch != nil {
			return scratch
		}
	}
	return nil
}

// keepBeyondFirst publishes reset scratch to an empty slot after the first and
// drops it when there is none. One pass over the slots bounds the work, so a
// caller never waits for a slot to empty.
func (p *SessionPool) keepBeyondFirst(scratch *session) {
	for i := 1; i < len(p.idle); i++ {
		if p.idle[i].CompareAndSwap(nil, scratch) {
			return
		}
	}
}

// NewSession creates an independently guarded reusable session for the pool's
// immutable schema. It does not use or populate the automatic idle slots.
func (p *SessionPool) NewSession(opts Options) (*Session, error) {
	limits, err := NormalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	if p == nil || p.rt == nil {
		return nil, p.unusable()
	}
	result := new(Session)
	initializeSession(&result.session, p.rt, limits)
	return result, nil
}

// unusable reports why p cannot validate, separating caller misuse from a
// library defect: only a zero or nil public Engine yields a nil pool, while
// NewSessionPool is only ever given a compiled schema.
func (p *SessionPool) unusable() error {
	if p == nil {
		return xsderrors.Validation(xsderrors.CodeValidationSession, msgEngineNotCompiled, nil)
	}
	return xsderrors.InternalInvariant("validation session pool has no schema", nil)
}

// setLimits is the only writer of a session's limits and of the identity
// limits derived from them, so a pooled session reused with new options and a
// fresh session enforce the same configuration.
func (s *session) setLimits(limits Limits) {
	s.limits = limits
	s.doc.identity.limits = identityLimits{
		Entries:    limits.IdentityEntries,
		TupleBytes: limits.IdentityTupleBytes,
	}
	s.doc.identity.maxScopes = limits.IdentityScopes
}
