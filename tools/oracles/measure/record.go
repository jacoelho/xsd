package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing/fstest"

	"github.com/jacoelho/xsd/internal/corpus"
)

// record writes results as observation rows. With all set it also writes the
// profile of the measurement, dated date; otherwise it keeps the rows of
// unmeasured cases and the profile they share.
func record(inv *corpus.Inventory, results map[string]runResult, all bool, digest, date string) error { //nolint:revive // all selects between a full and a partial rewrite, a single decision.
	versions, err := providerVersions(results)
	if err != nil {
		return err
	}
	if all {
		profile := corpus.Profile{Providers: versions, Date: date, Image: digest}
		return write(inv, results, nil, &profile)
	}
	kept, err := unmeasuredRows(inv, results, digest, versions)
	if err != nil {
		return err
	}
	return write(inv, results, kept, nil)
}

// providerVersions returns the one version each provider reported across
// every run. A provider whose every run failed, which run.sh reports with
// version "?", has none.
func providerVersions(results map[string]runResult) (map[corpus.Provider]string, error) {
	versions := make(map[corpus.Provider]string)
	for id, res := range results {
		for p, v := range res.versions {
			if prev, ok := versions[p]; ok && prev != v {
				return nil, fmt.Errorf("%s reported %s version %q and %q", id, p, prev, v)
			}
			versions[p] = v
		}
	}
	return versions, nil
}

// unmeasuredRows returns the existing rows of every measured case of inv not
// in results, dropping rows of cases inv no longer holds or no longer measures.
// The profile they come from must name image digest and every version in
// versions. It reads the tree without writing to it, so a refused run leaves it
// unchanged.
func unmeasuredRows(inv *corpus.Inventory, results map[string]runResult, digest string, versions map[corpus.Provider]string) ([]corpus.Row, error) {
	recorded, err := recordedObservations(inv)
	if err != nil {
		return nil, err
	}
	obs, err := corpus.LoadObservations(recorded, inv)
	if err != nil {
		return nil, err
	}
	if obs.Profile.Image != digest {
		return nil, fmt.Errorf("image inputs are %s in %s but %s now; measure every case", obs.Profile.Image, corpus.ProfilePath, digest)
	}
	for _, p := range corpus.Providers() {
		if v, reported := versions[p]; reported && obs.Profile.Providers[p] != v {
			return nil, fmt.Errorf("%s is %q in %s but %q now; measure every case", p, obs.Profile.Providers[p], corpus.ProfilePath, v)
		}
	}
	members := measuredCaseIDs(inv)
	return slices.DeleteFunc(obs.Rows, func(r corpus.Row) bool {
		_, remeasured := results[r.CaseID]
		return remeasured || !members[r.CaseID]
	}), nil
}

func measuredCaseIDs(inv *corpus.Inventory) map[string]bool {
	ids := make(map[string]bool, len(inv.Cases))
	for i := range inv.Cases {
		if inv.Cases[i].Measured() {
			ids[inv.Cases[i].ID] = true
		}
	}
	return ids
}

// recordedObservations returns the profile and every observation file of inv
// in memory. An observation file that does not exist, one whose shard was
// added since the last measurement, reads as an empty file: its cases have no
// rows to keep.
func recordedObservations(inv *corpus.Inventory) (fs.FS, error) {
	tree := os.DirFS("tests")
	profile, err := fs.ReadFile(tree, corpus.ProfilePath)
	if err != nil {
		return nil, err
	}
	recorded := fstest.MapFS{corpus.ProfilePath: {Data: profile}}
	for _, name := range inv.ObservationPaths() {
		data, err := fs.ReadFile(tree, name)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		recorded[name] = &fstest.MapFile{Data: data}
	}
	return recorded, nil
}

// write replaces every observation file with the rows of results and kept,
// and the profile with profile unless it is nil. It renders every file before
// writing any, so a row or profile that does not validate, or a measured case
// whose rows break the measured-row rule, leaves the tree unchanged. It writes
// the profile last: after a failed write the earlier profile remains, and its
// image digest refuses a partial run of a new image.
func write(inv *corpus.Inventory, results map[string]runResult, kept []corpus.Row, profile *corpus.Profile) error {
	files, profileText, err := render(inv, results, kept, profile)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if err := writeFile(filepath.Join("tests", filepath.FromSlash(name)), files[name]); err != nil {
			return err
		}
	}
	if profileText == nil {
		return nil
	}
	return writeFile(filepath.Join("tests", filepath.FromSlash(corpus.ProfilePath)), profileText)
}

// render returns the text of every observation file, keyed by path relative
// to the tests directory, and of the profile unless profile is nil.
func render(inv *corpus.Inventory, results map[string]runResult, kept []corpus.Row, profile *corpus.Profile) (files map[string][]byte, profileText []byte, err error) {
	measured, err := measuredRows(inv, results)
	if err != nil {
		return nil, nil, err
	}
	byFile, err := rowsByFile(inv, append(kept, measured...))
	if err != nil {
		return nil, nil, err
	}
	files = make(map[string][]byte, len(byFile))
	for name, fileRows := range byFile {
		if files[name], err = corpus.FormatRows(name, fileRows); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	if profile != nil {
		if profileText, err = corpus.FormatProfile(*profile); err != nil {
			return nil, nil, fmt.Errorf("measured profile: %w", err)
		}
	}
	return files, profileText, nil
}

// measuredRows returns the rows of results, which obey the measured-row rule
// of corpus.Case.CheckCoverage.
func measuredRows(inv *corpus.Inventory, results map[string]runResult) ([]corpus.Row, error) {
	var rows []corpus.Row
	for i := range inv.Cases {
		c := &inv.Cases[i]
		res, measured := results[c.ID]
		if !measured {
			continue
		}
		if err := c.CheckCoverage(res.rows); err != nil {
			return nil, err
		}
		rows = append(rows, res.rows...)
	}
	return rows, nil
}

// rowsByFile groups rows by observation file, with an entry for every
// observation file of inv.
func rowsByFile(inv *corpus.Inventory, rows []corpus.Row) (map[string][]corpus.Row, error) {
	byFile := make(map[string][]corpus.Row)
	for _, name := range inv.ObservationPaths() {
		byFile[name] = nil
	}
	for _, r := range rows {
		name, err := corpus.ObservationPath(r.CaseID)
		if err != nil {
			return nil, err
		}
		byFile[name] = append(byFile[name], r)
	}
	return byFile, nil
}

// writeFile replaces name with data through a temporary file of its own, so
// measurements in other checkouts that share the run cache can write the same
// entry at once and a reader sees either file whole.
func writeFile(name string, data []byte) error {
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(name)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	err = errors.Join(err, tmp.Chmod(0o644), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), name)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}
