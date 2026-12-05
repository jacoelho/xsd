package value

import (
	"errors"
	"math"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

// EvaluationLimits bound one top-level value evaluation. Every field must be
// positive and PatternTotal must be non-nil with a positive limit; otherwise
// evaluation returns ErrMetadata, even for programs without patterns.
//
// Work bounds type-graph traversal: each visited lexical value costs its byte
// length plus one. PatternWork bounds regular-expression matching across all
// pattern facets, list items and union attempts of the evaluation, in the
// units documented on xsdregex.MatchOptions. Exhausting it yields
// ErrPatternLimit. PatternTotal additionally bounds pattern work summed over
// every evaluation that shares the account; exhausting it yields
// ErrPatternTotalLimit.
type EvaluationLimits struct {
	PatternTotal *PatternAccount
	Work         uint64
	PatternWork  uint64
}

// PatternAccount is caller-owned pattern work shared by many top-level
// evaluations. Program.Validate mutates it through the pointer in
// EvaluationLimits; one account must not be used by concurrent evaluations,
// and it must be passed by pointer from its owner at each call, never
// snapshotted. A zero account has a zero limit and makes evaluation return
// ErrMetadata.
type PatternAccount struct{ limit, used uint64 }

// Reset sets the account's limit and clears its usage.
func (a *PatternAccount) Reset(limit uint64) {
	a.limit, a.used = limit, 0
}

// Limit returns the account's limit; a nil account has none.
func (a *PatternAccount) Limit() uint64 {
	if a == nil {
		return 0
	}
	return a.limit
}

// evaluationBudget is private to one top-level value evaluation. Its limits are
// selected by the caller, while every nested visit shares the same usage.
// Each visit charges its lexical byte length plus one against the traversal
// limit. Raw-byte attempts, list items, union member attempts and the typed
// fallback after an unhandled raw attempt all draw on the same budget;
// falling back never replenishes it.
//
// Pattern work is charged against two accounts at once. The per-value account
// (patternLimit, patternUsed) is private to this evaluation and bounds one
// value's regex cost across all pattern groups, list items and union
// attempts. The total account is owned by the caller (validate session per
// document, Builder per compilation) and bounds the sum over many values; it
// is reached through a pointer and never copied. Each match runs with
// MaxWork = min(per-value remainder, total remainder), so neither account can
// be overdrawn. A limit failure charges the granted work to both accounts. It
// reports ErrPatternTotalLimit only when the total remainder was strictly
// smaller; ties are attributed to the per-value limit.
// Enumeration membership is not charged: enumerationIndexMinLiterals bounds
// its per-group work instead. Nor are the bounds, of which a visit compares
// its value with at most one a side (sideBounds).
type evaluationBudget struct {
	total        *PatternAccount
	limit        uint64
	used         uint64
	patternLimit uint64
	patternUsed  uint64
}

func newEvaluationBudget(limits EvaluationLimits) (evaluationBudget, error) {
	if limits.Work == 0 || limits.PatternWork == 0 || limits.PatternTotal == nil || limits.PatternTotal.limit == 0 {
		return evaluationBudget{}, ErrMetadata
	}
	return evaluationBudget{limit: limits.Work, patternLimit: limits.PatternWork, total: limits.PatternTotal}, nil
}

// patternRemainders returns the unspent work of the per-value and total
// accounts. Both are positive on a nil error, so the next match may spend
// min(perRem, totRem). newEvaluationBudget admits only positive limits and an
// account.
func (b *evaluationBudget) patternRemainders() (perRem, totRem uint64, err error) {
	perRem = satSub(b.patternLimit, b.patternUsed)
	totRem = satSub(b.total.limit, b.total.used)
	if perRem == 0 {
		return 0, 0, ErrPatternLimit
	}
	if totRem == 0 {
		return 0, 0, ErrPatternTotalLimit
	}
	return perRem, totRem, nil
}

// matchString matches one pattern against both pattern accounts.
func (b *evaluationBudget) matchString(p *xsdregex.Pattern, lexical string, s *xsdregex.Scratch) (bool, error) {
	perRem, totRem, err := b.patternRemainders()
	if err != nil {
		return false, err
	}
	grant := min(perRem, totRem)
	matched, work, err := p.MatchStringWithScratch(lexical, xsdregex.MatchOptions{MaxWork: grant}, s)
	return b.settle(matched, work, err, perRem, totRem, grant)
}

func (b *evaluationBudget) matchBytes(p *xsdregex.Pattern, lexical []byte, s *xsdregex.Scratch) (bool, error) {
	perRem, totRem, err := b.patternRemainders()
	if err != nil {
		return false, err
	}
	grant := min(perRem, totRem)
	matched, work, err := p.MatchBytesWithScratch(lexical, xsdregex.MatchOptions{MaxWork: grant}, s)
	return b.settle(matched, work, err, perRem, totRem, grant)
}

func (b *evaluationBudget) settle(matched bool, work uint64, err error, perRem, totRem, grant uint64) (bool, error) {
	if err != nil {
		if xsdregex.IsLimit(err) {
			b.chargePattern(grant)
			if totRem < perRem {
				return false, ErrPatternTotalLimit
			}
			return false, ErrPatternLimit
		}
		return false, errors.Join(ErrMetadata, err)
	}
	b.chargePattern(work)
	return matched, nil
}

func (b *evaluationBudget) chargePattern(work uint64) {
	b.patternUsed = satAdd(b.patternUsed, work)
	b.total.used = satAdd(b.total.used, work)
}

func satSub(a, b uint64) uint64 {
	if b >= a {
		return 0
	}
	return a - b
}

func satAdd(a, b uint64) uint64 {
	if sum := a + b; sum >= a {
		return sum
	}
	return math.MaxUint64
}

func (b *evaluationBudget) charge(length uint64) error {
	// Checking the remaining capacity before adding prevents usage arithmetic
	// from wrapping, including a synthetic MaxUint64 lexical length.
	if length == ^uint64(0) {
		return ErrLimit
	}
	units := length + 1
	if b.used > b.limit || units > b.limit-b.used {
		return ErrLimit
	}
	b.used += units
	return nil
}

func lexicalLength(length int) uint64 {
	//nolint:gosec // all callers pass len(...), which is non-negative.
	return uint64(length)
}
