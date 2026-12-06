// Package outcome classifies failures of calls to an external party, such as
// a carrier API, by what the caller may safely do next. Class is a closed set
// whose zero value, Unknown, is the fail-safe reading: the other party may
// have acted, so the work stays retryable or reconcilable and is never failed.
//
// An adapter attaches a class with Classify or RateLimitedAfter at the point
// where it knows what happened, and callers read it back with ClassOf through
// any fmt.Errorf %w wrapping or errors.Join. An error that carries no class
// reads as Unknown, so a forgotten classification can delay work but never
// turn an ambiguous outcome into a permanent failure.
//
// Classification describes the failure, not whether repeating the call is
// safe. A repeated call after Unknown can duplicate a side effect; the caller
// owns idempotency and reconciliation. RetryClassifier and AttemptOutcome
// connect a class to the retry executor without changing that ownership.
// The package holds no state and every function is safe for concurrent use.
package outcome

import (
	"fmt"
	"time"
)

// Class is the closed set of failure classes. Callers switch over the five
// constants without a default arm; Valid reports whether a value is one of
// them. The zero value is Unknown.
type Class uint8

const (
	// Unknown means the other party may have acted: the request was sent and
	// its result cannot be proved, as after a timeout, a dropped connection,
	// a 5xx, or an unreadable success body. Work in this class must stay
	// retryable or go to reconciliation; it must never be marked failed. It is
	// also the class of every error that carries none.
	Unknown Class = iota
	// NotStarted means the other party did not act because the request never
	// reached it, as when encoding, authentication setup, or a local limiter
	// failed first. Repeating the call is safe.
	NotStarted
	// RateLimited means the other party refused the request because of a rate
	// limit before acting on it. Repeat it after a delay; RetryAfter reports a
	// delay the party asked for, when one was attached.
	RateLimited
	// Rejected means the other party refused the request and repeating the
	// same request cannot succeed, as for a validation error.
	Rejected
	// Unauthorized means the other party refused the credentials. Repeating
	// the call cannot succeed until the configuration changes.
	Unauthorized
)

// String returns the class name, or "outcome.Class(n)" for an invalid value.
func (class Class) String() string {
	switch class {
	case Unknown:
		return "unknown"
	case NotStarted:
		return "not started"
	case RateLimited:
		return "rate limited"
	case Rejected:
		return "rejected"
	case Unauthorized:
		return "unauthorized"
	}
	return fmt.Sprintf("outcome.Class(%d)", uint8(class))
}

// Valid reports whether class is one of the five declared classes.
func (class Class) Valid() bool {
	return class <= Unauthorized
}

// Error attaches a class to a cause. Error returns the cause's text unchanged
// and Unwrap returns the cause, so classifying an error never hides the
// adapter's context in logs or from errors.Is and errors.As. This differs
// from the retry package's RetryableError and PermanentError, which return
// fixed text: those markers sit at the executor boundary, while a class is
// attached deep inside an adapter whose message is the only diagnostic.
type Error struct {
	class Class
	after time.Duration
	cause error
}

// Error returns the cause's text.
func (err *Error) Error() string { return err.cause.Error() }

// Unwrap returns the cause.
func (err *Error) Unwrap() error { return err.cause }

// Class returns the attached class.
func (err *Error) Class() Class { return err.class }

// Classify attaches class to err. It returns nil for a nil err, so it can wrap
// a call's error directly. An invalid class panics: it can only come from a
// conversion in the caller's code, and classifying with it would silently
// read back as a class the caller did not choose.
func Classify(err error, class Class) error {
	if !class.Valid() {
		panic(fmt.Sprintf("outcome: Classify with invalid %v", class))
	}
	if err == nil {
		return nil
	}
	return &Error{class: class, cause: err}
}

// RateLimitedAfter classifies err as RateLimited with the delay the other
// party asked for, such as a parsed Retry-After header. It returns nil for a
// nil err. A delay that is not positive panics, because it is a parsing bug
// in the caller; use Classify(err, RateLimited) when there is no delay.
func RateLimitedAfter(err error, after time.Duration) error {
	if after <= 0 {
		panic(fmt.Sprintf("outcome: RateLimitedAfter with non-positive delay %v", after))
	}
	if err == nil {
		return nil
	}
	return &Error{class: RateLimited, after: after, cause: err}
}

// ClassOf returns the class of err. The outermost classification on a wrap
// chain wins, so an adapter can refine a class attached deeper down. An error
// that joins several errors, through errors.Join or several %w verbs, has a
// class only when every joined error has the same one; otherwise it is
// Unknown. Nil and unclassified errors are Unknown.
func ClassOf(err error) Class {
	return resolve(err).class
}

// RetryAfter returns the delay attached by RateLimitedAfter when err is
// RateLimited. For joined errors it returns the longest attached delay. It
// reports false when err is not RateLimited or carries no delay.
func RetryAfter(err error) (time.Duration, bool) {
	decision := resolve(err)
	return decision.after, decision.class == RateLimited && decision.after > 0
}

type decision struct {
	class Class
	after time.Duration
}

// resolve walks the chain by hand rather than with errors.As: errors.As would
// take the first classified error depth-first, so a join whose other parts are
// unclassified would read as classified instead of Unknown.
func resolve(err error) decision {
	//nolint:errorlint // Each wrap layer is inspected in order; see above.
	switch current := err.(type) {
	case *Error:
		return decision{class: current.class, after: current.after}
	case interface{ Unwrap() error }:
		return resolve(current.Unwrap())
	case interface{ Unwrap() []error }:
		return resolveJoined(current.Unwrap())
	}
	return decision{class: Unknown}
}

// resolveJoined treats a join as classified only when its parts agree, so an
// unclassified or differently classified part makes the whole Unknown.
func resolveJoined(errs []error) decision {
	joined := decision{class: Unknown}
	for index, err := range errs {
		part := resolve(err)
		if index > 0 && part.class != joined.class {
			return decision{class: Unknown}
		}
		joined.class = part.class
		joined.after = max(joined.after, part.after)
	}
	return joined
}
