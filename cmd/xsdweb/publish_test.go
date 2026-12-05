package main

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishWritesExactlyTheSite(t *testing.T) {
	site := map[string]string{
		"index.html":              "page",
		"wasm_exec.js":            "go runtime support",
		"xsd.wasm":                "module",
		"js/validation-flow.js":   "flow",
		"js/validation-worker.js": "client",
		"js/xml-highlight.js":     "highlighter",
		"js/xsd-worker.js":        "worker",
		"js/xsd-runtime.js":       "runtime",
	}
	dir := t.TempDir()
	writeFiles(t, dir, site)
	writeFiles(t, dir, map[string]string{
		"package.json":                 "private",
		"js/package-lock.json":         "private",
		"js/playwright.config.js":      "private",
		"js/validation-worker.test.js": "private",
		"js/browser/validator.spec.js": "private",
		"js/node_modules/m/index.js":   "private",
	})

	out := filepath.Join(t.TempDir(), "site")
	if err := publish(dir, out); err != nil {
		t.Fatalf("publish() error = %v", err)
	}

	got := map[string]string{}
	err := filepath.WalkDir(out, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(out, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // The path is under the test's own directory.
		got[filepath.ToSlash(rel)] = string(data)
		return err
	})
	if err != nil {
		t.Fatalf("WalkDir() error = %v", err)
	}
	if !maps.Equal(got, site) {
		t.Fatalf("published files = %v, want %v", got, site)
	}
}

func TestPublishRefusesAnExistingDirectory(t *testing.T) {
	dir := t.TempDir()
	writeRequiredAssets(t, dir)
	out := t.TempDir()

	if err := publish(dir, out); err == nil {
		t.Fatal("publish() into an existing directory succeeded")
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("publish() wrote %d entries into an existing directory", len(entries))
	}
}

func TestPublishRequiresCompleteBuild(t *testing.T) {
	dir := t.TempDir()
	writeRequiredAssets(t, dir)
	if err := os.Remove(filepath.Join(dir, "xsd.wasm")); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	out := filepath.Join(t.TempDir(), "site")

	err := publish(dir, out)
	if err == nil || !strings.Contains(err.Error(), "make wasm") {
		t.Fatalf("publish() error = %v, want build instruction", err)
	}
	if _, statErr := os.Stat(out); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("Stat(site) error = %v, want no directory after a failed publish", statErr)
	}
}

func TestPublishRemovesItsDirectoryWhenACopyFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads files whatever their mode")
	}
	dir := t.TempDir()
	writeRequiredAssets(t, dir)
	unreadable := filepath.Join(dir, "js", "xsd-runtime.js")
	if err := os.Chmod(unreadable, 0); err != nil {
		t.Fatalf("Chmod() error = %v", err)
	}
	out := filepath.Join(t.TempDir(), "site")

	err := publish(dir, out)
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("publish() error = %v, want the copy's permission error", err)
	}
	if _, statErr := os.Stat(out); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("Stat(site) error = %v, want no directory after a failed publish", statErr)
	}
}
