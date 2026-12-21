package schema_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestNestedCountsOfOptionalContentCompileAtDefaultLimits(t *testing.T) {
	t.Parallel()

	optional := func(name string, maximum int) string {
		return fmt.Sprintf(`<xs:element name="%s" minOccurs="0" maxOccurs="%d"/>`, name, maximum)
	}
	repeated := func(maximum int, content string) string {
		return fmt.Sprintf(`<xs:sequence maxOccurs="%d">%s</xs:sequence>`, maximum, content)
	}
	members := func(maximum int, names string) string {
		var b strings.Builder
		for name := range strings.SplitSeq(names, "") {
			b.WriteString(optional(name, maximum))
		}
		return b.String()
	}
	for _, tt := range []struct {
		name    string
		model   string
		full    string
		ordered string
		groups  int
		most    int
	}{
		{name: "two members of 80 in 80", model: repeated(80, members(80, "ab")), full: "a", most: 80 * 80, ordered: "ab", groups: 80},
		{name: "five members of 10 in 10", model: repeated(10, members(10, "abcde")), full: "c", most: 10 * 10, ordered: "abcde", groups: 10},
		{name: "three levels of 10", model: repeated(10, repeated(10, members(10, "ab"))), full: "a", most: 10 * 10 * 10, ordered: "ab", groups: 10 * 10},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			document := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType>` +
				tt.model + `</xs:complexType></xs:element></xs:schema>`
			rt := mustCompile(t, document)
			ordered := strings.Repeat(tt.ordered, tt.groups)
			for _, instance := range []struct {
				name, items string
				valid       bool
			}{
				{"most of one member", strings.Repeat(tt.full, tt.most), true},
				{"one more than the most of one member", strings.Repeat(tt.full, tt.most+1), false},
				{"every repetition in order", ordered, true},
				{"one repetition too many", ordered + tt.ordered[:1], false},
			} {
				var b strings.Builder
				for item := range strings.SplitSeq(instance.items, "") {
					b.WriteString("<" + item + "/>")
				}
				err := validateWithRuntime(rt, "<root>"+b.String()+"</root>")
				if (err == nil) != instance.valid {
					t.Errorf("%s: Validate() = %v, want valid %t", instance.name, err, instance.valid)
				}
			}
		})
	}
}
