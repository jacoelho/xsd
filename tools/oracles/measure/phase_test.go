package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/corpus"
)

func TestMeasureCaseRejectsProviderVersionChangeBetweenPhases(t *testing.T) {
	installFakeDocker(t, countingRun(`case "$*" in
	*.xml) `+passingRun+` ;;
	*) `+xmlschemaRun("P2\\tschema-valid\\t")+` ;;
esac
`))
	c := schemaCase(t, "project/a")
	writeTestTree(t, map[string]string{"one.xml": "<one/>"})
	c.Instances = []corpus.Instance{{TestName: "first", File: "one.xml", Expected: corpus.ExpectedValid}}
	m := &measurer{digest: testDigest, cache: t.TempDir()}
	_, err := m.measureCase(t.Context(), turn{slot: "slot"}, c)
	if err == nil || !strings.Contains(err.Error(), "phase first") || !strings.Contains(err.Error(), `xmlschema version "P2" and "P"`) {
		t.Fatalf("measureCase() error = %v, want both xmlschema versions and the conflicting phase", err)
	}
}

func TestMountRootCoversDeclaredFiles(t *testing.T) {
	installFakeDocker(t, countingRun(passingRun))
	writeTestTree(t, map[string]string{
		"corpus/case/main/a.xsd":     "<a/>",
		"corpus/case/main/i.xml":     "<i/>",
		"corpus/case/shared/dep.xsd": "<d/>",
		"corpus/other/x.xsd":         "<x/>",
	})
	c := &corpus.Case{
		ID:             "project/a",
		ExpectedSource: corpus.SourceProject,
		Schema:         &corpus.Schema{Expected: corpus.ExpectedValid, Documents: []corpus.File{{File: "corpus/case/main/a.xsd"}}},
		Instances:      []corpus.Instance{{TestName: "i", File: "corpus/case/main/i.xml", Expected: corpus.ExpectedValid}},
		Files:          []corpus.File{{File: "corpus/case/shared/dep.xsd", Role: "dependency"}},
	}
	m := &measurer{digest: testDigest, cache: t.TempDir()}

	if _, err := m.measureCase(context.Background(), turn{slot: "slot"}, c); err != nil {
		t.Fatalf("measureCase() error = %v", err)
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(filepath.Join(wd, "tests", "corpus", "case"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"--root " + root + " tests/corpus/case/main/a.xsd",
		"--root " + root + " tests/corpus/case/main/a.xsd tests/corpus/case/main/i.xml",
	}
	if got := runCalls(t); !slices.Equal(got, want) {
		t.Fatalf("run.sh calls = %q, want %q", got, want)
	}
}
