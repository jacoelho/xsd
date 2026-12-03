package main

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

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
		path := filepath.Join("tests", filepath.FromSlash(name))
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
	data, err := os.ReadFile(filepath.Join("tests", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRecordMeasuresACaseOfAShardWithNoObservationFile(t *testing.T) {
	t.Chdir(t.TempDir())
	const keptRow = "project/a\tschema\txerces\tschema-valid\t\n"
	writeTestTree(t, map[string]string{
		corpus.IndexPath:                  `{"version":"2.0","specification":"XSD 1.0","shards":["project/top-level","project/area"]}`,
		"manifest/project/top-level.json": `{"cases":[{"id":"project/a","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/a.xsd"}]}}]}`,
		"manifest/project/area.json":      `{"cases":[{"id":"project/area/b","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/b.xsd"}]}}]}`,
		corpus.ProfilePath:                `{"providers":{"xerces":"Xerces-J 2.12.2","dotnet":".NET 10.0.14","xmlschema":"xmlschema 4.3.2","libxml2":"libxml2 2.9.13"},"date":"2026-11-19","image":"` + testDigest + `"}`,
		"oracles/top-level.tsv":           keptRow,
	})
	inv, err := corpus.LoadInventory(os.DirFS("tests"))
	if err != nil {
		t.Fatal(err)
	}
	measured := everyProvider(corpus.Row{CaseID: "project/area/b", Phase: corpus.SchemaPhase, Verdict: corpus.SchemaInvalid, Message: "b.xsd:1: bad"})
	results := map[string]caseResult{"project/area/b": {
		versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2"},
		rows:     measured,
	}}

	if err := record(&inv, results, false, testDigest, testDate); err != nil {
		t.Fatalf("record() error = %v", err)
	}

	if got, want := readTestTree(t, "oracles/area.tsv"), rowLines(measured); got != want {
		t.Fatalf("oracles/area.tsv = %q, want %q", got, want)
	}
	if got := readTestTree(t, "oracles/top-level.tsv"); got != keptRow {
		t.Fatalf("oracles/top-level.tsv = %q, want %q", got, keptRow)
	}
}

func TestRecordPartialRunDropsRowsOfRemovedCases(t *testing.T) {
	t.Chdir(t.TempDir())
	const keptRow = "project/a\tschema\txerces\tschema-valid\t\n"
	writeTestTree(t, map[string]string{
		corpus.IndexPath:                  `{"version":"2.0","specification":"XSD 1.0","shards":["project/top-level"]}`,
		"manifest/project/top-level.json": `{"cases":[{"id":"project/a","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/a.xsd"}]}},{"id":"project/renamed","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/r.xsd"}]}}]}`,
		corpus.ProfilePath:                `{"providers":{"xerces":"Xerces-J 2.12.2","dotnet":".NET 10.0.14","xmlschema":"xmlschema 4.3.2","libxml2":"libxml2 2.9.13"},"date":"2026-11-19","image":"` + testDigest + `"}`,
		"oracles/top-level.tsv":           keptRow + "project/old-name\tschema\txerces\tschema-valid\t\n",
	})
	inv, err := corpus.LoadInventory(os.DirFS("tests"))
	if err != nil {
		t.Fatal(err)
	}
	measured := everyProvider(corpus.Row{CaseID: "project/renamed", Phase: corpus.SchemaPhase, Verdict: corpus.SchemaValid})
	results := map[string]caseResult{"project/renamed": {
		versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2"},
		rows:     measured,
	}}

	if err := record(&inv, results, false, testDigest, testDate); err != nil {
		t.Fatalf("record() error = %v", err)
	}

	if got, want := readTestTree(t, "oracles/top-level.tsv"), keptRow+rowLines(measured); got != want {
		t.Fatalf("oracles/top-level.tsv = %q, want %q", got, want)
	}
}

func TestRecordPartialRunKeepsW3COverrideRowsAndDropsRowsOfUnmeasuredW3CCases(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		overrideRow = "w3c/msMeta/Regex_w3c.xml/overridden\tschema\txerces\tschema-valid\t\n"
		upstreamRow = "w3c/msMeta/Regex_w3c.xml/upstream\tschema\txerces\tschema-valid\t\n"
	)
	writeTestTree(t, map[string]string{
		corpus.IndexPath:                  `{"version":"2.0","specification":"XSD 1.0","shards":["project/top-level","w3c/msMeta/Regex_w3c"]}`,
		"manifest/project/top-level.json": `{"cases":[{"id":"project/a","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/a.xsd"}]}}]}`,
		"manifest/w3c/msMeta/Regex_w3c.json": `{"cases":[` +
			`{"id":"w3c/msMeta/Regex_w3c.xml/overridden","expectedSource":"w3c","schema":{"expected":"invalid","documents":[{"file":"corpus/o.xsd"}],"oracle":{"w3c":{"expected":"valid","reason":"r"}}}},` +
			`{"id":"w3c/msMeta/Regex_w3c.xml/upstream","expectedSource":"w3c","schema":{"expected":"valid","documents":[{"file":"corpus/u.xsd"}]}}]}`,
		corpus.ProfilePath:      `{"providers":{"xerces":"Xerces-J 2.12.2","dotnet":".NET 10.0.14","xmlschema":"xmlschema 4.3.2","libxml2":"libxml2 2.9.13"},"date":"2026-11-19","image":"` + testDigest + `"}`,
		"oracles/top-level.tsv": "",
		"oracles/w3c.tsv":       overrideRow + upstreamRow,
	})
	inv, err := corpus.LoadInventory(os.DirFS("tests"))
	if err != nil {
		t.Fatal(err)
	}
	measured := everyProvider(corpus.Row{CaseID: "project/a", Phase: corpus.SchemaPhase, Verdict: corpus.SchemaValid})
	results := map[string]caseResult{"project/a": {
		versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2"},
		rows:     measured,
	}}

	if err := record(&inv, results, false, testDigest, testDate); err != nil {
		t.Fatalf("record() error = %v", err)
	}

	if got := readTestTree(t, "oracles/w3c.tsv"); got != overrideRow {
		t.Fatalf("oracles/w3c.tsv = %q, want only the overridden case's row %q", got, overrideRow)
	}
	if got, want := readTestTree(t, "oracles/top-level.tsv"), rowLines(measured); got != want {
		t.Fatalf("oracles/top-level.tsv = %q, want %q", got, want)
	}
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

func TestRecordRefusesAPartialRunAgainstAnotherProfileWithoutWriting(t *testing.T) {
	tests := []struct {
		name     string
		digest   string
		versions map[corpus.Provider]string
	}{
		{"image digest", "sha256:other", map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2"}},
		{"provider version", testDigest, map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.3"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			writeTestTree(t, map[string]string{
				corpus.IndexPath:                  `{"version":"2.0","specification":"XSD 1.0","shards":["project/top-level","project/area"]}`,
				"manifest/project/top-level.json": `{"cases":[{"id":"project/a","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/a.xsd"}]}}]}`,
				"manifest/project/area.json":      `{"cases":[{"id":"project/area/b","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/b.xsd"}]}}]}`,
				corpus.ProfilePath:                `{"providers":{"xerces":"Xerces-J 2.12.2","dotnet":".NET 10.0.14","xmlschema":"xmlschema 4.3.2","libxml2":"libxml2 2.9.13"},"date":"2026-11-19","image":"` + testDigest + `"}`,
				"oracles/top-level.tsv":           "project/a\tschema\txerces\tschema-valid\t\n",
			})
			inv, err := corpus.LoadInventory(os.DirFS("tests"))
			if err != nil {
				t.Fatal(err)
			}
			before := snapshotTestTree(t)
			results := map[string]caseResult{"project/area/b": {
				versions: tt.versions,
				rows:     everyProvider(corpus.Row{CaseID: "project/area/b", Phase: corpus.SchemaPhase, Verdict: corpus.SchemaValid}),
			}}

			if err := record(&inv, results, false, tt.digest, testDate); err == nil {
				t.Fatal("record() error = nil, want a profile mismatch")
			}

			if after := snapshotTestTree(t); !maps.Equal(after, before) {
				t.Fatalf("tree after refused run = %q, want %q", after, before)
			}
		})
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

func TestBuildContextHoldsExactlyTheInputsRelativeToTheContextRoot(t *testing.T) {
	inputs := []imageInput{
		{path: "tools/oracles/Dockerfile", data: []byte("FROM scratch\n")},
		{path: "tools/oracles/libxml2/oracle.sh", data: []byte("#!/bin/sh\n")},
	}
	data, err := buildContext("tools/oracles", inputs)
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		name string
		mode int64
		data string
	}
	var got []entry
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, entry{hdr.Name, hdr.Mode, string(body)})
	}
	want := []entry{{"Dockerfile", 0o755, "FROM scratch\n"}, {"libxml2/oracle.sh", 0o755, "#!/bin/sh\n"}}
	if !slices.Equal(got, want) {
		t.Fatalf("build context = %+v, want %+v", got, want)
	}
}

func TestCacheKeyChangesWithTheBytesOfEveryRunFile(t *testing.T) {
	t.Chdir(t.TempDir())
	files := map[string]string{"a.xsd": "<a/>", "b.xsd": "<b/>", "i.xml": "<i/>"}
	writeTestTree(t, files)
	c := &corpus.Case{ID: "project/a", Schema: &corpus.Schema{Documents: []corpus.Document{{File: "a.xsd"}, {File: "b.xsd"}}}}
	in, err := phaseInputs(c, "i.xml")
	if err != nil {
		t.Fatal(err)
	}
	base, err := new(fileDigests).cacheKey(testDigest, c, in)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		writeTestTree(t, map[string]string{name: data + " "})
		got, err := new(fileDigests).cacheKey(testDigest, c, in)
		if err != nil {
			t.Fatal(err)
		}
		if got == base {
			t.Errorf("cacheKey() after changing %s = the key before", name)
		}
		writeTestTree(t, map[string]string{name: data})
	}
}

func TestCacheKeyIsTheSameForIdenticalCheckoutsAtDifferentPaths(t *testing.T) {
	c := &corpus.Case{ID: "project/a", Schema: &corpus.Schema{Documents: []corpus.Document{{File: "a/a.xsd"}}}}
	keyAt := func(dir string) string {
		t.Helper()
		t.Chdir(dir)
		writeTestTree(t, map[string]string{"a/a.xsd": "<a/>", "a/b.xsd": "<b/>"})
		in, err := phaseInputs(c, "")
		if err != nil {
			t.Fatal(err)
		}
		key, err := new(fileDigests).cacheKey(testDigest, c, in)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	first, second := keyAt(t.TempDir()), keyAt(t.TempDir())
	if first != second {
		t.Fatalf("cacheKey() differs between checkouts: %s and %s", first, second)
	}
}

func TestCacheKeyCoversUndeclaredFilesUnderMountRoot(t *testing.T) {
	parent := t.TempDir()
	mustWrite := func(rel, data string) {
		t.Helper()
		name := filepath.Join(parent, rel)
		if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	keyOf := func(c *corpus.Case) (string, runInputs) {
		t.Helper()
		in, err := phaseInputs(c, "")
		if err != nil {
			t.Fatal(err)
		}
		key, err := new(fileDigests).cacheKey(testDigest, c, in)
		if err != nil {
			t.Fatal(err)
		}
		return key, in
	}
	schemaCase := func(files ...string) *corpus.Case {
		c := &corpus.Case{ID: "x", Schema: &corpus.Schema{}}
		for _, f := range files {
			c.Schema.Documents = append(c.Schema.Documents, corpus.Document{File: f})
		}
		return c
	}
	if err := os.MkdirAll(filepath.Join(parent, "tests"), 0o750); err != nil {
		t.Fatal(err)
	}
	t.Chdir(parent)

	t.Run("sibling imported but not declared", func(t *testing.T) {
		mustWrite("tests/dir/a.xsd", "<a/>")
		mustWrite("tests/dir/b.xsd", "<b/>")
		c := schemaCase("dir/a.xsd")
		base, _ := keyOf(c)
		if again, _ := keyOf(c); again != base {
			t.Fatal("key changed with nothing changed")
		}
		mustWrite("tests/dir/b.xsd", "<b2/>")
		if got, _ := keyOf(c); got == base {
			t.Error("key ignores an undeclared sibling under the root")
		}
	})
	t.Run("undeclared file in a directory between declared files", func(t *testing.T) {
		mustWrite("tests/dir/s1/a.xsd", "<a/>")
		mustWrite("tests/dir/s2/b.xsd", "<b/>")
		mustWrite("tests/dir/s3/c.xsd", "<c/>")
		c := schemaCase("dir/s1/a.xsd", "dir/s2/b.xsd")
		base, in := keyOf(c)
		want, err := filepath.EvalSymlinks(filepath.Join(parent, "tests", "dir"))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(in.args()[:2], []string{"--root", want}) {
			t.Errorf("args() = %q, want --root %s first", in.args(), want)
		}
		mustWrite("tests/dir/s3/c.xsd", "<c2/>")
		if got, _ := keyOf(c); got == base {
			t.Error("key ignores an undeclared file under the deepest common directory")
		}
	})
	t.Run("file outside the root", func(t *testing.T) {
		mustWrite("tests/dir/a.xsd", "<a/>")
		mustWrite("tests/outside.xsd", "<o/>")
		c := schemaCase("dir/a.xsd")
		base, _ := keyOf(c)
		mustWrite("tests/outside.xsd", "<o2/>")
		if got, _ := keyOf(c); got != base {
			t.Error("key changed with an undeclared file outside the root")
		}
	})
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

func installFakeDocker(t *testing.T, runScript string) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	calls := filepath.Join(dir, "docker-calls")
	bin := filepath.Join(dir, "bin")
	scripts := map[string]string{
		filepath.Join(bin, "docker"):                "#!/bin/sh\necho \"$*\" >> '" + calls + "'\n",
		filepath.Join("tools", "oracles", "run.sh"): runScript,
	}
	for name, body := range scripts {
		if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o700); err != nil { //nolint:gosec // The fake commands must be executable.
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

func dockerCalls(t *testing.T, calls string) []string {
	t.Helper()
	data, err := os.ReadFile(calls) //nolint:gosec // The path is the test's own temporary file.
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestRunOraclesInterruptedRemovesTheSlotContainersOnce(t *testing.T) {
	calls := installFakeDocker(t, "#!/bin/sh\necho started\nexec sleep 60\n")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	if _, err := runOracles(ctx, "slot", []string{"a.xsd"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("runOracles() error = %v, want a deadline", err)
	}

	if got, want := dockerCalls(t, calls), []string{"ps --all --no-trunc --format {{.ID}}\t{{.Image}}"}; !slices.Equal(got, want) {
		t.Fatalf("docker calls = %q, want %q", got, want)
	}
}

func TestRunOraclesThatNeverStartedRemovesNoContainers(t *testing.T) {
	calls := installFakeDocker(t, "#!/bin/sh\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := runOracles(ctx, "slot", []string{"a.xsd"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("runOracles() error = %v, want a cancellation", err)
	}

	if got := dockerCalls(t, calls); got != nil {
		t.Fatalf("docker calls = %q, want none", got)
	}
}

func TestRecordAllRewritesEveryFileAndTheProfile(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTestTree(t, map[string]string{
		corpus.IndexPath:                  `{"version":"2.0","specification":"XSD 1.0","shards":["project/top-level","project/area"]}`,
		"manifest/project/top-level.json": `{"cases":[{"id":"project/a","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/a.xsd"}]}}]}`,
		"manifest/project/area.json":      `{"cases":[{"id":"project/area/b","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/b.xsd"}]}}]}`,
		corpus.ProfilePath:                testProfile,
		"oracles/top-level.tsv":           "project/a\tschema\txerces\tschema-invalid\told\nproject/removed\tschema\txerces\tschema-valid\t\n",
		"oracles/area.tsv":                "project/area/b\tschema\txerces\tschema-invalid\told\n",
	})
	inv, err := corpus.LoadInventory(os.DirFS("tests"))
	if err != nil {
		t.Fatal(err)
	}
	rowsA := everyProvider(corpus.Row{CaseID: "project/a", Phase: corpus.SchemaPhase, Verdict: corpus.SchemaValid})
	rowsB := everyProvider(corpus.Row{CaseID: "project/area/b", Phase: corpus.SchemaPhase, Verdict: corpus.SchemaInvalid, Message: "b.xsd:2: bad"})
	results := map[string]caseResult{
		"project/a":      {versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.3", corpus.DotNet: ".NET 10.0.15"}, rows: rowsA},
		"project/area/b": {versions: map[corpus.Provider]string{corpus.XMLSchema: "xmlschema 4.3.3", corpus.LibXML2: "libxml2 2.9.14"}, rows: rowsB},
	}

	if err := record(&inv, results, true, "sha256:new", testDate); err != nil {
		t.Fatalf("record() error = %v", err)
	}

	want := map[string]string{
		"oracles/top-level.tsv": rowLines(rowsA),
		"oracles/area.tsv":      rowLines(rowsB),
		corpus.ProfilePath: `{
  "providers": {
    "dotnet": ".NET 10.0.15",
    "libxml2": "libxml2 2.9.14",
    "xerces": "Xerces-J 2.12.3",
    "xmlschema": "xmlschema 4.3.3"
  },
  "date": "2026-11-24",
  "image": "sha256:new"
}
`,
	}
	for name, data := range want {
		if got := readTestTree(t, name); got != data {
			t.Errorf("%s = %q, want %q", name, got, data)
		}
	}
}

// everyProvider returns r once for each provider, in the order an observation
// file lists them.
func everyProvider(r corpus.Row) []corpus.Row {
	providers := []corpus.Provider{corpus.DotNet, corpus.LibXML2, corpus.Xerces, corpus.XMLSchema}
	rows := make([]corpus.Row, 0, len(providers))
	for _, p := range providers {
		r.Provider = p
		rows = append(rows, r)
	}
	return rows
}

// rowLines returns the observation file text of rows.
func rowLines(rows []corpus.Row) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(strings.Join([]string{r.CaseID, r.Phase, string(r.Provider), string(r.Verdict), r.Message}, "\t") + "\n")
	}
	return b.String()
}

func TestRecordRefusesRowsOutsideTheMeasuredRowRuleWithoutWriting(t *testing.T) {
	schema := corpus.Row{CaseID: "project/a", Phase: corpus.SchemaPhase, Verdict: corpus.SchemaInvalid, Message: "a.xsd:1: bad"}
	instance := corpus.Row{CaseID: "project/a", Phase: "i1", Provider: corpus.Xerces, Verdict: corpus.Valid}
	tests := []struct {
		name string
		rows []corpus.Row
		want string
	}{
		{"instance row of a provider that rejected the schema", append(everyProvider(schema), instance), "project/a\ti1\txerces names no phase of a measured case"},
		{"schema phase without a row for every provider", everyProvider(schema)[1:], `has no row for phase "schema" provider dotnet`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			writeTestTree(t, map[string]string{
				corpus.IndexPath:                  `{"version":"2.0","specification":"XSD 1.0","shards":["project/top-level"]}`,
				"manifest/project/top-level.json": `{"cases":[{"id":"project/a","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/a.xsd"}]},"instances":[{"testName":"i1","file":"corpus/i1.xml","expected":"valid"}]}]}`,
				corpus.ProfilePath:                testProfile,
				"oracles/top-level.tsv":           "",
			})
			inv, err := corpus.LoadInventory(os.DirFS("tests"))
			if err != nil {
				t.Fatal(err)
			}
			before := snapshotTestTree(t)
			results := map[string]caseResult{"project/a": {versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2"}, rows: tt.rows}}

			if err := record(&inv, results, false, testDigest, testDate); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("record() error = %v, want containing %q", err, tt.want)
			}

			if after := snapshotTestTree(t); !maps.Equal(after, before) {
				t.Fatalf("tree after refused run = %q, want %q", after, before)
			}
		})
	}
}

func TestRecordWritesNothingWhenAnyOutputFileDoesNotValidate(t *testing.T) {
	tests := []struct {
		name     string
		all      bool
		versions map[corpus.Provider]string
		message  string
		want     string
	}{
		{"row of the last file", false, map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2"}, "b.xsd:1:\tbad", "a tab or a line break in its message"},
		{"profile without a provider version", true, map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2"}, "", "has no version for dotnet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			writeTestTree(t, map[string]string{
				corpus.IndexPath:                  `{"version":"2.0","specification":"XSD 1.0","shards":["project/top-level","project/zz"]}`,
				"manifest/project/top-level.json": `{"cases":[{"id":"project/a","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/a.xsd"}]}}]}`,
				"manifest/project/zz.json":        `{"cases":[{"id":"project/zz/b","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/b.xsd"}]}}]}`,
				corpus.ProfilePath:                testProfile,
				"oracles/top-level.tsv":           "project/a\tschema\txerces\tschema-invalid\told\n",
				"oracles/zz.tsv":                  "",
			})
			inv, err := corpus.LoadInventory(os.DirFS("tests"))
			if err != nil {
				t.Fatal(err)
			}
			before := snapshotTestTree(t)
			results := map[string]caseResult{
				"project/a":    {versions: tt.versions, rows: everyProvider(corpus.Row{CaseID: "project/a", Phase: corpus.SchemaPhase, Verdict: corpus.SchemaValid})},
				"project/zz/b": {versions: tt.versions, rows: everyProvider(corpus.Row{CaseID: "project/zz/b", Phase: corpus.SchemaPhase, Verdict: corpus.SchemaInvalid, Message: tt.message})},
			}

			if err := record(&inv, results, tt.all, testDigest, testDate); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("record() error = %v, want containing %q", err, tt.want)
			}

			if after := snapshotTestTree(t); !maps.Equal(after, before) {
				t.Fatalf("tree after refused run = %q, want %q", after, before)
			}
		})
	}
}

func TestParseRunReturnsRowsAndReportedVersions(t *testing.T) {
	out := "oracle\tversion\tverdict\tmessage\n" +
		"xerces\tXerces-J 2.12.2\tvalid\t\n" +
		"dotnet\t.NET 10.0.14\tinvalid\ti.xml:3: bad value\n" +
		"libxml2\t?\terror\tno output\n" +
		"xmlschema\t4.3.2\tblocked\tnon-file reference\n"

	run, err := parseRun("project/a", "i", corpus.Providers(), []byte(out))
	if err != nil {
		t.Fatalf("parseRun() error = %v", err)
	}

	wantRows := []corpus.Row{
		{CaseID: "project/a", Phase: "i", Provider: corpus.Xerces, Verdict: corpus.Valid},
		{CaseID: "project/a", Phase: "i", Provider: corpus.DotNet, Verdict: corpus.Invalid, Message: "i.xml:3: bad value"},
		{CaseID: "project/a", Phase: "i", Provider: corpus.LibXML2, Verdict: corpus.Error, Message: "no output"},
		{CaseID: "project/a", Phase: "i", Provider: corpus.XMLSchema, Verdict: corpus.Blocked, Message: "non-file reference"},
	}
	if !slices.Equal(run.rows, wantRows) {
		t.Errorf("rows = %+v, want %+v", run.rows, wantRows)
	}
	wantVersions := map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2", corpus.DotNet: ".NET 10.0.14", corpus.XMLSchema: "4.3.2"}
	if !maps.Equal(run.versions, wantVersions) {
		t.Errorf("versions = %v, want %v", run.versions, wantVersions)
	}
	if !run.errored {
		t.Error("errored = false, want true for a run with an error verdict")
	}
}

func TestParseRunYieldsNoRowForAProviderThePhaseIsNotMeasuredWith(t *testing.T) {
	out := "oracle\tversion\tverdict\tmessage\n" +
		"xerces\tXerces-J 2.12.2\tvalid\t\n" +
		"dotnet\t.NET 10.0.14\tschema-invalid\ta.xsd:1: bad\n" +
		"libxml2\t2.9.13\tschema-invalid\ta.xsd:1: bad\n" +
		"xmlschema\t4.3.2\tinvalid\ti.xml:2: bad\n"
	accepted := []corpus.Provider{corpus.Xerces, corpus.XMLSchema}

	run, err := parseRun("project/a", "i", accepted, []byte(out))
	if err != nil {
		t.Fatalf("parseRun() error = %v", err)
	}

	wantRows := []corpus.Row{
		{CaseID: "project/a", Phase: "i", Provider: corpus.Xerces, Verdict: corpus.Valid},
		{CaseID: "project/a", Phase: "i", Provider: corpus.XMLSchema, Verdict: corpus.Invalid, Message: "i.xml:2: bad"},
	}
	if !slices.Equal(run.rows, wantRows) {
		t.Errorf("rows = %+v, want %+v", run.rows, wantRows)
	}
	if len(run.versions) != 4 {
		t.Errorf("versions = %v, want one for each provider that reported", run.versions)
	}
	if run.errored {
		t.Error("errored = true for a run without an error verdict")
	}

	if _, err := parseRun("project/a", "i", corpus.Providers(), []byte(out)); err == nil || !strings.Contains(err.Error(), `schema verdict "schema-invalid" in instance phase "i"`) {
		t.Errorf("parseRun() error = %v, want the schema verdict of a provider the instance is measured with refused", err)
	}
}

func TestParseRunReportsAnErrorVerdictOfAProviderThePhaseIsNotMeasuredWith(t *testing.T) {
	out := "oracle\tversion\tverdict\tmessage\n" +
		"xerces\tXerces-J 2.12.2\tvalid\t\n" +
		"dotnet\t?\terror\ttimeout\n" +
		"libxml2\t2.9.13\tvalid\t\n" +
		"xmlschema\t4.3.2\tvalid\t\n"

	run, err := parseRun("project/a", "i", []corpus.Provider{corpus.Xerces}, []byte(out))

	if err != nil || !run.errored || len(run.rows) != 1 {
		t.Fatalf("parseRun() = %+v, %v; want one row and errored", run, err)
	}
}

func TestParseRunRejectsMalformedOutput(t *testing.T) {
	const header = "oracle\tversion\tverdict\tmessage\n"
	const rest = "dotnet\tv\tvalid\t\nlibxml2\tv\tvalid\t\nxmlschema\tv\tvalid\t\n"
	for _, tt := range []struct {
		name, out, want string
	}{
		{name: "other header", out: "oracle\tverdict\tmessage\nxerces\tv\tvalid\t\n" + rest, want: "unexpected run.sh output"},
		{name: "missing provider", out: header + rest, want: "unexpected run.sh output"},
		{name: "tab in message", out: header + "xerces\tv\tinvalid\ta\tb\n" + rest, want: "has 5 fields, want 4"},
		{name: "unknown provider", out: header + "saxon\tv\tvalid\t\n" + rest, want: `unknown provider "saxon"`},
		{name: "unknown verdict", out: header + "xerces\tv\taccepted\t\n" + rest, want: `unknown verdict "accepted"`},
		{name: "substituted provider", out: header + "xerces\tv\tvalid\t\nxerces\tv\tvalid\t\nlibxml2\tv\tvalid\t\nxmlschema\tv\tvalid\t\n", want: "run.sh reported xerces twice"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseRun("project/a", "i", corpus.Providers(), []byte(tt.out)); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("parseRun() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestProviderVersionsMergesAgreeingRuns(t *testing.T) {
	results := map[string]caseResult{
		"project/a": {versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2", corpus.DotNet: ".NET 10.0.14"}},
		"project/b": {versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2", corpus.LibXML2: "libxml2 2.9.13"}},
		"project/c": {},
	}

	got, err := providerVersions(results)

	want := map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2", corpus.DotNet: ".NET 10.0.14", corpus.LibXML2: "libxml2 2.9.13"}
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("providerVersions() = %v, %v; want %v", got, err, want)
	}
}

func TestProviderVersionsRejectsTwoVersionsOfOneProvider(t *testing.T) {
	results := map[string]caseResult{
		"project/a": {versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2"}},
		"project/b": {versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.3"}},
	}

	if got, err := providerVersions(results); err == nil || !strings.Contains(err.Error(), "reported xerces version") {
		t.Fatalf("providerVersions() = %v, %v; want two xerces versions refused", got, err)
	}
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

func TestMeasureAllStartsNoCaseAfterTheFirstFailure(t *testing.T) {
	installFakeDocker(t, countingRun("echo broken >&2\nexit 1\n"))
	cases := []*corpus.Case{schemaCase(t, "project/a"), schemaCase(t, "project/b"), schemaCase(t, "project/c")}
	m := &measurer{digest: testDigest, cache: t.TempDir()}

	_, err := m.measureAll(context.Background(), []string{"slot"}, cases)

	if err == nil || !strings.Contains(err.Error(), "project/a: phase schema: run.sh") {
		t.Fatalf("measureAll() error = %v, want the failure of project/a", err)
	}
	if got := runCalls(t); len(got) != 1 {
		t.Fatalf("run.sh calls = %q, want only the first case's", got)
	}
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

func TestMeasurePhaseRunsAndCachesOnlyOnACacheMiss(t *testing.T) {
	installFakeDocker(t, countingRun(passingRun))
	c := schemaCase(t, "project/a")
	m := &measurer{digest: testDigest, cache: t.TempDir()}
	in, err := phaseInputs(c, "")
	if err != nil {
		t.Fatal(err)
	}
	key, err := new(fileDigests).cacheKey(testDigest, c, in)
	if err != nil {
		t.Fatal(err)
	}
	cached := filepath.Join(m.cache, key[:2], key+".tsv")
	measure := func() os.FileInfo {
		t.Helper()
		if _, err := m.measurePhase(context.Background(), turn{slot: "slot"}, c, phase{name: corpus.SchemaPhase}, corpus.Providers()); err != nil {
			t.Fatalf("measurePhase() error = %v", err)
		}
		info, err := os.Stat(cached)
		if err != nil {
			t.Fatalf("cache file: %v", err)
		}
		return info
	}

	miss := measure()
	hit := measure()

	if got := runCalls(t); len(got) != 1 {
		t.Fatalf("run.sh calls = %q, want one, for the miss", got)
	}
	if !os.SameFile(miss, hit) {
		t.Fatal("a cache hit replaced the cache file")
	}
}

func TestMeasurePhaseFailsOnAnUnreadableCacheWithoutRunning(t *testing.T) {
	installFakeDocker(t, countingRun(passingRun))
	c := schemaCase(t, "project/a")
	m := &measurer{digest: testDigest, cache: t.TempDir()}
	in, err := phaseInputs(c, "")
	if err != nil {
		t.Fatal(err)
	}
	key, err := new(fileDigests).cacheKey(testDigest, c, in)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(m.cache, key[:2], key+".tsv"), 0o750); err != nil {
		t.Fatal(err)
	}

	if _, err := m.measurePhase(context.Background(), turn{slot: "slot"}, c, phase{name: corpus.SchemaPhase}, corpus.Providers()); err == nil || !strings.Contains(err.Error(), "read cache") {
		t.Fatalf("measurePhase() error = %v, want a cache read failure", err)
	}
	if got := runCalls(t); got != nil {
		t.Fatalf("run.sh calls = %q, want none", got)
	}
}

// xmlschemaRun is a fake run.sh for a schema that every provider accepts
// except xmlschema, whose version, verdict and message are line.
func xmlschemaRun(line string) string {
	return "printf 'oracle\\tversion\\tverdict\\tmessage\\n" +
		"xerces\\tX\\tschema-valid\\t\\n" +
		"dotnet\\tD\\tschema-valid\\t\\n" +
		"libxml2\\tL\\tschema-valid\\t\\n" +
		"xmlschema\\t" + line + "\\n'\n"
}

func xmlschemaRow(t *testing.T, results map[string]caseResult, id string) corpus.Row {
	t.Helper()
	rows := results[id].rows
	i := slices.IndexFunc(rows, func(r corpus.Row) bool { return r.Provider == corpus.XMLSchema })
	if i < 0 {
		t.Fatalf("rows of %s = %v, want one of xmlschema", id, rows)
	}
	return rows[i]
}

func TestErroredPhaseIsCachedAfterItsRetry(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		message string
	}{
		{name: "provider failure", line: "P\\terror\\tKeyError: k", message: "KeyError: k"},
		{name: "time limit", line: "?\\terror\\ttimed out after 120s", message: "timed out after 120s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			installFakeDocker(t, countingRun(xmlschemaRun(tt.line)))
			cases := []*corpus.Case{schemaCase(t, "project/a")}
			cache := t.TempDir()
			measure := func() []corpus.Row {
				t.Helper()
				m := &measurer{digest: testDigest, cache: cache}
				results, err := m.measureAll(context.Background(), []string{"slot-0", "slot-1"}, cases)
				if err != nil {
					t.Fatalf("measureAll() error = %v", err)
				}
				return results["project/a"].rows
			}

			first := measure()
			second := measure()

			want := corpus.Row{CaseID: "project/a", Phase: corpus.SchemaPhase, Provider: corpus.XMLSchema, Verdict: corpus.Error, Message: tt.message}
			if !slices.Contains(first, want) {
				t.Fatalf("rows = %v, want %v among them", first, want)
			}
			if !slices.Equal(second, first) {
				t.Fatalf("rows of the second measurement = %v, want those of the first, %v", second, first)
			}
			if got := runCalls(t); len(got) != 2 {
				t.Fatalf("run.sh calls = %q, want two: the run beside other slots and the run alone", got)
			}
		})
	}
}

func TestErroredPhaseOfASingleSlotMeasurementRunsOnce(t *testing.T) {
	installFakeDocker(t, countingRun(xmlschemaRun("P\\terror\\tKeyError: k")))
	cases := []*corpus.Case{schemaCase(t, "project/a")}
	m := &measurer{digest: testDigest, cache: t.TempDir()}

	results, err := m.measureAll(context.Background(), []string{"slot"}, cases)
	if err != nil {
		t.Fatalf("measureAll() error = %v", err)
	}

	if got := xmlschemaRow(t, results, "project/a"); got.Verdict != corpus.Error {
		t.Fatalf("xmlschema row = %v, want the error verdict", got)
	}
	if got := runCalls(t); len(got) != 1 {
		t.Fatalf("run.sh calls = %q, want one: no other slot ran beside it", got)
	}
}

func TestErrorBesideOtherSlotsIsMeasuredAgainAlone(t *testing.T) {
	installFakeDocker(t, countingRun(
		"if [ $(wc -l < run-calls) -eq 1 ]; then\n"+
			xmlschemaRun("?\\terror\\ttimed out after 120s")+
			"else\n"+
			xmlschemaRun("P\\tschema-valid\\t")+
			"fi\n"))
	cases := []*corpus.Case{schemaCase(t, "project/a")}
	m := &measurer{digest: testDigest, cache: t.TempDir()}

	results, err := m.measureAll(context.Background(), []string{"slot-0", "slot-1"}, cases)
	if err != nil {
		t.Fatalf("measureAll() error = %v", err)
	}

	if got := xmlschemaRow(t, results, "project/a"); got.Verdict != corpus.SchemaValid {
		t.Fatalf("xmlschema row = %v, want the verdict of the run alone, schema-valid", got)
	}
	if got := runCalls(t); len(got) != 2 {
		t.Fatalf("run.sh calls = %q, want two", got)
	}
}

func TestMeasuringACaseAgainRunsEveryPhaseAndReplacesItsCachedErrorVerdict(t *testing.T) {
	tests := []struct {
		phase string
		file  string
		want  corpus.Verdict
	}{
		{phase: corpus.SchemaPhase, file: "tests/corpus/a.xsd", want: corpus.SchemaValid},
		{phase: "first", file: "tests/corpus/first.xml", want: corpus.Valid},
		{phase: "second", file: "tests/corpus/second.xml", want: corpus.Valid},
	}
	for _, tt := range tests {
		t.Run(tt.phase, func(t *testing.T) {
			installFakeDocker(t, countingRun(`verdict=schema-valid
case "$*" in *.xml) verdict=valid ;; esac
version=P observed=$verdict message=
if [ ! -e recovered ]; then
	case "$*" in *`+tt.file+`) version='?' observed=error message='timed out after 120s' ;; esac
fi
printf 'oracle\tversion\tverdict\tmessage\nxerces\tX\t%s\t\ndotnet\tD\t%s\t\nlibxml2\tL\t%s\t\nxmlschema\t%s\t%s\t%s\n' \
	"$verdict" "$verdict" "$verdict" "$version" "$observed" "$message"
`))
			writeTestTree(t, map[string]string{
				"corpus/a.xsd":      "<a/>",
				"corpus/first.xml":  "<first/>",
				"corpus/second.xml": "<second/>",
			})
			cases := []*corpus.Case{{
				ID:             "project/a",
				ExpectedSource: corpus.SourceProject,
				Schema:         &corpus.Schema{Expected: corpus.ExpectedValid, Documents: []corpus.Document{{File: "corpus/a.xsd"}}},
				Instances: []corpus.Instance{
					{TestName: "first", File: "corpus/first.xml", Expected: corpus.ExpectedValid},
					{TestName: "second", File: "corpus/second.xml", Expected: corpus.ExpectedValid},
				},
			}}
			cache := t.TempDir()
			measure := func(m *measurer) corpus.Verdict {
				t.Helper()
				results, err := m.measureAll(context.Background(), []string{"slot"}, cases)
				if err != nil {
					t.Fatalf("measureAll() error = %v", err)
				}
				rows := results["project/a"].rows
				i := slices.IndexFunc(rows, func(r corpus.Row) bool { return r.Provider == corpus.XMLSchema && r.Phase == tt.phase })
				if i < 0 {
					t.Fatalf("rows = %v, want one of xmlschema for phase %s", rows, tt.phase)
				}
				return rows[i].Verdict
			}

			if got := measure(&measurer{digest: testDigest, cache: cache}); got != corpus.Error {
				t.Fatalf("first verdict = %s, want the error verdict the cache then holds", got)
			}
			first := runCalls(t)
			if len(first) != len(tests) {
				t.Fatalf("run.sh calls = %q, want one for each of the %d phases", first, len(tests))
			}
			if err := os.WriteFile("recovered", nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if got := measure(&measurer{digest: testDigest, cache: cache, again: true}); got != tt.want {
				t.Fatalf("verdict measured again = %s, want %s, the verdict of a run", got, tt.want)
			}
			if got, want := runCalls(t), slices.Concat(first, first); !slices.Equal(got, want) {
				t.Fatalf("run.sh calls = %q, want every phase run again: %q", got, want)
			}
			if got := measure(&measurer{digest: testDigest, cache: cache}); got != tt.want {
				t.Fatalf("verdict after measuring again = %s, want %s, read from the cache", got, tt.want)
			}
			if got := runCalls(t); len(got) != 2*len(tests) {
				t.Fatalf("run.sh calls = %q, want none after the measurement that measured again", got)
			}
		})
	}
}

func TestProfileNamesTheImageInputsOfThisTree(t *testing.T) {
	t.Chdir(filepath.Join("..", "..", ".."))
	if _, err := os.Stat(".git"); err != nil {
		t.Skipf("the image inputs are the files git tracks, and this tree is no checkout: %v", err)
	}
	tree := os.DirFS("tests")
	inv, err := corpus.LoadInventory(tree)
	if err != nil {
		t.Fatal(err)
	}
	obs, err := corpus.LoadObservations(tree, &inv)
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := readImageInputs(context.Background(), imageDir)
	if err != nil {
		t.Fatal(err)
	}

	if got := imageDigest(inputs); obs.Profile.Image != got {
		t.Fatalf("tests/%s names image inputs %s, but the tracked files under %s are %s: the rows were measured with another image, so measure every case (make oracle-measure)", corpus.ProfilePath, obs.Profile.Image, imageDir, got)
	}
}

// adapterRow returns what row.awk prints for output, the output of the xerces
// adapter of a run on root.
func adapterRow(t *testing.T, root, output string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "awk", "-v", "key=xerces", "-f", filepath.Join("..", "row.awk")) //nolint:gosec // The program is the repository's own.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "XSD_ORACLE_ROOT=" + root}
	cmd.Stdin = strings.NewReader(output)
	out, err := cmd.Output()
	return string(out), err
}

func TestAdapterOutputBecomesOneRowLine(t *testing.T) {
	const root = "/mnt/case root"
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{name: "no message", output: "V\tschema-valid\t\n", want: "xerces\tV\tschema-valid\t\n"},
		{
			name:   "carriage return, line feed and tab inside the message",
			output: "V\tinvalid\tValue 'a\r\nb\tc' is not valid.\n",
			want:   "xerces\tV\tinvalid\tValue 'a␍␊b␉c' is not valid.\n",
		},
		{name: "white space around the message", output: "V\tinvalid\t \n\tnot valid \r\n\n", want: "xerces\tV\tinvalid\tnot valid\n"},
		{
			name:   "stack trace after an error message",
			output: "V\terror\t\njava.lang.StackOverflowError\r\n\tat CMBuilder.multiNodes(Unknown Source)\n\tat XercesOracle.main(XercesOracle.java:113)\n",
			want:   "xerces\tV\terror\tjava.lang.StackOverflowError\n",
		},
		{
			name:   "paths under the root",
			output: "V\tinvalid\tfile:///mnt/case%20root/a.xsd names /mnt/case root/b.xml in /mnt/case root\n",
			want:   "xerces\tV\tinvalid\ta.xsd names b.xml in .\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := adapterRow(t, root, tt.output)
			if err != nil || got != tt.want {
				t.Fatalf("row of %q = %q, %v; want %q", tt.output, got, err, tt.want)
			}
		})
	}
}

func TestAdapterOutputThatIsNoRowFailsWithoutPrintingOne(t *testing.T) {
	tests := []struct {
		name   string
		output string
	}{
		{name: "no output", output: ""},
		{name: "no verdict field", output: "V\n"},
		{name: "no message field", output: "V\tvalid\n"},
		{name: "a line before the row", output: "Picked up JAVA_TOOL_OPTIONS\nV\tvalid\t\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := adapterRow(t, "/mnt/root", tt.output); err == nil || got != "" {
				t.Fatalf("row of %q = %q, %v; want no row and a failure", tt.output, got, err)
			}
		})
	}
}

func TestRunAllRefusesToRunWithoutATimeLimit(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "sh", filepath.Join("..", "run-all.sh"), "", "a.xsd") //nolint:gosec // The script is the repository's own.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "XSD_ORACLE_ROOT=" + t.TempDir()}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	out, err := cmd.Output()

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || len(out) != 0 || !strings.Contains(stderr.String(), "XSD_ORACLE_TIMEOUT=SECONDS") {
		t.Fatalf("run-all.sh without XSD_ORACLE_TIMEOUT: error = %v, output = %q, stderr = %q; want exit status 2, no row and the usage line", err, out, stderr.String())
	}
}

// runScriptSettings returns the name of every variable the real run.sh
// expands from its environment. run.sh names the variables it assigns in lower
// case, so an upper-case name it expands is one its caller sets.
func runScriptSettings(t *testing.T) []string {
	t.Helper()
	script, err := os.ReadFile(filepath.Join("..", "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, match := range regexp.MustCompile(`\$\{?([A-Z][A-Z0-9_]*)`).FindAllSubmatch(script, -1) {
		names = append(names, string(match[1]))
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) == 0 {
		t.Fatal("run.sh expands no variable of its environment")
	}
	return names
}

// settingsRunShSees runs runOracles on slot, with every variable of names set
// to callerValue in the caller's environment, against a fake run.sh that
// prints the variables of names it finds set. It returns what the fake saw.
func settingsRunShSees(t *testing.T, names []string, callerValue, slot string) map[string]string {
	t.Helper()
	var fake strings.Builder
	fake.WriteString("#!/bin/sh\n")
	for _, name := range names {
		fmt.Fprintf(&fake, "[ -z \"${%[1]s+set}\" ] || printf '%%s=%%s\\n' %[1]s \"$%[1]s\"\n", name)
		t.Setenv(name, callerValue)
	}
	installFakeDocker(t, fake.String())

	out, err := runOracles(context.Background(), slot, []string{"a.xsd"})
	if err != nil {
		t.Fatalf("runOracles() error = %v", err)
	}
	seen := make(map[string]string)
	for line := range strings.Lines(string(out)) {
		name, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		seen[name] = value
	}
	return seen
}

func TestRunOraclesPassesNoCallerVariableThatRunShReads(t *testing.T) {
	const callerValue, slot = "from-the-caller", "measured-slot"

	for name, value := range settingsRunShSees(t, runScriptSettings(t), callerValue, slot) {
		if value != slot {
			t.Errorf("run.sh reads %s and saw %q; want it unset or the slot image, never the caller's value", name, value)
		}
	}
}

func TestRunOraclesNamesTheSlotImageInAVariableRunShReads(t *testing.T) {
	const callerValue, slot = "from-the-caller", "measured-slot"

	seen := settingsRunShSees(t, runScriptSettings(t), callerValue, slot)

	if !slices.Contains(slices.Collect(maps.Values(seen)), slot) {
		t.Fatalf("run.sh saw %v; want one variable it reads to hold the slot image %q", seen, slot)
	}
}

func TestRecordAllWritesTheProfileOnlyAfterEveryObservationFile(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTestTree(t, map[string]string{
		corpus.IndexPath:                  `{"version":"2.0","specification":"XSD 1.0","shards":["project/top-level","project/zz"]}`,
		"manifest/project/top-level.json": `{"cases":[{"id":"project/a","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/a.xsd"}]}}]}`,
		"manifest/project/zz.json":        `{"cases":[{"id":"project/zz/b","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/b.xsd"}]}}]}`,
		corpus.ProfilePath:                testProfile,
		"oracles/top-level.tsv":           "",
		"oracles/zz.tsv":                  "",
	})
	if err := os.Mkdir(filepath.Join("tests", "oracles", "zz.tsv.tmp"), 0o750); err != nil {
		t.Fatal(err)
	}
	inv, err := corpus.LoadInventory(os.DirFS("tests"))
	if err != nil {
		t.Fatal(err)
	}
	versions := map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.3", corpus.DotNet: ".NET 10.0.15", corpus.XMLSchema: "xmlschema 4.3.3", corpus.LibXML2: "libxml2 2.9.14"}
	results := map[string]caseResult{
		"project/a":    {versions: versions, rows: everyProvider(corpus.Row{CaseID: "project/a", Phase: corpus.SchemaPhase, Verdict: corpus.SchemaValid})},
		"project/zz/b": {versions: versions, rows: everyProvider(corpus.Row{CaseID: "project/zz/b", Phase: corpus.SchemaPhase, Verdict: corpus.SchemaValid})},
	}

	if err := record(&inv, results, true, "sha256:new", testDate); err == nil {
		t.Fatal("record() error = nil, want the failed write of oracles/zz.tsv")
	}

	if got := readTestTree(t, corpus.ProfilePath); got != testProfile {
		t.Fatalf("profile after a failed observation write = %q, want the earlier %q", got, testProfile)
	}
}
