// Package comparison benchmarks go-retry beside cenkalti/backoff and
// avast/retry-go. It is a separate, non-releasable module so go-retry
// consumers do not inherit these comparison dependencies.
package comparison_test

import (
	"context"
	"testing"

	avastretry "github.com/avast/retry-go/v4"
	backoff "github.com/cenkalti/backoff/v5"
	retry "github.com/faustbrian/go-retry/v3"
)

// BenchmarkSuccessfulExecution compares a single successful callback, not full
// retry/composition semantics. The retry policy is constructed outside the timed
// sub-benchmark, not on each iteration.
// Peer APIs perform their own per-call setup, so these are not equal-work claims.
func BenchmarkSuccessfulExecution(b *testing.B) {
	policy, err := retry.NewPolicy(retry.Config{
		Backoff: retry.Constant(0), MaxAttempts: 1,
		Clock: retry.SystemClock{}, Sleeper: retry.SystemSleeper{},
		Classifier: retry.RetryableClassifier(),
	})
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	b.Run("retry", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_, _ = retry.Do(ctx, policy, func(context.Context) (retry.AttemptResult[struct{}], error) {
				return retry.AttemptResult[struct{}]{Value: struct{}{}, Outcome: retry.OutcomeKnown}, nil
			})
		}
	})
	b.Run("cenkalti-backoff-v5", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_, _ = backoff.Retry(ctx, func() (struct{}, error) { return struct{}{}, nil }, backoff.WithMaxTries(1))
		}
	})
	b.Run("avast-retry-go-v4", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_, _ = avastretry.DoWithData(func() (struct{}, error) { return struct{}{}, nil }, avastretry.Attempts(1))
		}
	})
}
