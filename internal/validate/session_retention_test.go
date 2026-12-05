package validate

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

// publishedSessionRetentionBytes is the per-session retention ceiling that
// docs/RESOURCE_LIMITS.md publishes; tests/resource_limits_doc_test.go fails
// when the two differ.
const publishedSessionRetentionBytes = 40 << 20

// pastCap exceeds every slice and map cap of the retention policy, and
// atCap stays within them after append growth, so the documents built from it
// leave the most the policy lets a session keep.
const (
	pastCap = maxRetainedMapLen + 4
	atCap   = 3000

	// activeScopeDepth nests the constraint-heavy element to an eighth of
	// the default MaxInstanceDepth: every element start allocates
	// maxRetainedMapLen identity scopes, so the full depth costs this test
	// about 0.8 GB of allocation for a further 14 MB of retention.
	activeScopeDepth = 32
)

func TestIdleSessionRetainsAtMostThePublishedBytes(t *testing.T) {
	rt := compileRuntimeForTest(t, retentionSchema())
	documents := append(retentionDocuments(pastCap, maxRetainedBufferCap+1024), retentionDocuments(atCap, maxRetainedBufferCap*3/4)...)
	documents = append(documents, activeScopeListsDocument())

	runtime.GC()
	before := liveHeapBytes()

	s := new(session)
	initializeSession(s, rt, mustNormalizeOptions(t, Options{}))
	for _, document := range documents {
		s.setLimits(mustNormalizeOptions(t, document.opts))
		err := s.validate(strings.NewReader(document.text))
		s.reset()
		if document.diagnostics == 0 && err != nil {
			t.Fatalf("%s: Validate() = %.300v, want valid", document.name, err)
		}
		if errs, ok := errors.AsType[*xsderrors.Errors](err); document.diagnostics > 0 && (!ok || errs.Len() != document.diagnostics) {
			t.Fatalf("%s: Validate() = %.300v, want %d diagnostics", document.name, err, document.diagnostics)
		}
	}
	s.setLimits(mustNormalizeOptions(t, Options{}))
	if err := s.validate(strings.NewReader("<root/>")); err != nil {
		t.Fatalf("Validate(<root/>) after the oversized documents = %v", err)
	}
	s.reset()

	runtime.GC()
	retained := liveHeapBytes() - before
	runtime.KeepAlive(s)
	runtime.KeepAlive(documents)
	if retained > publishedSessionRetentionBytes {
		t.Fatalf("idle session retains %d bytes after documents past and at every retention cap, want at most the published %d", retained, publishedSessionRetentionBytes)
	}
	t.Logf("idle session retains %d bytes", retained)
}

type retentionDocument struct {
	name        string
	text        string
	opts        Options
	diagnostics int
}

func liveHeapBytes() int64 {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return int64(stats.HeapAlloc) //nolint:gosec // The live heap of a test process is far below math.MaxInt64.
}

func mustNormalizeOptions(t *testing.T, opts Options) validationLimits {
	t.Helper()
	limits, err := normalizeOptions(opts)
	if err != nil {
		t.Fatal(err)
	}
	return limits
}

func retentionSchema() string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="base"/>
`)
	for i := range pastCap {
		fmt.Fprintf(&b, `  <xs:complexType name="t%d"><xs:complexContent><xs:extension base="base"/></xs:complexContent></xs:complexType>
`, i)
	}
	b.WriteString(`  <xs:simpleType name="patterned">
    <xs:restriction base="xs:string"><xs:pattern value="[a-z]{1,8}( [a-z]{1,8})*"/></xs:restriction>
  </xs:simpleType>
  <xs:complexType name="manyAttributes">
`)
	for i := range pastCap {
		fmt.Fprintf(&b, "    <xs:attribute name=\"a%d\" type=\"xs:string\"/>\n", i)
	}
	b.WriteString(`  </xs:complexType>
  <xs:complexType name="fullAttributes">
`)
	for i := range maxRetainedSliceCap {
		fmt.Fprintf(&b, "    <xs:attribute name=\"a%d\" type=\"xs:string\"/>\n", i)
	}
	b.WriteString(`  </xs:complexType>
  <xs:element name="scoped">
    <xs:complexType>
      <xs:sequence><xs:element ref="scoped" minOccurs="0"/></xs:sequence>
      <xs:attribute name="id" type="xs:string"/>
    </xs:complexType>
`)
	for i := range maxRetainedMapLen {
		fmt.Fprintf(&b, `    <xs:unique name="s%d"><xs:selector xpath="."/><xs:field xpath="@id"/></xs:unique>
`, i)
	}
	b.WriteString(`  </xs:element>
  <xs:element name="root">
    <xs:complexType>
      <xs:choice minOccurs="0" maxOccurs="unbounded">
        <xs:element ref="deep"/>
        <xs:element name="wide">
          <xs:complexType><xs:attribute name="id" type="xs:string"/></xs:complexType>
`)
	for i := range pastCap {
		fmt.Fprintf(&b, `          <xs:unique name="u%d"><xs:selector xpath="."/><xs:field xpath="@id"/></xs:unique>
`, i)
	}
	b.WriteString(`        </xs:element>
        <xs:element name="typed" type="base"/>
        <xs:element name="text" type="xs:string"/>
        <xs:element name="patterned" type="patterned"/>
        <xs:element name="tokens" type="xs:NMTOKENS"/>
        <xs:element name="many" type="manyAttributes"/>
        <xs:element name="full" type="fullAttributes"/>
        <xs:element ref="scoped"/>
        <xs:element name="namespaces"/>
        <xs:element name="bad" type="xs:int"/>
        <xs:any namespace="##other" processContents="lax"/>
      </xs:choice>
      <xs:attribute name="big" type="xs:string"/>
    </xs:complexType>
  </xs:element>
  <xs:element name="deep">
    <xs:complexType>
      <xs:all><xs:element ref="deep" minOccurs="0"/></xs:all>
      <xs:attribute name="id" type="xs:ID"/>
    </xs:complexType>
    <xs:unique name="deepUnique"><xs:selector xpath="."/><xs:field xpath="@id"/></xs:unique>
  </xs:element>
</xs:schema>`)
	return b.String()
}

func retentionDocuments(count, bufferBytes int) []retentionDocument {
	depth := count

	var deep strings.Builder
	deep.WriteString("<root>")
	for i := range depth {
		fmt.Fprintf(&deep, `<deep id="d%d">`, i)
	}
	deep.WriteString(strings.Repeat("</deep>", depth))
	deep.WriteString("</root>")

	var undeclared strings.Builder
	undeclared.WriteString(`<root xmlns:u="urn:undeclared">`)
	undeclared.WriteString(strings.Repeat("<u:nested>", depth))
	undeclared.WriteString(strings.Repeat("</u:nested>", depth))
	undeclared.WriteString("</root>")

	var typed strings.Builder
	typed.WriteString(`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`)
	for i := range count {
		fmt.Fprintf(&typed, `<typed xsi:type="t%d"/>`, i)
	}
	typed.WriteString("</root>")

	var many strings.Builder
	attributes := "many"
	if count <= maxRetainedSliceCap {
		attributes = "full"
	}
	many.WriteString("<root><" + attributes)
	for i := range count {
		fmt.Fprintf(&many, ` a%d="v"`, i)
	}
	many.WriteString("/><namespaces")
	for i := range count {
		fmt.Fprintf(&many, ` xmlns:p%d="urn:p%d"`, i, i)
	}
	many.WriteString("/></root>")

	var bad strings.Builder
	bad.WriteString("<root>")
	for range count {
		bad.WriteString("<bad>x</bad>")
	}
	bad.WriteString("<" + strings.Repeat("n", bufferBytes) + "/>")
	bad.WriteString("</root>")

	wordList := strings.TrimSuffix(strings.Repeat("abc ", count), " ")
	buffers := `<root big="` + strings.Repeat("v", bufferBytes) + `">` +
		"<!--" + strings.Repeat("c", bufferBytes) + "-->" +
		"<?pi " + strings.Repeat("p", bufferBytes) + "?>" +
		"<text>" + strings.Repeat("t&amp;", bufferBytes/2) + "</text>" +
		"<patterned>" + wordList + "</patterned>" +
		"<tokens>" + wordList + "</tokens>" +
		"</root>"

	return []retentionDocument{
		{
			name: "deep",
			text: deep.String(),
			opts: Options{
				MaxInstanceDepth:   depth + 1,
				MaxIdentityScopes:  2 * depth,
				MaxIdentityEntries: 4 * depth,
			},
		},
		{
			name: "undeclared namespace",
			text: undeclared.String(),
			opts: Options{MaxInstanceDepth: depth + 1},
		},
		{name: "typed", text: typed.String()},
		{
			name: "attributes and namespaces",
			text: many.String(),
			opts: Options{MaxInstanceAttributes: count},
		},
		{name: "buffers", text: buffers},
		{
			name: "wide identity scope",
			text: "<root><wide id=\"w\"/></root>",
			opts: Options{MaxIdentityScopes: 2 * pastCap, MaxIdentityEntries: 2 * pastCap},
		},
		{
			name:        "errors",
			text:        bad.String(),
			opts:        Options{MaxErrors: count + 1},
			diagnostics: count + 1,
		},
	}
}

// activeScopeListsDocument nests an element declaring maxRetainedMapLen
// identity constraints activeScopeDepth deep, so every active-scope list the
// retention policy keeps holds activeScopeDepth scopes.
func activeScopeListsDocument() retentionDocument {
	depth := activeScopeDepth
	var b strings.Builder
	b.WriteString("<root>")
	for i := range depth {
		fmt.Fprintf(&b, `<scoped id="s%d">`, i)
	}
	b.WriteString(strings.Repeat("</scoped>", depth))
	b.WriteString("</root>")
	scopes := depth * maxRetainedMapLen
	return retentionDocument{
		name: "active-scope lists",
		text: b.String(),
		opts: Options{MaxIdentityScopes: scopes, MaxIdentityEntries: scopes},
	}
}
