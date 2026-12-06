package validate

import (
	"math"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xmlstream"
)

const (
	defaultMaxErrors          = 100
	defaultMaxIdentityScopes  = 10_000
	defaultMaxIdentityEntries = 100_000
	// maxIdentityEntries is the most MaxIdentityEntries admits: an
	// identitySelection indexes pending selections and field slots in 32 bits.
	maxIdentityEntries           = math.MaxInt32
	defaultMaxIdentityTupleBytes = 4 << 10
	defaultMaxInstanceDepth      = 256
	defaultMaxInstanceAttributes = 4_096
	defaultMaxInstanceTextBytes  = 4 << 20
	defaultMaxInstanceTokenBytes = 4 << 20
	defaultMaxInstanceBytes      = 64 << 20
	// defaultMaxInstanceValueWork is the finite per-value evaluation ceiling.
	// Keep this literal in the validation owner so it does not depend on schema
	// construction limits or the builtin type count.
	defaultMaxInstanceValueWork uint64 = 4_194_502_132_335
	// defaultMaxInstancePatternWork bounds regular-expression matching CPU per
	// value, in the units documented on xsdregex.MatchOptions.
	// docs/RESOURCE_LIMITS.md records the measured worst case it bounds.
	defaultMaxInstancePatternWork uint64 = 1 << 29
	// defaultMaxInstanceTotalPatternWork bounds pattern work summed over one
	// document. It is the per-value default times the number of maximum-size
	// text values a maximum-size document can hold, so a document made
	// entirely of values at the per-value default stays admitted.
	defaultMaxInstanceTotalPatternWork uint64 = defaultMaxInstancePatternWork * (defaultMaxInstanceBytes / defaultMaxInstanceTextBytes)
)

// Each option constant is the name of the Options field, and of the public
// ValidateOptions field, that a diagnostic tells the caller to change. It is
// the only spelling of that name in the package's strings, which
// tests/facade_diagnostic_names_test.go enforces.
const (
	optionMaxInstanceBytes            = "MaxInstanceBytes"
	optionMaxInstanceTokenBytes       = "MaxInstanceTokenBytes"
	optionMaxInstanceAttributes       = "MaxInstanceAttributes"
	optionMaxInstanceDepth            = "MaxInstanceDepth"
	optionMaxInstancePatternWork      = "MaxInstancePatternWork"
	optionMaxInstanceTotalPatternWork = "MaxInstanceTotalPatternWork"
	optionMaxInstanceValueWork        = "MaxInstanceValueWork"
	optionMaxInstanceTextBytes        = "MaxInstanceTextBytes"
	optionMaxIdentityScopes           = "MaxIdentityScopes"
	optionMaxIdentityEntries          = "MaxIdentityEntries"
	optionMaxIdentityTupleBytes       = "MaxIdentityTupleBytes"
	optionMaxErrors                   = "MaxErrors"
)

// Options controls instance validation limits.
type Options struct {
	MaxErrors                   int
	MaxIdentityScopes           int
	MaxIdentityEntries          int
	MaxIdentityTupleBytes       int64
	MaxInstanceDepth            int
	MaxInstanceAttributes       int
	MaxInstanceTextBytes        int64
	MaxInstanceTokenBytes       int64
	MaxInstanceBytes            int64
	MaxInstanceValueWork        uint64
	MaxInstancePatternWork      uint64
	MaxInstanceTotalPatternWork uint64
}

// validationLimits is the normalized internal form of Options.
type validationLimits struct {
	Errors                   int
	IdentityScopes           int
	IdentityEntries          int
	IdentityTupleBytes       int64
	InstanceDepth            int
	InstanceAttributes       int
	InstanceTextBytes        int64
	InstanceTokenBytes       int64
	InstanceBytes            int64
	InstanceValueWork        uint64
	InstancePatternWork      uint64
	InstanceTotalPatternWork uint64
}

// evaluation projects the work limits onto the value program. total is the
// calling session's document account; it is passed by pointer at each call so
// every evaluation draws on the live account.
func (l validationLimits) evaluation(total *value.PatternAccount) value.EvaluationLimits {
	return value.EvaluationLimits{Work: l.InstanceValueWork, PatternWork: l.InstancePatternWork, PatternTotal: total}
}

// readerConfig projects the instance syntax limits onto the stream reader.
func (l validationLimits) readerConfig() xmlstream.Config {
	return xmlstream.Config{
		Limits: xmlstream.Limits{
			MaxInputBytes: l.InstanceBytes,
			MaxTokenBytes: l.InstanceTokenBytes,
			MaxAttrs:      l.InstanceAttributes,
			MaxDepth:      l.InstanceDepth,
		},
	}
}

// normalizeOptions validates options and returns runtime limits. A signed
// option is checked by the helper that defaults it, so every validationLimits
// field is positive and consumers compare against it without testing for
// "unset".
func normalizeOptions(opts Options) (validationLimits, error) {
	var negative error
	limits := validationLimits{
		Errors:                   signedLimit(&negative, optionMaxErrors, opts.MaxErrors, defaultMaxErrors),
		IdentityScopes:           signedLimit(&negative, optionMaxIdentityScopes, opts.MaxIdentityScopes, defaultMaxIdentityScopes),
		IdentityEntries:          min(signedLimit(&negative, optionMaxIdentityEntries, opts.MaxIdentityEntries, defaultMaxIdentityEntries), maxIdentityEntries),
		IdentityTupleBytes:       signedLimit(&negative, optionMaxIdentityTupleBytes, opts.MaxIdentityTupleBytes, defaultMaxIdentityTupleBytes),
		InstanceDepth:            signedLimit(&negative, optionMaxInstanceDepth, opts.MaxInstanceDepth, defaultMaxInstanceDepth),
		InstanceAttributes:       signedLimit(&negative, optionMaxInstanceAttributes, opts.MaxInstanceAttributes, defaultMaxInstanceAttributes),
		InstanceTextBytes:        signedLimit(&negative, optionMaxInstanceTextBytes, opts.MaxInstanceTextBytes, defaultMaxInstanceTextBytes),
		InstanceTokenBytes:       signedLimit(&negative, optionMaxInstanceTokenBytes, opts.MaxInstanceTokenBytes, defaultMaxInstanceTokenBytes),
		InstanceBytes:            signedLimit(&negative, optionMaxInstanceBytes, opts.MaxInstanceBytes, defaultMaxInstanceBytes),
		InstanceValueWork:        unsignedLimit(opts.MaxInstanceValueWork, defaultMaxInstanceValueWork),
		InstancePatternWork:      unsignedLimit(opts.MaxInstancePatternWork, defaultMaxInstancePatternWork),
		InstanceTotalPatternWork: unsignedLimit(opts.MaxInstanceTotalPatternWork, defaultMaxInstanceTotalPatternWork),
	}
	if negative != nil {
		return validationLimits{}, negative
	}
	return limits, nil
}

// signedLimit returns the limit a signed option configures: def when the
// option is zero. A negative option is recorded in negative, which keeps the
// first one.
func signedLimit[T int | int64](negative *error, name string, limit, def T) T {
	if limit < 0 && *negative == nil {
		*negative = optionError(optionNegativeMessage(name, int64(limit)))
	}
	if limit <= 0 {
		return def
	}
	return limit
}

func unsignedLimit(limit, def uint64) uint64 {
	if limit == 0 {
		return def
	}
	return limit
}
