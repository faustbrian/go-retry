package outcome

import (
	"context"

	retry "github.com/faustbrian/go-retry/v3"
)

// RetryClassifier returns a retry.Classifier that stops on Rejected and
// Unauthorized and retries every other class, including Unknown, so an
// unclassified error is never treated as permanent. It does not make a
// repeated call safe: report Unknown failures to the executor with
// AttemptOutcome, which stops execution instead of replaying a call whose
// result is unknown. The classifier ignores ctx.
func RetryClassifier() retry.Classifier {
	return retry.ClassifyFunc(func(_ context.Context, err error) (retry.Classification, error) {
		if class := ClassOf(err); class == Rejected || class == Unauthorized {
			return retry.ClassificationPermanent, nil
		}
		return retry.ClassificationRetryable, nil
	})
}

// AttemptOutcome returns the retry.Outcome an operation reports for err: nil
// and every class except Unknown are retry.OutcomeKnown, and Unknown is
// retry.OutcomeUnknown, which makes the executor stop and return the error
// for reconciliation rather than call the other party again.
func AttemptOutcome(err error) retry.Outcome {
	if err != nil && ClassOf(err) == Unknown {
		return retry.OutcomeUnknown
	}
	return retry.OutcomeKnown
}
