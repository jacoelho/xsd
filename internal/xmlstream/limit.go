package xmlstream

import (
	"errors"
	"math"
)

// Limits bounds parser-owned input and token state. Zero disables a limit;
// production callers are responsible for supplying normalized finite values.
type Limits struct {
	MaxInputBytes int64
	// MaxTokenBytes bounds the name, value and payload bytes of one token.
	// It also bounds the attribute records of one start tag, at 176 bytes
	// each: a start tag with more than 16 attributes and more than
	// MaxTokenBytes/176 exceeds it, whatever MaxAttrs allows.
	MaxTokenBytes int64
	// MaxAttrs is the consumer's bound on the attributes of one start tag.
	// The reader's memory for them is bounded by MaxTokenBytes without it.
	MaxAttrs int
	// MaxDepth bounds admitted element nesting. Zero leaves the bound
	// disabled; production callers should provide a finite value.
	MaxDepth int
}

// Limit identifies which Limits field a Reader failure exceeded. The set is
// closed and mirrors the Limits fields the Reader enforces on input; consumers
// map every Limit to their own option name in one exhaustive switch, so a new
// Limit is a compile-time (exhaustive linter) error in each consumer rather
// than a silent syntax error.
type Limit uint8

const (
	// LimitInputBytes is Limits.MaxInputBytes.
	LimitInputBytes Limit = iota + 1
	// LimitTokenBytes is Limits.MaxTokenBytes.
	LimitTokenBytes
	// LimitAttrs is Limits.MaxAttrs.
	LimitAttrs
	// LimitDepth is Limits.MaxDepth.
	LimitDepth
)

// LimitOf reports which Limit err exceeded. An error returned by the caller's reader is
// never classified, whatever its chain contains.
func LimitOf(err error) (Limit, bool) {
	switch {
	case originatesSentinel(err, errXMLInputLimit):
		return LimitInputBytes, true
	case originatesSentinel(err, errXMLTokenLimit):
		return LimitTokenBytes, true
	case originatesSentinel(err, errXMLAttributeLimit):
		return LimitAttrs, true
	case originatesSentinel(err, errXMLDepthLimit):
		return LimitDepth, true
	}
	return 0, false
}

var (
	errXMLAttributeLimit = errors.New("XML attribute count limit exceeded")
	errXMLInputLimit     = errors.New("XML input byte limit exceeded")
	errXMLTokenLimit     = errors.New("XML token byte limit exceeded")
	errXMLDepthLimit     = errors.New("XML nesting depth limit exceeded")
	errXMLNegativeLimit  = errors.New("XML parser limit cannot be negative")
)

// attributeBound returns the most attributes one start tag may carry and
// whether MaxTokenBytes rather than MaxAttrs sets that bound. Deriving it
// from the token limit keeps the records of one start tag within that limit
// for every configuration, whether or not the consumer sets MaxAttrs.
func attributeBound(limits Limits) (bound int, byTokenBytes bool) {
	bound = math.MaxInt
	if limits.MaxAttrs > 0 {
		bound = limits.MaxAttrs
	}
	if limits.MaxTokenBytes > 0 {
		records := max(limits.MaxTokenBytes/attrRecordBytes, unchargedAttrRecords)
		if records < int64(bound) {
			return int(records), true
		}
	}
	return bound, false
}

const (
	// attrRecordBytes is the charge for what the reader holds for one
	// attribute of a start tag beyond its charged name and value bytes: the
	// Attr and its duplicate-set entry.
	attrRecordBytes = 176
	// unchargedAttrRecords is the number of attributes every token limit
	// admits. Their records are fixed reader state, as the read window is, so
	// a limit below one record still measures lexical bytes and admits an
	// ordinary start tag.
	unchargedAttrRecords = 16
)

// appendTokenByte and appendTokenBytes charge the token limit before
// appending. A nil dst discards the payload but still charges it, so skipped
// values keep the same limit outcome.
func (p *parser) appendTokenByte(dst *[]byte, b byte) error {
	if p.maxTokenBytes <= 0 {
		if dst != nil {
			*dst = append(*dst, b)
		}
		return nil
	}
	if err := p.reserveRetainedBytes(1); err != nil {
		return err
	}
	if dst != nil {
		*dst = append(*dst, b)
	}
	return nil
}

func (p *parser) appendTokenBytes(dst *[]byte, data []byte) error {
	if p.maxTokenBytes <= 0 {
		if dst != nil {
			*dst = append(*dst, data...)
		}
		return nil
	}
	if err := p.reserveRetainedBytes(len(data)); err != nil {
		return err
	}
	if dst != nil {
		*dst = append(*dst, data...)
	}
	return nil
}

// chargeTokenBytes charges n token bytes that the caller retains outside a
// parser buffer, as appendTokenBytes would.
func (p *parser) chargeTokenBytes(n int) error {
	if p.maxTokenBytes <= 0 {
		return nil
	}
	return p.reserveRetainedBytes(n)
}

func (p *parser) checkTokenBytes(n int64) error {
	if p.maxTokenBytes > 0 && n > p.maxTokenBytes {
		return errXMLTokenLimit
	}
	return nil
}

func (p *parser) reserveRetainedBytes(n int) error {
	next := p.retainedBytes + int64(n)
	if next < p.retainedBytes {
		return errXMLTokenLimit
	}
	if err := p.checkTokenBytes(next); err != nil {
		return err
	}
	p.retainedBytes = next
	return nil
}

func (p *parser) checkRetainedPeak(transient int) error {
	if p.maxTokenBytes <= 0 {
		return nil
	}
	peak := p.retainedBytes + int64(transient)
	if peak < p.retainedBytes {
		return errXMLTokenLimit
	}
	return p.checkTokenBytes(peak)
}
