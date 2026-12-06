package outcome_test

import (
	"errors"
	"fmt"

	"github.com/faustbrian/go-retry/v3/outcome"
)

func ExampleClassOf() {
	book := func(status int) error {
		err := fmt.Errorf("carrier answered %d", status)
		return fmt.Errorf("book shipment: %w", outcome.Classify(err, outcome.FromHTTPStatus(status)))
	}
	for _, err := range []error{book(422), book(503), errors.New("connection reset")} {
		switch outcome.ClassOf(err) {
		case outcome.Unknown:
			fmt.Println("reconcile:", err)
		case outcome.NotStarted, outcome.RateLimited:
			fmt.Println("retry:", err)
		case outcome.Rejected, outcome.Unauthorized:
			fmt.Println("fail:", err)
		}
	}
	// Output:
	// fail: book shipment: carrier answered 422
	// reconcile: book shipment: carrier answered 503
	// reconcile: connection reset
}
