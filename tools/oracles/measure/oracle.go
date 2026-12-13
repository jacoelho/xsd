package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/jacoelho/xsd/internal/corpus"
)

// runTimeout bounds one run.sh invocation: four providers, each bounded by
// run.sh's own per-validator limit, plus container start.
const runTimeout = 15 * time.Minute

// oracleSettingPrefix begins the name of every variable run.sh reads from its
// environment.
const oracleSettingPrefix = "XSD_ORACLE"

// runOracles runs run.sh on the slot tag image. On timeout or interrupt the
// run.sh process, which execs the docker CLI, is killed, and once it has exited
// the slot's container is removed: the container outlives the CLI, since its
// init process ignores the signals the CLI forwards. Removing it once the CLI
// has exited means the CLI cannot create a container after the removal looked.
// A run that never started has no container to remove.
//
// run.sh inherits none of the caller's settings: a verdict must depend on
// nothing the cache key leaves out.
func runOracles(ctx context.Context, slot string, args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tools/oracles/run.sh", args...) //nolint:gosec // Arguments are inventory paths.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, oracleSettingPrefix) })
	cmd.Env = append(cmd.Env, "XSD_ORACLES_IMAGE="+slot)
	cmd.WaitDelay = dockerCleanupTimeout
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		err = errors.Join(err, ctx.Err())
		if cmd.Process != nil {
			err = errors.Join(err, removeContainers(ctx, slot))
		}
	}
	if err != nil {
		return nil, fmt.Errorf("run.sh %s: %w: %s", strings.Join(args, " "), err, stderr.String())
	}
	return out, nil
}

// runResult is what run.sh runs observed, of one phase or of every phase of a
// case: the observation rows of the providers each phase is measured with, the
// version each provider reported, and whether any provider reported an error
// verdict.
type runResult struct {
	versions map[corpus.Provider]string
	rows     []corpus.Row
	errored  bool
}

func mergeVersions(versions, reported map[corpus.Provider]string) error {
	for p, v := range reported {
		if prev, ok := versions[p]; ok && prev != v {
			return fmt.Errorf("reported %s version %q and %q", p, prev, v)
		}
		versions[p] = v
	}
	return nil
}

// parseRun reads run.sh output as phase of caseID measured with providers. The
// line of another provider is no observation of the phase and yields no row:
// a provider that did not accept the schema restates its schema verdict in an
// instance run.
func parseRun(caseID, phase string, providers []corpus.Provider, out []byte) (runResult, error) {
	lines, err := parseRunLines(out)
	if err != nil {
		return runResult{}, err
	}
	run := runResult{versions: make(map[corpus.Provider]string)}
	for _, line := range lines {
		if line.version != "?" {
			run.versions[line.provider] = line.version
		}
		run.errored = run.errored || line.verdict == corpus.Error
		if !slices.Contains(providers, line.provider) {
			continue
		}
		r := corpus.Row{CaseID: caseID, Phase: phase, Provider: line.provider, Verdict: line.verdict, Message: line.message}
		if err := r.Validate(); err != nil {
			return runResult{}, fmt.Errorf("run.sh row of %s: %w", line.provider, err)
		}
		run.rows = append(run.rows, r)
	}
	return run, nil
}

// runLine is one provider line of run.sh output.
type runLine struct {
	provider corpus.Provider
	version  string
	verdict  corpus.Verdict
	message  string
}

// parseRunLines splits run.sh output, a header and one line for each provider
// of corpus.Providers, into its provider lines.
func parseRunLines(out []byte) ([]runLine, error) {
	texts := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(texts) != 1+len(corpus.Providers()) || texts[0] != "oracle\tversion\tverdict\tmessage" {
		return nil, fmt.Errorf("unexpected run.sh output %q", out)
	}
	lines := make([]runLine, 0, len(texts)-1)
	for _, text := range texts[1:] {
		fields := strings.Split(text, "\t")
		if len(fields) != 4 {
			return nil, fmt.Errorf("run.sh row %q has %d fields, want 4", text, len(fields))
		}
		line := runLine{provider: corpus.Provider(fields[0]), version: fields[1], verdict: corpus.Verdict(fields[2]), message: fields[3]}
		switch {
		case !line.provider.Known():
			return nil, fmt.Errorf("run.sh row %q: unknown provider %q", text, line.provider)
		case slices.ContainsFunc(lines, func(prev runLine) bool { return prev.provider == line.provider }):
			return nil, fmt.Errorf("run.sh reported %s twice", line.provider)
		}
		lines = append(lines, line)
	}
	return lines, nil
}
