package xsderrors

import (
	"errors"
	"fmt"
	"testing"
)

func TestDiagnosticAccessorsAndLocationAreImmutable(t *testing.T) {
	t.Parallel()

	cause := errors.New("cause")
	original := requireDiagnostic(t, New(CodeSchemaXML, "invalid schema XML", cause))
	located := requireDiagnostic(t, WithLocation("schema.xsd", 3, 4, original))
	if located == original {
		t.Fatal("WithLocation() mutated the original diagnostic")
	}
	if original.Path() != "" || original.Line() != 0 || original.Column() != 0 {
		t.Fatalf("original location changed to %q %d:%d", original.Path(), original.Line(), original.Column())
	}
	if located.Category() != CategorySchema || located.Code() != CodeSchemaXML ||
		located.Path() != "schema.xsd" || located.Line() != 3 || located.Column() != 4 ||
		located.Message() != "invalid schema XML" || !errors.Is(located.Cause(), cause) {
		t.Fatalf("located diagnostic = %#v", located)
	}
	if !errors.Is(located, cause) {
		t.Fatal("located diagnostic lost its cause")
	}
}

func TestWithLocationPreservesWrappersAndExistingFields(t *testing.T) {
	t.Parallel()

	original := WithLocation("original.xsd", 1, 2, New(CodeSchemaReference, "missing type", nil))
	if got := WithLocation("replacement.xsd", 3, 4, original); got != original { //nolint:errorlint // Identity is the no-op contract.
		t.Fatal("WithLocation() replaced an already located diagnostic")
	}
	wrapper := fmt.Errorf("context: %w", original)
	if got := WithLocation("replacement.xsd", 3, 4, wrapper); got != wrapper { //nolint:errorlint // Wrappers are never discarded.
		t.Fatal("WithLocation() replaced a wrapper")
	}
}

func TestWithLocationStoresANegativeColumnAsUnknown(t *testing.T) {
	t.Parallel()

	located := requireDiagnostic(t, WithLocation("schema.xsd", 3, -1, New(CodeSchemaXML, "invalid schema XML", nil)))
	if located.Line() != 3 || located.Column() != 0 {
		t.Fatalf("location = %d:%d, want 3:0", located.Line(), located.Column())
	}
	if got, want := located.Error(), "schema.xml at 3:0 schema.xsd: invalid schema XML"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}

func TestErrorsOwnChildrenAndFilterNil(t *testing.T) {
	t.Parallel()

	target := New(CodeValidationType, "bad type", nil)
	unsupported := New(CodeUnsupportedEntity, "unsupported entity", nil)
	input := []error{nil, target, unsupported, nil}
	aggregate, ok := NewErrors(input...).(*Errors) //nolint:errorlint // Constructor returns this exact immutable aggregate.
	if !ok {
		t.Fatalf("NewErrors() type = %T, want *Errors", NewErrors(input...))
	}
	input[1] = nil
	children := aggregate.Unwrap()
	children[0] = nil
	first := aggregate.At(0)
	if aggregate.Len() != 2 || first != target { //nolint:errorlint // Exact ownership is under test.
		t.Fatalf("aggregate changed through an input/output slice: len=%d first=%v", aggregate.Len(), first)
	}
	if got := aggregate.Error(); got != "2 errors: "+target.Error() {
		t.Fatalf("Error() = %q", got)
	}
	if !errors.Is(aggregate, target) || !IsUnsupported(aggregate) {
		t.Fatal("aggregate traversal did not reach its children")
	}
}

func TestAggregateErrorComparesByIdentity(t *testing.T) {
	t.Parallel()

	left := New(CodeValidationFacet, "x is not an int", nil)
	right := New(CodeValidationFacet, "y is not an int", nil)
	first := NewErrors(left, right)
	if aggregate, ok := errors.AsType[*Errors](first); !ok || aggregate.Len() != 2 {
		t.Fatalf("NewErrors() = %T %v, want an aggregate of 2 diagnostics", first, first)
	}
	same := first
	if first != same { //nolint:errorlint // Identity is the contract.
		t.Error("an aggregate is not == to itself")
	}
	if _, found := map[error]struct{}{first: {}}[same]; !found {
		t.Error("an aggregate used as a map key is not found again")
	}
	if !errors.Is(first, same) {
		t.Error("errors.Is(aggregate, aggregate) = false")
	}
	second := NewErrors(left, right)
	if first == second { //nolint:errorlint // Identity is the contract.
		t.Error("two aggregates of the same diagnostics are ==")
	}
}

func TestNewErrorsCollapsesEmptyAndSingletonInputs(t *testing.T) {
	t.Parallel()

	var typedNil *Error
	if got := NewErrors(nil, typedNil); got != nil {
		t.Fatalf("NewErrors(nil) = %#v", got)
	}
	target := New(CodeValidationType, "bad type", nil)
	if got := NewErrors(nil, target, typedNil); got != target { //nolint:errorlint // Singleton identity is the contract.
		t.Fatalf("NewErrors(singleton) = %#v", got)
	}
	if got := Flatten(typedNil); got != nil {
		t.Fatalf("Flatten(typed nil) = %#v", got)
	}
	if IsUnsupported(typedNil) {
		t.Fatal("IsUnsupported(typed nil) = true")
	}
}

func TestTypedNilErrorsAreAbsent(t *testing.T) {
	t.Parallel()

	var typedNil *Errors
	var err error = typedNil
	if got := NewErrors(err); got != nil {
		t.Fatalf("NewErrors(typed nil *Errors) = %T, want nil", got)
	}
	if got := Flatten(err); got != nil {
		t.Fatalf("Flatten(typed nil *Errors) = %#v, want nil", got)
	}
	if IsUnsupported(err) {
		t.Fatal("IsUnsupported(typed nil *Errors) = true")
	}
	if got := WithLocation("schema.xsd", 1, 1, err); got != nil {
		t.Fatalf("WithLocation(typed nil *Errors) = %T, want nil", got)
	}

	diagnostic := New(CodeValidationType, "bad type", typedNil)
	if got := diagnostic.Error(); got != "validation.type: bad type" {
		t.Fatalf("diagnostic with typed nil cause = %q, want cause omitted", got)
	}
}

func TestNilErrorsMethodsReportNoDiagnostic(t *testing.T) {
	t.Parallel()

	var typedNil *Errors
	if got := typedNil.Error(); got != "<nil>" {
		t.Errorf("Error() = %q, want %q", got, "<nil>")
	}
	if got := typedNil.Len(); got != 0 {
		t.Errorf("Len() = %d, want 0", got)
	}
	if got := typedNil.At(0); got != nil {
		t.Errorf("At(0) = %v, want nil", got)
	}
	if got := typedNil.Unwrap(); len(got) != 0 {
		t.Errorf("Unwrap() = %v, want no children", got)
	}
	if errors.Is(typedNil, New(CodeValidationType, "bad type", nil)) {
		t.Error("errors.Is(nil *Errors, diagnostic) = true")
	}
}

func TestTypedNilErrorsAreSkippedThroughWrappersAndJoins(t *testing.T) {
	t.Parallel()

	var typedNil *Errors
	var typedNilError error = typedNil
	unsupported := New(CodeUnsupportedEntity, "unsupported entity", nil)
	wrappedNil := fmt.Errorf("wrapped: %w", typedNilError)
	if IsUnsupported(wrappedNil) {
		t.Fatal("IsUnsupported(wrapper around typed nil *Errors) = true")
	}
	if flat := Flatten(wrappedNil); len(flat) != 1 || flat[0] != wrappedNil { //nolint:errorlint // A non-diagnostic wrapper remains a leaf.
		t.Fatalf("Flatten(wrapper around typed nil *Errors) = %#v, want the wrapper leaf", flat)
	}

	for i, err := range []error{
		errors.Join(typedNilError, unsupported),
		fmt.Errorf("outer: %w", errors.Join(typedNilError, unsupported)),
	} {
		if !IsUnsupported(err) {
			t.Errorf("IsUnsupported(case %d) = false, want true", i)
		}
		flat := Flatten(err)
		if len(flat) != 1 || flat[0] != unsupported { //nolint:errorlint // Projection preserves the non-empty public diagnostic.
			t.Errorf("Flatten(case %d) = %#v, want the unsupported diagnostic only", i, flat)
		}
	}
}

type causeError struct{ detail string }

func (e *causeError) Error() string { return e.detail }

func TestEveryConstructorKeepsCodeMessageAndCause(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		build func(msg string, cause error) error
		code  Code
	}{
		{"New", func(m string, c error) error { return New(CodeValidationType, m, c) }, "validation.type"},
		{"InternalInvariant", InternalInvariant, "internal.invariant"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			sentinel := errors.New("sentinel")
			cause := fmt.Errorf("reading: %w", &causeError{detail: "typed cause"})
			joined := errors.Join(sentinel, cause)
			err := test.build("what failed", joined)
			diagnostic := requireDiagnostic(t, err)
			if diagnostic.Code() != test.code || diagnostic.Message() != "what failed" {
				t.Fatalf("%s() = %s %q, want %s %q", test.name, diagnostic.Code(), diagnostic.Message(), test.code, "what failed")
			}
			if want := string(test.code) + ": what failed: sentinel\nreading: typed cause"; err.Error() != want {
				t.Fatalf("%s().Error() = %q, want %q", test.name, err.Error(), want)
			}
			if !errors.Is(err, sentinel) {
				t.Fatalf("errors.Is(%s(), sentinel) = false", test.name)
			}
			typed, ok := errors.AsType[*causeError](err)
			if !ok || typed.detail != "typed cause" {
				t.Fatalf("errors.AsType[*causeError](%s()) = %v, %v", test.name, typed, ok)
			}
			if without := requireDiagnostic(t, test.build("what failed", nil)); without.Cause() != nil || without.Unwrap() != nil {
				t.Fatalf("%s() without a cause unwraps to %v", test.name, without.Unwrap())
			}
		})
	}
}

func TestNewReportsAnUnlistedCodeAsAnInternalInvariantKeepingMessageAndCause(t *testing.T) {
	t.Parallel()

	cause := errors.New("reader failed")
	tests := []struct {
		name        string
		err         error
		wantMessage string
	}{
		{
			name:        "with message",
			err:         New("validation.unlisted", "caller message", cause),
			wantMessage: `diagnostic code "validation.unlisted" is not in the catalog: caller message`,
		},
		{
			name:        "without message",
			err:         New("unknown.code", "", cause),
			wantMessage: `diagnostic code "unknown.code" is not in the catalog`,
		},
		{
			name:        "empty code",
			err:         New("", "caller message", cause),
			wantMessage: `diagnostic code "" is not in the catalog: caller message`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			diagnostic := requireDiagnostic(t, test.err)
			if diagnostic.Category() != CategoryInternal || diagnostic.Code() != CodeInternalInvariant {
				t.Fatalf("unlisted code produced %s/%s, want internal/internal.invariant", diagnostic.Category(), diagnostic.Code())
			}
			if diagnostic.Message() != test.wantMessage {
				t.Fatalf("Message() = %q, want %q", diagnostic.Message(), test.wantMessage)
			}
			if !errors.Is(test.err, cause) {
				t.Fatal("unlisted code dropped its cause")
			}
		})
	}
}

func requireDiagnostic(t *testing.T, err error) *Error {
	t.Helper()
	xerr, ok := err.(*Error) //nolint:errorlint // Test helper requires the direct public diagnostic type.
	if ok && xerr != nil {
		return xerr
	}
	t.Fatalf("error type = %T, want non-nil *Error", err)
	return nil
}
