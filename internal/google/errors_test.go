package google

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/oauth2"
	"google.golang.org/api/googleapi"
)

func TestSafeErrors(t *testing.T) {
	const private = "PRIVATE_MARKER"
	for _, tc := range []struct {
		code int
		hint string
	}{
		{400, "A1 range"}, {401, "connect"}, {403, "permissions"}, {404, "file still exists"}, {429, "rate limit"}, {503, "temporarily unavailable"}, {502, "unexpected response"},
	} {
		t.Run(http.StatusText(tc.code), func(t *testing.T) {
			raw := &googleapi.Error{Code: tc.code, Message: private, Body: private, Header: http.Header{"Authorization": {private}}}
			err := SafeError(t.Context(), fmt.Errorf("%s: %w", private, raw))
			if err == nil || !strings.Contains(err.Error(), fmt.Sprint(tc.code)) || !strings.Contains(err.Error(), tc.hint) || strings.Contains(err.Error(), private) {
				t.Fatalf("unexpected error %v", err)
			}
			if errors.Is(err, ErrUnauthorized) != (tc.code == 401) {
				t.Fatal("wrong refresh decision")
			}
		})
	}
	for _, tc := range []struct {
		name string
		err  error
		hint string
	}{
		{"network", errors.New(private), "network"},
		{"timeout", fmt.Errorf("%s: %w", private, context.DeadlineExceeded), "timed out"},
		{"cancel", fmt.Errorf("%s: %w", private, context.Canceled), "canceled"},
		{"client", &oauth2.RetrieveError{ErrorCode: "invalid_client", ErrorDescription: private}, "OAuth client"},
		{"grant", &oauth2.RetrieveError{ErrorCode: "invalid_grant", Body: []byte(private)}, "connect"},
		{"oauth", &oauth2.RetrieveError{ErrorCode: private}, "consent"},
		{"oauth outage", &oauth2.RetrieveError{Response: &http.Response{StatusCode: 503}, Body: []byte(private)}, "temporarily unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := SafeError(t.Context(), tc.err)
			if err == nil || !strings.Contains(err.Error(), tc.hint) || strings.Contains(err.Error(), private) {
				t.Fatalf("unexpected error %v", err)
			}
		})
	}
}

func TestReadRetryPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, method string
		code         int
		after        string
		recover      bool
		calls        int
	}{
		{"rate limited", "GET", 429, "1", true, 2},
		{"outage", "GET", 503, "date", true, 2},
		{"limit", "GET", 429, "", false, 3},
		{"unavailable", "GET", 503, "", false, 3},
		{"slow", "GET", 429, "60", false, 1},
		{"invalid delay", "GET", 503, "later", false, 1},
		{"budget", "GET", 429, "4", false, 1},
		{"bad request", "GET", 400, "", false, 1},
		{"session handles refresh", "GET", 401, "", false, 1},
		{"forbidden", "GET", 403, "", false, 1},
		{"missing", "GET", 404, "", false, 1},
		{"cell update", "PUT", 429, "", false, 1},
		{"link update", "POST", 503, "", false, 1},
		{"token exchange", "POST", 429, "", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				calls := 0
				client := NewClient(roundTrip(func(req *http.Request) (*http.Response, error) {
					calls++
					code := tc.code
					if tc.recover && calls > 1 {
						code = 200
					}
					after := tc.after
					if after == "date" {
						after = start.Add(2 * time.Second).UTC().Format(http.TimeFormat)
					}
					return &http.Response{StatusCode: code, Header: http.Header{"Retry-After": {after}}, Body: http.NoBody}, nil
				}), 4*time.Second)
				req, _ := http.NewRequestWithContext(t.Context(), tc.method, "https://example.test", nil)
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = resp.Body.Close() }()
				if calls != tc.calls || (resp.StatusCode == 200) != tc.recover {
					t.Fatalf("calls=%d status=%d", calls, resp.StatusCode)
				}
				if tc.recover && time.Since(start) < time.Second {
					t.Fatal("ignored Retry-After")
				}
				if calls == 3 && time.Since(start) <= 0 {
					t.Fatal("no backoff")
				}
			})
		})
	}
}

func TestCancelBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		calls := 0
		client := NewClient(roundTrip(func(req *http.Request) (*http.Response, error) {
			calls++
			time.AfterFunc(time.Millisecond, cancel)
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"2"}}, Body: http.NoBody}, nil
		}), 5*time.Second)
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://example.test", nil)
		if err := Do(client, req, nil); !errors.Is(err, context.Canceled) || calls != 1 {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	})
}

func TestConfiguredRetryLimit(t *testing.T) {
	for _, policy := range []RetryPolicy{{0, 4 * time.Second}, {2, time.Second}} {
		calls := 0
		client := NewClientWithRetry(roundTrip(func(req *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: 503, Header: http.Header{"Retry-After": {"2"}}, Body: http.NoBody}, nil
		}), 10*time.Second, policy)
		req, _ := http.NewRequestWithContext(t.Context(), "GET", "https://example.test", nil)
		if err := Do(client, req, nil); err == nil || calls != 1 {
			t.Errorf("calls=%d err=%v", calls, err)
		}
	}
}
