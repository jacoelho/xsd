package xsd_test

import (
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestPublicTypesRemainRootDefined(t *testing.T) {
	tests := []reflect.Type{
		reflect.TypeFor[xsd.Engine](),
		reflect.TypeFor[xsd.Session](),
		reflect.TypeFor[xsd.CompileOptions](),
		reflect.TypeFor[xsd.ValidateOptions](),
		reflect.TypeFor[xsd.SchemaSource](),
		reflect.TypeFor[xsd.ResolverFunc](),
	}
	for _, typ := range tests {
		if got := typ.PkgPath(); got != "github.com/jacoelho/xsd" {
			t.Fatalf("%s PkgPath = %q, want github.com/jacoelho/xsd", typ, got)
		}
	}
}

func TestUncreatedValidationReceiversReportCallerMisuse(t *testing.T) {
	var zeroEngine xsd.Engine
	var zeroSession xsd.Session
	var nilEngine *xsd.Engine
	var nilSession *xsd.Session
	tests := []struct {
		name     string
		validate func(io.Reader) error
	}{
		{name: "zero engine", validate: zeroEngine.Validate},
		{name: "nil engine", validate: nilEngine.Validate},
		{name: "zero session", validate: zeroSession.Validate},
		{name: "nil session", validate: nilSession.Validate},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			read := false
			err := test.validate(readerFunc(func([]byte) (int, error) {
				read = true
				return 0, io.EOF
			}))
			expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationSession)
			assertPublicErrorTree(t, err)
			if xsderrors.IsConclusiveValidation(err) {
				t.Fatalf("receiver misuse %v is a conclusive validation result", err)
			}
			if read {
				t.Fatal("receiver misuse read the document")
			}
		})
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestPublicAggregateErrorsDoNotExposeInternalDiagnostics(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="a" type="xs:int"/>
        <xs:element name="b" type="xs:int"/>
      </xs:sequence>
      <xs:attribute name="req" type="xs:string" use="required"/>
    </xs:complexType>
  </xs:element>
</xs:schema>`)))

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	err = engine.Validate(strings.NewReader(`<root><a>x</a><b>y</b></root>`))
	errs, ok := errors.AsType[*xsderrors.Errors](err)
	if !ok {
		t.Fatalf("Validate() error type = %T, want *xsderrors.Errors; err=%v", err, err)
	}
	if errs.Len() != 3 {
		t.Fatalf("xsderrors.Errors.Len() = %d, want 3; err=%v", errs.Len(), err)
	}
	assertPublicErrorTree(t, err)
	for i, child := range xsderrors.Flatten(errs) {
		if child == nil {
			t.Fatalf("xsderrors.Errors[%d] is nil", i)
		}
		assertPublicErrorTree(t, child)
	}
}

func TestAggregateErrorComparesByIdentity(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="n" type="xs:int" maxOccurs="unbounded"/>
      </xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	const document = `<root><n>x</n><n>y</n></root>`
	first := engine.Validate(strings.NewReader(document))
	if aggregate, ok := errors.AsType[*xsderrors.Errors](first); !ok || aggregate.Len() != 2 {
		t.Fatalf("Validate() = %T %v, want an aggregate of 2 diagnostics", first, first)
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
	second := engine.Validate(strings.NewReader(document))
	if first == second { //nolint:errorlint // Identity is the contract.
		t.Error("two validations returned the same aggregate")
	}
}

func assertPublicErrorTree(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("error is nil")
	}
	assertPublicErrorValue(t, err)
	if e, ok := errors.AsType[*xsderrors.Error](err); ok {
		if e.Cause() != nil {
			assertPublicErrorTree(t, e.Cause())
		}
	}
	if e, ok := errors.AsType[*xsderrors.Errors](err); ok {
		for _, child := range xsderrors.Flatten(e) {
			assertPublicErrorTree(t, child)
		}
	}
}

func assertPublicErrorValue(t *testing.T, err error) {
	t.Helper()
	typ := reflect.TypeOf(err)
	if typ == nil {
		t.Fatal("error type is nil")
	}
	if strings.Contains(typ.PkgPath(), "/internal/") {
		t.Fatalf("error type leaks internal package: %T", err)
	}
	if strings.Contains(err.Error(), "/internal/") {
		t.Fatalf("error string leaks internal package: %v", err)
	}
}
