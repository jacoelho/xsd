package schema_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestSchemaReaderLimitsNameOptions(t *testing.T) {
	const prefix = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`
	tests := []struct {
		name    string
		opts    schema.Options
		valid   string
		invalid string
		option  string
	}{
		{name: "depth", opts: schema.Options{MaxSchemaDepth: 3},
			valid:   prefix + `<xs:element name="r"><xs:complexType/></xs:element></xs:schema>`,
			invalid: prefix + `<xs:element name="r"><xs:complexType><xs:sequence/></xs:complexType></xs:element></xs:schema>`,
			option:  "MaxSchemaDepth=3"},
		{name: "attributes", opts: schema.Options{MaxSchemaAttributes: 3},
			valid:   `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r"/></xs:schema>`,
			invalid: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r" id="a" type="xs:string" nillable="true"/></xs:schema>`,
			option:  "MaxSchemaAttributes=3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := schema.Compile(tt.opts, []source.Source{source.Bytes("schema.xsd", []byte(tt.valid))}); err != nil {
				t.Fatalf("at-limit schema: %v", err)
			}
			_, err := schema.Compile(tt.opts, []source.Source{source.Bytes("schema.xsd", []byte(tt.invalid))})
			expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
			if !strings.Contains(err.Error(), tt.option) {
				t.Fatalf("error %q does not name %s", err, tt.option)
			}
		})
	}
}

func TestSchemaStartRequiresXMLAdmissionBeforeChargingANode(t *testing.T) {
	const root = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`
	for _, tt := range []struct {
		name    string
		child   string
		depth   int
		code    xsderrors.Code
		message string
	}{
		{"admitted", `<xs:annotation/>`, 2, xsderrors.CodeSchemaLimit, "MaxSchemaInstantiatedNodes"},
		{"depth", `<xs:annotation/>`, 1, xsderrors.CodeSchemaLimit, "MaxSchemaDepth=1"},
		{"namespace", `<unbound:annotation/>`, 2, xsderrors.CodeSchemaXML, "unbound namespace prefix"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := root + "\n  " + tt.child + "</xs:schema>"
			opts := schema.Options{MaxSchemaInstantiatedNodes: 1, MaxSchemaDepth: tt.depth}
			_, err := schema.Compile(opts, []source.Source{source.Bytes("schema.xsd", []byte(input))})
			expectCategoryCode(t, err, xsderrors.CategorySchema, tt.code)
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || diagnostic.Line() != 2 || diagnostic.Column() != 3 || !strings.Contains(err.Error(), tt.message) {
				t.Fatalf("Compile() error = %v, want %q at 2:3", err, tt.message)
			}
		})
	}
}

func compileSchemaAt(src string, limit int64) error {
	_, err := schema.Compile(schema.Options{MaxSchemaTokenBytes: limit}, []source.Source{source.Bytes("schema.xsd", []byte(src))})
	return err
}

func requireSchemaTokenLimit(t *testing.T, err error, limit int64) {
	t.Helper()
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	want := "MaxSchemaTokenBytes=" + strconv.FormatInt(limit, 10) + " exceeded"
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not contain %q", err, want)
	}
}

// The reader measures tokens lexically, so a start tag compiles at a limit
// equal to its source length however many names it expands to.
func TestSchemaTokenLimitIsLexical(t *testing.T) {
	const xsNS = `xmlns:xs="http://www.w3.org/2001/XMLSchema"`
	uri := "urn:" + strings.Repeat("u", 120)
	tests := map[string]string{
		"target namespace":   `<xs:schema ` + xsNS + ` targetNamespace="` + uri + `"/>`,
		"foreign attributes": `<xs:schema ` + xsNS + ` xmlns:f="` + uri + `" f:a="1" f:b="2" f:c="3" f:d="4"/>`,
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			tag := src[:strings.Index(src, ">")+1]
			if err := compileSchemaAt(src, int64(len(tag))); err != nil {
				t.Fatalf("compile at lexical start tag size %d: %v", len(tag), err)
			}
		})
	}
}

// Each case passes at the lexical boundary L (bytes of names and values the
// reader holds for the token) and fails at L-1.
func TestSchemaTokenLimitBoundaries(t *testing.T) {
	const open = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`
	const closing = `</xs:schema>`
	const n = 60
	tests := []struct {
		name  string
		src   string
		limit int64
		line  int64
	}{
		{"attribute value on non-root element",
			open + "\n\n" + `<xs:element name="` + strings.Repeat("a", n) + `"/>` + closing,
			int64(len("xs:element") + len("name") + n), 3},
		{"foreign element name",
			open + `<xs:annotation><xs:appinfo><` + strings.Repeat("e", n) + ` xmlns="urn:foreign"/></xs:appinfo></xs:annotation>` + closing,
			int64(n + len("xmlns") + len("urn:foreign")), 1},
		{"processing instruction target",
			open + `<xs:annotation><?` + strings.Repeat("p", n) + ` ` + strings.Repeat("d", 4*n) + `?></xs:annotation>` + closing,
			n, 1},
		{"text run",
			open + `<xs:annotation><xs:documentation>` + strings.Repeat("t", n) + `</xs:documentation></xs:annotation>` + closing,
			n, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := compileSchemaAt(tt.src, tt.limit); err != nil {
				t.Fatalf("compile at limit %d: %v", tt.limit, err)
			}
			err := compileSchemaAt(tt.src, tt.limit-1)
			requireSchemaTokenLimit(t, err, tt.limit-1)
			if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Line() != tt.line {
				t.Fatalf("diagnostic line = %v, want %d (%v)", xerr, tt.line, err)
			}
		})
	}
}

func TestSchemaTokenLimitDoesNotCountCommentOrProcessingInstructionText(t *testing.T) {
	const open = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`
	const closing = `</xs:schema>`
	const limit = 64
	markup := `<!--` + strings.Repeat("c", 4*limit) + `--><?pi ` + strings.Repeat("d", 4*limit) + `?>`
	if err := compileSchemaAt(open+markup+`<xs:element name="r"/>`+closing, limit); err != nil {
		t.Fatalf("schema whose comment and processing instruction exceed the limit: %v", err)
	}
	err := compileSchemaAt(open+markup+`<xs:element name="`+strings.Repeat("a", limit)+`"/>`+closing, limit)
	requireSchemaTokenLimit(t, err, limit)
}

func TestSchemaTokenLimitBoundsEachTextTokenNotTheirSum(t *testing.T) {
	const open = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`
	var indented strings.Builder
	indented.WriteString(open)
	for i := range 40 {
		indented.WriteString("\n          " + `<xs:element name="e` + strconv.Itoa(i) + `" type="xs:string"/>`)
	}
	indented.WriteString("\n</xs:schema>")
	text := strings.Repeat("a", 100)
	tests := map[string]string{
		"white space between children": indented.String(),
		"text tokens of one element":   open + `<xs:annotation><xs:documentation>` + text + `<![CDATA[` + text + `]]>` + text + `</xs:documentation></xs:annotation></xs:schema>`,
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			if err := compileSchemaAt(src, 256); err != nil {
				t.Fatalf("schema whose longest token is under 256 bytes: %v", err)
			}
		})
	}
}
