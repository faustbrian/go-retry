package outcome

import (
	"fmt"
	"net/http"
)

// FromHTTPStatus returns the class of an HTTP error response to a request
// that was sent, so every adapter maps statuses the same way:
//
//   - 429 Too Many Requests is RateLimited.
//   - 401 Unauthorized and 403 Forbidden are Unauthorized.
//   - 408 Request Timeout, 409 Conflict, 425 Too Early and every 5xx are
//     Unknown, because the other party may have acted on the request before
//     answering. A 409 to a create can mean the resource already exists.
//   - Every other 4xx is Rejected.
//
// A failure before the request was sent has no status; classify it as
// NotStarted with Classify. A status outside 400-599 panics: it is not an
// error response, and classifying a success or redirect as a failure is a bug
// in the caller that would otherwise go unnoticed.
func FromHTTPStatus(status int) Class {
	if status < 400 || status > 599 {
		panic(fmt.Sprintf("outcome: FromHTTPStatus with non-error status %d", status))
	}
	switch status {
	case http.StatusTooManyRequests:
		return RateLimited
	case http.StatusUnauthorized, http.StatusForbidden:
		return Unauthorized
	case http.StatusRequestTimeout, http.StatusConflict, http.StatusTooEarly:
		return Unknown
	}
	if status >= 500 {
		return Unknown
	}
	return Rejected
}
