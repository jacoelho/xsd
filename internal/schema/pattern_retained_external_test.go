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

const defaultPatternRetainedBytes = 64 << 20

// patternsSchema declares one simple type per pattern text, so a text repeated
// in the argument list is repeated in the schema.
func patternsSchema(patterns ...string) []byte {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	for i, p := range patterns {
		fmt.Fprintf(&b, `<xs:simpleType name="T%d"><xs:restriction base="xs:string"><xs:pattern value="%s"/></xs:restriction></xs:simpleType>`, i, p)
	}
	b.WriteString(`</xs:schema>`)
	return []byte(b.String())
}

func patternsSource(patterns ...string) source.Source {
	return source.Bytes("p.xsd", patternsSchema(patterns...))
}

// leastCompilingLimit returns the smallest limit from 1 to limit under which
// compile succeeds, found by binary search so tests state contracts
// (additivity, dedupe, order) without pinning what a schema spends.
func leastCompilingLimit[T int | int64](t *testing.T, limit T, compile func(T) error) T {
	t.Helper()
	if err := compile(limit); err != nil {
		t.Fatalf("compile at limit %d: %v", limit, err)
	}
	lo, hi := T(1), limit
	for lo < hi {
		mid := lo + (hi-lo)/2
		if compile(mid) == nil {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return lo
}

func compileRetained(limit int64, sources ...source.Source) error {
	_, err := schema.Compile(schema.Options{MaxSchemaPatternRetainedBytes: limit}, sources)
	return err
}

// retainedThreshold returns the smallest MaxSchemaPatternRetainedBytes under
// which the sources compile.
func retainedThreshold(t *testing.T, sources ...source.Source) int64 {
	t.Helper()
	return leastCompilingLimit(t, defaultPatternRetainedBytes, func(limit int64) error {
		return compileRetained(limit, sources...)
	})
}

func requireRetainedLimit(t *testing.T, err error, limit int64) {
	t.Helper()
	requireSchemaLimit(t, err, fmt.Sprintf("MaxSchemaPatternRetainedBytes=%d exceeded", limit))
}

func TestPatternRetainedBytesAreAdditive(t *testing.T) {
	ranges := func(tail string) string { return strings.Repeat(`[^\p{L}]`, 200) + tail }
	for _, test := range []struct{ name, p1, p2 string }{
		{"states", "(ab|c){1,200}", "(ab|d){1,200}"},
		{"ranges", ranges("a"), ranges("b")},
		// 15 repeats stay within 64 NFA states, so closures are precomputed.
		{"closures", "(a?){1,15}b", "(a?){1,15}c"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s1 := retainedThreshold(t, patternsSource(test.p1))
			s2 := retainedThreshold(t, patternsSource(test.p2))
			both := patternsSource(test.p1, test.p2)
			if err := compileRetained(s1+s2, both); err != nil {
				t.Fatalf("at S1+S2=%d: %v", s1+s2, err)
			}
			requireRetainedLimit(t, compileRetained(s1+s2-1, both), s1+s2-1)
		})
	}
}

func TestPatternRetainedBytesChargeIdenticalTextOnce(t *testing.T) {
	const p1, p2 = "(ab|c){1,200}", "(ab|d){1,200}"
	s1 := retainedThreshold(t, patternsSource(p1))
	s2 := retainedThreshold(t, patternsSource(p2))

	t.Run("two types", func(t *testing.T) {
		same := patternsSource(p1, p1)
		if err := compileRetained(s1, same); err != nil {
			t.Fatalf("at S1=%d: %v", s1, err)
		}
		requireRetainedLimit(t, compileRetained(s1-1, same), s1-1)
	})
	t.Run("chameleon include", func(t *testing.T) {
		included := []byte(string(patternsSchema(p1)))
		root := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:t">
<xs:include schemaLocation="inc.xsd"/>
<xs:simpleType name="Own"><xs:restriction base="xs:string"><xs:pattern value="` + p1 + `"/></xs:restriction></xs:simpleType>
</xs:schema>`)
		src := source.Bytes("root.xsd", root).WithResolver(source.Resolver(func(_, location string) (source.Source, error) {
			return source.Bytes(location, included), nil
		}))
		if err := compileRetained(s1, src); err != nil {
			t.Fatalf("at S1=%d: %v", s1, err)
		}
		requireRetainedLimit(t, compileRetained(s1-1, src), s1-1)
	})
	t.Run("distinct text", func(t *testing.T) {
		distinct := patternsSource(p1, p2)
		if err := compileRetained(s1+s2, distinct); err != nil {
			t.Fatalf("at S1+S2: %v", err)
		}
		requireRetainedLimit(t, compileRetained(s1+s2-1, distinct), s1+s2-1)
	})
}

func TestPatternRetainedBreachIsReportedAtTheFacetStartTag(t *testing.T) {
	const p1, p2 = "(ab|c){1,200}", "(ab|d){1,200}"
	s1 := retainedThreshold(t, patternsSource(p1))
	xsdText := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
<xs:element name="first" type="missing"/>
<xs:simpleType name="A"><xs:restriction base="xs:string"><xs:pattern value="` + p1 + `"/></xs:restriction></xs:simpleType>
<xs:simpleType name="B"><xs:restriction base="xs:string"><xs:pattern value="` + p2 + `"/></xs:restriction></xs:simpleType>
</xs:schema>`)
	err := compileRetained(s1, source.Bytes("p.xsd", xsdText))
	requireRetainedLimit(t, err, s1)
	if d, ok := errors.AsType[*xsderrors.Error](err); !ok || d.Line() != 4 || d.Column() != 58 {
		t.Fatalf("error = %v, want the second pattern's start tag at 4:58, before the unresolved type at 2:1", err)
	}
}

func TestInheritedPatternsAreNotRecharged(t *testing.T) {
	const p1, p2 = "(ab|c){1,200}", "(ab|d){1,200}"
	xsdText := func(extra string) source.Source {
		var b strings.Builder
		b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
		fmt.Fprintf(&b, `<xs:simpleType name="Base"><xs:restriction base="xs:string"><xs:pattern value="%s"/></xs:restriction></xs:simpleType>`, p1)
		for i := range 50 {
			fmt.Fprintf(&b, `<xs:simpleType name="D%d"><xs:restriction base="Base"><xs:maxLength value="%d"/></xs:restriction></xs:simpleType>`, i, 100+i)
		}
		if extra != "" {
			fmt.Fprintf(&b, `<xs:simpleType name="Extra"><xs:restriction base="Base"><xs:pattern value="%s"/></xs:restriction></xs:simpleType>`, extra)
		}
		b.WriteString(`</xs:schema>`)
		return source.Bytes("p.xsd", []byte(b.String()))
	}
	s1 := retainedThreshold(t, patternsSource(p1))
	s2 := retainedThreshold(t, patternsSource(p2))
	if got := retainedThreshold(t, xsdText("")); got != s1 {
		t.Fatalf("50 derived types need %d, want S1=%d", got, s1)
	}
	if got := retainedThreshold(t, xsdText(p2)); got != s1+s2 {
		t.Fatalf("one extra distinct pattern needs %d, want S1+S2=%d", got, s1+s2)
	}
}

// Each pattern uses a two-byte alternative so every pattern has the same
// source length and therefore the same estimate. Counters do not nest, so
// three nested repeats keep at least two levels written out.
func distinctPattern(i int) string {
	return fmt.Sprintf("(((ab|%c){1,20}){1,20}){1,20}", rune(0x100+i)) //nolint:gosec // i is small and non-negative.
}

func TestPatternRetainedBytesDefaultRejects(t *testing.T) {
	src := func(from, to int) source.Source {
		patterns := make([]string, 0, to-from)
		for i := from; i < to; i++ {
			patterns = append(patterns, distinctPattern(i))
		}
		return patternsSource(patterns...)
	}
	s1 := retainedThreshold(t, src(0, 1))
	n := int(defaultPatternRetainedBytes / s1)
	if n < 2 || n > 1000 {
		t.Fatalf("n = %d patterns fit under the default; adjust the pattern size", n)
	}
	if _, err := schema.Compile(schema.Options{}, []source.Source{src(0, n-1)}); err != nil {
		t.Fatalf("%d patterns: %v", n-1, err)
	}
	_, err := schema.Compile(schema.Options{}, []source.Source{src(0, n+1)})
	requireRetainedLimit(t, err, defaultPatternRetainedBytes)
}

func TestNegativePatternRetainedBytesIsRejected(t *testing.T) {
	err := compileRetained(-1, patternsSource("a"))
	requireSchemaLimit(t, err, "MaxSchemaPatternRetainedBytes")
}
