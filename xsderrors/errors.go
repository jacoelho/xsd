// Package xsderrors defines structured XSD diagnostics: the code catalog, the
// diagnostic and aggregate types, location decoration, the [Flatten]
// presentation projection and the [IsConclusiveValidation] and [IsUnsupported]
// classifiers. It decides no validity and writes no message: the operation that
// reports a diagnostic chooses its code and its text.
//
// A nil error, a nil [*Error], and an [*Errors] that is nil or has no children
// all mean "no diagnostic". Every function in this package treats them alike:
// [NewErrors] drops them, [Flatten] omits them, [WithLocation] returns nil for
// them, constructors discard them as causes, and the classifiers report false.
// Errors from other packages, including wrappers, keep their identity and cause
// chain; they are never unwrapped or replaced.
//
// A code decides its category: [Code.Category] reads the public catalog, and
// [New] builds a diagnostic of that category. Both constructors take a message
// and a cause, and the diagnostic they return unwraps to that cause, so
// [errors.Is] and [errors.As] reach it.
package xsderrors

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const nilErrorString = "<nil>"

// ErrSchemaNotFound reports that a resolver could not resolve a schema. A
// resolver miss may wrap or join this error with other resolver misses; a
// joined error containing any other cause is a fatal resolver failure.
var ErrSchemaNotFound = errors.New("schema not found")

// Error is an immutable structured diagnostic returned by compile and
// validation operations.
//
// Rejected: compatibility fields, aliases, and parallel constructors, because
// they would preserve two representations and two location paths for the
// same fact.
type Error struct {
	cause   error
	code    Code
	path    string
	message string
	line    int
	column  int
}

// New returns a diagnostic with the given code, whose category is
// [Code.Category] of that code. A code the catalog does not list yields a
// [CodeInternalInvariant] diagnostic whose message names the code before the
// caller's message, and which keeps the caller's cause.
//
// Rejected: one constructor per category, because the caller then states the
// category twice, by the function and by the code, and a pair that disagrees
// is found only when it runs. Rejected: one code type per category, because
// [Error.Code] would no longer compare with a code constant of any category.
func New(code Code, msg string, cause error) error {
	if isNilDiagnostic(cause) {
		cause = nil
	}
	if code.Category() == "" {
		unlisted := fmt.Sprintf("diagnostic code %q is not in the catalog", code)
		if msg != "" {
			unlisted += ": " + msg
		}
		return &Error{cause: cause, code: CodeInternalInvariant, message: unlisted}
	}
	return &Error{cause: cause, code: code, message: msg}
}

// InternalInvariant returns a [CodeInternalInvariant] diagnostic, which
// reports a defect of this module.
func InternalInvariant(msg string, cause error) error {
	return New(CodeInternalInvariant, msg, cause)
}

// WithLocation attaches missing source location fields to a direct diagnostic.
// It never unwraps or replaces an aggregate or wrapper.
func WithLocation(path string, line, column int, err error) error {
	if isNilDiagnostic(err) {
		return nil
	}
	x, ok := directDiagnostic(err)
	if !ok {
		return err
	}
	if (path == "" || x.path != "") && (line <= 0 || x.line > 0) {
		return err
	}
	y := *x
	if y.path == "" {
		y.path = path
	}
	if y.line == 0 && line > 0 {
		y.line, y.column = line, column
	}
	return &y
}

func directDiagnostic(err error) (*Error, bool) {
	x, ok := err.(*Error) //nolint:errorlint // Decoration must preserve wrapper and aggregate structure.
	return x, ok && x != nil
}

// Category returns the operation class that produced the diagnostic.
func (e *Error) Category() Category {
	if e == nil {
		return ""
	}
	return e.code.Category()
}

// Code returns the stable machine-readable diagnostic code.
func (e *Error) Code() Code {
	if e == nil {
		return ""
	}
	return e.code
}

// Path returns the source or instance path, when known. For instance
// diagnostics it is a bounded display path, not a resolvable XPath: names over
// 128 bytes are cut with "...", backslashes and non-printable characters are
// escaped as in quoted diagnostic values, and the middle of a path over 4096
// bytes is replaced by "/...". Schema diagnostics carry the unmodified source
// name.
func (e *Error) Path() string {
	if e == nil {
		return ""
	}
	return e.path
}

// Message returns the diagnostic message without its wrapped cause.
func (e *Error) Message() string {
	if e == nil {
		return ""
	}
	return e.message
}

// Line returns the one-based source line, or zero when unknown.
func (e *Error) Line() int {
	if e == nil {
		return 0
	}
	return e.line
}

// Column returns the one-based source column, or zero when unknown.
func (e *Error) Column() int {
	if e == nil {
		return 0
	}
	return e.column
}

// Cause returns the wrapped cause, when present.
func (e *Error) Cause() error {
	if e == nil {
		return nil
	}
	return e.cause
}

func (e *Error) Error() string {
	if e == nil {
		return nilErrorString
	}
	var b strings.Builder
	b.WriteString(string(e.code))
	if e.line > 0 {
		fmt.Fprintf(&b, " at %d:%d", e.line, e.column)
	}
	if e.path != "" {
		b.WriteString(" ")
		b.WriteString(e.path)
	}
	if e.message != "" {
		b.WriteString(": ")
		b.WriteString(e.message)
	}
	if e.cause != nil {
		b.WriteString(": ")
		b.WriteString(e.cause.Error())
	}
	return b.String()
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// Errors is an immutable aggregate returned for multiple recoverable errors.
// The error is a [*Errors], so an aggregate compares and hashes by identity
// like a single diagnostic.
//
//nolint:errname // Errors is the established public aggregate name.
type Errors struct {
	children []error
}

// NewErrors returns nil, the sole non-nil error, or an immutable [*Errors]
// aggregate.
func NewErrors(children ...error) error {
	count := 0
	var sole error
	for _, child := range children {
		if !isNilDiagnostic(child) {
			count++
			sole = child
		}
	}
	switch count {
	case 0:
		return nil
	case 1:
		return sole
	}
	owned := make([]error, 0, count)
	for _, child := range children {
		if !isNilDiagnostic(child) {
			owned = append(owned, child)
		}
	}
	return &Errors{children: owned}
}

func (e *Errors) Error() string {
	switch e.Len() {
	case 0:
		return nilErrorString
	case 1:
		return e.children[0].Error()
	default:
		return fmt.Sprintf("%d validation errors: %s", len(e.children), e.children[0])
	}
}

// Unwrap returns an owned copy so callers cannot mutate the aggregate.
func (e *Errors) Unwrap() []error {
	if e == nil {
		return nil
	}
	return slices.Clone(e.children)
}

// Len returns the number of diagnostics in the aggregate.
func (e *Errors) Len() int {
	if e == nil {
		return 0
	}
	return len(e.children)
}

// At returns the diagnostic at index, or nil when index is out of range.
func (e *Errors) At(index int) error {
	if index < 0 || index >= e.Len() {
		return nil
	}
	return e.children[index]
}

// isNilDiagnostic is the single definition of an absent diagnostic described
// in the package comment.
func isNilDiagnostic(err error) bool {
	if err == nil {
		return true
	}
	if diagnostic, ok := err.(*Error); ok { //nolint:errorlint // Typed nil is a direct public value case.
		return diagnostic == nil
	}
	if aggregate, ok := err.(*Errors); ok { //nolint:errorlint // Typed nil and zero aggregates are absent diagnostics.
		return aggregate == nil || len(aggregate.children) == 0
	}
	return false
}
