// Package corpus reads the conformance corpus under tests: the hand-written
// inventory of cases and expectations in tests/manifest, and the measured
// cross-validator observations in tests/oracles. tests/README.md owns the
// meaning of both; this package owns their file layout and grammar.
//
// Every loader reads from an fs.FS rooted at the tests directory, and every
// formatter returns the bytes of a file, so callers choose the filesystem and
// the package performs no file I/O of its own.
package corpus

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// IndexPath is the inventory index: the header and the ordered shard list.
const IndexPath = "manifest/index.json"

// Inventory is the hand-written corpus inventory: every case, in shard order.
type Inventory struct {
	shards []string
	Cases  []Case
}

// LoadInventory reads the index and every shard it lists from fsys, rooted at
// the tests directory, and validates the result. A key the grammar does not
// declare, a key spelt in another case and a repeated key are errors, so a
// misspelt optional key cannot load as an absent one.
func LoadInventory(fsys fs.FS) (Inventory, error) {
	var idx index
	if err := readJSON(fsys, IndexPath, &idx); err != nil {
		return Inventory{}, err
	}
	if idx.Version == "" || idx.Specification == "" || len(idx.Shards) == 0 {
		return Inventory{}, fmt.Errorf("%s needs a version, a specification and shards", IndexPath)
	}
	inv := Inventory{shards: idx.Shards}
	seen := make(map[string]bool, len(idx.Shards))
	for _, name := range idx.Shards {
		if seen[name] {
			return Inventory{}, fmt.Errorf("%s lists shard %q twice", IndexPath, name)
		}
		seen[name] = true
		cases, err := loadShard(fsys, name)
		if err != nil {
			return Inventory{}, err
		}
		inv.Cases = append(inv.Cases, cases...)
	}
	if err := validateCases(inv.Cases); err != nil {
		return Inventory{}, err
	}
	return inv, nil
}

// ShardPaths returns the slash-separated paths, relative to the tests
// directory, of every inventory file: the index, then the shards in order.
func (inv *Inventory) ShardPaths() []string {
	paths := []string{IndexPath}
	for _, name := range inv.shards {
		paths = append(paths, path.Clean(shardPath(name)))
	}
	return paths
}

// index is the IndexPath file; source records the upstream suites the
// inventory was extracted from, which no consumer interprets.
type index struct {
	Version       string          `json:"version"`
	Specification string          `json:"specification"`
	Source        json.RawMessage `json:"source"`
	Shards        []string        `json:"shards"`
}

// shard is an inventory shard file; loadShard decodes each case on its own so
// an error names the case.
type shard struct {
	Cases []json.RawMessage `json:"cases"`
}

// loadShard reads one shard; every case in it must belong to it.
func loadShard(fsys fs.FS, name string) ([]Case, error) {
	var s shard
	if err := readJSON(fsys, shardPath(name), &s); err != nil {
		return nil, err
	}
	cases := make([]Case, len(s.Cases))
	for i, raw := range s.Cases {
		c := &cases[i]
		if err := decodeJSON(raw, c); err != nil {
			var id struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(raw, &id) //nolint:errcheck // The ID only labels the decoding error; an undecodable one stays empty.
			return nil, fmt.Errorf("%s case %d %q: %w", shardPath(name), i, id.ID, err)
		}
		want, err := shardName(c.ID)
		if err != nil {
			return nil, err
		}
		if want != name {
			return nil, fmt.Errorf("case %q is in shard %q, want %q", c.ID, name, want)
		}
	}
	return cases, nil
}

// shardName returns the inventory shard that owns caseID: W3C cases by upstream
// test set, with the NIST datatype set split by its atomic, list and union
// groups to bound file size; Xerces-J cases together; project cases by their
// second ID segment, and single-segment project IDs in project/top-level.
func shardName(caseID string) (string, error) {
	segments := strings.Split(caseID, "/")
	source := Source(segments[0])
	switch {
	case source == SourceXercesJ && len(segments) > 1:
		return segments[0], nil
	case source == SourceProject && len(segments) == 2:
		return segments[0] + "/top-level", nil
	case source == SourceProject && len(segments) > 2:
		return segments[0] + "/" + segments[1], nil
	case source == SourceW3C && len(segments) > 3:
		set := strings.TrimSuffix(strings.TrimSuffix(segments[2], ".testSet"), ".xml")
		name := segments[0] + "/" + segments[1] + "/" + set
		if segments[2] == "NISTXMLSchemaDatatypes.testSet" {
			group, _, _ := strings.Cut(segments[3], "-")
			name += "-" + group
		}
		return name, nil
	}
	return "", fmt.Errorf("case ID %q has no shard", caseID)
}

func shardPath(name string) string {
	return "manifest/" + name + ".json"
}
