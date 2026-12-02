package tests_test

import (
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestCIRunsEveryStepForEveryChange(t *testing.T) {
	workflow, err := fs.ReadFile(os.DirFS(repoRoot(t)), ".github/workflows/test.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, condition := range workflowConditions(string(workflow)) {
		t.Errorf(".github/workflows/test.yml %s: the document guards read every Markdown file, so no job or step may depend on which paths changed", condition)
	}
}

func TestWorkflowConditionsReportsEachForm(t *testing.T) {
	workflow := strings.Join([]string{
		"on:",
		"  push:",
		"    paths-ignore: ['**.md']",
		"  pull_request:",
		"    paths:",
		"      - '**.go'",
		"jobs:",
		"  test:",
		"    if: needs.changes.outputs.code == 'true'",
		"    steps:",
		"      - if: needs.changes.outputs.code == 'true'",
		"        run: |",
		"          if [ -n \"$CI\" ]; then make test; fi",
		"      - name: Race",
		"        if: needs.changes.outputs.code == 'true'",
		"        run: make race",
		"",
	}, "\n")
	want := []string{
		"line 3: paths-ignore: ['**.md']",
		"line 5: paths:",
		"line 9: if: needs.changes.outputs.code == 'true'",
		"line 11: if: needs.changes.outputs.code == 'true'",
		"line 15: if: needs.changes.outputs.code == 'true'",
	}
	if got := workflowConditions(workflow); !slices.Equal(got, want) {
		t.Fatalf("workflowConditions() =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := workflowConditions("jobs:\n  test:\n    steps:\n      - run: make test\n"); len(got) != 0 {
		t.Fatalf("workflowConditions() of an unconditional workflow = %q", got)
	}
}

// workflowConditions returns the lines of a GitHub Actions workflow that can
// keep a job or step from running: an if key and the paths filters of a
// trigger. It reads the keys as text and does not evaluate them.
func workflowConditions(workflow string) []string {
	var conditions []string
	for number, line := range strings.Split(workflow, "\n") {
		entry := strings.TrimPrefix(strings.TrimLeft(line, " "), "- ")
		for _, key := range []string{"if:", "paths:", "paths-ignore:"} {
			if strings.HasPrefix(entry, key) {
				conditions = append(conditions, fmt.Sprintf("line %d: %s", number+1, entry))
			}
		}
	}
	return conditions
}
