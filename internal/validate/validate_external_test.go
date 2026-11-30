package validate_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func compileSchema(tb testing.TB, xsdText string) *schema.Schema {
	tb.Helper()
	return compileSources(tb, schema.Options{}, source.Bytes("schema.xsd", []byte(xsdText)))
}

func compileSources(tb testing.TB, opts schema.Options, sources ...source.Source) *schema.Schema {
	tb.Helper()
	rt, err := schema.Compile(opts, sources)
	if err != nil {
		tb.Fatalf("schema.Compile() error = %v", err)
	}
	return rt
}

func expectValidationCode(t *testing.T, err error, code xsderrors.Code) {
	t.Helper()
	x, ok := errors.AsType[*xsderrors.Error](err)
	if !ok {
		t.Fatalf("error %v is not *xsderrors.Error", err)
	}
	if x.Category() != xsderrors.CategoryValidation || x.Code() != code {
		t.Fatalf("error = (%s, %s), want (%s, %s): %v", x.Category(), x.Code(), xsderrors.CategoryValidation, code, err)
	}
}

func requireDiagnostic(t *testing.T, err error, code xsderrors.Code, mention string) {
	t.Helper()
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || diagnostic.Code() != code || !strings.Contains(diagnostic.Error(), mention) {
		t.Fatalf("error = %v, want %s mentioning %q", err, code, mention)
	}
}
