package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/jacoelho/xsd/internal/corpus"
)

type measurer struct {
	digest string
	cache  string
	files  fileDigests
	// again makes measureAll remove the cached runs of its cases before it
	// measures them.
	again bool
}

// measureAll measures cases with one concurrent run per slot, after
// forgetting their cached runs when m.again is set, and fails if any case
// failed. It stops starting cases on interrupt or after the first
// failure; runs already started finish, and every failure is reported.
func (m *measurer) measureAll(ctx context.Context, slots []string, cases []*corpus.Case) (map[string]caseResult, error) {
	if m.again {
		if err := m.forget(cases); err != nil {
			return nil, err
		}
	}
	col := &collector{results: make(map[string]caseResult, len(cases)), total: len(cases)}
	scheduling, stopScheduling := context.WithCancel(ctx)
	defer stopScheduling()
	queue := make(chan *corpus.Case)
	var wg sync.WaitGroup
	for _, slot := range slots {
		t := turn{slot: slot, alone: len(slots) == 1}
		wg.Go(func() {
			for c := range queue {
				m.measureScheduled(ctx, scheduling, stopScheduling, t, c, col)
			}
		})
	}
	enqueue(scheduling, queue, cases)
	close(queue)
	wg.Wait()
	col.reportProgress()
	if err := errors.Join(append(col.failures, ctx.Err())...); err != nil {
		return nil, err
	}
	return m.retryErrors(ctx, turn{slot: slots[0], alone: true}, cases, col.results)
}

// turn is one case's use of a slot. alone reports that no other slot runs a
// case meanwhile, so the measurement's own load cannot make a provider fail.
type turn struct {
	slot  string
	alone bool
}

// observes reports whether run is its phase's observation, which the cache
// keeps: it holds no error verdict, or none the load of another slot can have
// caused.
func (t turn) observes(run phaseRun) bool {
	return t.alone || !run.errored
}

// measureScheduled measures c unless scheduling has stopped, and stops it if
// c fails. A case queued as scheduling stopped is skipped.
func (m *measurer) measureScheduled(ctx, scheduling context.Context, stopScheduling context.CancelFunc, t turn, c *corpus.Case, col *collector) {
	if scheduling.Err() != nil {
		return
	}
	res, err := m.measureCase(ctx, t, c)
	if err != nil {
		stopScheduling()
	}
	col.add(c, res, err)
}

func enqueue(scheduling context.Context, queue chan<- *corpus.Case, cases []*corpus.Case) {
	for _, c := range cases {
		select {
		case queue <- c:
		case <-scheduling.Done():
			return
		}
	}
}

// collector gathers the workers' case results and reports progress.
type collector struct {
	results  map[string]caseResult
	failures []error
	total    int
	printed  int
	mu       sync.Mutex
}

func (col *collector) add(c *corpus.Case, res caseResult, err error) {
	col.mu.Lock()
	defer col.mu.Unlock()
	if err != nil {
		col.failures = append(col.failures, fmt.Errorf("%s: %w", c.ID, err))
	} else {
		col.results[c.ID] = res
	}
	if done := col.done(); done%100 == 0 || done == col.total {
		col.printProgress(done)
	}
}

// reportProgress prints the count of measured cases unless the last progress
// line already shows it, as it does not after a failure stops scheduling.
func (col *collector) reportProgress() {
	col.mu.Lock()
	defer col.mu.Unlock()
	if done := col.done(); done != col.printed {
		col.printProgress(done)
	}
}

func (col *collector) done() int {
	return len(col.results) + len(col.failures)
}

func (col *collector) printProgress(done int) {
	fmt.Fprintf(os.Stderr, "measured %d/%d cases\n", done, col.total)
	col.printed = done
}

// retryErrors measures again, one at a time, every case with an error
// verdict. It runs the phases whose error verdict a run beside other slots
// reported and reads every other phase from the cache.
func (m *measurer) retryErrors(ctx context.Context, t turn, cases []*corpus.Case, results map[string]caseResult) (map[string]caseResult, error) {
	for _, c := range cases {
		if !results[c.ID].errored {
			continue
		}
		res, err := m.measureCase(ctx, t, c)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.ID, err)
		}
		results[c.ID] = res
	}
	return results, nil
}
