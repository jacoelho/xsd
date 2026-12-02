package validate_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func keyrefToItems(name string) string {
	return `<xs:keyref name="` + name + `" refer="items"><xs:selector xpath="r"/><xs:field xpath="@ref"/></xs:keyref>`
}

// scopedKeySchema declares root, which holds m elements, each of which holds
// g elements, each of which holds i elements; every level then holds r
// elements. Each g declares the key items on the id of its i children. group,
// middle and root are the further constraints of g, m and root.
func scopedKeySchema(group, middle, root string) string {
	const refs = `<xs:element name="r" minOccurs="0" maxOccurs="unbounded"><xs:complexType><xs:attribute name="ref" type="xs:string" use="required"/></xs:complexType></xs:element>`
	return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="m" minOccurs="0" maxOccurs="unbounded">
        <xs:complexType><xs:sequence>
          <xs:element name="g" minOccurs="0" maxOccurs="unbounded">
            <xs:complexType><xs:sequence>
              <xs:element name="i" minOccurs="0" maxOccurs="unbounded"><xs:complexType><xs:attribute name="id" type="xs:string" use="required"/></xs:complexType></xs:element>
              ` + refs + `
            </xs:sequence></xs:complexType>
            <xs:key name="items"><xs:selector xpath="i"/><xs:field xpath="@id"/></xs:key>` + group + `
          </xs:element>
          ` + refs + `
        </xs:sequence></xs:complexType>` + middle + `
      </xs:element>
      ` + refs + `
    </xs:sequence></xs:complexType>` + root + `
  </xs:element>
</xs:schema>`
}

// scopedKeyDocument holds middles m elements of groups g elements of items i
// elements, each i with an id no other has. Each g also holds refs r elements,
// which refer to its first refs i elements.
func scopedKeyDocument(middles, groups, items, refs int) string {
	var b strings.Builder
	id := 0
	b.WriteString("<root>")
	for range middles {
		b.WriteString("<m>")
		for range groups {
			b.WriteString("<g>")
			for item := range items {
				fmt.Fprintf(&b, `<i id="%d"/>`, id+item)
			}
			for item := range refs {
				fmt.Fprintf(&b, `<r ref="%d"/>`, id+item)
			}
			id += items
			b.WriteString("</g>")
		}
		b.WriteString("</m>")
	}
	b.WriteString("</root>")
	return b.String()
}

func TestClosedScopeReleasesTuplesNoKeyrefCanRead(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                string
		group, middle, root string
		document            string
		wantLimit           bool
	}{
		{name: "no keyref", document: scopedKeyDocument(1, 1001, 100, 0)},
		{name: "keyref of each middle element", middle: keyrefToItems("middleRefs"), document: scopedKeyDocument(11, 91, 100, 0)},
		{name: "keyref of each group with its rows", group: keyrefToItems("groupRefs"), document: scopedKeyDocument(1, 1001, 50, 50)},
		{name: "keyref of the root", root: keyrefToItems("rootRefs"), document: scopedKeyDocument(1, 1001, 100, 0), wantLimit: true},
		{name: "keyref of the one middle element", middle: keyrefToItems("middleRefs"), document: scopedKeyDocument(1, 1001, 100, 0), wantLimit: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			pool := validate.NewSessionPool(compileSchema(t, scopedKeySchema(test.group, test.middle, test.root)))
			err := pool.Validate(strings.NewReader(test.document), validate.Options{})
			if test.wantLimit {
				expectValidationCode(t, err, xsderrors.CodeValidationLimit)
				return
			}
			if err != nil {
				t.Fatalf("a document that stores at most 9,100 identity entries at one time: %v", err)
			}
		})
	}
}

func TestKeyrefOfAnOpenAncestorReadsTheKeysOfClosedScopes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                string
		group, middle, root string
		document            string
		valid               bool
	}{
		{name: "root keyref resolves a key of a closed group", root: keyrefToItems("rootRefs"), valid: true,
			document: `<root><m><g><i id="a"/></g></m><r ref="a"/></root>`},
		{name: "root keyref misses a value no group holds", root: keyrefToItems("rootRefs"),
			document: `<root><m><g><i id="a"/></g></m><r ref="b"/></root>`},
		{name: "root keyref misses a value two groups hold", root: keyrefToItems("rootRefs"),
			document: `<root><m><g><i id="a"/></g><g><i id="a"/></g></m><r ref="a"/></root>`},
		{name: "root keyref resolves after the keyref of the middle element closed", middle: keyrefToItems("middleRefs"), root: keyrefToItems("rootRefs"), valid: true,
			document: `<root><m><g><i id="a"/></g><r ref="a"/></m><r ref="a"/></root>`},
		{name: "root keyref resolves after the keyref of the group closed", group: keyrefToItems("groupRefs"), root: keyrefToItems("rootRefs"), valid: true,
			document: `<root><m><g><i id="a"/><r ref="a"/></g><g><i id="b"/></g></m><r ref="b"/><r ref="a"/></root>`},
		{name: "middle keyref resolves the keys of its own groups", middle: keyrefToItems("middleRefs"), valid: true,
			document: `<root><m><g><i id="a"/></g><r ref="a"/></m><m><g><i id="a"/></g><r ref="a"/></m></root>`},
		{name: "middle keyref misses a key of another middle element", middle: keyrefToItems("middleRefs"),
			document: `<root><m><g><i id="a"/></g></m><m><g><i id="b"/></g><r ref="a"/></m></root>`},
		{name: "group keyref misses a key of an earlier group", group: keyrefToItems("groupRefs"),
			document: `<root><m><g><i id="a"/></g><g><i id="b"/><r ref="a"/></g></m></root>`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			pool := validate.NewSessionPool(compileSchema(t, scopedKeySchema(test.group, test.middle, test.root)))
			err := pool.Validate(strings.NewReader(test.document), validate.Options{})
			if !test.valid {
				expectValidationCode(t, err, xsderrors.CodeValidationIdentity)
				return
			}
			if err != nil {
				t.Fatalf("Validate() error = %v", err)
			}
		})
	}
}
