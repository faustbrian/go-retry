package retry_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	retry "github.com/faustbrian/go-retry/v3"
)

type deadlockError struct{ statement string }

func (err *deadlockError) Error() string { return "deadlock detected in " + err.statement }

// TestCancellationKeepsLastOperationErrorInHistory covers a caller that reruns
// a database transaction on deadlock and stops on cancellation: the
// ContextError still matches the context sentinel, its text names no
// operation value, and its Result history holds the last operation error.
func TestCancellationKeepsLastOperationErrorInHistory(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	config := baseConfig(newManualClock(time.Unix(100, 0)), retry.Config{})
	config.HistoryLimit = 1
	policy := mustStrictPolicy(t, config)
	first := &deadlockError{statement: "first secret statement"}
	last := &deadlockError{statement: "last secret statement"}
	calls := 0
	_, err := retry.Do(ctx, policy, func(context.Context) (retry.AttemptResult[struct{}], error) {
		calls++
		if calls == 1 {
			return retry.AttemptResult[struct{}]{Outcome: retry.OutcomeKnown}, retry.Retryable(first)
		}
		// The caller shuts down while the second attempt fails, so the
		// sleeper sees the cancellation before a third attempt.
		cancel()
		return retry.AttemptResult[struct{}]{Outcome: retry.OutcomeKnown}, retry.Retryable(last)
	})
	var contextErr *retry.ContextError
	if !errors.As(err, &contextErr) || !errors.Is(err, context.Canceled) || err.Error() != "retry canceled" {
		t.Fatalf("err = %v, want a ContextError matching context.Canceled", err)
	}
	if errors.Is(err, last) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v exposes the operation error", err)
	}
	history := contextErr.Result().History
	var got *deadlockError
	if calls != 2 || len(history) != 1 || !errors.As(history[len(history)-1].Err, &got) || got != last {
		t.Fatalf("calls = %d, history = %+v; want the last operation error", calls, history)
	}
}

func TestCancellationBeforeAnyAttemptHasNoOperationError(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	config := baseConfig(newManualClock(time.Unix(100, 0)), retry.Config{})
	config.HistoryLimit = 1
	policy := mustStrictPolicy(t, config)
	calls := 0
	_, err := retry.Do(ctx, policy, func(context.Context) (retry.AttemptResult[struct{}], error) {
		calls++
		return retry.AttemptResult[struct{}]{Outcome: retry.OutcomeKnown}, nil
	})
	var contextErr *retry.ContextError
	if calls != 0 || !errors.As(err, &contextErr) || !errors.Is(err, context.Canceled) ||
		contextErr.Outcome() != retry.OutcomeNotDispatched || len(contextErr.Result().History) != 0 {
		t.Fatalf("calls = %d, err = %v; want an undispatched ContextError with no history", calls, err)
	}
}

func TestUnknownOutcomeStopKeepsEarlierFailureWithTwoHistoryEntries(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	config := baseConfig(newManualClock(time.Unix(100, 0)), retry.Config{})
	config.HistoryLimit = 2
	policy := mustStrictPolicy(t, config)
	first := &deadlockError{statement: "first secret statement"}
	calls := 0
	result, err := retry.Do(ctx, policy, func(context.Context) (retry.AttemptResult[struct{}], error) {
		calls++
		if calls == 1 {
			return retry.AttemptResult[struct{}]{Outcome: retry.OutcomeKnown}, retry.Retryable(first)
		}
		// The caller shuts down while the second attempt's commit is in flight.
		cancel()
		return retry.AttemptResult[struct{}]{Outcome: retry.OutcomeUnknown}, errors.New("secret connection reset")
	})
	var contextErr *retry.ContextError
	if !errors.As(err, &contextErr) || !errors.Is(err, context.Canceled) || !errors.Is(err, retry.ErrOutcomeUnknown) ||
		contextErr.Outcome() != retry.OutcomeUnknown || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v, want an unknown-outcome ContextError matching context.Canceled", err)
	}
	history := contextErr.Result().History
	var got *deadlockError
	if calls != 2 || len(history) != 2 || !errors.As(history[0].Err, &got) || got != first ||
		history[1].Attempt != 2 || history[1].Err != nil {
		t.Fatalf("calls = %d, history = %+v; want the first failure, then attempt 2 with no error", calls, history)
	}
	if len(result.Retry.History) != 2 || result.Retry.History[0].Err != history[0].Err {
		t.Fatalf("ExecutionResult history = %+v, want the ContextError history", result.Retry.History)
	}
}

// expiringContext reaches its deadline when expire is called, so a test can
// stop a retry loop on context.DeadlineExceeded without waiting on a clock.
type expiringContext struct {
	context.Context
	done    chan struct{}
	expired atomic.Bool
}

func newExpiringContext() *expiringContext {
	return &expiringContext{Context: context.Background(), done: make(chan struct{})}
}

func (ctx *expiringContext) expire() {
	if ctx.expired.CompareAndSwap(false, true) {
		close(ctx.done)
	}
}

func (ctx *expiringContext) Done() <-chan struct{} { return ctx.done }

func (ctx *expiringContext) Err() error {
	if ctx.expired.Load() {
		return context.DeadlineExceeded
	}
	return nil
}

func TestDeadlineStopKeepsLastOperationErrorInHistory(t *testing.T) {
	t.Parallel()

	ctx := newExpiringContext()
	config := baseConfig(newManualClock(time.Unix(100, 0)), retry.Config{})
	config.HistoryLimit = 1
	policy := mustStrictPolicy(t, config)
	last := &deadlockError{statement: "last secret statement"}
	calls := 0
	_, err := retry.Do(ctx, policy, func(context.Context) (retry.AttemptResult[struct{}], error) {
		calls++
		if calls == 2 {
			ctx.expire()
			return retry.AttemptResult[struct{}]{Outcome: retry.OutcomeKnown}, retry.Retryable(last)
		}
		return retry.AttemptResult[struct{}]{Outcome: retry.OutcomeKnown}, retry.Retryable(errors.New("secret first"))
	})
	var contextErr *retry.ContextError
	if !errors.As(err, &contextErr) || !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) ||
		err.Error() != "retry deadline exceeded" || contextErr.Outcome() != retry.OutcomeKnown {
		t.Fatalf("err = %v, want a known-outcome ContextError matching context.DeadlineExceeded", err)
	}
	history := contextErr.Result().History
	var got *deadlockError
	if calls != 2 || len(history) != 1 || !errors.As(history[0].Err, &got) || got != last {
		t.Fatalf("calls = %d, history = %+v; want the last operation error", calls, history)
	}
}
