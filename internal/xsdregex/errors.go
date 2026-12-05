package xsdregex

import (
	"errors"
	"fmt"
)

// IsLimit reports whether err is a compile or match resource-limit error.
func IsLimit(err error) bool {
	var e *patternError
	return errors.As(err, &e) && e.kind == errorLimit
}

// IsInternal reports whether err is a defect of this package and not a
// property of the pattern text. Only compilation reports one; a match fails
// only with a limit error.
func IsInternal(err error) bool {
	var e *patternError
	return errors.As(err, &e) && e.kind == errorInternal
}

// patternError is returned for invalid patterns, exceeded resource limits and
// defects of this package; kind says which.
type patternError struct {
	what   reason
	offset int
	kind   errorKind
}

func (e *patternError) Error() string {
	if e.offset >= 0 {
		return fmt.Sprintf("xsdregex: %s at rune %d", string(e.what), e.offset)
	}
	return "xsdregex: " + string(e.what)
}

// reason is the text of a failure. Every reason is a constant, so an error
// never carries text taken from the pattern: offset locates the failure.
type reason string

// errorKind identifies a pattern compilation or matching failure.
type errorKind uint8

const (
	// errorSyntax indicates that a pattern is not valid XSD 1.0 syntax.
	errorSyntax errorKind = iota + 1
	// errorLimit indicates that an explicit resource limit was exceeded.
	errorLimit
	// errorInternal indicates a state Compile never builds: a defect of this
	// package, never of the pattern or the input.
	errorInternal
)

const matchWorkLimitError = "match work limit exceeded"
