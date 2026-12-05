package main

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCommandOptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    []string
		want    commandOptions
		wantErr error
	}{
		{name: "defaults", want: commandOptions{address: defaultAddress, dir: "web"}},
		{name: "overrides", args: []string{"-addr", "127.0.0.1:9000", "-dir", "site"}, want: commandOptions{address: "127.0.0.1:9000", dir: "site"}},
		{name: "publish", args: []string{"-publish", "out"}, want: commandOptions{address: defaultAddress, dir: "web", publish: "out"}},
		{name: "help", args: []string{"-h"}, wantErr: flag.ErrHelp},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var output bytes.Buffer
			got, err := parseCommandOptions(tt.args, &output)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("parseCommandOptions() error = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("parseCommandOptions() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseCommandOptionsRefusesAnUnknownFlag(t *testing.T) {
	t.Parallel()

	var output bytes.Buffer
	got, err := parseCommandOptions([]string{"-unknown"}, &output)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		t.Fatalf("parseCommandOptions(-unknown) = %+v, %v; want a refusal that is not a help request", got, err)
	}
	if !strings.Contains(output.String(), "-unknown") {
		t.Fatalf("parseCommandOptions(-unknown) reported %q, want the flag named", output.String())
	}
}

func TestParseCommandOptionsRefusesAListenAddressWithPublish(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"-addr", "127.0.0.1:9000", "-publish", "out"},
		{"-publish", "out", "-addr", "127.0.0.1:9000"},
		{"-publish", "out", "-addr", defaultAddress},
	} {
		var output bytes.Buffer
		got, err := parseCommandOptions(args, &output)
		if err == nil || errors.Is(err, flag.ErrHelp) {
			t.Fatalf("parseCommandOptions(%q) = %+v, %v; want a refusal", args, got, err)
		}
		if report := output.String(); !strings.Contains(report, "-addr") || !strings.Contains(report, "-publish") {
			t.Fatalf("parseCommandOptions(%q) reported %q, want both flags named", args, report)
		}
	}
}

func TestParseCommandOptionsJoinsARefusalItCannotWrite(t *testing.T) {
	t.Parallel()

	writeErr := errors.New("write failed")
	_, err := parseCommandOptions([]string{"-publish", "out", "-addr", defaultAddress}, failingWriter{err: writeErr})
	if !errors.Is(err, writeErr) || !strings.Contains(err.Error(), "-addr") {
		t.Fatalf("parseCommandOptions() error = %v, want the refusal joined with %v", err, writeErr)
	}
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("MkdirAll(%s) error = %v", path, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", path, err)
		}
	}
}
