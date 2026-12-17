# Verification

[Documentation map](index.md) · [Repository README](../README.md)
[Next: Operations](operations.md)

Ordinary development starts with `go test ./...` or a focused test selector.
`scripts/check.sh` runs the same checks as CI: `go vet`, race-enabled tests,
glippy, govulncheck and gosec. CI also runs the documentation check
(executable examples and `go doc` for every package), repeats the
no-background-workers test ten times, runs a short fuzz smoke for each fuzz
target, and compares the exported API with the pull request's base.

Mutation testing is optional and developer-local, not a PR prerequisite; it
does not waive a confirmed defect. See
[contributor verification](../CONTRIBUTING.md#verification) for focused 2s
fuzzing and selected API/adapter/composition requirements.

The deterministic strategy vectors include overflow and saturation. Jitter
tests use seeded sources and fixed statistical tolerances. Cancellation tests
cover before-attempt, in-attempt, and in-sleep precedence. HTTP tests cover
seconds, dates, clock skew, malformed input, and oversized values.

Release qualification requires applicable exact-source hosted checks and
public-consumer evidence. A local pass is not release qualification, and
CI-only changes do not require a module release.
