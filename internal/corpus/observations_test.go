package corpus

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func observationFS(rows string) fstest.MapFS {
	fsys := inventoryFS(validProjectCase, validW3CCase)
	fsys["oracles/profile.json"] = &fstest.MapFile{Data: []byte(testProfile)}
	fsys["oracles/top-level.tsv"] = &fstest.MapFile{Data: []byte(rows)}
	fsys["oracles/w3c.tsv"] = &fstest.MapFile{}
	return fsys
}

func TestLoadObservations(t *testing.T) {
	data := "project/a\ti\txerces\tinvalid\ti.xml:1: bad\nproject/a\tschema\tdotnet\terror\t\nproject/a\tschema\txerces\tschema-valid\t\n"
	fsys := observationFS(data)
	inv, err := LoadInventory(fsys)
	if err != nil {
		t.Fatal(err)
	}
	obs, err := LoadObservations(fsys, &inv)
	if err != nil {
		t.Fatalf("LoadObservations() error = %v", err)
	}
	want := []Row{
		{CaseID: "project/a", Phase: "i", Provider: Xerces, Verdict: Invalid, Message: "i.xml:1: bad"},
		{CaseID: "project/a", Phase: "schema", Provider: DotNet, Verdict: Error},
		{CaseID: "project/a", Phase: "schema", Provider: Xerces, Verdict: SchemaValid},
	}
	if len(obs.Rows) != len(want) {
		t.Fatalf("rows = %+v, want %+v", obs.Rows, want)
	}
	for i := range want {
		if obs.Rows[i] != want[i] {
			t.Fatalf("row %d = %+v, want %+v", i, obs.Rows[i], want[i])
		}
	}
	if obs.Profile.Providers[LibXML2] != "libxml2 2.9.13" || obs.Profile.Date != "2026-11-19" {
		t.Fatalf("profile = %+v", obs.Profile)
	}
	shuffled := []Row{want[2], want[0], want[1]}
	got, err := FormatRows("oracles/top-level.tsv", shuffled)
	if err != nil || string(got) != data {
		t.Fatalf("FormatRows() = %q, %v; want the sorted file %q", got, err, data)
	}
}

func TestFormatRowsRejectsRowsThatDoNotLoad(t *testing.T) {
	valid := Row{CaseID: "project/a", Phase: SchemaPhase, Provider: Xerces, Verdict: SchemaValid}
	for _, tt := range []struct {
		name string
		row  Row
		want string
	}{
		{name: "tab in message", row: Row{CaseID: "project/a", Phase: "i", Provider: Xerces, Verdict: Invalid, Message: "a\tb"}, want: "a tab or a line break in its message"},
		{name: "line break in message", row: Row{CaseID: "project/a", Phase: "i", Provider: Xerces, Verdict: Invalid, Message: "a\nb"}, want: "a tab or a line break in its message"},
		{name: "line break in phase", row: Row{CaseID: "project/a", Phase: "i\r", Provider: Xerces, Verdict: Invalid}, want: "holds a tab or a line break"},
		{name: "tab in case", row: Row{CaseID: "project/a\tb", Phase: "i", Provider: Xerces, Verdict: Invalid}, want: "holds a tab or a line break"},
		{name: "empty phase", row: Row{CaseID: "project/a", Provider: Xerces, Verdict: Invalid}, want: "empty case or phase"},
		{name: "unknown provider", row: Row{CaseID: "project/a", Phase: "i", Provider: "saxon", Verdict: Invalid}, want: `unknown provider "saxon"`},
		{name: "unknown verdict", row: Row{CaseID: "project/a", Phase: "i", Provider: Xerces, Verdict: "accepted"}, want: `unknown verdict "accepted"`},
		{name: "absolute path", row: Row{CaseID: "project/a", Phase: "i", Provider: Xerces, Verdict: Invalid, Message: "file:///x.xml: bad"}, want: "an absolute path in its message"},
		{name: "case of another file", row: Row{CaseID: "project/area/b", Phase: "i", Provider: Xerces, Verdict: Invalid}, want: `case "project/area/b" belongs in "oracles/area.tsv"`},
		{name: "repeated provider", row: Row{CaseID: "project/a", Phase: SchemaPhase, Provider: Xerces, Verdict: SchemaInvalid}, want: `case "project/a" phase "schema" has two rows for xerces`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FormatRows("oracles/top-level.tsv", []Row{valid, tt.row})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("FormatRows() = %q, %v; want an error containing %q", got, err, tt.want)
			}
		})
	}
}

func TestRowValidatePairsEachVerdictWithThePhasesRunShPrintsItFor(t *testing.T) {
	for _, tt := range []struct {
		verdict          Verdict
		schema, instance bool
	}{
		{SchemaValid, true, false},
		{SchemaInvalid, true, false},
		{Valid, false, true},
		{Invalid, false, true},
		{Unassessed, false, true},
		{Blocked, true, true},
		{Error, true, true},
	} {
		for phase, want := range map[string]bool{SchemaPhase: tt.schema, "i": tt.instance} {
			r := Row{CaseID: "project/a", Phase: phase, Provider: Xerces, Verdict: tt.verdict}
			if err := r.Validate(); (err == nil) != want {
				t.Errorf("%s in phase %q: Validate() = %v, want accepted %t", tt.verdict, phase, err, want)
			}
		}
	}
}

func TestLoadObservationsRejectsAnAbsentShardFile(t *testing.T) {
	fsys := observationFS("")
	delete(fsys, "oracles/top-level.tsv")
	inv, err := LoadInventory(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadObservations(fsys, &inv); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("LoadObservations() error = %v, want fs.ErrNotExist", err)
	}
}

func TestLoadObservationsRejectsBadRows(t *testing.T) {
	for _, tt := range []struct {
		name, rows, want string
	}{
		{name: "unsorted", rows: "project/a\tschema\txerces\tschema-valid\t\nproject/a\tschema\tdotnet\tschema-valid\t\n", want: "line 2 is not sorted"},
		{name: "duplicate", rows: strings.Repeat("project/a\tschema\txerces\tschema-valid\t\n", 2), want: "line 2 is not sorted after line 1, or repeats"},
		{name: "other shard", rows: "project/area/a\tschema\txerces\tschema-valid\t\n", want: `case "project/area/a" belongs in "oracles/area.tsv"`},
		{name: "W3C case", rows: "w3c/msMeta/Regex_w3c.xml/g\tschema\txerces\tschema-valid\t\n", want: `case "w3c/msMeta/Regex_w3c.xml/g" belongs in "oracles/w3c.tsv"`},
		{name: "Xerces-J case", rows: "xerces-j/a\tschema\txerces\tschema-valid\t\n", want: `case "xerces-j/a" has no observation file: case "xerces-j/a" is neither a project nor a W3C case`},
		{name: "unknown verdict", rows: "project/a\tschema\txerces\taccepted\t\n", want: `unknown verdict "accepted"`},
		{name: "unknown provider", rows: "project/a\tschema\tsaxon\tvalid\t\n", want: `unknown provider "saxon"`},
		{name: "instance verdict in the schema phase", rows: "project/a\tschema\txerces\tvalid\t\n", want: `instance verdict "valid" in the schema phase`},
		{name: "schema verdict in an instance phase", rows: "project/a\ti\txerces\tschema-invalid\t\n", want: `schema verdict "schema-invalid" in instance phase "i"`},
		{name: "field count", rows: "project/a\tschema\txerces\tvalid\n", want: "row has 4 fields, want 5"},
		{name: "encoded file URI", rows: "project/a\tschema\txmlschema\tschema-invalid\tSchema URL: file:///home/u/xsd/tests/corpus/project/a%23b/schema.xsd\n", want: "an absolute path in its message"},
		{name: "absolute corpus path", rows: "project/a\tschema\txerces\tschema-invalid\tC:\\src\\xsd/tests/corpus/project/a/schema.xsd: bad\n", want: "an absolute path in its message"},
		{name: "no final line break", rows: "project/a\tschema\txerces\tvalid\t", want: "does not end with a line break"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fsys := observationFS(tt.rows)
			inv, err := LoadInventory(fsys)
			if err != nil {
				t.Fatal(err)
			}
			_, err = LoadObservations(fsys, &inv)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("LoadObservations() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestVerdictExpectationIsItsValidityAndNoneForAVerdictThatMeasuredNone(t *testing.T) {
	for _, tt := range []struct {
		verdict  Verdict
		want     Expectation
		validity bool
	}{
		{SchemaValid, ExpectedValid, true},
		{Valid, ExpectedValid, true},
		{SchemaInvalid, ExpectedInvalid, true},
		{Invalid, ExpectedInvalid, true},
		{Unassessed, "", false},
		{Blocked, "", false},
		{Error, "", false},
	} {
		if got, ok := tt.verdict.Expectation(); got != tt.want || ok != tt.validity {
			t.Errorf("%s.Expectation() = %q, %t; want %q, %t", tt.verdict, got, ok, tt.want, tt.validity)
		}
	}
}
