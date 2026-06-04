package providers

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"time"
)

// HTTPClient wraps http.Client with retry logic and exponential backoff.
type HTTPClient struct {
	client          *http.Client
	maxRetries      int
	baseBackoff     time.Duration
	maxBackoff      time.Duration
	retryOnStatuses map[int]bool // extra status codes to retry beyond 429 and 5xx
}

// NewHTTPClient creates a new HTTP client with the given timeout and default retry config.
func NewHTTPClient(timeout time.Duration) *HTTPClient {
	return &HTTPClient{
		client: &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				MaxIdleConns:       100,
				MaxConnsPerHost:    10,
				IdleConnTimeout:    90 * time.Second,
				DisableCompression: false,
			},
		},
		maxRetries:  5,
		baseBackoff: 1 * time.Second,
		maxBackoff:  30 * time.Second,
	}
}

// NewHTTPClientWithRetryStatuses creates an HTTPClient that additionally retries
// the given HTTP status codes (beyond 429 and 5xx) with exponential backoff.
func NewHTTPClientWithRetryStatuses(timeout time.Duration, statuses ...int) *HTTPClient {
	c := NewHTTPClient(timeout)
	c.retryOnStatuses = make(map[int]bool, len(statuses))
	for _, s := range statuses {
		c.retryOnStatuses[s] = true
	}
	return c
}

// Do performs an HTTP request with retry and exponential backoff with jitter.
// Retriable conditions: network errors, 429, 5xx, and any status in retryOnStatuses.
// On retry the request body is reset via req.GetBody when available (set automatically
// by http.NewRequestWithContext for *bytes.Reader / *bytes.Buffer / strings.Reader).
func (c *HTTPClient) Do(req *http.Request) (*http.Response, error) {
	var resp *http.Response
	var lastErr error

	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		// Reset the body for retries so POST/PUT payloads are re-sent correctly.
		if attempt > 0 && req.GetBody != nil {
			body, err := req.GetBody()
			if err == nil {
				req.Body = body
			}
		}

		resp, lastErr = c.client.Do(req)

		// Network / transport error — back off and retry.
		if lastErr != nil {
			if attempt < c.maxRetries {
				c.sleep(attempt)
			}
			continue
		}

		switch {
		case resp.StatusCode == http.StatusTooManyRequests:
			// Respect Retry-After when present, then retry.
			wait := parseRetryAfter(resp)
			resp.Body.Close()
			time.Sleep(wait)

		case c.retryOnStatuses[resp.StatusCode]:
			// Caller-configured retriable status (e.g. 403 for Google rate limits).
			// Keep the last response so the caller can read the body if retries run out.
			if attempt < c.maxRetries {
				resp.Body.Close()
				c.sleep(attempt)
			} else {
				return resp, nil
			}

		case resp.StatusCode >= 500:
			if attempt < c.maxRetries {
				resp.Body.Close()
				c.sleep(attempt)
			} else {
				return resp, nil
			}

		default:
			// 1xx–4xx (excluding configured retriable codes): return immediately.
			return resp, nil
		}
	}

	return resp, lastErr
}

// sleep waits for 2^attempt * baseBackoff + jitter, capped at maxBackoff.
func (c *HTTPClient) sleep(attempt int) {
	backoff := time.Duration(math.Pow(2, float64(attempt))) * c.baseBackoff
	if backoff > c.maxBackoff {
		backoff = c.maxBackoff
	}
	jitter := time.Duration(rand.Int63n(int64(backoff/2 + 1)))
	time.Sleep(backoff + jitter)
}

// Get performs a GET request with retry logic.
func (c *HTTPClient) Get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("http: failed to create GET request: %w", err)
	}
	return c.Do(req)
}

func parseRetryAfter(resp *http.Response) time.Duration {
	if resp == nil {
		return 1 * time.Second
	}
	val := resp.Header.Get("Retry-After")
	if val == "" {
		return 1 * time.Second
	}
	// Try seconds
	if seconds, err := fmt.Sscanf(val, "%d", new(int)); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	// Try HTTP-date
	if t, err := time.Parse(time.RFC1123, val); err == nil {
		return time.Until(t)
	}
	return 1 * time.Second
}
