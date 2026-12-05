package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// publish writes the site from dir to the directory out, which it creates, so
// out holds exactly the site. It refuses an existing out and leaves it
// untouched; a publish that fails after creating out removes it.
func publish(dir, out string) (publishErr error) {
	assets, err := openSite(dir)
	if err != nil {
		return err
	}
	defer func() { publishErr = errors.Join(publishErr, assets.Close()) }()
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
