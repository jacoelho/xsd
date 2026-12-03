package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
		{name: "invalid", args: []string{"-unknown"}, wantErr: flag.ErrHelp},
		{name: "help", args: []string{"-h"}, wantErr: flag.ErrHelp},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var output bytes.Buffer
			got, err := parseCommandOptions(tt.args, &output)
			if tt.name == "invalid" {
				if err == nil {
					t.Fatal("parseCommandOptions() accepted unknown flag")
				}
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("parseCommandOptions() error = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("parseCommandOptions() = %+v, want %+v", got, tt.want)
			}
		})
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

func TestNewServerServesIndexAtHostedPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("ok"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	srv := httptest.NewServer(newServer(":0", openAssetRoot(t, dir)).Handler)
	defer srv.Close()

	for _, path := range []string{"/xsd/", "/xsd/index.html"} {
		resp := request(t, srv, http.MethodGet, path)
		if resp.StatusCode != http.StatusOK {
			closeResponse(t, resp)
			t.Fatalf("GET %s status = %d, want %d", path, resp.StatusCode, http.StatusOK)
		}
		body, err := io.ReadAll(resp.Body)
		closeResponse(t, resp)
		if err != nil {
			t.Fatalf("ReadAll() error = %v", err)
		}
		if string(body) != "ok" {
			t.Fatalf("GET %s body = %q, want %q", path, body, "ok")
		}
	}
}

func TestNewServerBoundsEveryConnectionPhase(t *testing.T) {
	srv := newServer(defaultAddress, openAssetRoot(t, t.TempDir()))
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Fatalf("server timeouts = header %s, read %s, write %s, idle %s, want every one positive",
			srv.ReadHeaderTimeout, srv.ReadTimeout, srv.WriteTimeout, srv.IdleTimeout)
	}
	if srv.MaxHeaderBytes <= 0 {
		t.Fatalf("MaxHeaderBytes = %d, want a positive bound", srv.MaxHeaderBytes)
	}
}

func TestServeStopsCleanlyOnCancellation(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("ok"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	var listen net.ListenConfig
	listener, err := listen.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, newServer(listener.Addr().String(), openAssetRoot(t, dir)), listener)
	}()

	client := &http.Client{Timeout: time.Second}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+listener.Addr().String()+"/xsd/", http.NoBody)
	if err != nil {
		t.Fatalf("NewRequestWithContext() error = %v", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	closeResponse(t, resp)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve() did not stop after cancellation")
	}
}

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

func TestAssetHandlerSetsHeadersRejectsWritesAndHidesDirectoryListings(t *testing.T) {
	dir := t.TempDir()
	writeRequiredAssets(t, dir)
	srv := httptest.NewServer(assetHandler{assets: openAssetRoot(t, dir)})
	defer srv.Close()

	resp := request(t, srv, http.MethodGet, "/xsd/xsd.wasm")
	if got := resp.Header.Get("Content-Type"); got != "application/wasm" {
		t.Fatalf("Content-Type = %q, want application/wasm", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	closeResponse(t, resp)

	resp = request(t, srv, http.MethodPost, "/xsd/")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want %d", resp.StatusCode, http.StatusMethodNotAllowed)
	}
	closeResponse(t, resp)

	resp = request(t, srv, http.MethodGet, "/xsd/js/")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("directory status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}
	closeResponse(t, resp)
}

func TestAssetHandlerServesOnlyCatalog(t *testing.T) {
	dir := t.TempDir()
	writeRequiredAssets(t, dir)
	for _, name := range []string{
		"package.json",
		"validation-worker.test.js",
		"node_modules/module/index.js",
		".secret",
		"browser/validator.spec.js",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("MkdirAll(%s) error = %v", path, err)
		}
		if err := os.WriteFile(path, []byte("private"), 0o600); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", path, err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "package.json"), filepath.Join(dir, "leak")); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}

	srv := httptest.NewServer(assetHandler{assets: openAssetRoot(t, dir)})
	defer srv.Close()
	for _, path := range []string{
		"/",
		"/index.html",
		"/xsd.wasm",
		"/js/xsd-worker.js",
		"/xsd",
		"/xsd/package.json",
		"/xsd/validation-worker.test.js",
		"/xsd/node_modules/module/index.js",
		"/xsd/.secret",
		"/xsd/browser/validator.spec.js",
		"/xsd/leak",
	} {
		resp := request(t, srv, http.MethodGet, path)
		if resp.StatusCode != http.StatusNotFound {
			closeResponse(t, resp)
			t.Fatalf("GET %s status = %d, want %d", path, resp.StatusCode, http.StatusNotFound)
		}
		closeResponse(t, resp)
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

func request(t *testing.T, srv *httptest.Server, method, path string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, http.NoBody)
	if err != nil {
		t.Fatalf("NewRequestWithContext() error = %v", err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	return resp
}

func closeResponse(t *testing.T, resp *http.Response) {
	t.Helper()
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("Body.Close() error = %v", err)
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

func TestAssetHandlerRejectsReplacedAssets(t *testing.T) {
	for _, replacement := range []string{"parent symlink", "file symlink", "directory"} {
		t.Run(replacement, func(t *testing.T) {
			dir := t.TempDir()
			writeRequiredAssets(t, dir)
			handler := assetHandler{assets: openAssetRoot(t, dir)}
			external := t.TempDir()
			const name = "validation-flow.js"
			if err := os.WriteFile(filepath.Join(external, name), []byte("external secret"), 0o600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "js", name)
			if replacement == "parent symlink" {
				path = filepath.Join(dir, "js")
			}
			if err := os.Rename(path, path+"-original"); err != nil {
				t.Fatal(err)
			}
			var err error
			switch replacement {
			case "parent symlink":
				err = os.Symlink(external, path)
			case "file symlink":
				err = os.Symlink(filepath.Join(external, name), path)
			case "directory":
				err = os.Mkdir(path, 0o700)
			}
			if err != nil {
				t.Fatal(err)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/xsd/js/"+name, http.NoBody))
			if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "external secret") {
				t.Fatalf("GET replaced asset = %d %q, want 404 without external content", response.Code, response.Body.String())
			}
		})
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
