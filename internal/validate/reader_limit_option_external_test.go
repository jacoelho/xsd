package validate_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestInstanceReaderLimitsNameOptions(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	tests := []struct {
		name    string
		opts    validate.Options
		valid   string
		invalid string
		option  string
	}{
		{name: "depth", opts: validate.Options{MaxInstanceDepth: 2}, valid: `<r><a/></r>`, invalid: `<r><a><b/></a></r>`, option: "MaxInstanceDepth=2"},
		{name: "attributes", opts: validate.Options{MaxInstanceAttributes: 1}, valid: `<r a="1"/>`, invalid: `<r a="1" b="2"/>`, option: "MaxInstanceAttributes=1"},
		{name: "token", opts: validate.Options{MaxInstanceTokenBytes: 4}, valid: `<r>xxxx</r>`, invalid: `<r>xxxxx</r>`, option: "MaxInstanceTokenBytes=4"},
		{name: "input", opts: validate.Options{MaxInstanceBytes: 11}, valid: `<r>xxxx</r>`, invalid: `<r>xxxxx</r>`, option: "MaxInstanceBytes=11"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session, err := pool.NewSession(tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			if validErr := session.Validate(strings.NewReader(tt.valid)); validErr != nil {
				t.Fatalf("at-limit document: %v", validErr)
			}
			err = session.Validate(strings.NewReader(tt.invalid))
			expectValidationCode(t, err, xsderrors.CodeValidationLimit)
			if !strings.Contains(err.Error(), tt.option) {
				t.Fatalf("error %q does not name %s", err, tt.option)
			}
		})
	}
}

// Every site that maps a reader limit failure reports '<option>=<n> exceeded'.
func TestInstanceReaderLimitMappingSites(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, validationReaderTestSchema))
	tests := []struct {
		name   string
		opts   validate.Options
		doc    string
		option string
	}{
		{"reset", validate.Options{MaxInstanceBytes: 1}, `<r/>`, "MaxInstanceBytes=1 exceeded"},
		{"token loop", validate.Options{MaxInstanceTokenBytes: 3}, `<r>xxxx</r>`, "MaxInstanceTokenBytes=3 exceeded"},
		{"start preparation", validate.Options{MaxInstanceDepth: 1}, `<r><a/></r>`, "MaxInstanceDepth=1 exceeded"},
		{"parse error after start", validate.Options{MaxInstanceAttributes: 1}, `<r a="1" b="2"/>`, "MaxInstanceAttributes=1 exceeded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session, sessErr := pool.NewSession(tt.opts)
			if sessErr != nil {
				t.Fatal(sessErr)
			}
			valErr := session.Validate(strings.NewReader(tt.doc))
			expectValidationCode(t, valErr, xsderrors.CodeValidationLimit)
			if !strings.Contains(valErr.Error(), tt.option) {
				t.Fatalf("error %q does not contain %q", valErr, tt.option)
			}
		})
	}
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = session.Validate(strings.NewReader(`<r a="1" a="2"/>`))
	expectValidationCode(t, err, xsderrors.CodeValidationXML)
	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Line() == 0 {
		t.Fatalf("duplicate attribute error has no position: %v", err)
	}
}

func TestValidateOptionsMaxInstanceTokenBytes(t *testing.T) {
	t.Parallel()

	pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r" type="xs:anyType"/></xs:schema>`))
	input := `<r a="12" b="34"/>`
	tests := []struct {
		name     string
		limit    int64
		validate func(*validate.SessionPool, string, validate.Options) error
		wantErr  bool
	}{
		{
			name:  "pool exact limit",
			limit: 7,
			validate: func(pool *validate.SessionPool, input string, opts validate.Options) error {
				return pool.Validate(strings.NewReader(input), opts)
			},
		},
		{
			name:  "pool over limit",
			limit: 6,
			validate: func(pool *validate.SessionPool, input string, opts validate.Options) error {
				return pool.Validate(strings.NewReader(input), opts)
			},
			wantErr: true,
		},
		{
			name:  "session exact limit",
			limit: 7,
			validate: func(pool *validate.SessionPool, input string, opts validate.Options) error {
				session, err := pool.NewSession(opts)
				if err != nil {
					return err
				}
				return session.Validate(strings.NewReader(input))
			},
		},
		{
			name:  "session over limit",
			limit: 6,
			validate: func(pool *validate.SessionPool, input string, opts validate.Options) error {
				session, err := pool.NewSession(opts)
				if err != nil {
					return err
				}
				return session.Validate(strings.NewReader(input))
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.validate(pool, input, validate.Options{MaxInstanceTokenBytes: tt.limit})
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeValidationLimit {
				t.Fatalf("Validate() error = %v, want validation limit", err)
			}
		})
	}
}
