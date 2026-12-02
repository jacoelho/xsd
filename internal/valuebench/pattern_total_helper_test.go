package valuebench

import "github.com/jacoelho/xsd/internal/value"

// benchPatternTotal is shared by the sequential benchmarks in this package.
// Its limit is effectively unbounded so it never alters measured behaviour,
// and sharing it keeps per-iteration allocations out of the results.
var benchPatternTotal = func() *value.PatternAccount {
	var a value.PatternAccount
	a.Reset(1 << 62)
	return &a
}()

func testPatternTotal() *value.PatternAccount { return benchPatternTotal }

// benchScratch is the one matcher scratch of every benchmark, as a session
// holds one for all its values: a scratch built inside the timed call would
// be cleared on every iteration and counted against the value.
var benchScratch = new(value.Scratch)
