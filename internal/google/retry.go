package google

import (
	"net/http"
	"strconv"
	"time"

	"github.com/googleapis/gax-go/v2"
)

type RetryPolicy struct {
	Count         int
	MaxRetryAfter time.Duration
}

func DefaultRetry() RetryPolicy { return RetryPolicy{Count: 2, MaxRetryAfter: 4 * time.Second} }

// readRetry sits below OAuth. The client timeout covers all attempts and waits.
type readRetry struct {
	base   http.RoundTripper
	policy RetryPolicy
}

func (r readRetry) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || (req.Body != nil && req.Body != http.NoBody) {
		return r.base.RoundTrip(req)
	}
	backoff := gax.Backoff{Initial: time.Second, Max: 2 * time.Second, Multiplier: 2}
	for attempt := 0; ; attempt++ {
		resp, err := r.base.RoundTrip(req.Clone(req.Context()))
		if err != nil || attempt >= r.policy.Count || (resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusServiceUnavailable) {
			return resp, err
		}
		delay := backoff.Pause()
		if raw := resp.Header.Get("Retry-After"); raw != "" {
			minimum, ok := retryAfter(raw)
			if !ok || minimum > r.policy.MaxRetryAfter {
				return resp, nil
			}
			delay = max(delay, minimum)
		}
		if deadline, ok := req.Context().Deadline(); ok && time.Until(deadline) <= delay {
			return resp, nil
		}
		_ = resp.Body.Close()
		if err := gax.Sleep(req.Context(), delay); err != nil {
			return nil, err
		}
	}
}

// Never shorten a server's requested wait to fit the local retry budget.
func retryAfter(raw string) (time.Duration, bool) {
	if seconds, err := strconv.ParseUint(raw, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second, true
	}
	when, err := http.ParseTime(raw)
	if err != nil {
		return 0, false
	}
	return time.Until(when), true
}
