package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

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
