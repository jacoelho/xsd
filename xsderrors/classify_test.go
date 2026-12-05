package xsderrors

import (
	"errors"
	"fmt"
	"testing"
)

type customDiagnosticError struct {
	diagnostic *Error
}

func (customDiagnosticError) Error() string { return "custom diagnostic wrapper" }

func (e customDiagnosticError) As(target any) bool {
	diagnostic, ok := target.(**Error)
	if !ok {
		return false
	}
	*diagnostic = e.diagnostic
	return true
}

func TestIsUnsupportedPreservesCustomAs(t *testing.T) {
	t.Parallel()

	diagnostic, ok := errors.AsType[*Error](New(CodeUnsupportedEntity, "unsupported entity", nil))
	if !ok {
		t.Fatal("New() did not return a diagnostic")
	}
	if !IsUnsupported(customDiagnosticError{diagnostic: diagnostic}) {
		t.Fatal("IsUnsupported(custom As wrapper) = false, want true")
	}
}

func TestIsConclusiveValidationTruthTable(t *testing.T) {
	t.Parallel()

	semantic := New(CodeValidationFacet, "invalid value", nil)
	semanticWithPlainCause := New(CodeValidationFacet, "invalid value", errors.New("lexical failure"))
	limit := New(CodeValidationLimit, "validation limit", nil)
	unsupported := New(CodeUnsupportedDTD, "DTD", nil)
	custom := customDiagnosticError{diagnostic: requireDiagnostic(t, semantic)}
	var typedNil *Errors
	var typedNilError error = typedNil
	empty := &Errors{}

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil},
		{name: "empty aggregate", err: empty},
		{name: "semantic", err: semantic, want: true},
		{name: "semantic with plain cause", err: semanticWithPlainCause, want: true},
		{name: "wrapped semantic", err: fmt.Errorf("document: %w", semantic), want: true},
		{name: "wrapped empty aggregate", err: fmt.Errorf("empty: %w", empty)},
		{name: "semantic and wrapped empty aggregate", err: errors.Join(semantic, fmt.Errorf("empty: %w", empty)), want: true},
		{name: "semantic with structured limit cause", err: New(CodeValidationFacet, "invalid value", limit)},
		{name: "semantic with joined plain causes", err: New(CodeValidationFacet, "invalid value", errors.Join(errors.New("first"), errors.New("second")))},
		{name: "semantic with joined semantic causes", err: New(CodeValidationFacet, "invalid value", errors.Join(semantic, semanticWithPlainCause)), want: true},
		{name: "semantic with wrapped empty aggregate cause", err: New(CodeValidationFacet, "invalid value", fmt.Errorf("empty: %w", empty)), want: true},
		{name: "semantic with empty and semantic aggregate cause", err: New(CodeValidationFacet, "invalid value", errors.Join(fmt.Errorf("empty: %w", empty), semantic)), want: true},
		{name: "semantic with joined absent causes", err: New(CodeValidationFacet, "invalid value", errors.Join(typedNilError, empty)), want: true},
		{name: "semantic with joined semantic and plain causes", err: New(CodeValidationFacet, "invalid value", errors.Join(semantic, errors.New("resource failure")))},
		{name: "semantic with joined semantic and limit causes", err: New(CodeValidationFacet, "invalid value", errors.Join(semantic, limit))},
		{name: "semantic with collected semantic causes", err: New(CodeValidationFacet, "invalid value", NewErrors(semantic, semanticWithPlainCause)), want: true},
		{name: "semantic with collected semantic and limit causes", err: New(CodeValidationFacet, "invalid value", NewErrors(semantic, limit))},
		{name: "semantic with nested aggregate causes", err: New(CodeValidationFacet, "invalid value", NewErrors(semantic, New(CodeValidationType, "invalid member", errors.Join(semantic, limit))))},
		{name: "two semantic branches", err: errors.Join(semantic, semanticWithPlainCause), want: true},
		{name: "semantic and plain branch", err: errors.Join(semantic, errors.New("resource failure"))},
		{name: "semantic and unsupported branch", err: errors.Join(semantic, unsupported)},
		{name: "wrapped joined semantic branches", err: fmt.Errorf("assessment: %w", errors.Join(semantic, semanticWithPlainCause)), want: true},
		{name: "custom As only", err: custom},
		{name: "custom As only beneath semantic", err: New(CodeValidationFacet, "invalid value", custom)},
		{name: "typed nil aggregate", err: typedNilError},
		{name: "semantic with typed nil aggregate", err: New(CodeValidationFacet, "invalid value", typedNilError), want: true},
		{name: "semantic element", err: New(CodeValidationElement, "invalid", nil), want: true},
		{name: "semantic attribute", err: New(CodeValidationAttribute, "invalid", nil), want: true},
		{name: "semantic text", err: New(CodeValidationText, "invalid", nil), want: true},
		{name: "semantic type", err: New(CodeValidationType, "invalid", nil), want: true},
		{name: "semantic content", err: New(CodeValidationContent, "invalid", nil), want: true},
		{name: "semantic nil", err: New(CodeValidationNil, "invalid", nil), want: true},
		{name: "semantic identity", err: New(CodeValidationIdentity, "invalid", nil), want: true},
		{name: "unknown", err: errors.New("unknown failure")},
		{name: "semantic collection", err: NewErrors(semantic, semanticWithPlainCause), want: true},
		{name: "semantic and limit collection", err: NewErrors(semantic, limit)},
		{name: "semantic root with nil cause", err: New(CodeValidationRoot, "missing root", nil), want: true},
		{name: "XML diagnostic", err: New(CodeValidationXML, "malformed XML", nil)},
		{name: "read diagnostic", err: New(CodeValidationRead, "read instance document", nil)},
		{name: "option diagnostic", err: New(CodeValidationOption, "invalid option", nil)},
		{name: "session diagnostic", err: New(CodeValidationSession, "session busy", nil)},
		{name: "limit diagnostic", err: limit},
		{name: "unsupported diagnostic", err: unsupported},
		{name: "internal diagnostic", err: InternalInvariant("broken invariant", nil)},
		{name: "schema diagnostic", err: New(CodeSchemaReference, "missing type", nil)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := IsConclusiveValidation(test.err); got != test.want {
				t.Fatalf("IsConclusiveValidation(%v) = %v, want %v", test.err, got, test.want)
			}
		})
	}
}

func TestIsUnsupportedReadsADiagnosticsOwnCategoryAndNotItsCause(t *testing.T) {
	t.Parallel()

	unsupported := New(CodeUnsupportedEntity, "unsupported entity", nil)
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"unsupported", unsupported, true},
		{"schema XML", New(CodeSchemaXML, "bad XML", nil), false},
		{"schema facet", New(CodeSchemaFacet, "bad facet", nil), false},
		{"validation", New(CodeValidationType, "bad type", nil), false},
		{"internal invariant", InternalInvariant("broken", nil), false},
		{"plain cause", New(CodeSchemaFacet, "bad facet", errors.New("plain")), false},
		{"wrapped unsupported", fmt.Errorf("outer: %w", unsupported), true},
		{"unsupported with schema cause", New(CodeUnsupportedDTD, "DTD", New(CodeSchemaFacet, "bad facet", nil)), true},
		{"wrapped schema XML with unsupported cause", fmt.Errorf("outer: %w", New(CodeSchemaXML, "bad XML", unsupported)), false},
		{"schema read with wrapped unsupported cause", New(CodeSchemaRead, "read schema", fmt.Errorf("upstream: %w", unsupported)), false},
		{"validation read with unsupported cause", New(CodeValidationRead, "read instance document", unsupported), false},
		{"internal invariant with unsupported cause", InternalInvariant("broken", unsupported), false},
		{"unlisted code spelled like an unsupported one", New("unsupported.unlisted", "unlisted", nil), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := IsUnsupported(test.err); got != test.want {
				t.Fatalf("IsUnsupported(%v) = %v, want %v", test.err, got, test.want)
			}
		})
	}
}
