package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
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

// openSite opens dir as the site root after checking that it holds every file
// of the site.
func openSite(dir string) (*os.Root, error) {
	assets, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open web asset directory %s: %w", dir, err)
	}
	if err := validateAssets(assets); err != nil {
		return nil, errors.Join(err, assets.Close())
	}
	return assets, nil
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
