# Failure classification

[Documentation map](index.md) · [Repository README](../README.md)

The `outcome` package records what an external party, such as a carrier API,
did with a failed call. An adapter attaches the class where it knows what
happened, and the caller reads it back anywhere above. The caller can then
decide between retrying, failing, and reconciling without knowing each
adapter's sentinels.

## Classes

| Class | Meaning | Caller response |
| --- | --- | --- |
| `Unknown` | The party may have acted: a timeout, dropped connection, 5xx, or unreadable success body after the request was sent. | Keep the work retryable or reconcile it. Never mark it failed. |
| `NotStarted` | The request never reached the party. | Retry. |
| `RateLimited` | The party refused because of a rate limit, before acting. | Retry after `RetryAfter`, when present. |
| `Rejected` | The party refused the request, and the same request cannot succeed. | Fail. |
| `Unauthorized` | The party refused the credentials. | Fail until the configuration changes. |

`Class` is a closed set, so a `switch` over the five constants needs no
default arm. Its zero value is `Unknown`.

## Fail-safe reading

`ClassOf` returns `Unknown` for any error that carries no class, including
`nil`. A forgotten classification therefore delays work but never turns an
ambiguous outcome into a permanent failure. For a chain of wrapped errors, the
outermost class wins, so an adapter can refine a class attached deeper down.
For joined errors, from `errors.Join` or several `%w` verbs, the join has a
class only when every part has the same one; otherwise it is `Unknown`.

## Attaching a class

```go
response, err := client.Do(request)
if err != nil {
	return outcome.Classify(fmt.Errorf("post booking: %w", err), outcome.Unknown)
}
if response.StatusCode >= 400 {
	return outcome.Classify(statusError(response), outcome.FromHTTPStatus(response.StatusCode))
}
```

`FromHTTPStatus` gives every adapter the same status mapping:

- 429 is `RateLimited`.
- 401 and 403 are `Unauthorized`.
- 408, 409, 423, 425 and 499 are `Unknown`, because the party may have
  acted before answering. A 409 to a create can mean the resource already
  exists, and a 423 or 499 says nothing about the request itself.
- Every 5xx, and any status from 600 up, is `Unknown`. A status above 599 is
  remote input, so it must not panic or read as a rejection.
- Every other 4xx is `Rejected`.

A failure before the request is sent has no status and is `NotStarted`.
`FromHTTPStatus` panics only for a status below 400, because classifying a
success or a redirect as a failure is a caller bug.

This mapping differs from the `adapters/http` classifier, which serves the
retry executor directly: it retries 408, 425, 429, 500, 502, 503 and 504 by
default and treats every other status as permanent, with no `Unknown` class.
Use `FromHTTPStatus` where a caller must tell an ambiguous outcome from a
rejection, and `adapters/http` where only retry or stop matters. See
[HTTP and PostgreSQL adapters](adapters.md).

`RateLimitedAfter` attaches the delay the party asked for, such as a parsed
`Retry-After` header. The `adapters/http` package parses that header within
bounded limits. A zero delay, from `Retry-After: 0` or a date in the past, is
`RateLimited` with no delay; only a negative delay panics.

## Error text

A classified error returns its cause's text and unwraps to the cause, so
`errors.Is`, `errors.As` and log messages see exactly what the adapter wrote.
This differs from `RetryableError` and `PermanentError` in the `retry` package,
which return fixed text. Those markers sit at the executor boundary, where the
cause may hold private data. A class is attached deep inside an adapter, whose
message is the only diagnostic a caller has.

## Embedding

`ClassOf` recognizes any error with the `Class` and `RetryDelay` methods of
`*Error`, so a type that embeds a `*Error` keeps its class. `Error` methods
are safe on the zero value and on a nil `*Error`, which read as `Unknown`.

## With the retry executor

`*Error` implements `retry.DelayHint`: a `RateLimited` error with a positive
delay from `RateLimitedAfter` makes the executor wait at least that long. A
`RateLimited` error without one passes on its cause's hint, so classifying an
`adapters/http` error keeps its `Retry-After`. Any other class hides the
cause's hint, because the outermost class decides.

`RetryClassifier` stops on `Rejected` and `Unauthorized` and retries every
other class, so an unclassified error is never permanent. Report the
operation's outcome with `AttemptOutcome`. It returns `retry.OutcomeUnknown`
for `Unknown`, so the executor stops and hands the error back for
reconciliation instead of calling the party again:

```go
result, err := retry.Do(ctx, policy, func(ctx context.Context) (retry.AttemptResult[Booking], error) {
	booking, err := carrier.Book(ctx, request)
	return retry.AttemptResult[Booking]{Value: booking, Outcome: outcome.AttemptOutcome(err)}, err
})
```

Classification never proves that repeating a call is safe. See
[Idempotency and ownership](idempotency.md).
