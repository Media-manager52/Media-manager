# Load and soak testing the Stremio addon and stream relay

The long-running load tests live behind the `load` build tag so normal CI and
pre-commit stay fast. They use only in-process fakes: a fake Media Manager,
fake Cinemeta, a fake in-memory video, and fake premeasure/catalog-rebuild
background work.

## Running

From the repository root:

```bash
go test -tags load -race -count=1 -v -timeout 15m ./internal/stremio -run TestLoadAddonConcurrentViewers
go test -tags load -race -count=1 -v -timeout 15m ./internal/relay -run TestLoadRelayConcurrentRangeReads
```

Run both commands with `-race` to make contention and data races visible. The
tests fail if goroutine count grows beyond a small tolerance or if heap growth
after GC exceeds the configured limit.

## Tuning

Environment variables:

- `LOAD_VIEWERS` (default `100`): concurrent simulated viewers.
- `LOAD_ITERATIONS` (default `10`): requests per viewer per endpoint. Increase
  for a longer soak.
- `LOAD_MAX_HEAP_GROWTH_MB` (default `256`): allowed heap growth after GC.

Example longer soak:

```bash
LOAD_VIEWERS=100 LOAD_ITERATIONS=50 \
  go test -tags load -race -count=1 -v -timeout 30m ./internal/stremio -run TestLoadAddonConcurrentViewers
```

## What is exercised

- `TestLoadAddonConcurrentViewers`: manifest, movie/series catalog, meta, and
  stream list requests through the addon HTTP handler. Background workers
  update the library-Danish premeasure state and repeatedly invalidate the
  library/release caches to simulate premeasure and catalog rebuild churn.
- `TestLoadRelayConcurrentRangeReads`: concurrent Range reads of a fake in-memory
  video through the stream relay, including byte-range parsing and streaming.

Each test reports p50 and p95 request latency in its log output.

## Short smoke tests

A small non-tagged concurrency test runs in normal CI:

- `TestAddonConcurrentSmoke`
- `TestRelayConcurrentRangeSmoke`

These use the same fixtures with few viewers and iterations to catch obvious
goroutine leaks or races quickly without turning CI into a soak run.
