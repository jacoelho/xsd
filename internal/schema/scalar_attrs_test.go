package schema

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestParseBooleanValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		value       string
		want        bool
		wantMessage string
	}{
		{name: "true literal", value: "\ttrue\n", want: true},
		{name: "one literal", value: "1", want: true},
		{name: "false literal", value: "\rfalse "},
		{name: "zero literal", value: "0"},
		{name: "invalid", value: "yes", wantMessage: "invalid boolean attribute \"mixed\""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseBooleanValue("mixed", tt.value)
			if tt.wantMessage != "" {
				expectInvalidAttributeMessage(t, err, tt.wantMessage)
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("parseBooleanValue(%q) = %v, %v, want %v", tt.value, got, err, tt.want)
			}
		})
	}
}

func TestAbsentBooleanAttributeTakesItsDefault(t *testing.T) {
	t.Parallel()

	if !(optionalBool{}).or(true) || (optionalBool{}).or(false) {
		t.Fatal("an absent attribute did not take its default")
	}
	if (optionalBool{Present: true}).or(true) || !(optionalBool{Value: true, Present: true}).or(false) {
		t.Fatal("a present attribute did not keep its value")
	}
}

func TestFormAttributesAreAdmittedAsQualifiedOrNot(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		admit       func(string) (optionalBool, error)
		value       string
		want        bool
		wantMessage string
	}{
		{name: "element qualified", admit: elementFormForTest, value: "qualified", want: true},
		{name: "element unqualified", admit: elementFormForTest, value: "unqualified"},
		{name: "attribute qualified", admit: attributeFormForTest, value: "qualified", want: true},
		{name: "invalid element", admit: elementFormForTest, value: "local", wantMessage: "invalid element form value \"local\""},
		{name: "invalid attribute", admit: attributeFormForTest, value: "local", wantMessage: "invalid attribute form \"local\""},
		{name: "form default qualified", admit: formDefaultForTest, value: "qualified", want: true},
		{name: "form default unqualified", admit: formDefaultForTest, value: "unqualified"},
		{name: "invalid form default", admit: formDefaultForTest, value: "local", wantMessage: "invalid \"elementFormDefault\" value \"local\""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := tt.admit(tt.value)
			if tt.wantMessage != "" {
				expectInvalidAttributeMessage(t, err, tt.wantMessage)
				return
			}
			if err != nil || got != (optionalBool{Value: tt.want, Present: true}) {
				t.Fatalf("admitted form %q = %+v, %v, want qualified %v", tt.value, got, err, tt.want)
			}
		})
	}
}

func elementFormForTest(value string) (optionalBool, error) {
	return admitForm("element", value)
}

func attributeFormForTest(value string) (optionalBool, error) {
	return admitForm("attribute", value)
}

func formDefaultForTest(value string) (optionalBool, error) {
	qualified, err := parseFormDefault("elementFormDefault", value)
	return optionalBool{Value: qualified, Present: true}, err
}

func TestSchemaDefaultsAreAdmittedAtTheRootTag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		attrs string
		want  schemaDefaults
	}{
		{name: "no default attributes"},
		{
			name:  "every default attribute",
			attrs: `targetNamespace="urn:test" blockDefault="#all" finalDefault="extension restriction" elementFormDefault="qualified" attributeFormDefault="unqualified"`,
			want: schemaDefaults{
				TargetNamespace:  "urn:test",
				BlockDefault:     derivationBlockDefaultMask,
				FinalDefault:     DerivationExtension | DerivationRestriction,
				ElementQualified: true,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			limits, err := NormalizeOptions(Options{})
			if err != nil {
				t.Fatal(err)
			}
			text := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" ` + tt.attrs + `/>`
			doc, err := parseSchemaDocument("schema.xsd", "schema.xsd", strings.NewReader(text), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
			if err != nil {
				t.Fatal(err)
			}
			if doc.defaults != tt.want {
				t.Fatalf("defaults = %+v, want %+v", doc.defaults, tt.want)
			}
		})
	}
}

func TestDocumentDefaultsRequireTypedSource(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		root *schemaNode
	}{
		{name: "missing root"},
		{name: "missing source", root: &schemaNode{}},
		{name: "wrong source", root: &schemaNode{semantic: schemaSemanticSource{kind: &schemaElementSource{}}}},
		{name: "nil document source", root: &schemaNode{semantic: schemaSemanticSource{kind: (*schemaDocumentSource)(nil)}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantMessage := "schema defaults require a parsed root"
			var wantPath string
			var wantLine, wantColumn int
			if tt.root != nil {
				wantMessage = "schema defaults require a typed document source"
				wantPath, wantLine, wantColumn = "defaults.xsd", 3, 5
				tt.root.doc = &schemaDocument{name: wantPath}
				tt.root.line, tt.root.column = wantLine, wantColumn
			}
			got, err := parseDocumentDefaultsNode(tt.root)
			issue, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || got != (schemaDefaults{}) {
				t.Fatalf("parseDocumentDefaultsNode() = %+v, %v, want zero defaults and invariant error", got, err)
			}
			if issue.Category() != xsderrors.CategoryInternal || issue.Code() != xsderrors.CodeInternalInvariant || issue.Message() != wantMessage {
				t.Fatalf("diagnostic = {%s %s %q}, want internal invariant %q", issue.Category(), issue.Code(), issue.Message(), wantMessage)
			}
			if issue.Path() != wantPath || issue.Line() != wantLine || issue.Column() != wantColumn {
				t.Fatalf("location = {%q %d %d}, want {%q %d %d}", issue.Path(), issue.Line(), issue.Column(), wantPath, wantLine, wantColumn)
			}
		})
	}
}

func expectInvalidAttributeMessage(t *testing.T, err error, message string) {
	t.Helper()
	diag, ok := errors.AsType[*xsderrors.Error](err)
	if !ok {
		t.Fatalf("error = %T %[1]v, want xsderrors.Error", err)
	}
	if diag.Category() != xsderrors.CategorySchemaCompile || diag.Code() != xsderrors.CodeSchemaInvalidAttribute || diag.Message() != message {
		t.Fatalf("diagnostic = (%s, %s, %q), want (%s, %s, %q)", diag.Category(), diag.Code(), diag.Message(), xsderrors.CategorySchemaCompile, xsderrors.CodeSchemaInvalidAttribute, message)
	}
}
