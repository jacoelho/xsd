package validate

import (
	"io"
	"sync/atomic"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

// SessionPool owns automatic validation scratch reuse for one immutable schema.
// It retains at most one idle raw session; concurrent callers that miss the
// slot allocate private scratch and never wait for another validation.
//
// Rejected: splitting out only the parser's inline buffer for reuse, because
// the remaining reusable session state would still be allocated per call.
type SessionPool struct {
	rt   *schema.Schema
	idle atomic.Pointer[session]
}

// NewSessionPool creates an automatic validation-session owner for the
// compiled schema rt.
func NewSessionPool(rt *schema.Schema) *SessionPool {
	return &SessionPool{rt: rt}
}

// Validate validates one document with options and returns ordinary-call
// scratch to the single idle slot after reset. Options are normalized before
// the pool or idle-session state is inspected, so a nil pool, which only a
// zero or nil public Engine produces, reports an option error first and
// otherwise [xsderrors.CodeValidationSession]. A panic drops the checked-out
// scratch: resetting and publishing it would put a defer on every pooled
// call, and the next call allocates a session instead. When the slot is
// already full the reset scratch is dropped.
func (p *SessionPool) Validate(r io.Reader, opts Options) error {
	limits, err := NormalizeOptions(opts)
	if err != nil {
		return err
	}
	if p == nil || p.rt == nil {
		return p.unusable()
	}

	scratch := p.idle.Swap(nil)
	if scratch == nil {
		scratch = new(session)
		initializeSession(scratch, p.rt, limits)
	} else {
		scratch.setLimits(limits)
	}

	err = scratch.validate(r)
	scratch.reset()
	p.idle.CompareAndSwap(nil, scratch)
	return err
}

// NewSession creates an independently guarded reusable session for the pool's
// immutable schema. It does not use or populate the automatic idle slot.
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
