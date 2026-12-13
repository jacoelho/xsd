package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jacoelho/xsd/internal/corpus"
)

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
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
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

func TestTagSlotsCleansUpFailedAttempt(t *testing.T) {
	const docker = `#!/bin/sh
case "$1" in
  tag)
    case "$3" in
      *-0) touch "$3" ;;
      *-1)
        if [ "$FAILURE" != "before" ]; then touch "$3"; fi
        echo "tag failed" >&2
        exit 1 ;;
    esac ;;
  rmi)
    shift 2
    if [ "$FAILURE" = "cleanup" ]; then echo "cleanup failed" >&2; exit 1; fi
    for tag do rm -f "$tag"; done ;;
  *) exit 2 ;;
esac
`
	for _, failure := range []string{"before", "after", "cleanup"} {
		t.Run(failure, func(t *testing.T) {
			installFakeDocker(t, "#!/bin/sh\n")
			t.Setenv("FAILURE", failure)
			if err := os.WriteFile("bin/docker", []byte(docker), 0o700); err != nil { //nolint:gosec // The test runs this private executable.
				t.Fatal(err)
			}
			_, err := tagSlots(t.Context(), "test-image", 3)
			if err == nil || !strings.Contains(err.Error(), "tag failed") {
				t.Fatalf("tagSlots() error = %v, want tag failure", err)
			}
			if failure == "cleanup" {
				if !strings.Contains(err.Error(), "cleanup failed") {
					t.Fatalf("cleanup failure missing from %v", err)
				}
				return
			}
			if tags, err := filepath.Glob("xsd-oracles-measure:*"); err != nil || len(tags) != 0 {
				t.Fatalf("remaining tags = %v, error = %v", tags, err)
			}
		})
	}
}
