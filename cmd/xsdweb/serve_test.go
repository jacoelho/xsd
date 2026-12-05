package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
