package schema_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

// leastDependencyStepsOf returns the smallest MaxSchemaDependencySteps under
// which sources compile, and fails unless every lower limit it tries is
// refused with schema.limit naming that option.
func leastDependencyStepsOf(t *testing.T, sources []source.Source) int {
	t.Helper()
	compile := func(limit int) error {
		_, err := schema.Compile(schema.Options{MaxSchemaDependencySteps: limit}, sources)
		if err == nil {
			return nil
		}
		diagnostic, ok := errors.AsType[*xsderrors.Error](err)
		if !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit || !strings.Contains(diagnostic.Message(), "MaxSchemaDependencySteps") {
			t.Fatalf("Compile(MaxSchemaDependencySteps: %d) error = %v, want %s naming MaxSchemaDependencySteps", limit, err, xsderrors.CodeSchemaLimit)
		}
		return err
	}
	low, high := 1, 1_000_000
	if err := compile(high); err != nil {
		t.Fatalf("Compile(MaxSchemaDependencySteps: %d) error = %v", high, err)
	}
	for low < high {
		if mid := low + (high-low)/2; compile(mid) == nil {
			high = mid
		} else {
			low = mid + 1
		}
	}
	return low
}

func TestCompileChargesEachLookupOfANamespaceNameToDependencySteps(t *testing.T) {
	t.Parallel()
	const (
		// bytesPerStep is the length of namespace name that
		// docs/RESOURCE_LIMITS.md says one step pays for.
		bytesPerStep = 4 << 10
		items        = 2_000
		manyItems    = 20_000
		long         = 1 << 20
	)
	const xs = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"`
	repeat := func(n int, format string) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, format, i)
		}
		return b.String()
	}
	imported := func(namespace, main string) []source.Source {
		return []source.Source{
			source.Bytes("main.xsd", []byte(xs+` xmlns:p="`+namespace+`"><xs:import namespace="`+namespace+`"/>`+main+`</xs:schema>`)),
			source.Bytes("imported.xsd", []byte(xs+` targetNamespace="`+namespace+`"><xs:simpleType name="t"><xs:restriction base="xs:string"/></xs:simpleType><xs:attribute name="a" type="xs:string"/></xs:schema>`)),
		}
	}
	for _, shape := range []struct {
		name string
		// sources returns a schema in which n items each name namespace.
		sources func(namespace string, n int) []source.Source
	}{
		{"type references", func(namespace string, n int) []source.Source {
			return imported(namespace, repeat(n, `<xs:element name="e%d" type="p:t"/>`))
		}},
		{"attribute references", func(namespace string, n int) []source.Source {
			return imported(namespace, repeat(n, `<xs:complexType name="c%d"><xs:attribute ref="p:a"/></xs:complexType>`))
		}},
		{"member types of one union", func(namespace string, n int) []source.Source {
			return imported(namespace, `<xs:simpleType name="u"><xs:union memberTypes="`+strings.Repeat("p:t ", n)+`"/></xs:simpleType>`)
		}},
		{"declarations in the target namespace", func(namespace string, n int) []source.Source {
			return []source.Source{source.Bytes("schema.xsd", []byte(xs+` targetNamespace="`+namespace+`">`+repeat(n, `<xs:element name="e%d" type="xs:string"/>`)+`</xs:schema>`))}
		}},
		{"unique constraints of one element", func(namespace string, n int) []source.Source {
			return []source.Source{source.Bytes("schema.xsd", []byte(xs+` targetNamespace="`+namespace+`"><xs:element name="root">`+
				repeat(n, `<xs:unique name="u%d"><xs:selector xpath="a"/><xs:field xpath="@id"/></xs:unique>`)+`</xs:element></xs:schema>`))}
		}},
		{"keyrefs naming one key", func(namespace string, n int) []source.Source {
			return []source.Source{source.Bytes("schema.xsd", []byte(xs+` xmlns:t="`+namespace+`" targetNamespace="`+namespace+`"><xs:element name="root">`+
				`<xs:key name="k"><xs:selector xpath="a"/><xs:field xpath="@id"/></xs:key>`+
				repeat(n, `<xs:keyref name="r%d" refer="t:k"><xs:selector xpath="a"/><xs:field xpath="@id"/></xs:keyref>`)+`</xs:element></xs:schema>`))}
		}},
		{"steps of one selector", func(namespace string, n int) []source.Source {
			return []source.Source{source.Bytes("schema.xsd", []byte(xs+` xmlns:p="`+namespace+`"><xs:element name="root"><xs:unique name="u"><xs:selector xpath="`+
				strings.TrimSuffix(strings.Repeat("p:e/", n), "/")+`"/><xs:field xpath="@id"/></xs:unique></xs:element></xs:schema>`))}
		}},
	} {
		t.Run(shape.name, func(t *testing.T) {
			t.Parallel()
			namespace := func(length int) string { return "urn:" + strings.Repeat("n", length-4) }
			free := leastDependencyStepsOf(t, shape.sources(namespace(16), items))
			if got := leastDependencyStepsOf(t, shape.sources(namespace(bytesPerStep-1), items)); got != free {
				t.Fatalf("%d items naming a %d-byte namespace need %d dependency steps and %d with a 16-byte one, want a name under %d bytes to cost nothing",
					items, bytesPerStep-1, got, free, bytesPerStep)
			}
			if got := leastDependencyStepsOf(t, shape.sources(namespace(bytesPerStep), items)); got < free+items {
				t.Fatalf("%d items naming a %d-byte namespace need %d dependency steps and %d with a 16-byte one, want at least one step more for each item",
					items, bytesPerStep, got, free)
			}
			_, err := schema.Compile(schema.Options{}, shape.sources(namespace(long), manyItems))
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit || !strings.Contains(diagnostic.Message(), "MaxSchemaDependencySteps") {
				t.Fatalf("Compile of %d items naming a %d-byte namespace: error = %v, want %s naming MaxSchemaDependencySteps", manyItems, long, err, xsderrors.CodeSchemaLimit)
			}
		})
	}
}
