package outcome

import (
	"fmt"
	"net/http"
)

// statusClientClosedRequest is nginx's 499, which a proxy reports when the
// client gave up while the upstream may still be working.
const statusClientClosedRequest = 499

// FromHTTPStatus returns the class of an HTTP error response to a request
// that was sent, so every adapter maps statuses the same way:
//
//   - 429 Too Many Requests is RateLimited.
//   - 401 Unauthorized and 403 Forbidden are Unauthorized.
//   - 408 Request Timeout, 409 Conflict, 423 Locked, 425 Too Early, 499
//     Client Closed Request, every 5xx and any status from 600 up are
//     Unknown, because the other party may have acted on the request before
//     answering. A 409 to a create can mean the resource already exists, a
//     423 or 499 says nothing about the request itself, and a status above
//     599 is remote input that must not panic or read as a rejection.
//   - Every other 4xx is Rejected.
//
// A failure before the request was sent has no status; classify it as
// NotStarted with Classify. A status below 400 panics: it is not an error
// response, and classifying a success or redirect as a failure is a bug in
// the caller that would otherwise go unnoticed.
//
// The adapters/http package classifies for the retry executor instead: it
// retries 408, 425, 429, 500, 502, 503 and 504 by default and treats every
// other status as permanent, without the Unknown class.
func FromHTTPStatus(status int) Class {
	if status < 400 {
		panic(fmt.Sprintf("outcome: FromHTTPStatus with non-error status %d", status))
	}
	switch status {
	case http.StatusTooManyRequests:
		return RateLimited
	case http.StatusUnauthorized, http.StatusForbidden:
		return Unauthorized
	case http.StatusRequestTimeout,
		http.StatusConflict,
		http.StatusLocked,
		http.StatusTooEarly,
		statusClientClosedRequest:
		return Unknown
	}
	if status >= 500 {
		return Unknown
	}
	return Rejected
}
