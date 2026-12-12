// Package client is a small HTTP client for the AQS Cloud API, covering the
// endpoints the Terraform provider manages.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the AQS Cloud API host.
const DefaultBaseURL = "https://api.aqscloud.online"

// Client talks to the AQS Cloud API with a bearer token.
type Client struct {
	baseURL   string
	token     string
	userAgent string
	http      *http.Client
	// rollout serves the requests that stay open until a deployment ends.
	rollout *http.Client
}

// New returns a client. An empty baseURL uses DefaultBaseURL.
func New(baseURL, token, userAgent string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		baseURL:   baseURL,
		token:     token,
		userAgent: userAgent,
		http:      &http.Client{Timeout: 60 * time.Second},
		rollout:   &http.Client{Timeout: 15 * time.Minute},
	}
}

// APIError is an error response from the API.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
	RequestID  string
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("AQS API error (HTTP %d", e.StatusCode)
	if e.Code != "" {
		msg += " " + e.Code
	}
	msg += "): " + e.Message
	if e.RequestID != "" {
		msg += " [request " + e.RequestID + "]"
	}
	return msg
}

// IsNotFound reports whether err is an API 404.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

// parseAPIError reads {"ok":false,"error":"text"} or
// {"ok":false,"error":{"code","message"},"meta":{"requestId"}}.
func parseAPIError(status int, body []byte) *APIError {
	apiErr := &APIError{StatusCode: status}
	var envelope struct {
		Error json.RawMessage `json:"error"`
		Meta  struct {
			RequestID string `json:"requestId"`
		} `json:"meta"`
	}
	if json.Unmarshal(body, &envelope) == nil {
		apiErr.RequestID = envelope.Meta.RequestID
		var text string
		var payload struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(envelope.Error, &text) == nil {
			apiErr.Message = text
		} else if json.Unmarshal(envelope.Error, &payload) == nil {
			apiErr.Code = payload.Code
			apiErr.Message = payload.Message
		}
	}
	if apiErr.Message == "" {
		apiErr.Message = http.StatusText(status)
	}
	return apiErr
}

// retryable statuses are transient; only requests that are safe to repeat are retried.
func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusBadGateway ||
		status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

// OutcomeUnknown reports whether err leaves open what a request did: the
// connection failed or a gateway answered for the API, so the API may still
// be carrying the request out.
func OutcomeUnknown(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return retryable(apiErr.StatusCode) && apiErr.StatusCode != http.StatusTooManyRequests
	}
	return true
}

// do sends a request and decodes the "data" field of the response into out.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	return c.send(ctx, c.http, method, path, query, body, out)
}

func (c *Client) send(ctx context.Context, sender *http.Client, method, path string, query url.Values, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return fmt.Errorf("encode request body: %w", err)
		}
	}
	target := c.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	attempts := 1
	if method == http.MethodGet {
		attempts = 4
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
			}
		}
		var reader io.Reader
		if payload != nil {
			reader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, target, reader)
		if err != nil {
			return fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.userAgent != "" {
			req.Header.Set("User-Agent", c.userAgent)
		}
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}

		resp, err := sender.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("%s %s: %w", method, path, err)
			if ctx.Err() != nil {
				return lastErr
			}
			continue
		}
		raw, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("%s %s: read response: %w", method, path, err)
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = parseAPIError(resp.StatusCode, raw)
			if retryable(resp.StatusCode) {
				continue
			}
			return lastErr
		}
		if out == nil {
			return nil
		}
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return fmt.Errorf("%s %s: decode response: %w", method, path, err)
		}
		if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
			return nil
		}
		if err := json.Unmarshal(envelope.Data, out); err != nil {
			return fmt.Errorf("%s %s: decode response data: %w", method, path, err)
		}
		return nil
	}
	return lastErr
}

func projectPath(projectID string, rest ...string) string {
	path := "/api/v1/projects/" + url.PathEscape(projectID)
	for _, part := range rest {
		path += "/" + part
	}
	return path
}

func esc(value string) string { return url.PathEscape(value) }
