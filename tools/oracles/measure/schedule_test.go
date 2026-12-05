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
