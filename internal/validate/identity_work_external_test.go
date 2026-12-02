package validate_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jacoelho/xsd/internal/validate"
)

// identityWorkSchema declares n, which nests in itself and holds w, and
// constraints unique constraints on n that select every n below it, so a chain
// of depth n elements holds constraints*depth*(depth-1)/2 selections pending.
func identityWorkSchema(constraints int, field string) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="n">
    <xs:complexType>
      <xs:choice minOccurs="0" maxOccurs="unbounded">
        <xs:element ref="n"/>
        <xs:element name="w">
          <xs:complexType>
            <xs:sequence>
              <xs:element name="v" minOccurs="0" maxOccurs="unbounded">
                <xs:complexType><xs:attribute name="a" type="xs:string"/></xs:complexType>
              </xs:element>
            </xs:sequence>
          </xs:complexType>
        </xs:element>
      </xs:choice>
    </xs:complexType>`)
	for i := range constraints {
		fmt.Fprintf(&b, `<xs:unique name="u%d"><xs:selector xpath=".//n"/><xs:field xpath="%s"/></xs:unique>`, i, field)
	}
	b.WriteString(`</xs:element></xs:schema>`)
	return b.String()
}

func identityWorkDocument(depth, leaves int, leaf string) string {
	var b strings.Builder
	b.WriteString(strings.Repeat("<n>", depth))
	b.WriteString("<w>")
	b.WriteString(strings.Repeat(leaf, leaves))
	b.WriteString("</w>")
	b.WriteString(strings.Repeat("</n>", depth))
	return b.String()
}

// fastestValidation returns the shortest of three validations of document,
// which must be valid.
func fastestValidation(t *testing.T, pool *validate.SessionPool, document string) time.Duration {
	t.Helper()
	best := time.Duration(-1)
	for range 3 {
		start := time.Now()
		if err := pool.Validate(strings.NewReader(document), validate.Options{}); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
		if elapsed := time.Since(start); best < 0 || elapsed < best {
			best = elapsed
		}
	}
	return best
}

func identityWorkPathAlternatives(count int) string {
	paths := make([]string, count)
	for i := range paths {
		paths[i] = fmt.Sprintf("p%d/v", i)
	}
	return strings.Join(paths, "|")
}

// TestIdentityWorkPerNodeDoesNotGrowWithPendingSelections validates leaves
// that no selection captures, below a chain of elements that holds hundreds
// to tens of thousands of selections pending. The leaves may cost what they
// cost below a chain of two, not a pass over the pending selections for each:
// the bound is twenty times the chain alone plus the same leaves below the
// short chain, where a pass for each leaf costs a hundred times or more.
func TestIdentityWorkPerNodeDoesNotGrowWithPendingSelections(t *testing.T) {
	const shallow = 2
	tests := []struct {
		name        string
		field       string
		leaf        string
		constraints int
		deep        int
		leaves      int
	}{
		{name: "element named by a field path", constraints: 1, field: "v", leaf: "<v/>", deep: 250, leaves: 5000},
		{name: "element named by the field paths of three constraints", constraints: 3, field: "v", leaf: "<v/>", deep: 250, leaves: 500},
		{name: "attribute beside a descendant attribute field", constraints: 1, field: ".//@q", leaf: `<v a="1"/>`, deep: 250, leaves: 5000},
		// 780 selections are pending, fewer than eight for each of the hundred
		// paths, and each would read all hundred.
		{name: "element named by a hundred field paths of one constraint", constraints: 1, field: identityWorkPathAlternatives(100), leaf: "<v/>", deep: 40, leaves: 5000},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool := validate.NewSessionPool(compileSchema(t, identityWorkSchema(test.constraints, test.field)))
			chain := fastestValidation(t, pool, identityWorkDocument(test.deep, 0, test.leaf))
			leavesBelowShortChain := fastestValidation(t, pool, identityWorkDocument(shallow, test.leaves, test.leaf))
			leavesBelowChain := fastestValidation(t, pool, identityWorkDocument(test.deep, test.leaves, test.leaf))
			if limit := 20 * (chain + leavesBelowShortChain); leavesBelowChain > limit {
				t.Fatalf("%d leaves below %d open elements took %v, want at most %v: the chain alone took %v and the leaves below %d elements %v",
					test.leaves, test.deep, leavesBelowChain, limit, chain, shallow, leavesBelowShortChain)
			}
		})
	}
}

// TestIdentityWorkPerCapturedValueDoesNotGrowWithThePathsOfOneField validates
// one value that 31,125 pending selections of a keyref capture through a
// field of ten thousand paths, each of which matches from every one of them.
// The value may cost each selection once, as under a field of one path, not
// once for each path: the bound is twenty times the same document under the
// field of one path, where a visit for each path costs hundreds of times.
func TestIdentityWorkPerCapturedValueDoesNotGrowWithThePathsOfOneField(t *testing.T) {
	const depth, paths = 250, 10000
	schemaWithField := func(paths int) string {
		return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="n">
    <xs:complexType>
      <xs:choice minOccurs="0" maxOccurs="unbounded">
        <xs:element ref="n"/>
        <xs:element name="w">
          <xs:complexType><xs:sequence><xs:element name="v" type="xs:string"/></xs:sequence></xs:complexType>
        </xs:element>
      </xs:choice>
    </xs:complexType>
    <xs:key name="k"><xs:selector xpath=".//w"/><xs:field xpath="v"/></xs:key>
    <xs:keyref name="r" refer="k"><xs:selector xpath=".//n"/><xs:field xpath="` + strings.TrimSuffix(strings.Repeat(".//v|", paths), "|") + `"/></xs:keyref>
  </xs:element>
</xs:schema>`
	}
	document := strings.Repeat("<n>", depth) + "<w><v>x</v></w>" + strings.Repeat("</n>", depth)
	onePath := fastestValidation(t, validate.NewSessionPool(compileSchema(t, schemaWithField(1))), document)
	manyPaths := fastestValidation(t, validate.NewSessionPool(compileSchema(t, schemaWithField(paths))), document)
	if limit := 20 * onePath; manyPaths > limit {
		t.Fatalf("a value below %d open elements took %v under a field of %d paths, want at most %v: under a field of one path it took %v",
			depth, manyPaths, paths, limit, onePath)
	}
}

// TestElementStartWorkDoesNotGrowWithDefaultsNoFieldCanReach validates three
// thousand items below a selected element that awaits its field. A field of
// another constraint names every default of their type, each in a path of
// its own, and reaches only the element its selector selects, so no field
// can take an attribute of an item and its defaults cost nothing: the bound
// is ten times the same items of a type with two defaults, where reading two
// thousand defaults for each item costs some fifty times.
func TestElementStartWorkDoesNotGrowWithDefaultsNoFieldCanReach(t *testing.T) {
	const items = 3000
	schemaWithDefaults := func(defaults int) string {
		var attributes strings.Builder
		names := make([]string, defaults)
		for i := range defaults {
			fmt.Fprintf(&attributes, `<xs:attribute name="d%d" type="xs:string" default="x"/>`, i)
			names[i] = fmt.Sprintf("@d%d", i)
		}
		return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="group">
          <xs:complexType>
            <xs:sequence>
              <xs:element name="id" type="xs:string"/>
              <xs:element name="item" minOccurs="0" maxOccurs="unbounded">
                <xs:complexType>` + attributes.String() + `</xs:complexType>
              </xs:element>
            </xs:sequence>
          </xs:complexType>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
    <xs:unique name="groups"><xs:selector xpath="group"/><xs:field xpath="id"/></xs:unique>
    <xs:unique name="others"><xs:selector xpath="other"/><xs:field xpath="` + strings.Join(names, "|") + `"/></xs:unique>
  </xs:element>
</xs:schema>`
	}
	document := "<root><group><id>g</id>" + strings.Repeat("<item/>", items) + "</group></root>"
	fewDefaults := fastestValidation(t, validate.NewSessionPool(compileSchema(t, schemaWithDefaults(2))), document)
	manyDefaults := fastestValidation(t, validate.NewSessionPool(compileSchema(t, schemaWithDefaults(2000))), document)
	if limit := 10 * fewDefaults; manyDefaults > limit {
		t.Fatalf("%d items of a type with 2000 defaults took %v, want at most %v: of a type with two defaults they took %v",
			items, manyDefaults, limit, fewDefaults)
	}
}
