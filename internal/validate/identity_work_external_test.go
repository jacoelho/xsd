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

// TestIdentityWorkPerNodeDoesNotGrowWithPendingSelections validates leaves
// that no selection captures, below a chain of elements that holds tens of
// thousands of selections pending. The leaves may cost what they cost below a
// chain of two, not a pass over the pending selections for each: the bound is
// twenty times the chain alone plus the same leaves below the short chain,
// where a pass for each leaf costs a hundred times or more.
func TestIdentityWorkPerNodeDoesNotGrowWithPendingSelections(t *testing.T) {
	const deep, shallow = 250, 2
	tests := []struct {
		name        string
		field       string
		leaf        string
		constraints int
		leaves      int
	}{
		{name: "element named by a field path", constraints: 1, field: "v", leaf: "<v/>", leaves: 5000},
		{name: "element named by the field paths of three constraints", constraints: 3, field: "v", leaf: "<v/>", leaves: 500},
		{name: "attribute beside a descendant attribute field", constraints: 1, field: ".//@q", leaf: `<v a="1"/>`, leaves: 5000},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool := validate.NewSessionPool(compileSchema(t, identityWorkSchema(test.constraints, test.field)))
			fastest := func(document string) time.Duration {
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
			chain := fastest(identityWorkDocument(deep, 0, test.leaf))
			leavesBelowShortChain := fastest(identityWorkDocument(shallow, test.leaves, test.leaf))
			leavesBelowChain := fastest(identityWorkDocument(deep, test.leaves, test.leaf))
			if limit := 20 * (chain + leavesBelowShortChain); leavesBelowChain > limit {
				t.Fatalf("%d leaves below %d open elements took %v, want at most %v: the chain alone took %v and the leaves below %d elements %v",
					test.leaves, deep, leavesBelowChain, limit, chain, shallow, leavesBelowShortChain)
			}
		})
	}
}
