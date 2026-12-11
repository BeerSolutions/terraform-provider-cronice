// Package client calls the JSON REST API of Cronice (docs/APIReference.md in the Cronice repository).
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

// Client sends API calls to one Cronice server with an API Key.
type Client struct {
	endpoint  string
	apiKey    string
	headers   map[string]string
	userAgent string
	http      *http.Client
}

// New returns a client for the server at endpoint, such as https://cronice.example.com. Every request carries
// the extra headers, for example the credentials of an authenticating proxy in front of the server.
func New(endpoint, apiKey string, headers map[string]string, userAgent string) (*Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("endpoint must be an http or https URL, such as https://cronice.example.com, got %q", endpoint)
	}
	return &Client{
		endpoint:  strings.TrimRight(endpoint, "/"),
		apiKey:    apiKey,
		headers:   headers,
		userAgent: userAgent,
		http: &http.Client{
			Timeout: time.Minute,
			// A secondary server answers with a redirect to the primary. Following it would send the API Key to
			// whatever host the redirect names, so the redirect becomes an error instead.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// APIError is an error response of the API: a non-zero code with a description.
type APIError struct {
	Call        string
	Code        string
	Description string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: %s (%s)", e.Call, e.Description, e.Code)
}

// IsNotFound tells whether err says that the event or category of the call does not exist.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && strings.HasPrefix(apiErr.Description, "Failed to locate ")
}

// Call sends params as JSON to the API call name and decodes the successful response into out (when not nil).
func (c *Client) Call(ctx context.Context, name string, params, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("%s: encoding the request: %w", name, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"/api/app/"+name+"/v1", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fmt.Errorf("%s: reading the response: %w", name, err)
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return fmt.Errorf("%s: the server redirects to %q (HTTP %d): set the endpoint to the primary server",
			name, resp.Header.Get("Location"), resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d: %s", name, resp.StatusCode, snippet(data))
	}

	var status struct {
		Code        json.RawMessage `json:"code"`
		Description string          `json:"description"`
	}
	if err := json.Unmarshal(data, &status); err != nil || status.Code == nil {
		return fmt.Errorf("%s: the response is not an API response: %s", name, snippet(data))
	}
	if string(status.Code) != "0" {
		var code string
		if json.Unmarshal(status.Code, &code) != nil {
			code = string(status.Code)
		}
		return &APIError{Call: name, Code: code, Description: status.Description}
	}
	if out == nil {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("%s: decoding the response: %w", name, err)
	}
	return nil
}

func snippet(data []byte) string {
	s := strings.TrimSpace(string(data))
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}
