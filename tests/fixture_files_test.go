package tests_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTestFile(tb testing.TB, path, data string) {
	tb.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		tb.Fatalf("MkdirAll(%s) error = %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		tb.Fatalf("WriteFile(%s) error = %v", path, err)
	}
}
