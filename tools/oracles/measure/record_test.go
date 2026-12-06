package main

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jacoelho/xsd/internal/corpus"
)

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
	results := map[string]runResult{"project/area/b": {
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
	results := map[string]runResult{"project/renamed": {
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
	results := map[string]runResult{"project/a": {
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
			results := map[string]runResult{"project/area/b": {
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
	results := map[string]runResult{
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
			results := map[string]runResult{"project/a": {versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2"}, rows: tt.rows}}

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
			results := map[string]runResult{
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

func TestProviderVersionsMergesAgreeingRuns(t *testing.T) {
	results := map[string]runResult{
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
	results := map[string]runResult{
		"project/a": {versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.2"}},
		"project/b": {versions: map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.3"}},
	}

	if got, err := providerVersions(results); err == nil || !strings.Contains(err.Error(), "reported xerces version") {
		t.Fatalf("providerVersions() = %v, %v; want two xerces versions refused", got, err)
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
		"oracles/zz.tsv/occupied":         "",
	})
	inv, err := corpus.LoadInventory(os.DirFS("tests"))
	if err != nil {
		t.Fatal(err)
	}
	versions := map[corpus.Provider]string{corpus.Xerces: "Xerces-J 2.12.3", corpus.DotNet: ".NET 10.0.15", corpus.XMLSchema: "xmlschema 4.3.3", corpus.LibXML2: "libxml2 2.9.14"}
	results := map[string]runResult{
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

func TestWriteFileConcurrentWritersOfOneNameAllSucceed(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "run.tsv")
	const writers, writes = 8, 50
	contents := make([]string, writers)
	errs := make(chan error, writers*writes)
	var wg sync.WaitGroup
	for w := range writers {
		contents[w] = strings.Repeat(strconv.Itoa(w), 1<<12)
		wg.Go(func() {
			for range writes {
				errs <- writeFile(name, []byte(contents[w]))
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("writeFile() error = %v", err)
		}
	}
	data, err := fs.ReadFile(os.DirFS(dir), filepath.Base(name))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(contents, string(data)) {
		t.Fatalf("file holds %d bytes that no single write wrote", len(data))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("directory holds %d entries, want only %s", len(entries), filepath.Base(name))
	}
}
