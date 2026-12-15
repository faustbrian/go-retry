# Retry comparison benchmarks

This non-releasable module isolates comparison dependencies from the public
`github.com/faustbrian/go-retry/v3` module, so consumers do not inherit
`cenkalti/backoff` or `avast/retry-go` in their module graph.

`benchmark_test.go` measures one successful callback in go-retry,
cenkalti/backoff and avast/retry-go. The peers do their own per-call setup, so
the figures are not equal-work claims. The root module keeps the go-retry-only
benchmarks.

`make check`, `make ci` and the shared CI workflow run every module with
`GOWORK=off`. There this module builds against the go-retry release named in
its `go.mod`, not against the code in the checkout, so it guards the
comparison code and the peers' behavior rather than this change. Run it from
the repository root, where `go.work` makes the go-retry cases use the
checked-out code:

```sh
go test -run '^$' -bench . -benchmem ./benchmarks/comparison/...
```
