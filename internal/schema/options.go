package schema

import (
	"cmp"

	"github.com/jacoelho/xsd/xsderrors"
)

const (
	defaultMaxSchemaDepth             = 256
	defaultMaxSchemaAttributes        = 256
	defaultMaxSchemaTokenBytes        = int64(4 << 20)
	defaultMaxSchemaSourceBytes       = int64(64 << 20)
	defaultMaxSchemaSources           = 1024
	defaultMaxSchemaTotalBytes        = int64(256 << 20)
	defaultMaxSchemaReferences        = 16_384
	defaultMaxSchemaDependencySteps   = 1_000_000
	defaultMaxSchemaTargetContexts    = 4096
	defaultMaxSchemaInstantiatedNodes = 1_000_000
	defaultMaxContentModelStates      = 16_384
	// Counter determinization can perform many scalar configuration operations
	// per retained DFA state; keep the work cap proportional to the state cap.
	defaultMaxContentModelAnalysisSteps  = defaultMaxContentModelStates * 1024
	defaultMaxSubstitutionClosureEntries = 1_000_000
	// defaultMaxSchemaPatternWork bounds regular-expression matching per
	// compiler literal, in the units documented on xsdregex.MatchOptions.
	defaultMaxSchemaPatternWork = uint64(1 << 29)
	// defaultMaxSchemaTotalPatternWork is the per-literal default x 16; the
	// same headroom ratio as the instance plane.
	defaultMaxSchemaTotalPatternWork   = uint64(1 << 33)
	defaultMaxSimpleUnionMemberEntries = 1_000_000
	// defaultMaxSchemaPatternRetainedBytes is derived from a byte target, not
	// from the per-pattern caps; docs/RESOURCE_LIMITS.md gives the derivation.
	defaultMaxSchemaPatternRetainedBytes = int64(64 << 20)
	// defaultMaxSchemaPatternAnalysisSteps admits 2,048 patterns that each
	// spend the xsdregex table-attempt step bound, or 62 that also spend its
	// set-construction step bound; docs/RESOURCE_LIMITS.md gives the
	// derivation.
	defaultMaxSchemaPatternAnalysisSteps = 1 << 28
)

// Each option constant is the name of the Options field, and of the public
// CompileOptions field, that a diagnostic tells the caller to change. It is
// the only spelling of that name in the package's strings, which
// tests/facade_diagnostic_names_test.go enforces.
const (
	optionMaxSchemaDepth                = "MaxSchemaDepth"
	optionMaxSchemaAttributes           = "MaxSchemaAttributes"
	optionMaxSchemaTokenBytes           = "MaxSchemaTokenBytes" //nolint:gosec // G101 reads "Token" as a credential; the value is an option name.
	optionMaxSchemaSourceBytes          = "MaxSchemaSourceBytes"
	optionMaxSchemaSources              = "MaxSchemaSources"
	optionMaxSchemaTotalBytes           = "MaxSchemaTotalBytes"
	optionMaxSchemaReferences           = "MaxSchemaReferences"
	optionMaxSchemaDependencySteps      = "MaxSchemaDependencySteps"
	optionMaxSchemaTargetContexts       = "MaxSchemaTargetContexts"
	optionMaxSchemaInstantiatedNodes    = "MaxSchemaInstantiatedNodes"
	optionMaxSchemaNames                = "MaxSchemaNames"
	optionMaxFiniteOccurs               = "MaxFiniteOccurs"
	optionMaxContentModelStates         = "MaxContentModelStates"
	optionMaxContentModelAnalysisSteps  = "MaxContentModelAnalysisSteps"
	optionMaxSubstitutionClosureEntries = "MaxSubstitutionClosureEntries"
	optionMaxSimpleUnionMemberEntries   = "MaxSimpleUnionMemberEntries"
	optionMaxSchemaPatternWork          = "MaxSchemaPatternWork"
	optionMaxSchemaTotalPatternWork     = "MaxSchemaTotalPatternWork"
	optionMaxSchemaPatternRetainedBytes = "MaxSchemaPatternRetainedBytes"
	optionMaxSchemaPatternAnalysisSteps = "MaxSchemaPatternAnalysisSteps"
)

// Options controls schema compilation resource limits.
type Options struct {
	MaxSchemaDepth                int
	MaxSchemaAttributes           int
	MaxSchemaTokenBytes           int64
	MaxSchemaSourceBytes          int64
	MaxSchemaSources              int
	MaxSchemaTotalBytes           int64
	MaxSchemaReferences           int
	MaxSchemaDependencySteps      int
	MaxSchemaTargetContexts       int
	MaxSchemaInstantiatedNodes    int
	MaxSchemaNames                int
	MaxFiniteOccurs               uint64
	MaxContentModelStates         int
	MaxContentModelAnalysisSteps  int
	MaxSubstitutionClosureEntries int
	MaxSimpleUnionMemberEntries   int
	MaxSchemaPatternWork          uint64
	MaxSchemaTotalPatternWork     uint64
	MaxSchemaPatternRetainedBytes int64
	MaxSchemaPatternAnalysisSteps int
}

// compileLimits is Options with every limit validated and its default filled
// in.
type compileLimits Options

// normalizeOptions validates options and fills default limits. MaxSchemaNames
// and MaxFiniteOccurs have no default and stay zero.
func normalizeOptions(opts Options) (compileLimits, error) {
	limits := compileLimits(opts)
	if err := cmp.Or(
		fillLimit(optionMaxSchemaDepth, &limits.MaxSchemaDepth, defaultMaxSchemaDepth),
		fillLimit(optionMaxSchemaAttributes, &limits.MaxSchemaAttributes, defaultMaxSchemaAttributes),
		fillLimit(optionMaxSchemaTokenBytes, &limits.MaxSchemaTokenBytes, defaultMaxSchemaTokenBytes),
		fillLimit(optionMaxSchemaSourceBytes, &limits.MaxSchemaSourceBytes, defaultMaxSchemaSourceBytes),
		fillLimit(optionMaxSchemaSources, &limits.MaxSchemaSources, defaultMaxSchemaSources),
		fillLimit(optionMaxSchemaTotalBytes, &limits.MaxSchemaTotalBytes, defaultMaxSchemaTotalBytes),
		fillLimit(optionMaxSchemaReferences, &limits.MaxSchemaReferences, defaultMaxSchemaReferences),
		fillLimit(optionMaxSchemaDependencySteps, &limits.MaxSchemaDependencySteps, defaultMaxSchemaDependencySteps),
		fillLimit(optionMaxSchemaTargetContexts, &limits.MaxSchemaTargetContexts, defaultMaxSchemaTargetContexts),
		fillLimit(optionMaxSchemaInstantiatedNodes, &limits.MaxSchemaInstantiatedNodes, defaultMaxSchemaInstantiatedNodes),
		fillLimit(optionMaxSchemaNames, &limits.MaxSchemaNames, 0),
		fillLimit(optionMaxContentModelStates, &limits.MaxContentModelStates, defaultMaxContentModelStates),
		fillLimit(optionMaxContentModelAnalysisSteps, &limits.MaxContentModelAnalysisSteps, defaultMaxContentModelAnalysisSteps),
		fillLimit(optionMaxSubstitutionClosureEntries, &limits.MaxSubstitutionClosureEntries, defaultMaxSubstitutionClosureEntries),
		fillLimit(optionMaxSimpleUnionMemberEntries, &limits.MaxSimpleUnionMemberEntries, defaultMaxSimpleUnionMemberEntries),
		fillLimit(optionMaxSchemaPatternRetainedBytes, &limits.MaxSchemaPatternRetainedBytes, defaultMaxSchemaPatternRetainedBytes),
		fillLimit(optionMaxSchemaPatternAnalysisSteps, &limits.MaxSchemaPatternAnalysisSteps, defaultMaxSchemaPatternAnalysisSteps),
	); err != nil {
		return compileLimits{}, err
	}
	limits.MaxSchemaPatternWork = cmp.Or(limits.MaxSchemaPatternWork, defaultMaxSchemaPatternWork)
	limits.MaxSchemaTotalPatternWork = cmp.Or(limits.MaxSchemaTotalPatternWork, defaultMaxSchemaTotalPatternWork)
	return limits, nil
}

// fillLimit sets a zero limit to its default and rejects a negative one.
func fillLimit[T int | int64](name string, limit *T, def T) error {
	if *limit < 0 {
		return negativeOptionError(name)
	}
	if *limit == 0 {
		*limit = def
	}
	return nil
}

func negativeOptionError(option string) error {
	return xsderrors.New(xsderrors.CodeSchemaOption, option+" cannot be negative", nil)
}
