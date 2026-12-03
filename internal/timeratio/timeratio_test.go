package timeratio_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jacoelho/xsd/internal/timeratio"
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
	timeratio.WithinControls(v, sleeping(20*time.Millisecond, &runs),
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
	timeratio.WithinControls(v, sleeping(20*time.Millisecond, &runs), sleeping(time.Millisecond, &controlRuns))
	if v.failure == "" {
		t.Fatal("a workload of 20 ms passed against a control of 1 ms")
	}
	if runs != 12 || controlRuns != 12 {
		t.Fatalf("the workload ran %d times and its control %d times, want 12 each", runs, controlRuns)
	}
}

func TestAWorkloadWithoutAControlFails(t *testing.T) {
	v := &verdict{TB: t}
	timeratio.WithinControls(v, func() { time.Sleep(time.Millisecond) })
	if v.failure == "" {
		t.Fatal("a workload passed with no control to bound it")
	}
}
