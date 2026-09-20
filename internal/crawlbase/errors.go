package crawlbase

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors. Callers should test them with errors.Is; every error
// returned by this package that stems from one of these wraps it.
var (
	// ErrNormalTokenRequired is returned when a crawl needs the normal
	// token and Config.Token is empty.
	ErrNormalTokenRequired = errors.New("crawlbase: normal token required but not configured")
	// ErrJSTokenRequired is returned when a crawl or storage call needs
	// the JavaScript token and Config.JSToken is empty.
	ErrJSTokenRequired = errors.New("crawlbase: JavaScript token required but not configured")
	// ErrNoToken is returned by storage calls when neither token is set.
	ErrNoToken = errors.New("crawlbase: no token configured")
	// ErrNotFound is wrapped by the *APIError returned when the storage
	// API answers 404.
	ErrNotFound = errors.New("crawlbase: not found in storage")
	// ErrInvalidParams is wrapped when caller-supplied parameters fail
	// local validation (e.g. rid count outside 1..100). The CLI maps it
	// to a usage error.
	ErrInvalidParams = errors.New("crawlbase: invalid parameters")
)

// APIError describes a failed Crawlbase request: an HTTP-level failure, a
// non-chargeable crawl verdict, or a storage error. It is the only error
// type this package returns for remote failures.
type APIError struct {
	// Op names the operation, e.g. "crawl", "storage_get".
	Op string `json:"op"`
	// Message is the human-readable failure description.
	Message string `json:"message"`
	// Status is the HTTP status Crawlbase answered with (0 = transport error).
	Status int `json:"status,omitempty"`
	// CBStatus is the Crawlbase verdict header (cb_status / pc_status).
	CBStatus int `json:"cb_status,omitempty"`
	// OriginalStatus is the status the target site returned to Crawlbase.
	OriginalStatus int `json:"original_status,omitempty"`
	// Retryable reports whether the retry policy considers this transient.
	Retryable bool `json:"-"`

	cause error
}

// Error implements error.
func (e *APIError) Error() string {
	var b strings.Builder
	b.WriteString("crawlbase: ")
	if e.Op != "" {
		b.WriteString(e.Op)
		b.WriteString(": ")
	}
	b.WriteString(e.Message)
	var extra []string
	if e.Status != 0 {
		extra = append(extra, fmt.Sprintf("status=%d", e.Status))
	}
	if e.CBStatus != 0 {
		extra = append(extra, fmt.Sprintf("cb_status=%d", e.CBStatus))
	}
	if e.OriginalStatus != 0 {
		extra = append(extra, fmt.Sprintf("original_status=%d", e.OriginalStatus))
	}
	if len(extra) > 0 {
		b.WriteString(" (")
		b.WriteString(strings.Join(extra, ", "))
		b.WriteString(")")
	}
	return b.String()
}

// Unwrap exposes the underlying cause (ErrNotFound, a transport error, …)
// so errors.Is / errors.As work through an *APIError.
func (e *APIError) Unwrap() error { return e.cause }

// isRetryable reports whether err is an *APIError flagged Retryable.
func isRetryable(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Retryable
}
