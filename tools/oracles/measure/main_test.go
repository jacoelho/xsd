package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/corpus"
)

const (
	testDigest  = "sha256:inputs"
	testDate    = "2026-11-24"
	testProfile = `{"providers":{"xerces":"Xerces-J 2.12.2","dotnet":".NET 10.0.14","xmlschema":"xmlschema 4.3.2","libxml2":"libxml2 2.9.13"},"date":"2026-11-19","image":"` + testDigest + `"}`
)

func writeTestTree(t *testing.T, files map[string]string) {
	t.Helper()
	for name, data := range files {
		path := filepath.Join("tests", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func readTestTree(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("tests", name)) //nolint:gosec // The test reads files it wrote under its own directory.
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBuildModeTakesNoMeasurementArgument(t *testing.T) {
	for _, argv := range [][]string{
		{"-build", "-cache", "/nonexistent"},
		{"-build", "-j", "2"},
		{"-build", "project/a"},
		{"-cache", "/nonexistent", "-build"},
		{"-j", "2", "-build"},
	} {
		if err := run(argv); err == nil {
			t.Errorf("run(%q) = nil, want an argument error", argv)
		}
	}
}

func TestSelectCasesAcceptsOnlyMeasuredCases(t *testing.T) {
	inv := corpus.Inventory{Cases: []corpus.Case{
		{ID: "project/a", ExpectedSource: corpus.SourceProject},
		{ID: "w3c/s/t.xml/overridden", ExpectedSource: corpus.SourceW3C, Schema: &corpus.Schema{Expected: corpus.ExpectedInvalid, Oracle: map[corpus.Source]corpus.Provenance{corpus.SourceW3C: {Expected: corpus.ExpectedValid, Reason: "r"}}}},
		{ID: "w3c/s/t.xml/upstream", ExpectedSource: corpus.SourceW3C, Schema: &corpus.Schema{Expected: corpus.ExpectedValid}},
	}}

	every, all, err := selectCases(&inv, nil)
	if err != nil || !all || len(every) != 2 || every[0].ID != "project/a" || every[1].ID != "w3c/s/t.xml/overridden" {
		t.Fatalf("selectCases(nil) = %v, %v, %v; want project/a and the overridden W3C case, all", every, all, err)
	}
	if _, all, err := selectCases(&inv, []string{"w3c/s/t.xml/overridden", "project/a"}); err != nil || !all {
		t.Fatalf("selectCases(every member) all = %v, error = %v; want true, nil", all, err)
	}
	if _, _, err := selectCases(&inv, []string{"w3c/s/t.xml/upstream"}); err == nil || !strings.Contains(err.Error(), "is not a measured case") {
		t.Fatalf("selectCases(upstream W3C case) error = %v, want not a measured case", err)
	}
}

func snapshotTestTree(t *testing.T) map[string]string {
	t.Helper()
	files := make(map[string]string)
	err := filepath.WalkDir("tests", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // The path comes from walking the test's own temporary tree.
		files[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// countingRun returns a fake run.sh that appends a line to run-calls in the
// working directory on each invocation and then runs body.
func countingRun(body string) string {
	return "#!/bin/sh\necho \"$*\" >> run-calls\n" + body
}

func runCalls(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile("run-calls")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func schemaCase(t *testing.T, id string) *corpus.Case {
	t.Helper()
	file := strings.ReplaceAll(id, "/", "-") + ".xsd"
	writeTestTree(t, map[string]string{file: "<schema/>"})
	return &corpus.Case{ID: id, ExpectedSource: corpus.SourceProject, Schema: &corpus.Schema{Expected: corpus.ExpectedValid, Documents: []corpus.Document{{File: file}}}}
}

// passingRun is a fake run.sh that prints, for every provider, a schema-valid
// verdict for a schema and a valid verdict when its last argument is an
// instance.
const passingRun = "verdict=schema-valid\ncase \"$*\" in *.xml) verdict=valid ;; esac\n" +
	"printf 'oracle\\tversion\\tverdict\\tmessage\\n" +
	"xerces\\tX\\t%s\\t\\n" +
	"dotnet\\tD\\t%s\\t\\n" +
	"libxml2\\tL\\t%s\\t\\n" +
	"xmlschema\\tP\\t%s\\t\\n' \"$verdict\" \"$verdict\" \"$verdict\" \"$verdict\"\n"
