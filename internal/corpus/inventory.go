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
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
)

// IndexPath is the inventory index: the header and the ordered shard list.
const IndexPath = "manifest/index.json"

// Source is where the expected results of a case come from. It is the first
// segment of the case's ID.
type Source string

// The expected sources of a case.
const (
	SourceProject Source = "project"
	SourceXercesJ Source = "xerces-j"
	SourceW3C     Source = "w3c"
)

// Sources returns every expected source, in the order the harness runs them.
func Sources() []Source {
	return []Source{SourceProject, SourceXercesJ, SourceW3C}
}

// prefix returns what the ID of every case of s starts with.
func (s Source) prefix() string {
	return string(s) + "/"
}

// SchemaPhase names the schema phase of a case; an instance phase is named by
// its instance's test name.
const SchemaPhase = "schema"

// Inventory is the hand-written corpus inventory: every case, in shard order.
type Inventory struct {
	shards []string
	Cases  []Case
}

// Case is one corpus case: an optional schema phase and its instance phases.
// Title, Source, DocRefs and Internal are provenance metadata that no
// consumer interprets; Source and DocRefs keep their upstream shape.
type Case struct {
	Schema         *Schema         `json:"schema"`
	ID             string          `json:"id"`
	ExpectedSource Source          `json:"expectedSource"`
	Title          string          `json:"title"`
	Source         json.RawMessage `json:"source"`
	DocRefs        json.RawMessage `json:"docRefs"`
	Internal       json.RawMessage `json:"internal"`
	Instances      []Instance      `json:"instances"`
	Files          []File          `json:"files"`
}

// Schema is the schema phase of a case. TestName, Status and Version are
// upstream provenance metadata that no consumer interprets.
type Schema struct {
	Rule        *Rule                   `json:"rule"`
	Oracle      map[Source]Provenance   `json:"oracle"`
	Differences map[Provider]Difference `json:"differences"`
	Expected    Expectation             `json:"expected"`
	ErrorCode   string                  `json:"errorCode"`
	TestName    string                  `json:"testName"`
	Status      string                  `json:"status"`
	Version     string                  `json:"version"`
	Documents   []Document              `json:"documents"`
}

// Instance is one instance phase of a case. Status, Version and
// InternalExpected are upstream or extraction provenance metadata that no
// consumer interprets.
type Instance struct {
	Rule             *Rule                   `json:"rule"`
	Oracle           map[Source]Provenance   `json:"oracle"`
	Differences      map[Provider]Difference `json:"differences"`
	TestName         string                  `json:"testName"`
	File             string                  `json:"file"`
	Expected         Expectation             `json:"expected"`
	ErrorCode        string                  `json:"errorCode"`
	Status           string                  `json:"status"`
	Version          string                  `json:"version"`
	InternalExpected string                  `json:"internalExpected"`
}

// Phase is what every schema or instance phase has: its name within its case,
// the project expectation, the rule that decides it, the hand-written
// provenance, the diagnosed differences of cross-validator providers and the
// code of the diagnostic an expected rejection reports first.
type Phase struct {
	rule        *Rule
	oracle      map[Source]Provenance
	Differences map[Provider]Difference
	Name        string
	Expected    Expectation
	errorCode   string
}

// Document is a schema compilation root. Role is upstream metadata that no
// consumer interprets.
type Document struct {
	File string `json:"file"`
	Role string `json:"role"`
}

// File is a corpus file a case references.
type File struct {
	File string `json:"file"`
	Role string `json:"role"`
}

// Expectation is the project's expected result of a schema or instance phase.
type Expectation string

// The project expectations.
const (
	ExpectedValid   Expectation = "valid"
	ExpectedInvalid Expectation = "invalid"
)

// known reports whether e is a project expectation.
func (e Expectation) known() bool {
	return e == ExpectedValid || e == ExpectedInvalid
}

// Provenance is a hand-written original expectation under oracle.w3c or
// oracle.project: the upstream or earlier project result that the effective
// expectation corrects.
type Provenance struct {
	Expected Expectation `json:"expected"`
	Reason   string      `json:"reason"`
	SpecRef  string      `json:"specRef"`
}

// Rule names the specification clause or interpretation record that decides
// a phase's expectation. Clause is empty where no label was recorded.
type Rule struct {
	SpecRef string `json:"specRef"`
	Clause  string `json:"clause"`
}

// Difference explains why a provider's measured validity differs from the
// project expectation: Record names an interpretation record (I-NNN) or the
// anchor of a qualification-table row in docs/spec/INTERPRETATIONS.md.
type Difference struct {
	Record string `json:"record"`
}

// Phases returns the case's phases in order: the schema phase, when present,
// then every instance phase.
func (c *Case) Phases() []Phase {
	phases := make([]Phase, 0, 1+len(c.Instances))
	if s := c.Schema; s != nil {
		phases = append(phases, Phase{Name: SchemaPhase, Expected: s.Expected, rule: s.Rule, oracle: s.Oracle, Differences: s.Differences, errorCode: s.ErrorCode})
	}
	for _, inst := range c.Instances {
		phases = append(phases, Phase{Name: inst.TestName, Expected: inst.Expected, rule: inst.Rule, oracle: inst.Oracle, Differences: inst.Differences, errorCode: inst.ErrorCode})
	}
	return phases
}

// DeclaredFiles returns the slash-separated paths, relative to the tests
// directory, of every file c declares: its schema roots, its instances and its
// files entries, in that order. A file declared twice appears twice. Every
// path of a case from LoadInventory is under corpus/ and has no empty, "." or
// ".." element.
func (c *Case) DeclaredFiles() []string {
	var files []string
	if c.Schema != nil {
		for _, doc := range c.Schema.Documents {
			files = append(files, doc.File)
		}
	}
	for _, inst := range c.Instances {
		files = append(files, inst.File)
	}
	for _, f := range c.Files {
		files = append(files, f.File)
	}
	return files
}

// Measured reports whether the oracle observation contract of the
// tests/README.md Corpus Contract covers c: c is a project case, or a W3C case
// with a phase that carries an oracle.w3c expectation. LoadInventory rejects
// an oracle expectation equal to the effective one, so such a phase overrides
// the W3C expectation.
func (c *Case) Measured() bool {
	switch c.ExpectedSource {
	case SourceProject:
		return true
	case SourceW3C:
		return slices.ContainsFunc(c.Phases(), func(p Phase) bool {
			_, ok := p.oracle[SourceW3C]
			return ok
		})
	case SourceXercesJ:
	}
	return false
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

// validateCases checks the case invariants the tests/README.md Corpus Contract
// states: unique case IDs prefixed by their expected source, known expected
// values, an error code only on a phase expected invalid, every declared file
// a path under corpus/, a schema phase with at least one root, unique schema
// roots and instance names, well-formed provenance whose original expectation
// differs from the effective one, and well-formed rules and differences.
func validateCases(cases []Case) error {
	ids := make(map[string]bool, len(cases))
	for i := range cases {
		c := &cases[i]
		if ids[c.ID] {
			return fmt.Errorf("case %q is duplicated", c.ID)
		}
		ids[c.ID] = true
		if err := validateCase(c); err != nil {
			return err
		}
	}
	return nil
}

func validateCase(c *Case) error {
	if !slices.Contains(Sources(), c.ExpectedSource) {
		return fmt.Errorf("case %q has unknown expectedSource %q", c.ID, c.ExpectedSource)
	}
	if !strings.HasPrefix(c.ID, c.ExpectedSource.prefix()) {
		return fmt.Errorf("case %q is not prefixed by its expectedSource %q", c.ID, c.ExpectedSource)
	}
	if err := validateDeclaredFiles(c); err != nil {
		return err
	}
	if c.Schema != nil {
		if err := validateDocuments(c.ID, c.Schema.Documents); err != nil {
			return err
		}
	}
	if err := validateInstances(c); err != nil {
		return err
	}
	for _, p := range c.Phases() {
		if err := validatePhase(&p); err != nil {
			return fmt.Errorf("case %q phase %q: %w", c.ID, p.Name, err)
		}
	}
	return nil
}

// corpusDir is the directory, relative to the tests directory, that holds
// every file a case declares.
const corpusDir = "corpus"

// validateDeclaredFiles requires every file c declares, of any kind, to be a
// path that names one file under corpusDir by one spelling: slash-separated,
// with no empty, "." or ".." element. A consumer may then join a declared
// path onto the tests directory and compare two of them as strings.
func validateDeclaredFiles(c *Case) error {
	for _, name := range c.DeclaredFiles() {
		if !fs.ValidPath(name) || strings.ContainsRune(name, '\\') || !strings.HasPrefix(name, corpusDir+"/") {
			return fmt.Errorf("case %q declares file %q, want a slash-separated path under %s/ with no empty, \".\" or \"..\" element", c.ID, name, corpusDir)
		}
	}
	return nil
}

// validateInstances requires every instance a unique test name other than the
// schema phase's, since the name keys the instance phase.
func validateInstances(c *Case) error {
	names := make(map[string]bool, len(c.Instances))
	for _, inst := range c.Instances {
		switch {
		case inst.TestName == "" || inst.TestName == SchemaPhase:
			return fmt.Errorf("case %q has instance test name %q", c.ID, inst.TestName)
		case names[inst.TestName]:
			return fmt.Errorf("case %q duplicates instance %q", c.ID, inst.TestName)
		}
		names[inst.TestName] = true
	}
	return nil
}

func validateDocuments(id string, docs []Document) error {
	if len(docs) == 0 {
		return fmt.Errorf("case %q has a schema phase without documents", id)
	}
	files := make(map[string]bool, len(docs))
	for _, doc := range docs {
		if files[doc.File] {
			return fmt.Errorf("case %q duplicates schema document %q", id, doc.File)
		}
		files[doc.File] = true
	}
	return nil
}

func validatePhase(p *Phase) error {
	switch {
	case !p.Expected.known():
		return fmt.Errorf("unknown expected value %q", p.Expected)
	case p.Expected == ExpectedValid && p.errorCode != "":
		return fmt.Errorf("errorCode %q on a phase expected valid", p.errorCode)
	}
	for _, key := range slices.Sorted(maps.Keys(p.oracle)) {
		if err := validateProvenance(key, p.oracle[key], p.Expected); err != nil {
			return err
		}
	}
	if p.rule != nil && blank(p.rule.SpecRef) {
		return errors.New("rule has no specRef")
	}
	for _, provider := range slices.Sorted(maps.Keys(p.Differences)) {
		if err := validateDifference(provider, p.Differences[provider]); err != nil {
			return err
		}
	}
	return nil
}

func validateProvenance(key Source, entry Provenance, effective Expectation) error {
	switch {
	case key != SourceW3C && key != SourceProject:
		return fmt.Errorf("unknown oracle key %q", key)
	case !entry.Expected.known():
		return fmt.Errorf("oracle %q has unknown expected value %q", key, entry.Expected)
	case entry.Expected == effective:
		return fmt.Errorf("oracle %q expectation %q equals the effective expectation, so it corrects nothing", key, entry.Expected)
	case blank(entry.Reason):
		return fmt.Errorf("oracle %q has no reason", key)
	}
	return nil
}

func validateDifference(provider Provider, d Difference) error {
	if !provider.Known() {
		return fmt.Errorf("difference for unknown provider %q", provider)
	}
	switch {
	case d.Record == "":
		return fmt.Errorf("difference for %s has no record", provider)
	case !isRecordName(d.Record):
		return fmt.Errorf("difference for %s names record %q, want I-NNN or a row anchor", provider, d.Record)
	}
	return nil
}

// isRecordName reports whether s names an interpretation record, I-NNN, or a
// qualification-table row anchor of lowercase letters, digits and hyphens.
func isRecordName(s string) bool {
	if digits, ok := strings.CutPrefix(s, "I-"); ok {
		return len(digits) == 3 && strings.Trim(digits, "0123456789") == ""
	}
	return s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

func blank(s string) bool {
	return strings.Trim(s, " \t\r\n") == ""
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
