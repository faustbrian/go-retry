package outcome_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	retry "github.com/faustbrian/go-retry/v3"
	retryhttp "github.com/faustbrian/go-retry/v3/adapters/http"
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
		if !errors.As(err, &classified) || classified.Class() != class || !errors.Is(classified.Unwrap(), cause) {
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
	if outcome.ClassOf(outcome.RateLimitedAfter(cause, 0)) != outcome.RateLimited {
		t.Error("RateLimitedAfter(_, 0) is not RateLimited")
	}
	noDelay := []error{
		outcome.RateLimitedAfter(cause, 0),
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
	assertPanics(t, "outcome: RateLimitedAfter with negative delay -1ns", func() {
		_ = outcome.RateLimitedAfter(cause, -1)
	})
	assertPanics(t, "outcome: RateLimitedAfter with negative delay -1s", func() {
		_ = outcome.RateLimitedAfter(nil, -time.Second)
	})
}

func TestFromHTTPStatus(t *testing.T) {
	t.Parallel()

	special := map[int]outcome.Class{
		401: outcome.Unauthorized,
		403: outcome.Unauthorized,
		408: outcome.Unknown,
		409: outcome.Unknown,
		423: outcome.Unknown,
		425: outcome.Unknown,
		499: outcome.Unknown,
		429: outcome.RateLimited,
	}
	for status := 400; status <= 1100; status++ {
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
	for _, status := range []int{600, 999, 1 << 20} {
		if got := outcome.FromHTTPStatus(status); got != outcome.Unknown {
			t.Errorf("FromHTTPStatus(%d) = %v, want Unknown", status, got)
		}
	}
	for _, status := range []int{-1, 0, 200, 304, 399} {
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

func TestErrorZeroValueAndNilAreUnknown(t *testing.T) {
	t.Parallel()

	var typedNil *outcome.Error
	for name, err := range map[string]*outcome.Error{"zero": {}, "nil": typedNil} {
		if err.Error() != "outcome: unknown" || err.Unwrap() != nil || err.Class() != outcome.Unknown {
			t.Errorf("%s: Error %q, Unwrap %v, Class %v", name, err.Error(), err.Unwrap(), err.Class())
		}
		if delay, ok := err.RetryDelay(time.Time{}); ok || delay != 0 {
			t.Errorf("%s: RetryDelay = %v, %v", name, delay, ok)
		}
		if got := outcome.ClassOf(err); got != outcome.Unknown {
			t.Errorf("%s: ClassOf = %v", name, got)
		}
	}
}

func TestEmbeddedErrorKeepsItsClass(t *testing.T) {
	t.Parallel()

	var classified *outcome.Error
	if !errors.As(outcome.RateLimitedAfter(errors.New("429"), time.Minute), &classified) {
		t.Fatal("RateLimitedAfter did not return an *outcome.Error")
	}
	err := fmt.Errorf("carrier: %w", carrierError{classifiedError: classified, carrier: "posti"})
	if got := outcome.ClassOf(err); got != outcome.RateLimited {
		t.Errorf("ClassOf(embedded) = %v, want RateLimited", got)
	}
	if after, ok := outcome.RetryAfter(err); !ok || after != time.Minute {
		t.Errorf("RetryAfter(embedded) = %v, %v", after, ok)
	}
	if got := outcome.ClassOf(foreignClass{}); got != outcome.Unknown {
		t.Errorf("ClassOf(foreign Class()) = %v, want Unknown", got)
	}
}

func TestRetryDelayHintsTheExecutor(t *testing.T) {
	t.Parallel()

	var classified *outcome.Error
	_ = errors.As(outcome.RateLimitedAfter(errors.New("429"), 3*time.Second), &classified)
	if delay, ok := classified.RetryDelay(time.Now()); !ok || delay != 3*time.Second {
		t.Fatalf("RetryDelay = %v, %v", delay, ok)
	}
	var zeroDelay *outcome.Error
	_ = errors.As(outcome.RateLimitedAfter(errors.New("429"), 0), &zeroDelay)
	if delay, ok := zeroDelay.RetryDelay(time.Now()); ok || delay != 0 {
		t.Fatalf("zero-delay RetryDelay = %v, %v, want no hint", delay, ok)
	}
	var _ retry.DelayHint = classified
	sleeper := &recordingSleeper{}
	policy, err := retry.NewPolicy(retry.Config{
		Backoff: retry.Constant(time.Millisecond), MaxAttempts: 2,
		Clock: retry.SystemClock{}, Sleeper: sleeper,
		Classifier: outcome.RetryClassifier(), HistoryLimit: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	statusErr, err := retryhttp.NewError(
		http.StatusTooManyRequests,
		http.Header{"Retry-After": []string{"3"}},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	failures := []error{
		fmt.Errorf("track: %w", outcome.RateLimitedAfter(errors.New("429"), 3*time.Second)),
		outcome.Classify(outcome.RateLimitedAfter(errors.New("429"), 3*time.Second), outcome.NotStarted),
		outcome.RateLimitedAfter(errors.New("429"), 0),
		outcome.Classify(statusErr, outcome.RateLimited),
		outcome.Classify(statusErr, outcome.FromHTTPStatus(http.StatusTooManyRequests)),
		outcome.Classify(statusErr, outcome.NotStarted),
		outcome.Classify(errors.New("429"), outcome.RateLimited),
	}
	want := []time.Duration{
		3 * time.Second, time.Millisecond, time.Millisecond,
		3 * time.Second, 3 * time.Second, time.Millisecond, time.Millisecond,
	}
	for index, failure := range failures {
		sleeper.delays = nil
		_, _ = retry.Do(context.Background(), policy, func(context.Context) (retry.AttemptResult[int], error) {
			return retry.AttemptResult[int]{Outcome: retry.OutcomeKnown}, failure
		})
		if len(sleeper.delays) != 1 || sleeper.delays[0] != want[index] {
			t.Errorf("case %d: slept %v, want [%v]", index, sleeper.delays, want[index])
		}
	}
}

// classifiedError names the embedded field, so carrierError gets the promoted
// Error method and the unexported method ClassOf reads the class through.
type classifiedError = outcome.Error

type carrierError struct {
	*classifiedError
	carrier string
}

// foreignClass has the exported methods of *outcome.Error but is not one, so
// ClassOf must not trust its class.
type foreignClass struct{}

func (foreignClass) Error() string                              { return "foreign" }
func (foreignClass) Class() outcome.Class                       { return outcome.Rejected }
func (foreignClass) RetryDelay(time.Time) (time.Duration, bool) { return time.Hour, true }

type recordingSleeper struct{ delays []time.Duration }

func (sleeper *recordingSleeper) Sleep(_ context.Context, delay time.Duration) error {
	sleeper.delays = append(sleeper.delays, delay)
	return nil
}
