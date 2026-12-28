package githubsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultAPIURL is GitHub's REST API. A GitHub Enterprise Server has its own,
// such as https://github.example.com/api/v3.
const DefaultAPIURL = "https://api.github.com"

// apiVersion is the REST API version the requests ask for.
const apiVersion = "2022-11-28"

// StopError says the run must stop asking GitHub and leave the rest to the
// next run: the rate limit is used up or nearly so, GitHub asked for a
// pause, or the run has made as many requests as it may. It is not a
// failure: a run records nothing twice, so the next one carries on.
type StopError struct {
	Reason string
	// ResetAt is when GitHub's limit is full again, zero when unknown.
	ResetAt time.Time
}

func (e *StopError) Error() string {
	if e.ResetAt.IsZero() {
		return e.Reason
	}
	return fmt.Sprintf("%s (GitHub's limit resets at %s)", e.Reason, e.ResetAt.UTC().Format(time.RFC3339))
}

// NotFoundError is GitHub's 404: the repository does not exist, or the token
// may not see it (GitHub answers 404 for both).
type NotFoundError struct{ Path string }

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("GitHub answered 404 for %s: the repository does not exist or the token has no access to it", e.Path)
}

// Client reads GitHub's REST API with a token. It only ever sends GET.
//
// The token is sent in the Authorization header and nowhere else: it is not
// in a URL, and no error or log line of this package holds it (every message
// that carries text from outside goes through redact).
type Client struct {
	base  *url.URL
	token string
	http  *http.Client

	// MaxRequests is how many requests a run may make; Reserve is how many
	// of the hour's requests are left for whoever else uses the token.
	MaxRequests int
	Reserve     int

	requests  int
	remaining int // -1 until a response has said
	stop      *StopError
}

// NewClient returns a client for the API at apiURL. The URL must be https, so
// that the token is never sent in the clear; plain http is taken only for a
// loopback address, which is what a test's stand-in server has.
func NewClient(apiURL, token string, timeout time.Duration) (*Client, error) {
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("no GitHub token: " + TokenEnv + " is empty")
	}
	if apiURL == "" {
		apiURL = DefaultAPIURL
	}
	base, err := url.Parse(strings.TrimRight(apiURL, "/"))
	if err != nil || base.Host == "" {
		return nil, fmt.Errorf("%s %q is not a URL such as %s", APIURLEnv, apiURL, DefaultAPIURL)
	}
	if base.Scheme != "https" && !(base.Scheme == "http" && loopback(base.Hostname())) {
		return nil, fmt.Errorf("%s %q must be https: the token is not sent over plain http", APIURLEnv, apiURL)
	}
	if base.User != nil {
		return nil, fmt.Errorf("%s must not carry credentials", APIURLEnv)
	}
	return &Client{
		base:  base,
		token: strings.TrimSpace(token),
		// A redirect is not followed: the API does not send one for these
		// reads, and the token goes nowhere but the host that was named.
		http: &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		MaxRequests: DefaultMaxRequests,
		Reserve:     DefaultReserve,
		remaining:   -1,
	}, nil
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Requests is how many requests the client has made.
func (c *Client) Requests() int { return c.requests }

// Remaining is what GitHub last said is left of the hour's requests, and
// false when no response has said.
func (c *Client) Remaining() (int, bool) { return c.remaining, c.remaining >= 0 }

// redact takes the token out of a text that came from outside (a response
// body, a transport error), in case it was echoed there.
func (c *Client) redact(text string) string {
	return Redact(text, c.token)
}

// Redact replaces every occurrence of secret in text.
func Redact(text, secret string) string {
	if secret == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "[redacted]")
}

// get reads one JSON document. path is below the API's base, as in
// "repos/acme/widgets/pulls". Once the client has been told to stop, every
// call returns the same *StopError without asking GitHub.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	if c.stop != nil {
		return c.stop
	}
	if c.requests >= c.MaxRequests {
		c.stop = &StopError{Reason: fmt.Sprintf("the run's limit of %d requests is reached", c.MaxRequests)}
		return c.stop
	}

	target := c.base.JoinPath(path)
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return fmt.Errorf("GitHub request for %s: %s", path, c.redact(err.Error()))
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	req.Header.Set("User-Agent", "hadron-github-sync")

	c.requests++
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("GitHub request for %s: %s", path, c.redact(err.Error()))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("GitHub answer for %s: %s", path, c.redact(err.Error()))
	}

	var resetAt time.Time
	if seconds, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && seconds > 0 {
		resetAt = time.Unix(seconds, 0)
	}
	remaining, limited := -1, false
	if n, err := strconv.Atoi(resp.Header.Get("X-RateLimit-Remaining")); err == nil {
		remaining, limited = n, true
		c.remaining = n
	}

	switch {
	case resp.StatusCode == http.StatusOK:
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("GitHub answer for %s is not the JSON expected: %s", path, c.redact(err.Error()))
		}
		// This answer is used; the next request is not made.
		if limited && remaining <= c.Reserve {
			c.stop = &StopError{Reason: fmt.Sprintf("%d requests are left of GitHub's hourly limit, and %d are kept in reserve", remaining, c.Reserve), ResetAt: resetAt}
		}
		return nil

	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		message := githubMessage(body)
		retryAfter := resp.Header.Get("Retry-After")
		if retryAfter != "" || (limited && remaining == 0) || strings.Contains(strings.ToLower(message), "rate limit") {
			c.stop = &StopError{Reason: fmt.Sprintf("GitHub's rate limit is reached (%d)", resp.StatusCode), ResetAt: resetAt}
			if seconds, err := strconv.Atoi(retryAfter); err == nil && seconds > 0 {
				c.stop.Reason += fmt.Sprintf("; GitHub asks for %d seconds before the next request", seconds)
			}
			return c.stop
		}
		return fmt.Errorf("GitHub refused %s (%d): %s. The token needs read access to this repository's %s",
			path, resp.StatusCode, c.redact(message), TokenPermissions)

	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("GitHub refused the token (401) for %s: it is wrong, expired or revoked", path)

	case resp.StatusCode == http.StatusNotFound:
		return &NotFoundError{Path: path}
	}
	return fmt.Errorf("GitHub answered %d for %s: %s", resp.StatusCode, path, c.redact(githubMessage(body)))
}

// githubMessage is the "message" of a GitHub error body, cut short, or the
// start of the body when it is not GitHub's JSON.
func githubMessage(body []byte) string {
	var parsed struct {
		Message string `json:"message"`
	}
	text := strings.TrimSpace(string(body))
	if json.Unmarshal(body, &parsed) == nil && parsed.Message != "" {
		text = parsed.Message
	}
	if len(text) > 200 {
		text = text[:200] + "..."
	}
	if text == "" {
		text = "no message"
	}
	return text
}
