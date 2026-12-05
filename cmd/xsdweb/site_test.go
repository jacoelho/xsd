package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateAssetsRequiresCompleteBuild(t *testing.T) {
	dir := t.TempDir()
	err := validateAssets(openAssetRoot(t, dir))
	if err == nil || !strings.Contains(err.Error(), "make wasm") {
		t.Fatalf("validateAssets() error = %v, want build instruction", err)
	}

	writeRequiredAssets(t, dir)
	if err := validateAssets(openAssetRoot(t, dir)); err != nil {
		t.Fatalf("validateAssets() error = %v", err)
	}

	wasm := filepath.Join(dir, "xsd.wasm")
	if err := os.Remove(wasm); err != nil {
		t.Fatalf("Remove(%s) error = %v", wasm, err)
	}
	if err := os.Symlink(filepath.Join(dir, "index.html"), wasm); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}
	if err := validateAssets(openAssetRoot(t, dir)); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("validateAssets(symlink) error = %v, want regular-file error", err)
	}
}

func writeRequiredAssets(t *testing.T, dir string) {
	t.Helper()
	for _, asset := range webAssets {
		path := filepath.Join(dir, filepath.FromSlash(asset.name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("MkdirAll(%s) error = %v", path, err)
		}
		if err := os.WriteFile(path, []byte("asset"), 0o600); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", path, err)
		}
	}
}

func TestValidateAssetsRejectsEscapingParentSymlink(t *testing.T) {
	dir := t.TempDir()
	writeRequiredAssets(t, dir)
	external := t.TempDir()
	for _, name := range []string{"validation-flow.js", "validation-worker.js", "xml-highlight.js", "xsd-worker.js", "xsd-runtime.js"} {
		if err := os.WriteFile(filepath.Join(external, name), []byte("external"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	js := filepath.Join(dir, "js")
	if err := os.Rename(js, filepath.Join(dir, "original-js")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, js); err != nil {
		t.Fatal(err)
	}
	if err := validateAssets(openAssetRoot(t, dir)); err == nil {
		t.Fatal("validateAssets() accepted an asset outside the configured directory")
	}
}

func openAssetRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Errorf("Root.Close() = %v", err)
		}
	})
	return root
}
