package validate

import (
	"encoding/xml"
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestXMLDocumentPathRejectsInvalidMode(t *testing.T) {
	t.Parallel()

	for _, mode := range []xmlPathMode{xmlPathInvalid, xmlPathMode(99)} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("PathString() accepted mode %d", mode)
				}
			}()
			doc := xmlDocument[struct{}]{
				elements: []xmlDocumentElement[struct{}]{{
					name:     xml.Name{Local: "root"},
					pathMode: mode,
				}},
			}
			doc.pathString()
		}()
	}
}

func TestXMLDocumentDiagnosticPathsAtReaderFailure(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		document, path, message string
	}{
		{`<missing:root/>`, "/", `unbound namespace prefix "missing"`},
		{`<root xmlns:p="urn:test" xmlns:q="urn:test"><a p:id="" q:id=""/></root>`, "/root", `duplicate attribute "{urn:test}id"`},
		{`<a/><p:b/>`, "/", "multiple root elements"},
		{`<p:root xmlns:p="urn:test" xmlns:q="urn:test"></q:root>`, "/root", `end element "q:root" does not match start element "p:root"`},
		{``, "/", "no root element"},
		{`<root><a>`, "/root/a", "unclosed element"},
	} {
		err := CheckXMLWellFormed(strings.NewReader(tc.document), Options{})
		diag := requireDiagnostic(t, err, xsderrors.CodeValidationXML)
		if diag.Path() != tc.path || !strings.Contains(diag.Error(), tc.message) {
			t.Errorf("CheckXMLWellFormed(%q) = %v, want %q at %q", tc.document, diag, tc.message, tc.path)
		}
	}
}

func TestXMLDocumentStatePathsStayLazyAndRecoverAcrossTransitions(t *testing.T) {
	var doc xmlDocument[struct{}]
	doc.commitStart(xml.Name{Local: "root"})
	doc.commitStart(xml.Name{Local: "child"})
	if got := doc.pathString(); got != "/root/child" {
		t.Fatalf("path before pop = %q", got)
	}
	doc.commitEnd()
	doc.commitStart(xml.Name{Local: "child"})

	doc.commitEnd()
	if got := doc.pathString(); got != "/root" {
		t.Fatalf("path after pop = %q", got)
	}
	doc.commitStart(xml.Name{Local: "sibling"})
	if got := doc.pathString(); got != "/root/sibling" {
		t.Fatalf("sibling path = %q", got)
	}

	capacity := cap(doc.elements)
	doc.reset()
	if doc.depth() != 0 {
		t.Fatalf("Reset() retained document state: %+v", doc)
	}
	if cap(doc.elements) != capacity {
		t.Fatalf("Reset() capacity = %d, want %d", cap(doc.elements), capacity)
	}
}

func TestXMLDocumentPathAtDepthProjectsAncestors(t *testing.T) {
	t.Parallel()

	var doc xmlDocument[struct{}]
	doc.commitStart(xml.Name{Local: "root"})
	doc.commitStart(xml.Name{Local: "child"})
	doc.commitStart(xml.Name{Local: "grandchild"})

	if got := doc.pathStringAtDepth(1); got != "/root" {
		t.Fatalf("root path = %q", got)
	}
	if got := doc.pathStringAtDepth(2); got != "/root/child" {
		t.Fatalf("child path = %q", got)
	}
	if got := doc.pathString(); got != "/root/child/grandchild" {
		t.Fatalf("current path = %q", got)
	}
	if got := doc.pathStringAtDepth(1); got != "/root" {
		t.Fatalf("cached root path = %q", got)
	}

	doc.commitEnd()
	if got := doc.pathString(); got != "/root/child" {
		t.Fatalf("path after pop = %q", got)
	}
}

func TestXMLDocumentRetainedPathsSharePrefixesAndSurvivePop(t *testing.T) {
	t.Parallel()

	var doc xmlDocument[struct{}]
	root := strings.Repeat("r", 100)
	doc.commitStart(xml.Name{Local: root})
	doc.commitStart(xml.Name{Local: "first"})
	first := doc.retainPathAtDepth(2)
	if len(doc.retainedPaths.nodes) != 1 || doc.elements[0].pathRef.node != 1 {
		t.Fatalf("first retained path state: nodes=%d root=%+v", len(doc.retainedPaths.nodes), doc.elements[0].pathRef)
	}
	doc.commitEnd()
	doc.commitStart(xml.Name{Local: "second"})
	second := doc.retainPathAtDepth(2)
	if len(doc.retainedPaths.nodes) != 2 || doc.retainedPaths.nodes[1].parent != doc.elements[0].pathRef {
		t.Fatalf("sibling retained path did not share root: %+v", doc.retainedPaths.nodes)
	}
	if got := doc.retainedPathString(first); got != "/"+root+"/first" {
		t.Fatalf("first retained path = %q", got)
	}
	if got := doc.retainedPathString(second); got != "/"+root+"/second" {
		t.Fatalf("second retained path = %q", got)
	}
}

func TestXMLDocumentRetainedPathReferencesEverySegmentBoundary(t *testing.T) {
	t.Parallel()

	var doc xmlDocument[struct{}]
	doc.commitStart(xml.Name{Local: "root"})
	doc.commitExpandedStart(xml.Name{Space: "urn:test", Local: "middle"}, 2)
	doc.commitStart(xml.Name{Local: "leaf"})
	deepest := doc.retainPathAtDepth(3)
	if got, want := doc.retainedPathString(deepest), "/root/{urn:test}middle/leaf"; got != want {
		t.Fatalf("retained path = %q, want %q", got, want)
	}
	if got := len(doc.retainedPaths.nodes); got != 1 {
		t.Fatalf("retained nodes = %d, want 1", got)
	}
	for i := 1; i < len(doc.elements); i++ {
		previous, current := doc.elements[i-1].pathRef, doc.elements[i].pathRef
		if current.node != 1 || current.end <= previous.end {
			t.Fatalf("element %d path reference = %+v after %+v", i, current, previous)
		}
	}
	for depth, want := range []string{"/root", "/root/{urn:test}middle", "/root/{urn:test}middle/leaf"} {
		if got := doc.retainedPathString(doc.retainPathAtDepth(depth + 1)); got != want {
			t.Fatalf("retained path at depth %d = %q, want %q", depth+1, got, want)
		}
	}
	if len(doc.retainedPaths.nodes) != 1 || len(doc.retainedPaths.namespaces) != 1 {
		t.Fatal("retaining annotated ancestors grew path storage")
	}
}

func TestXMLDocumentRetainedExpandedPath(t *testing.T) {
	t.Parallel()

	var doc xmlDocument[struct{}]
	space := strings.Repeat("u", 256)
	doc.commitExpandedStart(xml.Name{Space: space, Local: "root"}, 2)
	doc.commitStart(xml.Name{Local: "child"})
	path := doc.retainPathAtDepth(2)
	if got := doc.retainedPathString(path); got != "/{"+strings.Repeat("u", 128)+"...}root/child" {
		t.Fatalf("retained expanded path = %q", got)
	}
	if len(doc.retainedPaths.nodes) != 1 || len(doc.retainedPaths.namespaces) != 1 {
		t.Fatalf("retained expanded path state: nodes=%d namespaces=%d", len(doc.retainedPaths.nodes), len(doc.retainedPaths.namespaces))
	}
}

func TestXMLDocumentRetainedExpandedSiblingsShareLargeNamespace(t *testing.T) {
	t.Parallel()

	const siblings = 64
	var doc xmlDocument[struct{}]
	doc.commitStart(xml.Name{Local: "root"})
	space := strings.Repeat("u", 256)
	var first retainedPath
	for sibling := range siblings {
		doc.commitExpandedStart(xml.Name{Space: space, Local: "child"}, 2)
		path := doc.retainPathAtDepth(2)
		if sibling == 0 {
			first = path
		}
		doc.commitEnd()
	}
	if got, want := len(doc.retainedPaths.nodes), 2; got != want {
		t.Fatalf("retained expanded sibling nodes = %d, want %d", got, want)
	}
	if got, want := len(doc.retainedPaths.namespaces), 2; got != want {
		t.Fatalf("retained sibling namespace headers = %d, want %d", got, want)
	}
	for i, node := range doc.retainedPaths.nodes {
		if strings.Contains(node.text, space) || strings.IndexByte(node.text, 0) < 0 {
			t.Fatalf("expanded sibling node %d retained rendered namespace: %+v", i, node)
		}
	}
	if got, want := doc.retainedPathString(first), "/root/{"+strings.Repeat("u", 128)+"...}child"; got != want {
		t.Fatalf("first retained expanded sibling path = %q, want %q", got, want)
	}
}

func TestXMLDocumentRetainedExpandedCommonPrefixUsesBoundaryReference(t *testing.T) {
	t.Parallel()

	const (
		commonDepth = 62
		siblings    = 64
	)
	var doc xmlDocument[struct{}]
	doc.commitStart(xml.Name{Local: "root"})
	var prefix strings.Builder
	prefix.WriteString("/root")
	for level := range commonDepth {
		namespace := fmt.Sprintf("urn:%02d", level)
		doc.commitExpandedStart(xml.Name{Space: namespace, Local: "n"}, uint64(level+2))
		fmt.Fprintf(&prefix, "/{%s}n", namespace)
	}

	var first, second retainedPath
	for sibling := range siblings {
		doc.commitExpandedStart(xml.Name{Space: "urn:leaf", Local: "n"}, commonDepth+2)
		path := doc.retainPathAtDepth(doc.depth())
		switch sibling {
		case 0:
			first = path
		case 1:
			second = path
		}
		doc.commitEnd()
	}
	if got, want := len(doc.retainedPaths.nodes), 2; got != want {
		t.Fatalf("retained nodes = %d, want %d", got, want)
	}
	if got, want := len(doc.retainedPaths.namespaces), commonDepth+2; got != want {
		t.Fatalf("retained namespace headers = %d, want %d", got, want)
	}
	common := doc.elements[commonDepth].pathRef
	if common.node != 1 || common.end <= 0 || common.end >= len(doc.retainedPaths.nodes[0].text) {
		t.Fatalf("common-prefix reference = %+v, first text bytes = %d", common, len(doc.retainedPaths.nodes[0].text))
	}
	if parent := doc.retainedPaths.nodes[1].parent; parent != common {
		t.Fatalf("second sibling parent = %+v, want %+v", parent, common)
	}
	want := prefix.String() + "/{urn:leaf}n"
	if got := doc.retainedPathString(first); got != want {
		t.Fatalf("first retained path = %q, want %q", got, want)
	}
	if got := doc.retainedPathString(second); got != want {
		t.Fatalf("second retained path = %q, want %q", got, want)
	}
}

func TestXMLDocumentRetainedPathBeyondInlineChain(t *testing.T) {
	t.Parallel()

	var doc xmlDocument[struct{}]
	for range 40 {
		doc.commitStart(xml.Name{Local: "n"})
		_ = doc.retainPathAtDepth(doc.depth())
	}
	if got, want := doc.retainedPathString(doc.retainPathAtDepth(40)), strings.Repeat("/n", 40); got != want {
		t.Fatalf("retained deep path = %q, want %q", got, want)
	}
	if len(doc.retainedPaths.nodes) != 40 {
		t.Fatalf("retained deep path nodes = %d, want 40", len(doc.retainedPaths.nodes))
	}
}

func TestXMLDocumentRetainedDisjointPathsAreBoundedByBytes(t *testing.T) {
	t.Parallel()

	const (
		branches = 64
		depth    = 128
	)
	var doc xmlDocument[struct{}]
	doc.commitStart(xml.Name{Local: "root"})
	var first retainedPath
	for branch := range branches {
		for range depth {
			doc.commitStart(xml.Name{Local: "node"})
		}
		path := doc.retainPathAtDepth(depth + 1)
		if branch == 0 {
			first = path
		}
		for range depth {
			doc.commitEnd()
		}
	}
	if got, want := len(doc.retainedPaths.nodes), branches; got != want {
		t.Fatalf("retained disjoint path nodes = %d, want %d", got, want)
	}
	if got, want := doc.retainedPathString(first), "/root"+strings.Repeat("/node", depth); got != want {
		t.Fatalf("first retained disjoint path = %q, want %q", got, want)
	}
}

func TestXMLDocumentRetainedDisjointExpandedPathsAreBoundedByBytes(t *testing.T) {
	t.Parallel()

	const (
		branches = 64
		depth    = 128
	)
	var doc xmlDocument[struct{}]
	doc.commitStart(xml.Name{Local: "root"})
	var first retainedPath
	for branch := range branches {
		for range depth {
			doc.commitExpandedStart(xml.Name{Space: "u", Local: "n"}, 2)
		}
		path := doc.retainPathAtDepth(depth + 1)
		if branch == 0 {
			first = path
		}
		for range depth {
			doc.commitEnd()
		}
	}
	if got, want := len(doc.retainedPaths.nodes), branches; got != want {
		t.Fatalf("retained disjoint expanded path nodes = %d, want %d", got, want)
	}
	if got := len(doc.retainedPaths.namespaces); got != branches {
		t.Fatalf("retained disjoint namespace headers = %d, want %d", got, branches)
	}
	if got, want := doc.retainedPathString(first), "/root"+strings.Repeat("/{u}n", depth); got != want {
		t.Fatalf("first retained disjoint expanded path = %q, want %q", got, want)
	}
}

func TestXMLDocumentRetainedSiblingPathsShareNodesOnlyWhenEqual(t *testing.T) {
	t.Parallel()

	var doc xmlDocument[struct{}]
	doc.commitStart(xml.Name{Local: "root"})
	doc.commitStart(xml.Name{Local: "parent"})
	type sibling struct {
		name  xml.Name
		want  string
		nodes int
	}
	siblings := []sibling{
		{xml.Name{Local: "a"}, "/root/parent/a", 1},
		{xml.Name{Local: "a"}, "/root/parent/a", 2},
		{xml.Name{Local: "a"}, "/root/parent/a", 2},
		{xml.Name{Local: "ab"}, "/root/parent/ab", 3},
		{xml.Name{Space: "urn:x", Local: "a"}, "/root/parent/{urn:x}a", 4},
		{xml.Name{Space: "urn:x", Local: "a"}, "/root/parent/{urn:x}a", 4},
		{xml.Name{Space: "urn:y", Local: "a"}, "/root/parent/{urn:y}a", 5},
		{xml.Name{Local: "a"}, "/root/parent/a", 6},
	}
	var paths []retainedPath
	for i, sibling := range siblings {
		start := sibling.name
		if sibling.name.Space != "" {
			doc.commitExpandedStart(start, map[string]uint64{"urn:x": 2, "urn:y": 3}[start.Space])
		} else {
			doc.commitStart(start)
		}
		paths = append(paths, doc.retainPathAtDepth(3))
		doc.commitEnd()
		if got := len(doc.retainedPaths.nodes); got != sibling.nodes {
			t.Fatalf("after sibling %d retained nodes = %d, want %d", i, got, sibling.nodes)
		}
	}
	if got, want := len(doc.retainedPaths.namespaces), 2; got != want {
		t.Fatalf("retained namespace headers = %d, want %d", got, want)
	}
	doc.commitEnd()
	doc.commitStart(xml.Name{Local: "other"})
	doc.commitStart(xml.Name{Local: "a"})
	paths = append(paths, doc.retainPathAtDepth(3))
	siblings = append(siblings, sibling{want: "/root/other/a"})
	for i, path := range paths {
		if got := doc.retainedPathString(path); got != siblings[i].want {
			t.Fatalf("retained path %d = %q, want %q", i, got, siblings[i].want)
		}
	}
}

func TestXMLDocumentResetDropsOversizedPathNamespaceState(t *testing.T) {
	t.Parallel()

	var doc xmlDocument[struct{}]
	for i := range maxRetainedSliceCap + 1 {
		doc.commitExpandedStart(xml.Name{Space: fmt.Sprintf("urn:%d", i), Local: "n"}, uint64(i+2))
	}
	_ = doc.retainPathAtDepth(doc.depth())
	if len(doc.retainedPaths.namespaces) <= maxRetainedSliceCap {
		t.Fatal("test setup did not grow retained path namespace state past the reset limit")
	}
	if len(doc.retainedPaths.namespaceScratch) != 0 {
		t.Fatal("path namespace scratch retained keys after encoding")
	}

	doc.reset()
	if cap(doc.retainedPaths.namespaces) != 0 || doc.retainedPaths.namespaceScratch != nil {
		t.Fatal("reset retained oversized path namespace state")
	}
}

func TestXMLSyntaxDiagnosticParity(t *testing.T) {
	rt, err := compileSources([]source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="a" type="xs:anyType"/>
</xs:schema>`))})

	if err != nil {
		t.Fatal(err)
	}

	tests := []string{
		`<a/><p:b/>`,
		`<a/><p:b xmlns:p="urn:test"/>`,
		`<a/><p:b xmlns:q="urn:test"/>`,
		`<a/><b p:id="1"/>`,
	}
	for _, input := range tests {
		t.Run(input, func(t *testing.T) {
			preflightErr := CheckXMLWellFormed(strings.NewReader(input), Options{})
			session, err := newSessionForTest(rt, Options{})
			if err != nil {
				t.Fatal(err)
			}
			validationErr := session.Validate(strings.NewReader(input))
			if preflightErr == nil || validationErr == nil {
				t.Fatalf("errors = preflight %v, validation %v", preflightErr, validationErr)
			}
			if preflightErr.Error() != validationErr.Error() {
				t.Fatalf("diagnostics differ:\npreflight: %v\nvalidation: %v", preflightErr, validationErr)
			}
		})
	}
}
