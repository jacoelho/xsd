package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jacoelho/xsd/internal/corpus"
)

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
		Schema:         &corpus.Schema{Expected: corpus.ExpectedValid, Documents: []corpus.Document{{File: "corpus/case/main/a.xsd"}}},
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
