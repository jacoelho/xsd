package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// run owns one os.Root for the whole run: startup asset checks and every
// request-time open go through it, so replacing a file or parent directory
// cannot redirect reads outside dir. The root closes only after serving stops,
// including on startup and shutdown failures, and its close error is joined
// into the result.
func run(ctx context.Context, addr, dir string) (runErr error) {
	assets, err := openSite(dir)
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, assets.Close()) }()
	srv := newServer(addr, assets)
	var listen net.ListenConfig
	listener, err := listen.Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	log.Printf("serving %s at http://%s%s", dir, listener.Addr(), sitePath)
	return serve(ctx, srv, listener)
}

func serve(ctx context.Context, srv *http.Server, listener net.Listener) error {
	result := make(chan error, 1)
	go func() {
		result <- srv.Serve(listener)
	}()

	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return errors.Join(fmt.Errorf("shut down web server: %w", err), srv.Close())
		}
		err := <-result
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func newServer(addr string, assets *os.Root) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           assetHandler{assets: assets},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
}

type assetHandler struct {
	assets *os.Root
}

// ServeHTTP checks regularity on the opened file, not the path, so a swap
// after startup validation cannot serve a directory or special file. The file
// is closed when the request returns.
func (h assetHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	asset, ok := assetForPath(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	file, err := h.assets.Open(filepath.FromSlash(asset.name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			log.Printf("close web asset %s: %v", asset.name, closeErr)
		}
	}()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", asset.contentType)
	http.ServeContent(w, r, asset.name, info.ModTime(), file)
}
