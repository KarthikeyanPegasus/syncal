// Package providers — Retry-After header parsing utility.
// OUTLOOK-3 FIX: parses the Retry-After value from 429 error messages so the
// Cadence activity can sleep the correct duration before Cadence retries.
package providers

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ParseRetryAfterFromError extracts the Retry-After duration from a provider
// error message that contains "retry-after=<seconds>". Returns 0 if not found.
func ParseRetryAfterFromError(errMsg string) time.Duration {
	// Error format: "outlook: API error [429] retry-after=30: ..."
	idx := strings.Index(errMsg, "retry-after=")
	if idx < 0 {
		return 0
	}
	rest := errMsg[idx+len("retry-after="):]
	// Read until space or colon
	end := strings.IndexAny(rest, " :")
	if end > 0 {
		rest = rest[:end]
	}
	secs, err := strconv.Atoi(strings.TrimSpace(rest))
	if err != nil || secs <= 0 {
		return 0
	}
	return time.Duration(secs) * time.Second
}

// RetryAfterError wraps a provider error with an explicit retry-after duration.
// Return this from an activity to tell Cadence how long to wait before retrying.
type RetryAfterError struct {
	After time.Duration
	Inner error
}

func (e *RetryAfterError) Error() string {
	return fmt.Sprintf("retry-after=%d: %v", int(e.After.Seconds()), e.Inner)
}

func (e *RetryAfterError) Unwrap() error { return e.Inner }
