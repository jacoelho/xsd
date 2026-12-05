package corpus

import (
	"slices"
	"testing"
)

func TestCaseMeasured(t *testing.T) {
	override := func(original Expectation) map[Source]Provenance {
		return map[Source]Provenance{SourceW3C: {Expected: original, Reason: "r"}}
	}
	for _, tt := range []struct {
		name string
		c    Case
		want bool
	}{
		{name: "project case", c: Case{ExpectedSource: SourceProject}, want: true},
		{name: "W3C case without override", c: Case{ExpectedSource: SourceW3C, Schema: &Schema{Expected: ExpectedValid}}, want: false},
		{name: "W3C schema override", c: Case{ExpectedSource: SourceW3C, Schema: &Schema{Expected: ExpectedInvalid, Oracle: override(ExpectedValid)}}, want: true},
		{name: "W3C instance override", c: Case{ExpectedSource: SourceW3C, Schema: &Schema{Expected: ExpectedValid}, Instances: []Instance{
			{TestName: "a", Expected: ExpectedValid},
			{TestName: "b", Expected: ExpectedInvalid, Oracle: override(ExpectedValid)},
		}}, want: true},
		{name: "W3C case with a project correction only", c: Case{ExpectedSource: SourceW3C, Schema: &Schema{Expected: ExpectedInvalid, Oracle: map[Source]Provenance{SourceProject: {Expected: ExpectedValid, Reason: "r"}}}}, want: false},
		{name: "Xerces-J case with a W3C-keyed override", c: Case{ExpectedSource: SourceXercesJ, Schema: &Schema{Expected: ExpectedInvalid, Oracle: override(ExpectedValid)}}, want: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.c.Measured(); got != tt.want {
				t.Fatalf("Measured() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCaseDeclaredFilesListsSchemaRootsInstancesAndFilesEntries(t *testing.T) {
	inv, err := LoadInventory(inventoryFS(`{"id":"project/a","expectedSource":"project",
		"schema":{"expected":"valid","documents":[{"file":"corpus/a.xsd"},{"file":"corpus/b.xsd"}]},
		"instances":[{"testName":"i","file":"corpus/i.xml","expected":"valid"}],
		"files":[{"file":"corpus/shared/dep.xsd","role":"dependency"},{"file":"corpus/a.xsd","role":"schema"}]}`,
		`{"id":"w3c/msMeta/Regex_w3c.xml/g","expectedSource":"w3c","instances":[{"testName":"i","file":"corpus/w.xml","expected":"valid"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"corpus/a.xsd", "corpus/b.xsd", "corpus/i.xml", "corpus/shared/dep.xsd", "corpus/a.xsd"},
		{"corpus/w.xml"},
	}
	for i := range inv.Cases {
		if got := inv.Cases[i].DeclaredFiles(); !slices.Equal(got, want[i]) {
			t.Errorf("%s: DeclaredFiles() = %q, want %q", inv.Cases[i].ID, got, want[i])
		}
	}
}
