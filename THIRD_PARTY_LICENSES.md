# Third-party licenses

Production adapter dependencies include pgx and OpenTelemetry under their
respective permissive licenses. Tests use goleak. The non-releasable
`benchmarks/comparison` module uses avast/retry-go and cenkalti/backoff;
neither is a dependency of the retry module.

Exact versions and transitive dependencies are recorded in `go.mod` and
`go.sum`. Distributors should reproduce the dependency license inventory for
the version they ship.
