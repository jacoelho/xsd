package corpus

import (
	"slices"
	"strings"
	"testing"
)

func TestCaseCheckCoverage(t *testing.T) {
	const id = "project/measured"
	row := func(phase string, p Provider, v Verdict) Row {
		return Row{CaseID: id, Phase: phase, Provider: p, Verdict: v}
	}
	c := Case{
		ID: id, ExpectedSource: SourceProject,
		Schema:    &Schema{Expected: ExpectedValid},
		Instances: []Instance{{TestName: "i1", Expected: ExpectedValid}},
	}
	complete := []Row{
		row(SchemaPhase, Xerces, SchemaValid),
		row(SchemaPhase, DotNet, SchemaInvalid),
		row(SchemaPhase, XMLSchema, SchemaValid),
		row(SchemaPhase, LibXML2, Error),
		row("i1", Xerces, Valid),
		row("i1", XMLSchema, Unassessed),
	}
	with := func(r Row) []Row { return append(slices.Clone(complete), r) }
	other := row(SchemaPhase, Xerces, SchemaValid)
	other.CaseID = "project/other"
	for _, tt := range []struct {
		name string
		rows []Row
		want string
	}{
		{name: "every required row and no other", rows: complete},
		{name: "missing schema row", rows: complete[1:], want: `measured case "project/measured" has no row for phase "schema" provider xerces`},
		{name: "missing instance row", rows: complete[:5], want: `measured case "project/measured" has no row for phase "i1" provider xmlschema`},
		{
			name: "unexpected row followed by missing rows in phase order",
			rows: []Row{complete[0], complete[1], complete[2], row("i1", DotNet, Valid)},
			want: "row project/measured\ti1\tdotnet names no phase of a measured case measured with that provider\n" +
				`measured case "project/measured" has no row for phase "schema" provider libxml2
measured case "project/measured" has no row for phase "i1" provider xerces
measured case "project/measured" has no row for phase "i1" provider xmlschema`,
		},
		{name: "instance row of a provider that rejected the schema", rows: with(row("i1", DotNet, Valid)), want: "row project/measured\ti1\tdotnet names no phase of a measured case measured with that provider"},
		{name: "instance row of a provider that errored on the schema", rows: with(row("i1", LibXML2, Valid)), want: "row project/measured\ti1\tlibxml2 names no phase of a measured case"},
		{name: "unknown phase", rows: with(row("i2", Xerces, Valid)), want: "row project/measured\ti2\txerces names no phase of a measured case"},
		{name: "row of another case", rows: with(other), want: "row project/other\tschema\txerces names no phase of a measured case"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := c.CheckCoverage(tt.rows)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("CheckCoverage() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("CheckCoverage() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestCaseCheckCoverageOfACaseWithoutASchemaAllowsNoRow(t *testing.T) {
	c := Case{ID: "project/instance-only", ExpectedSource: SourceProject, Instances: []Instance{{TestName: "i1", Expected: ExpectedValid}}}
	if err := c.CheckCoverage(nil); err != nil {
		t.Fatalf("CheckCoverage() error = %v, want nil", err)
	}
	rows := []Row{{CaseID: c.ID, Phase: "i1", Provider: Xerces, Verdict: Valid}}
	if err := c.CheckCoverage(rows); err == nil {
		t.Fatal("CheckCoverage() error = nil, want the instance row refused")
	}
}
