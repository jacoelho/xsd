package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/jacoelho/xsd/internal/corpus"
)

func cachePath(dir string) (string, error) {
	if dir != "" {
		return dir, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "xsd-oracles-measure"), nil
}

// cachedRun returns the cache file of the run of c on in.
func (m *measurer) cachedRun(c *corpus.Case, in runInputs) (string, error) {
	key, err := m.files.cacheKey(m.digest, c, in)
	if err != nil {
		return "", err
	}
	return filepath.Join(m.cache, key[:2], key+".tsv"), nil
}

// forget removes the cached run of every phase of cases. A phase's key does
// not depend on the providers it is measured with, so every phase is known
// before the schema phase has run.
func (m *measurer) forget(cases []*corpus.Case) error {
	for _, c := range cases {
		for _, p := range phases(c) {
			if err := m.forgetPhase(c, p); err != nil {
				return fmt.Errorf("%s: %w", c.ID, err)
			}
		}
	}
	return nil
}

func (m *measurer) forgetPhase(c *corpus.Case, p phase) error {
	in, err := phaseInputs(c, p.instance)
	if err != nil {
		return err
	}
	cached, err := m.cachedRun(c, in)
	if err != nil {
		return err
	}
	if err := os.Remove(cached); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// fileDigests memoises the content digest of each file by absolute path, so
// overlapping mount roots read a file once per run.
type fileDigests struct {
	digests map[string][sha256.Size]byte
	mu      sync.Mutex
}

func (d *fileDigests) of(abs string) ([sha256.Size]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if sum, ok := d.digests[abs]; ok {
		return sum, nil
	}
	data, err := os.ReadFile(abs) //nolint:gosec // Names are inventory paths under tests.
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	if d.digests == nil {
		d.digests = make(map[string][sha256.Size]byte)
	}
	sum := sha256.Sum256(data)
	d.digests[abs] = sum
	return sum, nil
}

// cacheKey covers the image digest, the case, the run arguments and the bytes
// of every regular file under the mount root, since the providers read the
// whole mounted directory and nothing outside it. The root enters the key
// relative to the working directory, so checkouts at different paths share
// cached runs.
func (d *fileDigests) cacheKey(digest string, c *corpus.Case, in runInputs) (string, error) {
	h := sha256.New()
	writeField(h, digest)
	writeField(h, c.ID)
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if wd, err = filepath.EvalSymlinks(wd); err != nil {
		return "", err
	}
	relRoot, err := filepath.Rel(wd, in.root)
	if err != nil {
		return "", err
	}
	keyed := in
	keyed.root = filepath.ToSlash(relRoot)
	for _, a := range keyed.args() {
		writeField(h, a)
	}
	if err := d.writeTree(h, in.root); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (d *fileDigests) writeTree(h hash.Hash, root string) error {
	return filepath.WalkDir(root, func(abs string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			return err
		}
		return d.write(h, filepath.ToSlash(rel), abs)
	})
}

func (d *fileDigests) write(h hash.Hash, label, abs string) error {
	sum, err := d.of(abs)
	if err != nil {
		return err
	}
	writeField(h, label)
	writeField(h, string(sum[:]))
	return nil
}

func writeField(h hash.Hash, s string) {
	h.Write(fmt.Appendf(nil, "%d:%s,", len(s), s))
}
