package xsderrors

import "testing"

func TestCodeCategoryIsTheCatalogCategory(t *testing.T) {
	t.Parallel()

	for code, want := range catalogCategories {
		if got := code.Category(); got != want {
			t.Errorf("Code(%q).Category() = %q, want %q", code, got, want)
		}
	}
	for _, code := range []Code{"", "unknown.code", "validation", "validation.unlisted", "Validation.XML"} {
		if got := code.Category(); got != "" {
			t.Errorf("Code(%q).Category() = %q, want no category", code, got)
		}
	}
}

func TestEveryCatalogCodeBuildsADiagnosticOfItsCategory(t *testing.T) {
	t.Parallel()

	for code, category := range catalogCategories {
		diagnostic := requireDiagnostic(t, New(code, "what failed", nil))
		if diagnostic.Code() != code || diagnostic.Category() != category || diagnostic.Message() != "what failed" {
			t.Errorf("New(%q) = %s/%s %q, want %s/%s %q", code,
				diagnostic.Category(), diagnostic.Code(), diagnostic.Message(), category, code, "what failed")
		}
	}
}

var catalogCategories = map[Code]Category{
	"schema.read":                 CategorySchema,
	"schema.xml":                  CategorySchema,
	"schema.root":                 CategorySchema,
	"schema.duplicate":            CategorySchema,
	"schema.reference":            CategorySchema,
	"schema.facet":                CategorySchema,
	"schema.occurrence":           CategorySchema,
	"schema.content_model":        CategorySchema,
	"schema.no_sources":           CategorySchema,
	"schema.invalid_attribute":    CategorySchema,
	"schema.identity":             CategorySchema,
	"schema.limit":                CategorySchema,
	"schema.option":               CategorySchema,
	"unsupported.dtd":             CategoryUnsupported,
	"unsupported.external_entity": CategoryUnsupported,
	"unsupported.entity":          CategoryUnsupported,
	"unsupported.non_utf8":        CategoryUnsupported,
	"unsupported.xs_redefine":     CategoryUnsupported,
	"unsupported.xml_version":     CategoryUnsupported,
	"unsupported.xsd_1_1":         CategoryUnsupported,
	"validation.xml":              CategoryValidation,
	"validation.read":             CategoryValidation,
	"validation.root":             CategoryValidation,
	"validation.element":          CategoryValidation,
	"validation.attribute":        CategoryValidation,
	"validation.text":             CategoryValidation,
	"validation.type":             CategoryValidation,
	"validation.facet":            CategoryValidation,
	"validation.content":          CategoryValidation,
	"validation.nil":              CategoryValidation,
	"validation.identity":         CategoryValidation,
	"validation.option":           CategoryValidation,
	"validation.session":          CategoryValidation,
	"validation.limit":            CategoryValidation,
	"internal.invariant":          CategoryInternal,
}
