package outcome_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	retry "github.com/faustbrian/go-retry/v3"
	"github.com/faustbrian/go-retry/v3/outcome"
)

var classes = []outcome.Class{
	outcome.Unknown,
	outcome.NotStarted,
	outcome.RateLimited,
	outcome.Rejected,
	outcome.Unauthorized,
}

func TestClassNamesAndValidity(t *testing.T) {
	t.Parallel()

	want := []string{"unknown", "not started", "rate limited", "rejected", "unauthorized"}
	for index, class := range classes {
		if got := class.String(); got != want[index] {
			t.Errorf("%d.String() = %q, want %q", index, got, want[index])
		}
		if !class.Valid() {
			t.Errorf("%v.Valid() = false", class)
		}
	}
	invalid := outcome.Unauthorized + 1
	if invalid.Valid() {
		t.Error("Unauthorized+1 is valid")
	}
	if got := invalid.String(); got != "outcome.Class(5)" {
		t.Errorf("invalid String() = %q", got)
	}
	if got := outcome.Class(255).String(); got != "outcome.Class(255)" {
		t.Errorf("Class(255).String() = %q", got)
	}
	var zero outcome.Class
	if zero != outcome.Unknown {
		t.Errorf("zero Class = %v, want Unknown", zero)
	}
}

func TestClassifyKeepsCauseTextAndChain(t *testing.T) {
	t.Parallel()

	cause := fmt.Errorf("post booking: %w", io.ErrUnexpectedEOF)
	for _, class := range classes {
		err := outcome.Classify(cause, class)
		if err.Error() != cause.Error() {
			t.Errorf("%v: Error() = %q, want the cause text", class, err.Error())
		}
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("%v: errors.Is lost the cause", class)
		}
		var classified *outcome.Error
		if !errors.As(err, &classified) || classified.Class() != class || !errors.Is(classified.Unwrap(), cause) || classified.Unwrap().Error() != cause.Error() {
			t.Errorf("%v: errors.As = %#v", class, classified)
		}
		if got := outcome.ClassOf(err); got != class {
			t.Errorf("ClassOf(Classify(_, %v)) = %v", class, got)
		}
		if got := outcome.ClassOf(fmt.Errorf("book: %w", fmt.Errorf("carrier: %w", err))); got != class {
			t.Errorf("ClassOf through two %%w wraps = %v, want %v", got, class)
		}
	}
	if err := outcome.Classify(nil, outcome.Rejected); err != nil {
		t.Errorf("Classify(nil) = %v, want nil", err)
	}
}

func TestClassifyRejectsInvalidClass(t *testing.T) {
	t.Parallel()

	assertPanics(t, "outcome: Classify with invalid outcome.Class(5)", func() {
		_ = outcome.Classify(errors.New("x"), outcome.Unauthorized+1)
	})
	assertPanics(t, "outcome: Classify with invalid outcome.Class(9)", func() {
		_ = outcome.Classify(nil, outcome.Class(9))
	})
}

func TestClassOfFailsSafeToUnknown(t *testing.T) {
	t.Parallel()

	rejected := outcome.Classify(errors.New("invalid postcode"), outcome.Rejected)
	limited := outcome.Classify(errors.New("slow down"), outcome.RateLimited)
	plain := errors.New("connection reset")
	tests := []struct {
		name string
		err  error
		want outcome.Class
	}{
		{"nil", nil, outcome.Unknown},
		{"unclassified", plain, outcome.Unknown},
		{"wrapped unclassified", fmt.Errorf("book: %w", plain), outcome.Unknown},
		{"wrap ends in nil", fmt.Errorf("book: %w", nil), outcome.Unknown},
		{"outermost wins", outcome.Classify(fmt.Errorf("refine: %w", rejected), outcome.NotStarted), outcome.NotStarted},
		{"join agrees", errors.Join(rejected, fmt.Errorf("second: %w", rejected)), outcome.Rejected},
		{"join disagrees", errors.Join(rejected, limited), outcome.Unknown},
		{"join with unclassified", errors.Join(rejected, plain), outcome.Unknown},
		{"join with unclassified first", errors.Join(plain, rejected), outcome.Unknown},
		{"multiple %w agree", fmt.Errorf("%w and %w", rejected, rejected), outcome.Rejected},
		{"multiple %w disagree", fmt.Errorf("%w and %w", rejected, plain), outcome.Unknown},
		{"empty join", emptyJoin{}, outcome.Unknown},
		{"classified join", outcome.Classify(errors.Join(rejected, plain), outcome.Rejected), outcome.Rejected},
	}
	for _, test := range tests {
		if got := outcome.ClassOf(test.err); got != test.want {
			t.Errorf("%s: ClassOf = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestRateLimitedAfterReportsTheDelay(t *testing.T) {
	t.Parallel()

	cause := errors.New("429")
	err := fmt.Errorf("track: %w", outcome.RateLimitedAfter(cause, 30*time.Second))
	if got := outcome.ClassOf(err); got != outcome.RateLimited {
		t.Fatalf("ClassOf = %v", got)
	}
	if after, ok := outcome.RetryAfter(err); !ok || after != 30*time.Second {
		t.Errorf("RetryAfter = %v, %v", after, ok)
	}
	if err.Error() != "track: 429" || !errors.Is(err, cause) {
		t.Errorf("RateLimitedAfter changed the cause: %q", err)
	}
	joined := errors.Join(
		outcome.RateLimitedAfter(cause, time.Second),
		outcome.RateLimitedAfter(cause, time.Minute),
		outcome.Classify(cause, outcome.RateLimited),
	)
	if after, ok := outcome.RetryAfter(joined); !ok || after != time.Minute {
		t.Errorf("joined RetryAfter = %v, %v, want the longest delay", after, ok)
	}
	noDelay := []error{
		nil,
		cause,
		outcome.Classify(cause, outcome.RateLimited),
		outcome.Classify(outcome.RateLimitedAfter(cause, time.Second), outcome.Unknown),
		errors.Join(outcome.RateLimitedAfter(cause, time.Second), cause),
	}
	for index, err := range noDelay {
		if after, ok := outcome.RetryAfter(err); ok {
			t.Errorf("case %d: RetryAfter = %v, %v, want no delay", index, after, ok)
		}
	}
	if outcome.RateLimitedAfter(nil, time.Second) != nil {
		t.Error("RateLimitedAfter(nil) is not nil")
	}
	assertPanics(t, "outcome: RateLimitedAfter with non-positive delay 0s", func() {
		_ = outcome.RateLimitedAfter(cause, 0)
	})
	assertPanics(t, "outcome: RateLimitedAfter with non-positive delay -1ns", func() {
		_ = outcome.RateLimitedAfter(nil, -1)
	})
}

func TestFromHTTPStatus(t *testing.T) {
	t.Parallel()

	special := map[int]outcome.Class{
		401: outcome.Unauthorized,
		403: outcome.Unauthorized,
		408: outcome.Unknown,
		409: outcome.Unknown,
		425: outcome.Unknown,
		429: outcome.RateLimited,
	}
	for status := 400; status <= 999; status++ {
		want, ok := special[status]
		switch {
		case ok:
		case status >= 500:
			want = outcome.Unknown
		default:
			want = outcome.Rejected
		}
		if got := outcome.FromHTTPStatus(status); got != want {
			t.Errorf("FromHTTPStatus(%d) = %v, want %v", status, got, want)
		}
	}
	for _, status := range []int{0, 200, 304, 399, 1000} {
		assertPanics(t, fmt.Sprintf("outcome: FromHTTPStatus with non-error status %d", status), func() {
			_ = outcome.FromHTTPStatus(status)
		})
	}
}

func TestRetryClassifierNeverMakesUnknownPermanent(t *testing.T) {
	t.Parallel()

	classifier := outcome.RetryClassifier()
	want := map[outcome.Class]retry.Classification{
		outcome.Unknown:      retry.ClassificationRetryable,
		outcome.NotStarted:   retry.ClassificationRetryable,
		outcome.RateLimited:  retry.ClassificationRetryable,
		outcome.Rejected:     retry.ClassificationPermanent,
		outcome.Unauthorized: retry.ClassificationPermanent,
	}
	for _, class := range classes {
		got, err := classifier.Classify(context.Background(), outcome.Classify(errors.New("x"), class))
		if err != nil || got != want[class] {
			t.Errorf("%v: Classify = %v, %v, want %v", class, got, err, want[class])
		}
	}
	got, err := classifier.Classify(context.Background(), errors.New("unclassified"))
	if err != nil || got != retry.ClassificationRetryable {
		t.Errorf("unclassified: Classify = %v, %v", got, err)
	}
}

func TestAttemptOutcome(t *testing.T) {
	t.Parallel()

	if got := outcome.AttemptOutcome(nil); got != retry.OutcomeKnown {
		t.Errorf("AttemptOutcome(nil) = %v", got)
	}
	if got := outcome.AttemptOutcome(errors.New("reset")); got != retry.OutcomeUnknown {
		t.Errorf("AttemptOutcome(unclassified) = %v", got)
	}
	for _, class := range classes[1:] {
		if got := outcome.AttemptOutcome(outcome.Classify(errors.New("x"), class)); got != retry.OutcomeKnown {
			t.Errorf("AttemptOutcome(%v) = %v", class, got)
		}
	}
	if got := outcome.AttemptOutcome(outcome.Classify(errors.New("x"), outcome.Unknown)); got != retry.OutcomeUnknown {
		t.Errorf("AttemptOutcome(Unknown) = %v", got)
	}
}

func TestExecutorStopsOnUnknownAndRetriesNotStarted(t *testing.T) {
	t.Parallel()

	policy, err := retry.NewPolicy(retry.Config{
		Backoff: retry.Constant(0), MaxAttempts: 3,
		Clock: retry.SystemClock{}, Sleeper: retry.SystemSleeper{},
		Classifier: outcome.RetryClassifier(), HistoryLimit: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	run := func(failure error) (int, retry.Outcome) {
		calls := 0
		result, _ := retry.Do(context.Background(), policy, func(context.Context) (retry.AttemptResult[int], error) {
			calls++
			return retry.AttemptResult[int]{Outcome: outcome.AttemptOutcome(failure)}, failure
		})
		return calls, result.Outcome
	}
	if calls, got := run(outcome.Classify(errors.New("timeout"), outcome.Unknown)); calls != 1 || got != retry.OutcomeUnknown {
		t.Errorf("Unknown: %d calls, outcome %v, want 1 call and OutcomeUnknown", calls, got)
	}
	if calls, _ := run(outcome.Classify(errors.New("token"), outcome.NotStarted)); calls != 3 {
		t.Errorf("NotStarted: %d calls, want 3", calls)
	}
	if calls, _ := run(outcome.Classify(errors.New("invalid"), outcome.Rejected)); calls != 1 {
		t.Errorf("Rejected: %d calls, want 1", calls)
	}
}

type emptyJoin struct{}

func (emptyJoin) Error() string   { return "empty" }
func (emptyJoin) Unwrap() []error { return nil }

func assertPanics(t *testing.T, want string, call func()) {
	t.Helper()
	defer func() {
		if got := recover(); got != want {
			t.Errorf("panic = %v, want %q", got, want)
		}
	}()
	call()
}
