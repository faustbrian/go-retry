# Retry comparison benchmarks

This non-releasable module isolates comparison dependencies from the public
`github.com/faustbrian/go-retry/v3` module, so consumers do not inherit
`cenkalti/backoff` or `avast/retry-go` in their module graph.

`benchmark_test.go` measures one successful callback in go-retry,
cenkalti/backoff and avast/retry-go. The peers do their own per-call setup, so
the figures are not equal-work claims. The root module keeps the go-retry-only
benchmarks.

`scripts/check.sh` and CI build and test every module through a temporary
`go.work`, so this module's go-retry cases use the code in the checkout; its
lint, vulnerability and gosec checks resolve the go-retry release named in
its `go.mod`. CI does not run benchmarks. Run them from the repository root,
where `go.work` makes the go-retry cases use the checked-out code:

```sh
go test -run '^$' -bench . -benchmem ./benchmarks/comparison/...
```
