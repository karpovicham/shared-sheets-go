// Package google centralizes HTTP timeouts, redirect policy and safe errors.
package google

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"google.golang.org/api/googleapi"
)

var ErrUnauthorized = errors.New("authorization rejected by Google (HTTP 401). If this persists, run disconnect then connect to sign in again")

func NewClient(transport http.RoundTripper, timeout time.Duration) *http.Client {
	return NewClientWithRetry(transport, timeout, DefaultRetry())
}

func NewClientWithRetry(transport http.RoundTripper, timeout time.Duration, policy RetryPolicy) *http.Client {
	if transport == nil {
		transport = http.DefaultTransport
	}
	return &http.Client{
		Transport: readRetry{transport, policy}, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// SafeError avoids disclosing request URLs, headers and Google response bodies.
func SafeError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("request to Google timed out. Check the sheet before repeating a write: %w", context.DeadlineExceeded)
	}
	var grant *oauth2.RetrieveError
	if errors.As(err, &grant) {
		switch grant.ErrorCode {
		case "invalid_grant":
			return errors.New("sign-in to Google expired. Run connect again")
		case "invalid_client", "unauthorized_client":
			return errors.New("invalid OAuth client for Google. Check the client configuration")
		}
		if grant.Response != nil && (grant.Response.StatusCode == 429 || grant.Response.StatusCode >= 500) {
			return statusError(grant.Response.StatusCode)
		}
		return errors.New("sign-in to Google failed. Check OAuth settings and consent")
	}
	var status *googleapi.Error
	if errors.As(err, &status) {
		return statusError(status.Code)
	}
	return errors.New("connection to Google failed. Check the network and verify any pending write before retrying")
}

func statusError(code int) error {
	var hint string
	switch code {
	case http.StatusBadRequest:
		hint = "invalid request. Check the tab name, A1 range and value dimensions"
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusForbidden:
		hint = "access denied. Check the selected account, spreadsheet permissions and enabled Drive and Sheets APIs"
	case http.StatusNotFound:
		hint = "spreadsheet unavailable. Check that the selected file still exists and is accessible"
	case http.StatusTooManyRequests:
		hint = "rate limit reached. Wait before retrying"
	case http.StatusServiceUnavailable:
		hint = "service temporarily unavailable. Wait and verify any pending write before retrying"
	default:
		hint = "unexpected response. Verify any pending write before retrying"
	}
	return fmt.Errorf("request to Google returned HTTP %d: %s", code, hint)
}

func Do(client *http.Client, req *http.Request, dest any) error {
	resp, err := client.Do(req)
	if err != nil {
		return SafeError(req.Context(), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return SafeError(req.Context(), &googleapi.Error{Code: resp.StatusCode})
	}
	if json.NewDecoder(resp.Body).Decode(dest) != nil {
		return errors.New("invalid Google response")
	}
	return nil
}
