package xsderrors

import "slices"

// IsConclusiveValidation reports whether err contains only conclusive schema
// validation failures. A conclusive result has at least one semantic
// validation diagnostic and no independent branch or nested structured
// diagnostic that prevents assessment. False includes insufficient evidence
// and does not imply that the document is valid.
//
// Plain causes may explain a semantic diagnostic along a single cause chain.
// Aggregate causes are assessed branch by branch, so every non-empty branch
// must independently contain a semantic validation diagnostic. Presentation
// projection is intentionally separate; use Flatten when diagnostics need to
// be rendered.
func IsConclusiveValidation(err error) bool {
	return assessConclusiveValidation(err) == validationConclusive
}

type validationAssessment uint8

const (
	validationAbsent validationAssessment = iota
	validationInconclusive
	validationConclusive
)

func assessConclusiveValidation(err error) validationAssessment {
	if isNilDiagnostic(err) {
		return validationAbsent
	}
	switch direct := err.(type) { //nolint:errorlint // Classification depends on canonical public shapes.
	case *Error:
		if !isConclusiveValidationDiagnostic(direct) || !conclusiveDiagnosticCause(direct.cause) {
			return validationInconclusive
		}
		return validationConclusive
	case *Errors:
		return assessConclusiveValidationAggregate(direct.children)
	case interface{ Unwrap() []error }:
		return assessConclusiveValidationAggregate(direct.Unwrap())
	case interface{ Unwrap() error }:
		return assessConclusiveValidation(direct.Unwrap())
	default:
		return validationInconclusive
	}
}

// assessConclusiveValidationAggregate is the one branch-by-branch rule for an
// aggregate, at the root and as a cause.
//
// Rejected: a second fold for aggregate causes with a smaller frame, because
// it restated the branch rule to save 16 bytes of stack per nested aggregate
// cause on a failure path.
func assessConclusiveValidationAggregate(children []error) validationAssessment {
	result := validationAbsent
	for _, child := range children {
		if isNilDiagnostic(child) {
			continue
		}
		branch := assessConclusiveValidation(child)
		if branch == validationAbsent {
			continue
		}
		if branch != validationConclusive {
			return validationInconclusive
		}
		result = validationConclusive
	}
	return result
}

// conclusiveDiagnosticCause reports whether cause leaves its enclosing
// semantic diagnostic conclusive.
//
// Rejected: moving the cause-only custom-As check into the root type switch
// of assessConclusiveValidation, because first use of a plain root type can
// allocate an additional persistent runtime interface-table entry; reopen
// only with evidence of equal first-use cache retention, which warm allocation
// counters do not establish.
func conclusiveDiagnosticCause(cause error) bool {
	if isNilDiagnostic(cause) {
		return true
	}
	switch direct := cause.(type) { //nolint:errorlint // Cause policy distinguishes aggregate and canonical diagnostics.
	case *Error:
		return assessConclusiveValidation(direct) == validationConclusive
	case *Errors:
		return assessConclusiveValidationAggregate(direct.children) != validationInconclusive
	case interface{ Unwrap() []error }:
		return assessConclusiveValidationAggregate(direct.Unwrap()) != validationInconclusive
	case interface{ Unwrap() error }:
		return conclusiveDiagnosticCause(direct.Unwrap())
	default:
		// An opaque As-only wrapper cannot establish semantic evidence or
		// safely explain a structured diagnostic hidden behind it.
		if _, ok := cause.(interface{ As(target any) bool }); ok {
			return false
		}
		return true
	}
}

// isConclusiveValidationDiagnostic reads the disposition from the catalog,
// which the code alone selects.
func isConclusiveValidationDiagnostic(err *Error) bool {
	return err != nil && catalogEntry(err.code).conclusive
}

// IsUnsupported reports whether err represents an unsupported feature: whether
// a diagnostic whose own category is [CategoryUnsupported] is reachable through
// aggregates, joined errors and wrappers of other packages. The cause of a
// diagnostic is never searched, because a cause explains its diagnostic and
// does not reclassify it: a read failure whose reader returned an unsupported
// diagnostic stays a read failure.
func IsUnsupported(err error) bool {
	if isNilDiagnostic(err) {
		return false
	}
	switch x := err.(type) { //nolint:errorlint // Classification depends on canonical public shapes.
	case *Error:
		return x.Category() == CategoryUnsupported
	case *Errors:
		return slices.ContainsFunc(x.children, IsUnsupported)
	}
	if x, ok := asDiagnostic(err); ok && x.Category() == CategoryUnsupported {
		return true
	}
	return isUnsupportedWrapper(err)
}

func asDiagnostic(err error) (*Error, bool) {
	if as, ok := err.(interface{ As(target any) bool }); ok {
		var diagnostic *Error
		if as.As(&diagnostic) {
			return diagnostic, true
		}
	}
	return nil, false
}

func isUnsupportedWrapper(err error) bool {
	if x, ok := err.(interface{ Unwrap() []error }); ok {
		return slices.ContainsFunc(x.Unwrap(), IsUnsupported)
	}
	if x, ok := err.(interface{ Unwrap() error }); ok {
		return IsUnsupported(x.Unwrap())
	}
	return false
}
