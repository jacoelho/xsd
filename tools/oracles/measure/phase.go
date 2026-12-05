package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/jacoelho/xsd/internal/corpus"
)

// caseResult is the rows of one case and the provider versions its runs
// reported.
type caseResult struct {
	versions map[corpus.Provider]string
	rows     []corpus.Row
	errored  bool
}

// phase is one run of a case: the schema phase, which has no instance, or the
// phase of one instance.
type phase struct {
	name     string
	instance string
}

// phases returns the runs of c in the order a measurement makes them: the
// schema phase, then the phase of each instance. A case without a schema has
// none.
func phases(c *corpus.Case) []phase {
	if c.Schema == nil {
		return nil
	}
	runs := make([]phase, 0, 1+len(c.Instances))
	runs = append(runs, phase{name: corpus.SchemaPhase})
	for _, inst := range c.Instances {
		runs = append(runs, phase{name: inst.TestName, instance: inst.File})
	}
	return runs
}

// measureCase measures the phases of c: the schema phase with every provider
// and each instance phase with the providers that accepted the schema, so it
// stops after the schema phase when none did.
func (m *measurer) measureCase(ctx context.Context, t turn, c *corpus.Case) (caseResult, error) {
	res := caseResult{versions: make(map[corpus.Provider]string)}
	providers := corpus.Providers()
	for _, p := range phases(c) {
		if len(providers) == 0 {
			break
		}
		run, err := m.measurePhase(ctx, t, c, p, providers)
		if err != nil {
			return caseResult{}, err
		}
		res.add(run)
		if p.instance == "" {
			providers = corpus.InstanceProviders(run.rows)
		}
	}
	return res, nil
}

func (r *caseResult) add(run phaseRun) {
	r.rows = append(r.rows, run.rows...)
	maps.Copy(r.versions, run.versions)
	r.errored = r.errored || run.errored
}

// measurePhase returns phase p of c measured with providers, from the cache
// or a run, and caches the output of a run that t observes.
func (m *measurer) measurePhase(ctx context.Context, t turn, c *corpus.Case, p phase, providers []corpus.Provider) (phaseRun, error) {
	in, err := phaseInputs(c, p.instance)
	if err != nil {
		return phaseRun{}, err
	}
	args := in.args()
	cached, err := m.cachedRun(c, in)
	if err != nil {
		return phaseRun{}, err
	}
	out, err := os.ReadFile(cached) //nolint:gosec // The cache path is derived from a content hash.
	fresh := errors.Is(err, fs.ErrNotExist)
	switch {
	case fresh:
		out, err = runOracles(ctx, t.slot, args)
		if err != nil {
			return phaseRun{}, fmt.Errorf("phase %s: %w", p.name, err)
		}
	case err != nil:
		return phaseRun{}, fmt.Errorf("phase %s: read cache: %w", p.name, err)
	}
	run, err := parseRun(c.ID, p.name, providers, out)
	if err != nil {
		return phaseRun{}, fmt.Errorf("phase %s: %w", p.name, err)
	}
	if fresh && t.observes(run) {
		if err := writeFile(cached, out); err != nil {
			return phaseRun{}, err
		}
	}
	return run, nil
}

// runInputs is the files of one phase run: the case's schema documents in
// manifest order and, for an instance phase, the instance. root is the
// directory run.sh mounts, which measure passes as --root and which every
// phase of a case shares.
type runInputs struct {
	instance string
	root     string
	schemas  []string
}

func phaseInputs(c *corpus.Case, instance string) (runInputs, error) {
	in := runInputs{schemas: make([]string, 0, len(c.Schema.Documents))}
	for _, doc := range c.Schema.Documents {
		in.schemas = append(in.schemas, filepath.Join("tests", doc.File))
	}
	if instance != "" {
		in.instance = filepath.Join("tests", instance)
	}
	root, err := mountRoot(c)
	if err != nil {
		return runInputs{}, err
	}
	in.root = root
	return in, nil
}

// mountRoot returns the deepest directory containing every file c declares,
// so the providers, which read only the mounted directory, see every schema
// root, dependency and instance of the case. Each file's directory is resolved
// through symlinks and the file's own name is kept, as run.sh does.
func mountRoot(c *corpus.Case) (string, error) {
	var root string
	for _, file := range c.DeclaredFiles() {
		abs, err := filepath.Abs(filepath.Join("tests", filepath.FromSlash(file)))
		if err != nil {
			return "", err
		}
		dir, err := filepath.EvalSymlinks(filepath.Dir(abs))
		if err != nil {
			return "", err
		}
		if root == "" {
			root = dir
			continue
		}
		for !within(root, dir) {
			root = filepath.Dir(root)
		}
	}
	if root == string(filepath.Separator) {
		return "", errors.New("case files share no directory narrower than /")
	}
	return root, nil
}

func within(root, name string) bool {
	rel, err := filepath.Rel(root, name)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// args returns the run.sh arguments: the mounted root, every schema document
// after the first as a --schema option, then the first, then the instance.
func (in runInputs) args() []string {
	args := []string{"--root", in.root}
	for _, doc := range in.schemas[1:] {
		args = append(args, "--schema", doc)
	}
	args = append(args, in.schemas[0])
	if in.instance != "" {
		args = append(args, in.instance)
	}
	return args
}
