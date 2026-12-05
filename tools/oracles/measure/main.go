// Command measure runs tools/oracles/run.sh on the corpus cases the
// observation contract covers, as corpus.Case.Measured selects them, and
// rewrites their rows in tests/oracles.
//
// Usage, from the repository root:
//
//	go run ./tools/oracles/measure [-j N] [-cache DIR] [-again] [case-id...]
//	go run ./tools/oracles/measure -build
//
// Without case IDs it measures every such case and rewrites every
// observation file and the profile. With case IDs it replaces only those
// cases' rows and keeps the profile, whose image digest and provider versions
// the run must match.
//
// With -build, which takes no other argument, it builds the oracle image, tags
// it xsd-oracles:local, prints its ID and measures nothing: run.sh builds the
// image that way, so the image has one recipe.
//
// It builds the oracle image once and runs every phase against private tags of
// that image ID, one per concurrent run, so a concurrent rebuild of the tag
// cannot change providers mid-run and an interrupted run's container can be
// found and removed. A rebuild yields a new image ID even from unchanged
// inputs, so the image is identified by the digest of its inputs, every file
// git tracks under tools/oracles outside this command, and is built from a
// context holding exactly those files. Every run of a case mounts the deepest
// directory containing every file the case declares. Each run's output is
// cached under a key covering that digest, the run arguments and the bytes of
// every file under the mounted directory, so an interrupted measurement
// resumes where it stopped and a measurement of unchanged inputs starts no
// container.
//
// An error verdict is a phase's observation, cached like any other, once a run
// reported it while no other slot ran a case. A run beside other slots can
// owe its error verdict to their load, so that output is not cached and its
// case is measured again, alone, after the others. Load from outside the
// measurement is not told apart: an error verdict it causes in a run alone is
// recorded and cached. With -again the measurement first removes the cached
// runs of the cases it measures, so every phase of them runs and the cache
// holds that run afterwards. An empty -cache directory measures again too, but
// leaves the default cache as it was. Every run
// has run.sh's default time limit and its memory limit, which are image inputs
// and so part of the digest; the measurement passes run.sh no setting from its
// caller's environment. The runs of -j slots may together hold -j times that
// memory limit.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"time"

	"github.com/jacoelho/xsd/internal/corpus"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "measure:", err)
		os.Exit(1)
	}
}

// imageDir holds the image inputs, relative to the repository root.
const imageDir = "tools/oracles"

// buildMode is the argument that selects the image build. It is a mode, not a
// flag of the measurement, so no measurement flag can accompany it.
const buildMode = "-build"

// run parses argv and either builds the image or measures the selected cases.
func run(argv []string) error {
	if len(argv) > 0 && argv[0] == buildMode {
		if len(argv) > 1 {
			return fmt.Errorf("%s takes no other argument, got %q", buildMode, argv[1:])
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return printImage(ctx)
	}
	flags := flag.NewFlagSet("measure", flag.ContinueOnError)
	jobs := flags.Int("j", 6, "concurrent run.sh invocations")
	cacheDir := flags.String("cache", "", "run output cache (default: the user cache directory)")
	again := flags.Bool("again", false, "run every phase of the measured cases, replacing their cached runs")
	if err := flags.Parse(argv); err != nil {
		return err
	}
	if *jobs < 1 {
		return errors.New("-j must be at least 1")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return measure(ctx, flags.Args(), *jobs, *cacheDir, *again)
}

// measure measures the cases ids name, or every measured case when there are
// none, again as measurer.again defines. It removes the slot tags on every
// exit after tagging them, and reports a removal failure after the
// measurement's own error.
func measure(ctx context.Context, ids []string, jobs int, cacheDir string, again bool) (err error) {
	inv, err := corpus.LoadInventory(os.DirFS("tests"))
	if err != nil {
		return err
	}
	cases, all, err := selectCases(&inv, ids)
	if err != nil {
		return err
	}
	cache, err := cachePath(cacheDir)
	if err != nil {
		return err
	}
	inputs, err := readImageInputs(ctx, imageDir)
	if err != nil {
		return err
	}
	digest := imageDigest(inputs)
	imageID, err := buildImage(ctx, imageDir, inputs)
	if err != nil {
		return err
	}
	slots, err := tagSlots(ctx, imageID, jobs)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, untagSlots(ctx, slots)) }()
	m := &measurer{digest: digest, cache: cache, again: again}
	results, err := m.measureAll(ctx, slots, cases)
	if err != nil {
		return err
	}
	return record(&inv, results, all, digest, time.Now().UTC().Format(time.DateOnly))
}

// selectCases returns the measured cases named by ids, or every measured case
// when ids is empty, and whether the selection is every measured case.
func selectCases(inv *corpus.Inventory, ids []string) ([]*corpus.Case, bool, error) {
	byID := make(map[string]*corpus.Case)
	var measured []*corpus.Case
	for i := range inv.Cases {
		c := &inv.Cases[i]
		if c.Measured() {
			byID[c.ID] = c
			measured = append(measured, c)
		}
	}
	if len(ids) == 0 {
		return measured, true, nil
	}
	selected := make([]*corpus.Case, 0, len(ids))
	for _, id := range slices.Compact(slices.Sorted(slices.Values(ids))) {
		c, ok := byID[id]
		if !ok {
			return nil, false, fmt.Errorf("%q is not a measured case", id)
		}
		selected = append(selected, c)
	}
	return selected, len(selected) == len(measured), nil
}
