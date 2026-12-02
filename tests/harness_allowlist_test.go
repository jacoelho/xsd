package tests_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/corpus"
)

func TestParseUnsupportedAllowlistAcceptsSchemaAndInstance(t *testing.T) {
	data := strings.Join([]string{
		"instance\tcase-a\tcase-a.v\tunsupported.dtd",
		"schema\tcase-b\tunsupported.xsd_1_1",
		"",
	}, "\n")
	unsupported, err := parseUnsupportedAllowlist(data)
	if err != nil {
		t.Fatalf("parseUnsupportedAllowlist() error = %v", err)
	}
	if len(unsupported) != 2 {
		t.Fatalf("len(unsupported) = %d, want 2", len(unsupported))
	}
	if err := unsupported.use(unsupportedKey{kind: unsupportedInstance, caseID: "case-a", instance: "case-a.v"}, "unsupported.dtd"); err != nil {
		t.Fatalf("use() error = %v", err)
	}
	if err := unsupported.use(unsupportedKey{kind: unsupportedSchema, caseID: "case-b"}, "unsupported.xsd_1_1"); err != nil {
		t.Fatalf("use() error = %v", err)
	}
}

func TestParseUnsupportedAllowlistRejectsBadLines(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "malformed schema",
			data: "schema\tcase\n",
			want: "want 3",
		},
		{
			name: "schema with a source column",
			data: "schema\tw3c\tw3c/case\tunsupported.dtd\n",
			want: "want 3",
		},
		{
			name: "instance with a source column",
			data: "instance\tw3c\tw3c/case\tcase.v\tunsupported.dtd\n",
			want: "want 4",
		},
		{
			name: "unsorted",
			data: "schema\tcase-b\tunsupported.dtd\ninstance\tcase-a\tcase-a.v\tunsupported.dtd\n",
			want: "not sorted",
		},
		{
			name: "duplicate key",
			data: "schema\tcase\tunsupported.dtd\nschema\tcase\tunsupported.xsd_1_1\n",
			want: "duplicates",
		},
		{
			name: "unknown kind",
			data: "document\tcase\tunsupported.dtd\n",
			want: "unknown kind",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseUnsupportedAllowlist(tt.data)
			if err == nil {
				t.Fatal("parseUnsupportedAllowlist() succeeded")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("parseUnsupportedAllowlist() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestUnsupportedAllowlistUseRequiresKnownCode(t *testing.T) {
	key := unsupportedKey{kind: unsupportedSchema, caseID: "case"}
	unsupported := unsupportedAllowlist{
		key: {code: "unsupported.dtd"},
	}
	if err := unsupported.use(key, "unsupported.xsd_1_1"); err == nil {
		t.Fatal("use() accepted wrong code")
	}
	if err := unsupported.use(unsupportedKey{kind: unsupportedSchema, caseID: "other"}, "unsupported.dtd"); err == nil {
		t.Fatal("use() accepted unlisted key")
	}
	if err := unsupported.use(key, "unsupported.dtd"); err != nil {
		t.Fatalf("use() error = %v", err)
	}
	if !unsupported[key].used {
		t.Fatal("use() did not mark entry used")
	}
}

func TestHarnessRunCoverageRequiresFullCorpus(t *testing.T) {
	m := corpus.Inventory{
		Cases: []corpus.Case{
			{Schema: &corpus.Schema{Expected: corpus.ExpectedValid}, Instances: []corpus.Instance{{}, {}}},
			{Schema: &corpus.Schema{Expected: corpus.ExpectedValid}, Instances: []corpus.Instance{{}}},
			{Schema: &corpus.Schema{Expected: corpus.ExpectedInvalid}, Instances: []corpus.Instance{{}}},
			{Instances: []corpus.Instance{{}}},
		},
	}
	if !(harnessRunCoverage{schemaCases: 3, schemaLessCases: 1, instanceRuns: 4, blockedInstanceRuns: 1}).complete(m) {
		t.Fatal("complete run reported incomplete")
	}
	if (harnessRunCoverage{schemaCases: 2, schemaLessCases: 1, instanceRuns: 4, blockedInstanceRuns: 1}).complete(m) {
		t.Fatal("partial schema run reported complete")
	}
	if (harnessRunCoverage{schemaCases: 3, schemaLessCases: 0, instanceRuns: 4, blockedInstanceRuns: 1}).complete(m) {
		t.Fatal("partial schema-less run reported complete")
	}
	if (harnessRunCoverage{schemaCases: 3, schemaLessCases: 1, instanceRuns: 3, blockedInstanceRuns: 1}).complete(m) {
		t.Fatal("partial instance run reported complete")
	}
	if !(harnessRunCoverage{schemaCases: 3, schemaLessCases: 1, instanceRuns: 2, blockedInstanceRuns: 3}).complete(m) {
		t.Fatal("instances behind a selected unsupported schema reported incomplete")
	}
}

func TestInvalidSchemaInstancesAreAccountedAsBlocked(t *testing.T) {
	dir := t.TempDir()
	writeHarnessTestFile(t, filepath.Join(dir, "schema.xsd"), `<xs:schema`)
	tc := corpus.Case{
		ID:             "invalid-schema",
		ExpectedSource: corpus.SourceProject,
		Schema: &corpus.Schema{
			Expected:  corpus.ExpectedInvalid,
			Documents: []corpus.Document{{File: "schema.xsd"}},
		},
		Instances: []corpus.Instance{
			{TestName: "first", Expected: corpus.ExpectedValid},
			{TestName: "second", Expected: corpus.ExpectedInvalid},
		},
	}
	var run harnessRunCoverage
	if !t.Run("case", func(t *testing.T) {
		runCase(t, dir, nil, tc, &run)
	}) {
		t.Fatal("expected-invalid schema case failed")
	}
	if run.schemaCases != 1 || run.instanceRuns != 0 || run.blockedInstanceRuns != 2 {
		t.Fatalf("run coverage = %+v, want one schema and two blocked instances", run)
	}
}
