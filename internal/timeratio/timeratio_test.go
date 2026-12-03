package timeratio

import (
	"fmt"
	"testing"
	"time"
)

// verdict records how WithinControls ends instead of failing the test that asks.
type verdict struct {
	testing.TB

	failure string
}

func (*verdict) Helper() {}

func (*verdict) Logf(string, ...any) {}

func (v *verdict) Fatalf(format string, args ...any) {
	v.failure = fmt.Sprintf(format, args...)
}

func sleeping(duration time.Duration, runs *int) func() {
	return func() {
		*runs++
		time.Sleep(duration)
	}
}

func TestAWorkloadOverEitherControlAndWithinBothTogetherPassesAtTheThirdRound(t *testing.T) {
	var runs, firstControlRuns, secondControlRuns int
	v := &verdict{TB: t}
	WithinControls(v, sleeping(20*time.Millisecond, &runs),
		sleeping(10*time.Millisecond, &firstControlRuns), sleeping(10*time.Millisecond, &secondControlRuns))
	if v.failure != "" {
		t.Fatalf("a workload of 20 ms failed against controls of 10 ms and 10 ms: %s", v.failure)
	}
	if runs != 3 || firstControlRuns != 3 || secondControlRuns != 3 {
		t.Fatalf("the workload ran %d times and its controls %d and %d times, want 3 each", runs, firstControlRuns, secondControlRuns)
	}
}

func TestAWorkloadOverItsControlFailsAfterTwelveRounds(t *testing.T) {
	var runs, controlRuns int
	v := &verdict{TB: t}
	WithinControls(v, sleeping(20*time.Millisecond, &runs), sleeping(time.Millisecond, &controlRuns))
	if v.failure == "" {
		t.Fatal("a workload of 20 ms passed against a control of 1 ms")
	}
	if runs != 12 || controlRuns != 12 {
		t.Fatalf("the workload ran %d times and its control %d times, want 12 each", runs, controlRuns)
	}
}

func TestAWorkloadWithoutAControlFails(t *testing.T) {
	v := &verdict{TB: t}
	WithinControls(v, func() { time.Sleep(time.Millisecond) })
	if v.failure == "" {
		t.Fatal("a workload passed with no control to bound it")
	}
}

// stated stands in for the clock: a run states the time it took and measure
// reports it.
type stated struct {
	took time.Duration
}

func (s *stated) measure(run func()) time.Duration {
	run()
	return s.took
}

// taking returns a workload whose runs take the durations in turn, and the
// last of them from then on.
func (s *stated) taking(durations ...time.Duration) func() {
	run := 0
	return func() {
		s.took = durations[min(run, len(durations)-1)]
		run++
	}
}

func TestAWorkloadPassesAtOneAndAHalfTimesItsControlAndFailsOneNanosecondOver(t *testing.T) {
	for _, tt := range []struct {
		name  string
		took  time.Duration
		fails bool
	}{
		{name: "one and a half times", took: 15 * time.Millisecond},
		{name: "one nanosecond over", took: 15*time.Millisecond + time.Nanosecond, fails: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var clock stated
			v := &verdict{TB: t}
			withinMeasured(v, clock.measure, clock.taking(tt.took), []func(){clock.taking(10 * time.Millisecond)})
			if failed := v.failure != ""; failed != tt.fails {
				t.Fatalf("a workload of %v against a control of 10 ms: failed = %t (%q), want %t", tt.took, failed, v.failure, tt.fails)
			}
		})
	}
}

func TestAWorkloadSlowInEveryRoundButOnePassesByItsShortestRound(t *testing.T) {
	var clock stated
	v := &verdict{TB: t}
	withinMeasured(v, clock.measure,
		clock.taking(100*time.Millisecond, 10*time.Millisecond, 100*time.Millisecond),
		[]func(){clock.taking(10 * time.Millisecond)})
	if v.failure != "" {
		t.Fatalf("a workload of 10 ms in its second round and 100 ms in every other failed against a control of 10 ms: %s", v.failure)
	}
}

func TestAControlSlowInEveryRoundButOneBoundsByItsShortestRound(t *testing.T) {
	var clock stated
	v := &verdict{TB: t}
	withinMeasured(v, clock.measure,
		clock.taking(20*time.Millisecond),
		[]func(){clock.taking(100*time.Millisecond, 10*time.Millisecond, 100*time.Millisecond)})
	if v.failure == "" {
		t.Fatal("a workload of 20 ms passed against a control of 10 ms in its second round and 100 ms in every other")
	}
}
