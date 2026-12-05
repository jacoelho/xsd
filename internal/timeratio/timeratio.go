// Package timeratio bounds the time of a workload by the time of control
// workloads. A bound names no duration, so it holds on a machine of any speed:
// what a test allows a workload is what its controls do. It holds only while
// nothing else keeps every CPU of the machine busy: under constant saturation
// the scheduler pauses a longer workload more often than its controls, so a
// step that runs these tests does not share its machine with CPU-bound steps.
package timeratio

import (
	"math"
	"testing"
	"time"
)

// ratio is how many times as long as its controls together a workload may
// take. It is one number for every test, so a test widens its bound only by
// naming a control that does the work it allows. A workload of a few
// milliseconds that does the work of its controls measures up to 1.4 at the
// third round. The race detector slows a control more than it slows the
// comparison of two names, so a workload the tests forbid measures as little
// as 1.7 under it.
const ratio = 1.5

// firstVerdict is the first round that can pass and rounds the last.
const firstVerdict, rounds = 3, 12

// WithinControls fails tb when work takes more than one and a half times as
// long as control and the other controls take together. A round runs work and every control,
// and the time of each is the shortest of its rounds, so load on the machine
// reaches them alike. Load only lengthens a run, so a round over the bound is
// followed by another: work passes at the first round from the third that is
// within the bound, and fails when the twelfth is over it.
func WithinControls(tb testing.TB, work, control func(), controls ...func()) {
	tb.Helper()
	withinMeasured(tb, elapsed, work, append([]func(){control}, controls...))
}

// withinMeasured is WithinControls over the time measure reports for each
// run. elapsed is the only code that reads the clock, so a test of the verdict
// states the time of every run.
func withinMeasured(tb testing.TB, measure func(run func()) time.Duration, work func(), controls []func()) {
	tb.Helper()
	took := time.Duration(math.MaxInt64)
	controlsTook := make([]time.Duration, len(controls))
	for i := range controlsTook {
		controlsTook[i] = math.MaxInt64
	}
	var controlTook time.Duration
	for round := 1; round <= rounds; round++ {
		took = min(took, measure(work))
		controlTook = 0
		for i, control := range controls {
			controlsTook[i] = min(controlsTook[i], measure(control))
			controlTook += controlsTook[i]
		}
		if round >= firstVerdict && float64(took) <= ratio*float64(controlTook) {
			tb.Logf("took %v against %v of control, %.2f times as long, after %d rounds", took, controlTook, float64(took)/float64(controlTook), round)
			return
		}
	}
	tb.Fatalf("took %v against %v of control, %.2f times as long, each the shortest of %d rounds, want at most %v times",
		took, controlTook, float64(took)/float64(controlTook), rounds, ratio)
}

func elapsed(run func()) time.Duration {
	start := time.Now()
	run()
	return time.Since(start)
}
