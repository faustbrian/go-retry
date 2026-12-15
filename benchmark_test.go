package retry_test

import (
	"context"
	"testing"

	retry "github.com/faustbrian/go-retry/v3"
)

// BenchmarkSuccessfulExecution measures a single successful callback, not full
// retry/composition semantics. The retry policy is constructed outside the
// timed sub-benchmark, not on each iteration. The cenkalti/backoff and
// avast/retry-go comparisons live in the benchmarks/comparison module.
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
}

// BenchmarkBackoffStrategies measures strategy calls over rotating ordinals 1..32
// and fixed previous delay, with seeded RNG creation outside the iteration loop.
func BenchmarkBackoffStrategies(b *testing.B) {
	strategies := map[string]retry.Backoff{
		"constant": retry.Constant(100), "linear": retry.Linear(100, 100),
		"polynomial": retry.Polynomial(100, 100, 2), "fibonacci": retry.Fibonacci(100),
		"exponential":         retry.Exponential(100, 2),
		"full-jitter":         retry.FullJitter(retry.Exponential(100, 2)),
		"equal-jitter":        retry.EqualJitter(retry.Exponential(100, 2)),
		"exponential-jitter":  retry.ExponentialJitter(100, 2, 0.25),
		"decorrelated-jitter": retry.DecorrelatedJitter(100),
	}
	for name, strategy := range strategies {
		b.Run(name, func(b *testing.B) {
			random := retry.NewRandom(1, 2)
			b.ReportAllocs()
			for index := 0; index < b.N; index++ {
				_ = strategy.Delay(uint(index%32+1), 100, random)
			}
		})
	}
}
