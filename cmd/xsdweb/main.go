// Package main serves the browser validator site on a local address, or writes
// it to a directory for publication.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	defaultAddress = "127.0.0.1:8765"
	addressFlag    = "addr"
	// sitePath is the URL path of the hosted page. The local server serves the
	// site there, so a page module that names a root-absolute URL fails locally
	// as it would when hosted.
	sitePath              = "/xsd/"
	indexName             = "index.html"
	javascriptContentType = "text/javascript; charset=utf-8"
)

type webAsset struct {
	name        string
	contentType string
}

type commandOptions struct {
	address string
	dir     string
	publish string
}

// webAssets is the site: the files the server serves under sitePath and the
// files publish writes. sitePath itself serves indexName.
var webAssets = [...]webAsset{
	{name: indexName, contentType: "text/html; charset=utf-8"},
	{name: "wasm_exec.js", contentType: javascriptContentType},
	{name: "xsd.wasm", contentType: "application/wasm"},
	{name: "js/validation-flow.js", contentType: javascriptContentType},
	{name: "js/validation-worker.js", contentType: javascriptContentType},
	{name: "js/xml-highlight.js", contentType: javascriptContentType},
	{name: "js/xsd-worker.js", contentType: javascriptContentType},
	{name: "js/xsd-runtime.js", contentType: javascriptContentType},
}

func main() {
	options, err := parseCommandOptions(os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		os.Exit(2)
	}
	if err := command(options); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func parseCommandOptions(args []string, output io.Writer) (commandOptions, error) {
	flags := flag.NewFlagSet("xsdweb", flag.ContinueOnError)
	flags.SetOutput(output)
	options := commandOptions{}
	flags.StringVar(&options.address, addressFlag, defaultAddress, "listen address; refused with -publish, which does not listen")
	flags.StringVar(&options.dir, "dir", "web", "directory holding the built site")
	flags.StringVar(&options.publish, "publish", "", "write the site to this new directory instead of serving it")
	if err := flags.Parse(args); err != nil {
		return commandOptions{}, err
	}
	if options.publish != "" && flagIsSet(flags, addressFlag) {
		conflict := fmt.Errorf("-%s does not apply with -publish, which does not listen", addressFlag)
		_, printErr := fmt.Fprintln(output, conflict)
		return commandOptions{}, errors.Join(conflict, printErr)
	}
	return options, nil
}

func flagIsSet(flags *flag.FlagSet, name string) bool {
	set := false
	flags.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

func command(options commandOptions) error {
	if options.publish != "" {
		return publish(options.dir, options.publish)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, options.address, options.dir)
}

// run owns one os.Root for the whole run: startup asset checks and every
// request-time open go through it, so replacing a file or parent directory
// cannot redirect reads outside dir. The root closes only after serving stops,
// including on startup and shutdown failures, and its close error is joined
// into the result.
func run(ctx context.Context, addr, dir string) (runErr error) {
	assets, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open web asset directory %s: %w", dir, err)
	}
	defer func() { runErr = errors.Join(runErr, assets.Close()) }()
	if assetErr := validateAssets(assets); assetErr != nil {
		return assetErr
	}

	srv := newServer(addr, assets)
	var listen net.ListenConfig
	listener, err := listen.Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	log.Printf("serving %s at http://%s%s", dir, listener.Addr(), sitePath)
	return serve(ctx, srv, listener)
}

// publish writes the site from dir to the directory out, which it creates, so
// out holds exactly the site. It refuses an existing out and leaves it
// untouched; a publish that fails after creating out removes it.
func publish(dir, out string) (publishErr error) {
	assets, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open web asset directory %s: %w", dir, err)
	}
	defer func() { publishErr = errors.Join(publishErr, assets.Close()) }()
	if assetErr := validateAssets(assets); assetErr != nil {
		return assetErr
	}
	//nolint:gosec // The host that serves the published site reads it as another user.
	if mkdirErr := os.Mkdir(out, 0o755); mkdirErr != nil {
		return fmt.Errorf("publish needs a new site directory: %w", mkdirErr)
	}
	defer func() {
		if publishErr != nil {
			publishErr = errors.Join(publishErr, os.RemoveAll(out))
		}
	}()
	site, err := os.OpenRoot(out)
	if err != nil {
		return fmt.Errorf("open site directory %s: %w", out, err)
	}
	defer func() { publishErr = errors.Join(publishErr, site.Close()) }()
	for _, asset := range webAssets {
		if copyErr := copyAsset(assets, site, filepath.FromSlash(asset.name)); copyErr != nil {
			return fmt.Errorf("publish web asset %s: %w", asset.name, copyErr)
		}
	}
	return nil
}

func copyAsset(from, to *os.Root, name string) error {
	data, err := from.ReadFile(name)
	if err != nil {
		return err
	}
	if err := to.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	return to.WriteFile(name, data, 0o644)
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

func validateAssets(assets *os.Root) error {
	for _, asset := range webAssets {
		path := filepath.Join(assets.Name(), filepath.FromSlash(asset.name))
		info, err := assets.Lstat(filepath.FromSlash(asset.name))
		if err != nil {
			return fmt.Errorf("web asset %s is unavailable; run `make wasm`: %w", path, err)
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("web asset %s must be a non-empty regular file; run `make wasm`", path)
		}
	}
	return nil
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

func assetForPath(urlPath string) (webAsset, bool) {
	name, ok := strings.CutPrefix(urlPath, sitePath)
	if !ok {
		return webAsset{}, false
	}
	if name == "" {
		name = indexName
	}
	for _, asset := range webAssets {
		if name == asset.name {
			return asset, true
		}
	}
	return webAsset{}, false
}
