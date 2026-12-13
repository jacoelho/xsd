package limitsdoc

import (
	"maps"
	"strings"
	"testing"
	"testing/fstest"
)

func TestParseDefault(t *testing.T) {
	for _, test := range []struct {
		cell    string
		want    uint64
		wantErr bool
	}{
		{cell: "`4 MiB`", want: 4 << 20},
		{cell: " `64 KiB` ", want: 64 << 10},
		{cell: "`16_384`", want: 16384},
		{cell: "`0`", want: 0},
		{cell: "`18_446_744_073_709_551_615`", want: 1<<64 - 1},
		{cell: "`18_014_398_509_481_983 KiB`", want: 1<<64 - 1<<10},
		{cell: "`18_014_398_509_481_984 KiB`", wantErr: true},
		{cell: "`17_592_186_044_415 MiB`", want: 1<<64 - 1<<20},
		{cell: "`17_592_186_044_416 MiB`", wantErr: true},
		{cell: "`1 KiB MiB`", wantErr: true},
		{cell: "`1 MiB KiB`", wantErr: true},
		{cell: "4 MiB", wantErr: true},
		{cell: "`4 GiB`", wantErr: true},
		{cell: "`1__0`", wantErr: true},
		{cell: "`_1`", wantErr: true},
		{cell: "`1_`", wantErr: true},
		{cell: "``", wantErr: true},
	} {
		got, err := parseDefault(test.cell)
		if (err != nil) != test.wantErr || got != test.want {
			t.Errorf("parseDefault(%q) = %d, %v; want %d, error=%v", test.cell, got, err, test.want, test.wantErr)
		}
	}
}

func moduleWithDoc(doc string) fstest.MapFS {
	return fstest.MapFS{docPath: {Data: []byte(doc)}}
}

func TestDefaultsReadsOnlyTheOptionRowsUnderTheHeading(t *testing.T) {
	module := moduleWithDoc(strings.Join([]string{
		"# Limits",
		"",
		"## Compilation",
		"",
		"| Option | Default | Meaning |",
		"| --- | --- | --- |",
		"| `MaxA` | `4 KiB` | a |",
		"| `Other` | `7` | not an option |",
		"| `MaxB` | `1_000` | b |",
		"",
		"## Validation",
		"",
		"| `MaxC` | `3` | c |",
	}, "\n"))
	got, err := Defaults(module, "Compilation")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]uint64{"MaxA": 4096, "MaxB": 1000}; !maps.Equal(got, want) {
		t.Errorf("Defaults(Compilation) = %v, want %v", got, want)
	}
}

func TestDefaultsFails(t *testing.T) {
	for name, test := range map[string]struct{ doc, heading string }{
		"missing heading":   {"## Compilation\n| `MaxA` | `1` | a |\n", "Validation"},
		"heading prefix":    {"## Compilations\n| `MaxA` | `1` | a |\n", "Compilation"},
		"documented twice":  {"## Compilation\n| `MaxA` | `1` | a |\n| `MaxA` | `2` | a |\n", "Compilation"},
		"malformed default": {"## Compilation\n| `MaxA` | 1 | a |\n", "Compilation"},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := Defaults(moduleWithDoc("\n"+test.doc), test.heading); err == nil {
				t.Errorf("Defaults = %v, want an error", got)
			}
		})
	}
	if got, err := Defaults(fstest.MapFS{}, "Compilation"); err == nil {
		t.Errorf("Defaults without the document = %v, want an error", got)
	}
}
