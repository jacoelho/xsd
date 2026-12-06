package validate_test

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

const valueWorkStringSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:string"/>
</xs:schema>`

func TestInstanceValueWorkIsIndependentOfSchemaCompilationLimits(t *testing.T) {
	text := strings.Repeat("x", 20_000)
	instance := "<root>" + text + "</root>"
	compile := func(opts schema.Options) *validate.SessionPool {
		t.Helper()
		pool := validate.NewSessionPool(compileSources(t, opts, source.Bytes("schema.xsd", []byte(valueWorkStringSchema))))
		return pool
	}

	low := compile(schema.Options{
		MaxSchemaTokenBytes:        256,
		MaxSchemaInstantiatedNodes: 2,
	})
	high := compile(schema.Options{
		MaxSchemaTokenBytes:        1 << 20,
		MaxSchemaInstantiatedNodes: 128,
	})
	validateDocument := func(pool *validate.SessionPool, work uint64) {
		t.Helper()
		err := pool.Validate(strings.NewReader(instance), validate.Options{
			MaxInstanceTextBytes:  30_000,
			MaxInstanceTokenBytes: 30_000,
			MaxInstanceValueWork:  work,
		})
		if err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
	}
	for _, work := range []struct {
		name  string
		value uint64
	}{
		{name: "default", value: 0},
		{name: "explicit", value: 100_000},
	} {
		t.Run(work.name, func(t *testing.T) {
			validateDocument(low, work.value)
			validateDocument(high, work.value)
		})
	}
}

func TestInstanceValueWorkRemainsIndependentAcrossValueShapes(t *testing.T) {
	text := strings.Repeat("x", 20_000)
	listText := strings.Repeat("x ", 9_999) + "x"
	tests := []struct {
		name     string
		schema   string
		instance string
	}{
		{
			name: "projected attribute",
			schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType>
    <xs:attribute name="value" type="xs:string" use="required"/>
  </xs:complexType>
    <xs:unique name="valueKey"><xs:selector xpath="."/><xs:field xpath="@value"/></xs:unique>
  </xs:element>
</xs:schema>`,
			instance: `<root value="` + text + `"/>`,
		},
		{
			name: "restricted string",
			schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="restricted"><xs:restriction base="xs:string"><xs:minLength value="1"/></xs:restriction></xs:simpleType>
  <xs:element name="root" type="restricted"/>
</xs:schema>`,
			instance: `<root>` + text + `</root>`,
		},
		{
			name: "list",
			schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="items"><xs:list itemType="xs:string"/></xs:simpleType>
  <xs:element name="root" type="items"/>
</xs:schema>`,
			instance: `<root>` + listText + `</root>`,
		},
		{
			name: "late union",
			schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="late"><xs:union memberTypes="xs:int xs:string"/></xs:simpleType>
  <xs:element name="root" type="late"/>
</xs:schema>`,
			instance: `<root>` + text + `</root>`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, schemaLimit := range []struct {
				name string
				opts schema.Options
			}{
				{name: "low", opts: schema.Options{MaxSchemaTokenBytes: 256, MaxSchemaInstantiatedNodes: 32}},
				{name: "high", opts: schema.Options{MaxSchemaTokenBytes: 1 << 20, MaxSchemaInstantiatedNodes: 128}},
			} {
				t.Run(schemaLimit.name, func(t *testing.T) {
					pool := validate.NewSessionPool(compileSources(t, schemaLimit.opts, source.Bytes("schema.xsd", []byte(test.schema))))
					if err := pool.Validate(strings.NewReader(test.instance), validate.Options{
						MaxIdentityTupleBytes: 30_000,
						MaxInstanceTextBytes:  30_000,
						MaxInstanceTokenBytes: 30_000,
						MaxInstanceValueWork:  100_000,
					}); err != nil {
						t.Fatalf("Validate() error = %v", err)
					}
				})
			}
		})
	}
}

func TestInstanceValueWorkScalarBoundaryAndSessionReuse(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, valueWorkStringSchema))
	for _, test := range []struct {
		name  string
		limit uint64
		want  xsderrors.Code
	}{
		{name: "below charge", limit: 1, want: xsderrors.CodeValidationLimit},
		{name: "at charge", limit: 2},
		{name: "above charge", limit: 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			validationErr := pool.Validate(strings.NewReader(`<root>x</root>`), validate.Options{
				MaxInstanceValueWork: test.limit,
			})
			if test.want == "" {
				if validationErr != nil {
					t.Fatalf("Validate() error = %v", validationErr)
				}
				return
			}
			expectValidationCode(t, validationErr, test.want)
		})
	}

	session, err := pool.NewSession(validate.Options{MaxInstanceValueWork: 1})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	expectValidationCode(t, session.Validate(strings.NewReader(`<root>x</root>`)), xsderrors.CodeValidationLimit)
	if err := session.Validate(strings.NewReader(`<root/>`)); err != nil {
		t.Fatalf("reused Session.Validate() error = %v", err)
	}

	if err := pool.Validate(strings.NewReader(`<root>x</root>`), validate.Options{
		MaxInstanceValueWork: uint64(math.MaxInt64) + 1,
	}); err != nil {
		t.Fatalf("MaxInstanceValueWork above MaxInt64 error = %v", err)
	}
}

func TestInstanceValueWorkChargesAListAndEachItemOneVisit(t *testing.T) {
	for _, itemType := range []string{"xs:int", "xs:anyURI", "xs:string"} {
		schemaText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="items"><xs:list itemType="` + itemType + `"/></xs:simpleType>
  <xs:element name="root"><xs:complexType><xs:simpleContent><xs:extension base="items">
    <xs:attribute name="a" type="items"/>
  </xs:extension></xs:simpleContent></xs:complexType></xs:element>
</xs:schema>`
		pool := validate.NewSessionPool(compileSchema(t, schemaText))
		const charge = uint64(len("1 2") + 1 + 2*(len("1")+1))
		for _, instance := range []struct{ name, text string }{
			{name: "element", text: `<root>1 2</root>`},
			{name: "attribute", text: `<root a="1 2"/>`},
		} {
			t.Run(itemType+"/"+instance.name, func(t *testing.T) {
				if err := pool.Validate(strings.NewReader(instance.text), validate.Options{MaxInstanceValueWork: charge}); err != nil {
					t.Fatalf("Validate() at charge error = %v", err)
				}
				expectValidationCode(t, pool.Validate(strings.NewReader(instance.text), validate.Options{MaxInstanceValueWork: charge - 1}), xsderrors.CodeValidationLimit)
			})
		}
	}
}

const valueWorkUnionListSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="item">
    <xs:union memberTypes="xs:int xs:string"/>
  </xs:simpleType>
  <xs:simpleType name="items"><xs:list itemType="item"/></xs:simpleType>
  <xs:element name="root" type="items"/>
</xs:schema>`

func TestInstanceValueWorkIsSharedByNestedListUnionEvaluation(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, valueWorkUnionListSchema))
	instance := strings.NewReader(`<root>late</root>`)
	expectValidationCode(t, pool.Validate(instance, validate.Options{
		MaxInstanceValueWork: 9,
	}), xsderrors.CodeValidationLimit)

	if err := pool.Validate(strings.NewReader(`<root>late</root>`), validate.Options{
		MaxInstanceValueWork: 64,
	}); err != nil {
		t.Fatalf("sufficient nested evaluation budget error = %v", err)
	}
}

const valueWorkAttributeSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType>
    <xs:attribute name="value" type="xs:string" use="required"/>
  </xs:complexType>
    <xs:unique name="valueKey"><xs:selector xpath="."/><xs:field xpath="@value"/></xs:unique>
  </xs:element>
</xs:schema>`

func TestInstanceValueWorkCoversProjectedAttributeValues(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, valueWorkAttributeSchema))
	if err := pool.Validate(strings.NewReader(`<root value="x"/>`), validate.Options{
		MaxInstanceValueWork: 2,
	}); err != nil {
		t.Fatalf("attribute at scalar charge error = %v", err)
	}
	expectValidationCode(t, pool.Validate(strings.NewReader(`<root value="x"/>`), validate.Options{
		MaxInstanceValueWork: 1,
	}), xsderrors.CodeValidationLimit)
}

const valueWorkFixedAttributeSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType>
    <xs:attribute name="ordinary" type="xs:string"/>
    <xs:attribute name="fixed" type="xs:string" fixed="fixed"/>
    <xs:attribute name="unicode" type="xs:string" fixed="é"/>
    <xs:attribute name="identity" type="xs:string" fixed="x"/>
  </xs:complexType>
    <xs:unique name="identityKey"><xs:selector xpath="."/><xs:field xpath="@identity"/></xs:unique>
  </xs:element>
</xs:schema>`

func TestInstanceValueWorkChargesFixedAttributeBeforeComparison(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, valueWorkFixedAttributeSchema))
	for _, test := range []struct {
		name  string
		doc   string
		limit uint64
		want  xsderrors.Code
	}{
		{name: "ordinary below charge", doc: `<root ordinary="x"/>`, limit: 1, want: xsderrors.CodeValidationLimit},
		{name: "ordinary at charge", doc: `<root ordinary="x"/>`, limit: 2},
		{name: "fixed literal below charge", doc: `<root fixed="fixed"/>`, limit: 5, want: xsderrors.CodeValidationLimit},
		{name: "fixed literal at charge", doc: `<root fixed="fixed"/>`, limit: 6},
		{name: "fixed literal above charge", doc: `<root fixed="fixed"/>`, limit: 7},
		{name: "fixed character references below decoded charge", doc: `<root fixed="&#x66;&#x69;&#x78;&#x65;&#x64;"/>`, limit: 5, want: xsderrors.CodeValidationLimit},
		{name: "fixed character references at decoded charge", doc: `<root fixed="&#x66;&#x69;&#x78;&#x65;&#x64;"/>`, limit: 6},
		{name: "fixed character references above decoded charge", doc: `<root fixed="&#x66;&#x69;&#x78;&#x65;&#x64;"/>`, limit: 7},
		{name: "fixed nonASCII character reference below decoded byte charge", doc: `<root unicode="&#xE9;"/>`, limit: 2, want: xsderrors.CodeValidationLimit},
		{name: "fixed nonASCII character reference at decoded byte charge", doc: `<root unicode="&#xE9;"/>`, limit: 3},
		{name: "fixed nonASCII character reference above decoded byte charge", doc: `<root unicode="&#xE9;"/>`, limit: 4},
		{name: "fixed mismatch below charge", doc: `<root fixed="fix&#x65;d!"/>`, limit: 6, want: xsderrors.CodeValidationLimit},
		{name: "fixed mismatch after admission", doc: `<root fixed="fix&#x65;d!"/>`, limit: 7, want: xsderrors.CodeValidationAttribute},
		{name: "identity selected below charge", doc: `<root identity="x"/>`, limit: 1, want: xsderrors.CodeValidationLimit},
		{name: "identity selected at charge", doc: `<root identity="x"/>`, limit: 2},
		{name: "omitted fixed reuses prevalidated value", doc: `<root/>`, limit: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			validationErr := pool.Validate(strings.NewReader(test.doc), validate.Options{
				MaxInstanceValueWork: test.limit,
			})
			if test.want == "" {
				if validationErr != nil {
					t.Fatalf("Validate() error = %v", validationErr)
				}
				return
			}
			expectValidationCode(t, validationErr, test.want)
		})
	}

	session, err := pool.NewSession(validate.Options{MaxInstanceValueWork: 5})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	expectValidationCode(t, session.Validate(strings.NewReader(`<root fixed="fix&#x65;d"/>`)), xsderrors.CodeValidationLimit)
	if err := session.Validate(strings.NewReader(`<root/>`)); err != nil {
		t.Fatalf("Validate() after fixed attribute limit failure = %v", err)
	}
}

const valueWorkDefaultFixedSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="long"><xs:restriction base="xs:string"><xs:minLength value="8"/></xs:restriction></xs:simpleType>
  <xs:element name="defaulted" type="long" default="longtext"/>
  <xs:element name="fixed" type="long" fixed="longtext"/>
</xs:schema>`

func TestInstanceValueWorkUsesPrevalidatedDefaultAndFixedValues(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, valueWorkDefaultFixedSchema))
	for _, instance := range []string{`<defaulted/>`, `<fixed/>`} {
		if err := pool.Validate(strings.NewReader(instance), validate.Options{
			MaxInstanceTextBytes: 1,
			MaxInstanceValueWork: 1,
		}); err != nil {
			t.Fatalf("Validate(%s) error = %v", instance, err)
		}
	}
	if err := pool.Validate(strings.NewReader(`<fixed>longtext</fixed>`), validate.Options{
		MaxInstanceTextBytes: 8,
		MaxInstanceValueWork: 9,
	}); err != nil {
		t.Fatalf("fixed value revalidation error = %v", err)
	}
}

func TestInstanceValueWorkRevalidatesElementConstraintForXSIType(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <xs:simpleType name="restricted"><xs:restriction base="xs:string"><xs:minLength value="8"/></xs:restriction></xs:simpleType>
  <xs:element name="root" type="xs:string" fixed="longtext"/>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	if err := pool.Validate(strings.NewReader(`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:type="restricted"/>`), validate.Options{
		MaxInstanceTextBytes: 1,
		MaxInstanceValueWork: 9,
	}); err != nil {
		t.Fatalf("XSI type element constraint validation error = %v", err)
	}
}

func TestInstanceValueWorkConstraintFailureReleasesIdentityTarget(t *testing.T) {
	for _, constraint := range []string{"default", "fixed"} {
		t.Run(constraint, func(t *testing.T) {
			src := fmt.Sprintf(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:value">
  <xs:simpleType name="Actual"><xs:restriction base="xs:QName"/></xs:simpleType>
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="s" type="xs:QName" %s="p:value"/>
  </xs:sequence></xs:complexType>
    <xs:key name="value"><xs:selector xpath="s"/><xs:field xpath="."/></xs:key>
  </xs:element>
</xs:schema>`, constraint)
			pool := validate.NewSessionPool(compileSchema(t, src))
			session, err := pool.NewSession(validate.Options{MaxInstanceValueWork: 8})
			if err != nil {
				t.Fatal(err)
			}
			const unbound = `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><s xsi:type="Actual"/></root>`
			const changed = `<root xmlns:p="urn:value" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><s xsi:type="Actual"/></root>`
			for range 2 {
				expectValidationCode(t, session.Validate(strings.NewReader(unbound)), xsderrors.CodeValidationFacet)
				if err := session.Validate(strings.NewReader(`<root xmlns:p="urn:value"><s/></root>`)); err != nil {
					t.Fatalf("declared-type constraint after failed changed-type evaluation: %v", err)
				}
			}
			expectValidationCode(t, pool.Validate(strings.NewReader(changed), validate.Options{MaxInstanceValueWork: 7}), xsderrors.CodeValidationLimit)
			if err := pool.Validate(strings.NewReader(changed), validate.Options{MaxInstanceValueWork: 8}); err != nil {
				t.Fatalf("changed-type constraint at work boundary: %v", err)
			}
		})
	}
}

func TestInstanceValueWorkEvaluatesAssembledCharacterDataOnce(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, valueWorkDefaultFixedSchema))
	const assembled = `<defaulted><![CDATA[12345678]]><![CDATA[abcdefgh]]><![CDATA[IJKLMNOP]]><![CDATA[qrstuvwx]]></defaulted>`
	if err := pool.Validate(strings.NewReader(assembled), validate.Options{
		MaxInstanceTokenBytes: 16,
		MaxInstanceTextBytes:  32,
		MaxInstanceValueWork:  33,
	}); err != nil {
		t.Fatalf("assembled character data validation error = %v", err)
	}
	expectValidationCode(t, pool.Validate(strings.NewReader(assembled), validate.Options{
		MaxInstanceTokenBytes: 16,
		MaxInstanceTextBytes:  32,
		MaxInstanceValueWork:  32,
	}), xsderrors.CodeValidationLimit)
}

func TestInstanceValueWorkPreservesXMLByteLimits(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, valueWorkStringSchema))
	doc := `<root>` + strings.Repeat("x", 32) + `</root>`
	for _, test := range []struct {
		name  string
		text  int64
		token int64
		input int64
	}{
		{name: "at byte limits", text: 32, token: 32, input: int64(len(doc))},
		{name: "text exhausted", text: 31, token: 32, input: int64(len(doc))},
		{name: "token exhausted", text: 32, token: 31, input: int64(len(doc))},
		{name: "input exhausted", text: 32, token: 32, input: int64(len(doc) - 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			validationErr := pool.Validate(strings.NewReader(doc), validate.Options{
				MaxInstanceTextBytes:  test.text,
				MaxInstanceTokenBytes: test.token,
				MaxInstanceBytes:      test.input,
				MaxInstanceValueWork:  33,
			})
			if test.name == "at byte limits" {
				if validationErr != nil {
					t.Fatalf("validation at byte limits = %v", validationErr)
				}
				return
			}
			expectValidationCode(t, validationErr, xsderrors.CodeValidationLimit)
		})
	}
}

const valueWorkXSIIdentitySchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <xs:element name="root" nillable="true">
    <xs:complexType><xs:sequence/></xs:complexType>
    <xs:unique name="nilValue"><xs:selector xpath="."/><xs:field xpath="@xsi:nil"/></xs:unique>
  </xs:element>
</xs:schema>`

func TestInstanceValueWorkLimitInXSIIdentityReleasesTarget(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, valueWorkXSIIdentitySchema))
	session, err := pool.NewSession(validate.Options{MaxInstanceValueWork: 1})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	expectValidationCode(t, session.Validate(strings.NewReader(`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:nil="false"/>`)), xsderrors.CodeValidationLimit)
	if err := session.Validate(strings.NewReader(`<root/>`)); err != nil {
		t.Fatalf("validation after XSI value-limit failure = %v", err)
	}
}

const valueWorkXSISchemaLocationSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="source"><xs:complexType/></xs:element>
  </xs:sequence></xs:complexType>
    <xs:unique name="locations"><xs:selector xpath="source"/><xs:field xpath="@xsi:schemaLocation"/></xs:unique>
  </xs:element>
</xs:schema>`

func TestInstanceValueWorkGivesEachXSISchemaLocationItemItsOwnBudget(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, valueWorkXSISchemaLocationSchema))
	doc := `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><source xsi:schemaLocation="a b"/></root>`
	if err := pool.Validate(strings.NewReader(doc), validate.Options{
		MaxInstanceValueWork: 2,
	}); err != nil {
		t.Fatalf("separate xsi:schemaLocation item evaluations error = %v", err)
	}
}

func TestInstanceValueWorkDoesNotCoupleConcurrentSessions(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, valueWorkStringSchema))
	limited, err := pool.NewSession(validate.Options{MaxInstanceValueWork: 1})
	if err != nil {
		t.Fatalf("NewSession(limited) error = %v", err)
	}
	open, err := pool.NewSession(validate.Options{MaxInstanceValueWork: 2})
	if err != nil {
		t.Fatalf("NewSession(open) error = %v", err)
	}
	results := make(chan error, 2)
	go func() { results <- limited.Validate(strings.NewReader(`<root>x</root>`)) }()
	go func() { results <- open.Validate(strings.NewReader(`<root>x</root>`)) }()
	var limitErr, success bool
	for range 2 {
		err := <-results
		if err == nil {
			success = true
			continue
		}
		var diagnostic *xsderrors.Error
		if !errors.As(err, &diagnostic) || diagnostic.Code() != xsderrors.CodeValidationLimit {
			t.Fatalf("concurrent validation error = %v, want validation.limit", err)
		}
		limitErr = true
	}
	if !limitErr || !success {
		t.Fatalf("concurrent sessions outcomes = limit %v, success %v", limitErr, success)
	}
}

const valueWorkOuterUnionSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="item"><xs:union memberTypes="xs:int xs:string"/></xs:simpleType>
  <xs:simpleType name="items"><xs:list itemType="item"/></xs:simpleType>
  <xs:simpleType name="two"><xs:restriction base="items"><xs:length value="2"/></xs:restriction></xs:simpleType>
  <xs:simpleType name="three"><xs:restriction base="items"><xs:minLength value="3"/></xs:restriction></xs:simpleType>
  <xs:simpleType name="outer"><xs:union memberTypes="two three"/></xs:simpleType>
  <xs:element name="root" type="outer"/>
</xs:schema>`

func TestInstanceValueWorkBoundsOuterUnionListCrossProduct(t *testing.T) {
	compile := func(opts schema.Options) *validate.SessionPool {
		t.Helper()
		pool := validate.NewSessionPool(compileSources(t, opts, source.Bytes("schema.xsd", []byte(valueWorkOuterUnionSchema))))
		return pool
	}
	lowSchema := compile(schema.Options{
		MaxSchemaTokenBytes:        256,
		MaxSchemaInstantiatedNodes: 32,
	})
	highSchema := compile(schema.Options{
		MaxSchemaTokenBytes:        1 << 20,
		MaxSchemaInstantiatedNodes: 128,
	})
	doc := `<root>late late late</root>`
	for _, test := range []struct {
		name  string
		work  uint64
		isErr bool
	}{
		{name: "small shared budget", work: 64, isErr: true},
		{name: "sufficient shared budget", work: 256},
	} {
		for _, variant := range []struct {
			name  string
			value *validate.SessionPool
		}{
			{name: "low schema limits", value: lowSchema},
			{name: "high schema limits", value: highSchema},
		} {
			t.Run(test.name+"/"+variant.name, func(t *testing.T) {
				err := variant.value.Validate(strings.NewReader(doc), validate.Options{
					MaxInstanceValueWork: test.work,
				})
				if test.isErr {
					var diagnostic *xsderrors.Error
					if !errors.As(err, &diagnostic) || diagnostic.Code() != xsderrors.CodeValidationLimit {
						t.Fatalf("validation error = %v, want validation.limit", err)
					}
					return
				}
				if err != nil {
					t.Fatalf("validation error = %v", err)
				}
			})
		}
	}
}
