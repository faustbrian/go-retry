package retry_test

import (
	"context"
	"errors"
	"strings"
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
