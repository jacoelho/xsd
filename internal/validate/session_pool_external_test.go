package validate_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestSessionPoolValidateAllocatesNothingOnReuse(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="child" minOccurs="0"/>
      </xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`))
	const document = `<root/>`
	if err := pool.Validate(strings.NewReader(document), validate.Options{}); err != nil {
		t.Fatal(err)
	}
	reader := strings.NewReader(document)
	allocs := testing.AllocsPerRun(100, func() {
		reader.Reset(document)
		if err := pool.Validate(reader, validate.Options{}); err != nil {
			t.Fatalf("reused validation: %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("automatic validation allocations = %.0f, want 0", allocs)
	}
}

const identityLimitSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="group" maxOccurs="unbounded">
          <xs:complexType>
            <xs:sequence>
              <xs:element name="item" maxOccurs="unbounded">
                <xs:complexType><xs:attribute name="id" type="xs:string"/></xs:complexType>
              </xs:element>
            </xs:sequence>
          </xs:complexType>
          <xs:unique name="perGroup"><xs:selector xpath="item"/><xs:field xpath="@id"/></xs:unique>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
    <xs:unique name="all"><xs:selector xpath="group/item"/><xs:field xpath="@id"/></xs:unique>
  </xs:element>
</xs:schema>`

// The document holds two simultaneously active identity scopes (root and one
// group) and three stored entries, each with a non-empty key.
const identityLimitDocument = `<root><group><item id="aa"/><item id="bb"/></group><group><item id="cc"/></group></root>`

var identityLimitCases = []struct {
	name    string
	opts    validate.Options
	message string
}{
	{name: "scopes", opts: validate.Options{MaxIdentityScopes: 1}, message: "MaxIdentityScopes=1"},
	{name: "entries", opts: validate.Options{MaxIdentityEntries: 2}, message: "MaxIdentityEntries=2"},
	{name: "tuple bytes", opts: validate.Options{MaxIdentityTupleBytes: 1}, message: "MaxIdentityTupleBytes=1"},
}

func requireIdentityLimit(t *testing.T, err error, message string) {
	t.Helper()
	xerr, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || xerr.Code() != xsderrors.CodeValidationLimit || !strings.Contains(xerr.Error(), message) {
		t.Fatalf("error = %v, want %s naming %s", err, xsderrors.CodeValidationLimit, message)
	}
}

func TestSessionPoolValidateAppliesEachCallsIdentityLimits(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, identityLimitSchema))
	validateDocument := func(opts validate.Options) error {
		return pool.Validate(strings.NewReader(identityLimitDocument), opts)
	}
	if err := validateDocument(validate.Options{}); err != nil {
		t.Fatalf("default limits: %v", err)
	}
	// Alternate limits on one pool so a reused session must replace every
	// identity limit the previous call configured.
	for _, round := range []string{"first", "second"} {
		for _, tc := range identityLimitCases {
			requireIdentityLimit(t, validateDocument(tc.opts), tc.message)
			if err := validateDocument(validate.Options{}); err != nil {
				t.Fatalf("%s round: default limits after %s limit: %v", round, tc.name, err)
			}
		}
	}
}

func TestSessionPoolNewSessionAppliesIdentityLimits(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, identityLimitSchema))
	for _, tc := range identityLimitCases {
		t.Run(tc.name, func(t *testing.T) {
			session, err := pool.NewSession(tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			requireIdentityLimit(t, session.Validate(strings.NewReader(identityLimitDocument)), tc.message)
		})
	}
}

func TestSessionPoolReusesASessionStoppedWithASelectionPending(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="row" maxOccurs="unbounded">
        <xs:complexType><xs:attribute name="a" type="xs:string"/><xs:attribute name="id" type="xs:string"/></xs:complexType>
      </xs:element>
    </xs:sequence></xs:complexType>
    <xs:key name="aKey"><xs:selector xpath="row"/><xs:field xpath="@a"/></xs:key>
    <xs:key name="idKey"><xs:selector xpath="row"/><xs:field xpath="@id"/></xs:key>
  </xs:element>
</xs:schema>`))
	const (
		valid = `<root><row a="1" id="x"/><row a="2" id="y"/></root>`
		// The second row lacks the field of aKey and repeats that of idKey.
		invalid  = `<root><row a="1" id="x"/><row id="x"/></root>`
		missing  = `identity constraint "aKey", field 1: a key requires a value`
		repeated = `duplicate value for identity constraint "idKey"`
	)
	err := pool.Validate(strings.NewReader(invalid), validate.Options{})
	if !errorTreeContains(err, missing) || !errorTreeContains(err, repeated) {
		t.Fatalf("Validate(invalid) error = %v, want both identity failures", err)
	}
	for round := range 3 {
		err := pool.Validate(strings.NewReader(invalid), validate.Options{MaxErrors: 1})
		if !errorTreeContains(err, missing) || errorTreeContains(err, repeated) {
			t.Fatalf("round %d: Validate(invalid, MaxErrors: 1) error = %v, want only the missing key", round, err)
		}
		if err := pool.Validate(strings.NewReader(valid), validate.Options{MaxErrors: 1}); err != nil {
			t.Fatalf("round %d: Validate(valid) after a stop error = %v", round, err)
		}
	}
}
