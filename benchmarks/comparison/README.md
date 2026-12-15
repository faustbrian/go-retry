# Retry comparison benchmarks

This non-releasable module isolates comparison dependencies from the public
`github.com/faustbrian/go-retry/v3` module, so consumers do not inherit
`cenkalti/backoff` or `avast/retry-go` in their module graph.

`benchmark_test.go` measures one successful callback in go-retry,
cenkalti/backoff and avast/retry-go. The peers do their own per-call setup, so
the figures are not equal-work claims. The root module keeps the go-retry-only
benchmarks.

From the repository root, `go.work` builds this module against the local
go-retry source. Run with:

```sh
go test -run '^$' -bench . -benchmem ./benchmarks/comparison/...
```
