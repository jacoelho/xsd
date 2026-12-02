package tests_test

import (
	"errors"
	"fmt"
	"go/importer"
	"go/token"
	"maps"
	"slices"
	"testing"

	"github.com/jacoelho/xsd/internal/corpus"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestExpectedFailureRejectsInternalErrors(t *testing.T) {
	invariant := xsderrors.InternalInvariant("corrupted content model", nil)
	deep := invariant
	for range 300 {
		deep = fmt.Errorf("context: %w", deep)
	}
	for _, phase := range []struct {
		name      string
		semantic  error
		code      xsderrors.Code
		withCause error
		causeCode xsderrors.Code
	}{
		{
			name:      "compile",
			semantic:  xsderrors.Schema(xsderrors.CodeSchemaContentModel, "invalid model", nil),
			code:      xsderrors.CodeSchemaContentModel,
			withCause: xsderrors.Schema(xsderrors.CodeSchemaXML, "schema error", invariant),
			causeCode: xsderrors.CodeSchemaXML,
		},
		{
			name:      "validation",
			semantic:  xsderrors.Validation(xsderrors.CodeValidationContent, "invalid content", nil),
			code:      xsderrors.CodeValidationContent,
			withCause: xsderrors.Validation(xsderrors.CodeValidationContent, "content error", invariant),
			causeCode: xsderrors.CodeValidationContent,
		},
	} {
		t.Run(phase.name, func(t *testing.T) {
			for _, failure := range []struct {
				name string
				err  error
				code xsderrors.Code
			}{
				{"internal", invariant, xsderrors.CodeInternalInvariant},
				{"wrapped", fmt.Errorf("context: %w", invariant), xsderrors.CodeInternalInvariant},
				{"deeply wrapped", deep, xsderrors.CodeInternalInvariant},
				{"structured cause", phase.withCause, phase.causeCode},
				{"diagnostic aggregate", xsderrors.NewErrors(phase.semantic, invariant), phase.code},
				{"joined errors", errors.Join(phase.semantic, invariant), phase.code},
				{"unsupported cause", xsderrors.Unsupported(xsderrors.CodeUnsupportedEntity, "unsupported entity", invariant), xsderrors.CodeUnsupportedEntity},
				{"unsupported sibling", errors.Join(xsderrors.Unsupported(xsderrors.CodeUnsupportedEntity, "unsupported entity", nil), invariant), xsderrors.CodeUnsupportedEntity},
			} {
				t.Run(failure.name, func(t *testing.T) {
					for _, code := range []string{"", string(failure.code)} {
						if err := checkExpectedFailure(failure.err, code); !errors.Is(err, invariant) {
							t.Errorf("checkExpectedFailure(%v, %q) = %v, want internal failure", failure.err, code, err)
						}
					}
				})
			}
		})
	}
}

func TestExpectedFailurePreservesCorpusOutcomes(t *testing.T) {
	for _, outcome := range []struct {
		name string
		err  error
		code xsderrors.Code
	}{
		{"invalid schema", xsderrors.Schema(xsderrors.CodeSchemaContentModel, "invalid model", nil), xsderrors.CodeSchemaContentModel},
		{"invalid instance", xsderrors.Validation(xsderrors.CodeValidationContent, "invalid content", nil), xsderrors.CodeValidationContent},
		{"malformed schema", xsderrors.Schema(xsderrors.CodeSchemaXML, "malformed schema", errors.New("unexpected end")), xsderrors.CodeSchemaXML},
		{"malformed XML", xsderrors.Validation(xsderrors.CodeValidationXML, "malformed XML", errors.New("unexpected end")), xsderrors.CodeValidationXML},
		{"unsupported", xsderrors.Unsupported(xsderrors.CodeUnsupportedEntity, "unsupported entity", nil), xsderrors.CodeUnsupportedEntity},
	} {
		t.Run(outcome.name, func(t *testing.T) {
			for _, code := range []string{"", string(outcome.code)} {
				if err := checkExpectedFailure(outcome.err, code); err != nil {
					t.Errorf("checkExpectedFailure(%v, %q) = %v", outcome.err, code, err)
				}
			}
			if err := checkExpectedFailure(outcome.err, "different.code"); err == nil {
				t.Error("checkExpectedFailure() accepted a mismatched expected error code")
			}
		})
	}
	if err := checkExpectedFailure(nil, ""); err == nil {
		t.Error("checkExpectedFailure() accepted successful assessment")
	}
}

func TestExpectedFailureAcceptsAnInconclusiveCodeOnlyAsItsDeclaredErrorCode(t *testing.T) {
	for _, failure := range []struct {
		name string
		err  error
		code xsderrors.Code
	}{
		{"schema limit", xsderrors.Schema(xsderrors.CodeSchemaLimit, "schema limit", nil), xsderrors.CodeSchemaLimit},
		{"validation limit", xsderrors.Validation(xsderrors.CodeValidationLimit, "validation limit", nil), xsderrors.CodeValidationLimit},
		{"wrapped limit", fmt.Errorf("compile: %w", xsderrors.Schema(xsderrors.CodeSchemaLimit, "schema limit", nil)), xsderrors.CodeSchemaLimit},
		{"read failure", xsderrors.Validation(xsderrors.CodeValidationRead, "read failed", errors.New("disk")), xsderrors.CodeValidationRead},
		{"option error", xsderrors.Validation(xsderrors.CodeValidationOption, "bad option", nil), xsderrors.CodeValidationOption},
		{"session misuse", xsderrors.Validation(xsderrors.CodeValidationSession, "session reused", nil), xsderrors.CodeValidationSession},
		{"schema read failure at a reference", xsderrors.WithLocation("a.xsd", 1, 56, xsderrors.Schema(xsderrors.CodeSchemaRead, "read schema", errors.New("is a directory"))), xsderrors.CodeSchemaRead},
		{"no schema source", xsderrors.Schema(xsderrors.CodeSchemaNoSources, "at least one schema source is required", nil), xsderrors.CodeSchemaNoSources},
	} {
		t.Run(failure.name, func(t *testing.T) {
			if err := checkExpectedFailure(failure.err, string(failure.code)); err != nil {
				t.Errorf("checkExpectedFailure(%v, %q) = %v, want nil", failure.err, failure.code, err)
			}
			if err := checkExpectedFailure(failure.err, ""); err == nil {
				t.Errorf("checkExpectedFailure(%v, \"\") accepted a code no errorCode declares", failure.err)
			}
			if err := checkExpectedFailure(failure.err, string(xsderrors.CodeSchemaContentModel)); err == nil {
				t.Errorf("checkExpectedFailure(%v, %q) accepted the failure as another code", failure.err, xsderrors.CodeSchemaContentModel)
			}
		})
	}
}

func TestUpstreamInconclusivePinsNameEveryUncorrectedW3CPhase(t *testing.T) {
	correction := map[string]corpus.Provenance{corpus.SourceW3C: {Expected: corpus.ExpectedValid, Reason: "resource limit"}}
	m := corpus.Inventory{Cases: []corpus.Case{
		{ID: "w3c/s/pinned", ExpectedSource: corpus.SourceW3C, Schema: &corpus.Schema{Expected: corpus.ExpectedInvalid, ErrorCode: string(xsderrors.CodeSchemaLimit)}},
		{ID: "w3c/s/corrected", ExpectedSource: corpus.SourceW3C, Schema: &corpus.Schema{Expected: corpus.ExpectedInvalid, ErrorCode: string(xsderrors.CodeSchemaLimit), Oracle: correction}},
		{ID: "w3c/s/conclusive", ExpectedSource: corpus.SourceW3C, Schema: &corpus.Schema{Expected: corpus.ExpectedInvalid, ErrorCode: string(xsderrors.CodeSchemaOccurrence)}},
		{ID: "w3c/s/instances", ExpectedSource: corpus.SourceW3C, Schema: &corpus.Schema{Expected: corpus.ExpectedValid}, Instances: []corpus.Instance{
			{TestName: "limit", Expected: corpus.ExpectedInvalid, ErrorCode: string(xsderrors.CodeValidationLimit)},
			{TestName: "malformed", Expected: corpus.ExpectedInvalid, ErrorCode: string(xsderrors.CodeValidationXML)},
		}},
		{ID: "project/limit", ExpectedSource: corpus.SourceProject, Schema: &corpus.Schema{Expected: corpus.ExpectedInvalid, ErrorCode: string(xsderrors.CodeSchemaLimit)}},
	}}
	want := []string{
		"case w3c/s/pinned phase schema declares errorCode schema.limit, which is inconclusive, and keeps its W3C expectation",
		"case w3c/s/instances phase limit declares errorCode validation.limit, which is inconclusive, and keeps its W3C expectation",
	}
	if got := upstreamInconclusivePins(m); !slices.Equal(got, want) {
		t.Errorf("upstreamInconclusivePins() = %q, want %q", got, want)
	}
}

func TestInconclusiveCodesAreNoEvidenceOfInvalidity(t *testing.T) {
	t.Parallel()
	want := map[xsderrors.Code]bool{
		xsderrors.CodeSchemaLimit:       true,
		xsderrors.CodeSchemaRead:        true,
		xsderrors.CodeSchemaNoSources:   true,
		xsderrors.CodeValidationLimit:   true,
		xsderrors.CodeValidationRead:    true,
		xsderrors.CodeValidationOption:  true,
		xsderrors.CodeValidationSession: true,

		xsderrors.CodeSchemaXML:              false,
		xsderrors.CodeSchemaRoot:             false,
		xsderrors.CodeSchemaDuplicate:        false,
		xsderrors.CodeSchemaReference:        false,
		xsderrors.CodeSchemaFacet:            false,
		xsderrors.CodeSchemaOccurrence:       false,
		xsderrors.CodeSchemaContentModel:     false,
		xsderrors.CodeSchemaInvalidAttribute: false,
		xsderrors.CodeSchemaIdentity:         false,
		xsderrors.CodeUnsupportedDTD:         false,
		xsderrors.CodeUnsupportedExternal:    false,
		xsderrors.CodeUnsupportedEntity:      false,
		xsderrors.CodeUnsupportedNonUTF8:     false,
		xsderrors.CodeUnsupportedRedefine:    false,
		xsderrors.CodeUnsupportedXMLVersion:  false,
		xsderrors.CodeUnsupportedXSD11:       false,
		xsderrors.CodeValidationXML:          false,
		xsderrors.CodeValidationRoot:         false,
		xsderrors.CodeValidationElement:      false,
		xsderrors.CodeValidationAttribute:    false,
		xsderrors.CodeValidationText:         false,
		xsderrors.CodeValidationType:         false,
		xsderrors.CodeValidationFacet:        false,
		xsderrors.CodeValidationContent:      false,
		xsderrors.CodeValidationNil:          false,
		xsderrors.CodeValidationIdentity:     false,
		xsderrors.CodeInternalInvariant:      false,
	}
	for code, want := range want {
		if got := inconclusive(code); got != want {
			t.Errorf("inconclusive(%s) = %t, want %t", code, got, want)
		}
	}

	catalog, err := importer.ForCompiler(token.NewFileSet(), "source", nil).Import(module + "/xsderrors")
	if err != nil {
		t.Fatalf("import xsderrors: %v", err)
	}
	declared := diagnosticCodes(catalog)
	if len(declared) == 0 {
		t.Fatal("xsderrors declares no Code constant")
	}
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		if _, ok := want[declared[name]]; !ok {
			t.Errorf("xsderrors.%s (%s) has no row stating whether it is evidence of invalidity", name, declared[name])
		}
	}
}

func TestDiagnosticLocationsRejectUnlocatedDiagnostics(t *testing.T) {
	located := func(err error) error { return xsderrors.WithLocation("a.xsd", 3, 7, err) }
	compileDiagnostic := xsderrors.Schema(xsderrors.CodeSchemaContentModel, "UPA violation", nil)
	parseDiagnostic := xsderrors.Schema(xsderrors.CodeSchemaXML, "invalid schema XML", nil)
	unsupported := xsderrors.Unsupported(xsderrors.CodeUnsupportedDTD, "", nil)
	validation := xsderrors.Validation(xsderrors.CodeValidationContent, "invalid content", nil)
	for _, test := range []struct {
		name       string
		err        error
		categories []xsderrors.Category
		wantErr    bool
	}{
		{"compile success", nil, compileLocatedCategories, false},
		{"located compile", located(compileDiagnostic), compileLocatedCategories, false},
		{"located parse", located(parseDiagnostic), compileLocatedCategories, false},
		{"located unsupported", located(unsupported), compileLocatedCategories, false},
		{"unlocated compile", compileDiagnostic, compileLocatedCategories, true},
		{"unlocated parse", parseDiagnostic, compileLocatedCategories, true},
		{"unlocated unsupported at compile", unsupported, compileLocatedCategories, true},
		{"path without line", xsderrors.WithLocation("a.xsd", 0, 0, compileDiagnostic), compileLocatedCategories, true},
		{"line without path", xsderrors.WithLocation("", 3, 7, compileDiagnostic), compileLocatedCategories, true},
		{"unlocated branch of an aggregate", xsderrors.NewErrors(located(compileDiagnostic), compileDiagnostic), compileLocatedCategories, true},
		{"unlocated wrapped", fmt.Errorf("context: %w", compileDiagnostic), compileLocatedCategories, true},
		{"internal is not a document diagnostic", xsderrors.InternalInvariant("corrupted", nil), compileLocatedCategories, false},
		{"located validation", located(validation), instanceLocatedCategories, false},
		{"unlocated validation", validation, instanceLocatedCategories, true},
		{"unlocated unsupported at validation", unsupported, instanceLocatedCategories, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := checkDiagnosticLocations(test.err, test.categories)
			if (err != nil) != test.wantErr {
				t.Fatalf("checkDiagnosticLocations(%v) = %v, want error %t", test.err, err, test.wantErr)
			}
		})
	}
}
