# Benchmarks

See the [benchmark results and measurement dates](../README.md#benchmarks) in the
README.

Each result is the upper median (sixth sorted value) of 10 runs after one
warm-up per workload and validator. CPU time, elapsed time, and peak RSS are
summarized independently.

The [benchmark harness](../tests/large_benchmark_test.go) runs both validators
itself, alternating them run by run so a drift in machine load affects both
alike. CPU time is the user plus system time and peak RSS is the maximum
resident set size that the kernel accounts to each child process (`wait4`
rusage, microsecond resolution); no wrapper process is timed. CPU time and
elapsed time include process startup, schema compilation, and validation. Go
streams input; libxml2 uses `--stream --huge --noout --schema`. These synthetic
workloads are not a production traffic mix.

The harness generates documents from 20 MiB through 2 GiB, plus 100,000 rows
with ID/IDREF, key, unique, and keyref constraints. It runs the repository's
`bin/xmllint` with input-byte and identity-entry limits that admit each
generated document.

To reproduce the README table, run:

```sh
make bench-libxml2
```

It builds `bin/xmllint`, prints the libxml2 version, and runs the harness with
`XSD_LARGE_RUNS=10` and `XSD_LARGE_LIBXML2=/usr/bin/xmllint`. Set `LIBXML2` to
select another libxml2 executable explicitly, so it cannot be confused with the
repository's Go binary, and `LARGE_RUNS` to change the sample count. The
harness summarizes fewer than 20 samples by their upper median and 20 or more
by their 95th percentile. Without `XSD_LARGE_RUNS` it takes 20 samples. The
summary prints the statistic it used and, per workload, each validator's CPU
time, elapsed time, and peak RSS, and the Go-to-libxml2 CPU and RSS ratios.

Without `XSD_LARGE_LIBXML2` the harness measures `bin/xmllint` alone. For a
smoke run, replace `XSD_LARGE_RUNS=10` with
`XSD_LARGE_SIZE_BYTES=1048576 XSD_LARGE_IDENTITY_ROWS=1000 XSD_LARGE_RUNS=1`.
The harness removes generated files unless `XSD_LARGE_DIR` names a directory
to keep them in; remove that directory when finished.

## Session reuse

For persistent workers with allocation-heavy bursts of more overlapping calls
than the engine keeps idle sessions
([Resource limits](RESOURCE_LIMITS.md#session-retention) gives that number),
measure one session per worker, reused sequentially. A call that finds no idle
session allocates its scratch, and a call that returns while the engine already
holds its idle sessions discards its own. Each session retains its
own bounded scratch; bound the worker count and compare retained heap, throughput,
and allocations under both steady traffic and overlapping bursts.
`BenchmarkSessionOwnershipSerial`, `BenchmarkSessionOwnershipSteady`,
`BenchmarkSessionOwnershipOverlap` and `BenchmarkSessionOwnershipRetained`
in the root package cover these workloads:

```sh
go test -run '^$' -bench '^BenchmarkSessionOwnership' -benchmem .
```

A session that has validated the 10 KB document of these benchmarks retains
about 20 KB. On an Apple M2 Max, `BenchmarkSessionOwnershipRetained` reports
about 20 KB of live heap for the engine after bursts of 16 overlapping calls
(`engine-1`: its idle session and the readers of the benchmark; 15 to
23 KB over ten runs), and 20, 79 and 322 KB for 1, 4 and 16 caller-owned
sessions. [Resource limits](RESOURCE_LIMITS.md) gives the most a session can
retain.

## Benchmark packages

A benchmark lives in the package it measures and calls that package's
interface. The large generated workloads are the exception: they live in
`tests` and run through the facade.

| Package | Benchmarks |
| --- | --- |
| Root (`.`) | What the facade adds or exposes as a caller's choice: `BenchmarkCompileAndFirstSession`, `BenchmarkValidateConcurrent`, `BenchmarkEngineValidateReusableReader` and the four session-ownership benchmarks |
| `internal/validate` | Instance validation on `validate.SessionPool` and `validate.Session`: element start, content models, attributes, simple values, identity constraints, recovery and session setup |
| `internal/schema` | `schema.Compile`: content models, derivation, identity programs, source graphs, streaming sources and retained size |
| `internal/xmlstream`, `internal/xsdregex`, `internal/value`, `internal/valuebench`, `internal/lex`, `internal/format`, `internal/uriref`, `cmd/wasmxsd` | The package's own parser, matcher, value program, formatter or adapter |
| `tests` | The large generated workloads of the cross-validator comparison and the commit comparisons, in `large_benchmark_test.go` and `payments_benchmark_test.go` |

Select a benchmark by its package and name:

```sh
go test -run '^$' -bench '^BenchmarkSessionElementStartWideVocabulary$' -benchmem -count 10 ./internal/validate
go test -run '^$' -bench '^BenchmarkCompileRetainedContentModels$' -benchmem -count 10 ./internal/schema
```

`make bench` runs every benchmark of every package, and `make bench-smoke`
runs each for two iterations.

## Browser schema cache

`web/js/benchmark-schema-cache.mjs` measures what the worker's schema cache
saves in a browser: the time per edit of a validation round trip, formatting
included, when the XSD text is unchanged and when it changes on every other
edit. It drives headless Chromium against the local server, so it needs the
browser test dependencies that the [README](../README.md#validate-in-a-browser)
installs. Start the server in one terminal and run the script in another:

```sh
make web
node web/js/benchmark-schema-cache.mjs
```

It prints ten samples of 100 edits for each mode as JSON. Set `XSD_BENCH_URL`
to measure a page served at another address.

## Commit comparisons

These in-process benchmarks exclude process startup and compilation, so two
commits can be compared on the same harness:

| Workload | Benchmark |
| --- | --- |
| 20 MiB streaming validation | `BenchmarkLargeStreamingValidation` (`tests`) |
| 13,000-transaction credit-transfer batch validation | `BenchmarkLargePaymentsValidation` (`tests`) |
| 100,000-row identity validation | `BenchmarkLargeIdentityValidation` (`tests`) |
| Peak in-document heap, identity | `BenchmarkLargeIdentityPeakHeap` (`tests`) |
| Retained compiled schema | `BenchmarkCompileRetainedContentModels` (`internal/schema`) |
| Element start cycling 256 and 1,024 distinct element and attribute names | `BenchmarkSessionElementStartWideVocabulary`, `BenchmarkSessionElementStartVocabularyBeyondNameCache` (`internal/validate`) |
| `xs:all` child step, and 1,000 empty elements of an `xs:all` type of 8, 512 and 4,096 terms | `BenchmarkSessionValidateAllContent`, `BenchmarkSessionValidateAllContentEnds` (`internal/validate`) |
| Pattern matching per rune | `BenchmarkPatternStress` (`internal/xsdregex`) |
| Pattern matching per value | `BenchmarkPatternValues`, `BenchmarkPatternValueRotation` (`internal/xsdregex`) |
| Pattern compilation | `BenchmarkPatternValueCompile` (`internal/xsdregex`) |

`BenchmarkLargePaymentsValidation` validates a synthetic batch shaped like an
ISO 20022 pacs.008 message. Where the streaming fixture is attribute-heavy rows
of one shape, this one is element-dense: 36 elements per transaction on
average, nested up to nine deep in one default namespace, with one attribute kind,
optional elements and choices that vary by transaction, and leaf values
restricted by facets. Each transaction carries two decimals restricted by
`minInclusive`, `fractionDigits`, `totalDigits` and a pattern, and one date
restricted by a pattern. The schema and names are project-owned; no published
schema text is reused.

`BenchmarkLargeIdentityPeakHeap` reports `peak-HeapInuse-delta-B` and
`peak-HeapInuse-B` from a 1 ms `HeapInuse` sampler with GC percent pinned to 100.
`BenchmarkCompileRetainedContentModels` reports `retained-B/op`, the live-heap
delta across `schema.Compile` after two collections on each side. Each metric is the
median over iterations. Both benchmarks call `runtime.ReadMemStats` or
`runtime.GC` inside the loop, so their `ns/op` is not a timing. The sampler is a
lower bound on the true peak; run it at `-benchtime=1x` with several `-count`
samples and `-cpu` of at least 2, so the sampler is not starved by validation.
`BenchmarkPatternStress` reports `ns/rune` and `work/rune` for
character-class, active-state, counted-repeat, backtracking-prone and
early-rejection patterns at two input lengths. Its cases cover every matcher a
pattern can compile to. `BenchmarkPatternValues` matches one value of the
length schemas restrict against each of 13 patterns, and
`BenchmarkPatternValueRotation` matches them in turn and reports `ns/match`, so
consecutive matches run different patterns. `BenchmarkPatternValueCompile`
compiles the same patterns; a change that speeds matching by building more at
compile time shows its cost there.

`benchstat` pairs results by package and name, and a benchmark keeps its name
when it moves to another package. When the two commits hold a benchmark in
different packages, as they do when one of them predates the move of the
validation and compilation benchmarks out of the root package, ignore the
package so the rows pair:

```sh
benchstat -ignore pkg base.txt head.txt
```

Across that move the timed code loses the facade's own allocations, so these
differences are expected and are not a change in the library. A compile
benchmark reports three fewer `allocs/op`, the source-slice copy, the session
pool and the `Engine`. It reports two fewer when it compiles a slice of sources
it reuses, which it clones on each iteration because `schema.Compile` reorders
its argument, and one fewer when the compile fails. `retained-B/op` falls by 24 bytes. A benchmark
that creates a session inside its timed loop reports one fewer per session.

Function placement in the linked binary can move a benchmark by 1–2% when
only unrelated packages change. Before attributing such a delta to a commit,
build both commits with several `-ldflags=-randlayout=N` seeds and compare the
per-seed medians; a delta that vanishes across seeds is a layout artifact.
Run the base and candidate binaries alternately, then repeat with their order
swapped: a delta that follows the binary is real, and one that follows the run
position is an ordering effect.
