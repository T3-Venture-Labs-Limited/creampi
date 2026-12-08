// Package usage reads how much of a provider's usage limits has been used, with the credentials
// Pi already holds. One Reader per provider; each pins its host, refuses redirects to another
// host, times out, and treats every field of the answer as optional.
//
// A credential is held in memory for one request. It is sent only over HTTPS (or to the loopback
// address in tests) to the service that issued it, and never appears in an error, a log line or a
// Report.
package usage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Window is one limit: a bar, a percentage and when it resets.
type Window struct {
	Name string
	// Percent is how much is used, 0 to 100. HasPercent is false when only Detail is known.
	Percent    float64
	HasPercent bool
	// ResetsAt is zero when the reset time is unknown.
	ResetsAt time.Time
	// Detail is extra text for the line ("$25.50 of $100.00 · resets monthly").
	Detail string
}

// Report is what one provider said.
type Report struct {
	ID      string // Pi's provider id
	Name    string
	Plan    string // "pro", "plus", ... when the service says
	Windows []Window
	// Lines are extra facts that are not a bar ("credits: $12.00 left").
	Lines []string
	// Note replaces the windows for a provider with no reader ("usage not available here").
	Note    string
	Console string
	At      time.Time
}

// Error is a failure with a fixed, safe message. It never wraps response text or a credential.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

// The messages an entry can show.
var (
	ErrExpired    = &Error{"sign-in expired: /login"}
	ErrUnreadable = &Error{"could not read usage"}
	ErrTimeout    = &Error{"timed out"}
	ErrRefused    = &Error{"the service refused the request"}
	ErrNetwork    = &Error{"could not reach the service"}
)

// Reader reads one provider's usage.
type Reader interface {
	// ID is Pi's provider id ("anthropic").
	ID() string
	// Name is what the window calls the provider ("Claude").
	Name() string
	// Console is where the user can see the usage in a browser.
	Console() string
	// Read asks the service. cred is the bearer token or API key from `pi auth`.
	Read(ctx context.Context, cred string) (Report, error)
}

// Timeout is how long one request may take.
const Timeout = 10 * time.Second

// maxBody bounds what is read from a response.
const maxBody = 1 << 20

// client is one reader's HTTP access, pinned to the host of its base URL.
type client struct {
	base *url.URL
	hc   *http.Client
}

func newClient(base string) (*client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("usage: bad base URL")
	}
	if u.Scheme != "https" && !loopback(u.Hostname()) {
		return nil, fmt.Errorf("usage: credentials are only sent over https")
	}
	return clientFor(u), nil
}

// httpsHost is the client for a fixed https host, which needs no parsing and cannot fail.
func httpsHost(host string) *client { return clientFor(&url.URL{Scheme: "https", Host: host}) }

func clientFor(u *url.URL) *client {
	c := &client{base: u}
	c.hc = &http.Client{
		Timeout: Timeout,
		// a redirect may stay on the pinned host and scheme; anywhere else would carry the
		// credential to a service that never issued it
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 {
				return http.ErrUseLastResponse
			}
			if req.URL.Host != u.Host || (req.URL.Scheme != u.Scheme && u.Scheme == "https") {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	return c
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// get sends the request and decodes a JSON object into out. It returns only the fixed errors.
func (c *client) get(ctx context.Context, path string, headers map[string]string, out any) error {
	u := *c.base
	if i := strings.Index(path, "?"); i >= 0 {
		u.Path, u.RawQuery = strings.TrimRight(c.base.Path, "/")+path[:i], path[i+1:]
	} else {
		u.Path = strings.TrimRight(c.base.Path, "/") + path
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return ErrUnreadable
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "creampi")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		var ne net.Error
		switch {
		case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
			return ErrTimeout
		case errors.Is(err, context.Canceled):
			return ErrNetwork
		}
		return ErrNetwork
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrExpired
	case resp.StatusCode == http.StatusForbidden:
		return ErrRefused
	case resp.StatusCode >= 300:
		return ErrUnreadable // includes a refused redirect: the 3xx is the last response
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return ErrTimeout
		}
		return ErrUnreadable
	}
	if err := json.Unmarshal(body, out); err != nil {
		return ErrUnreadable
	}
	return nil
}

func bearer(cred string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + cred}
}

// clamp keeps a percentage in range.
func clamp(p float64) float64 {
	switch {
	case p < 0:
		return 0
	case p > 100:
		return 100
	}
	return p
}

// parseTime reads an ISO 8601 time; zero when it is missing or odd.
func parseTime(s *string) time.Time {
	if s == nil {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, *s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// epoch reads Unix seconds (or milliseconds, when the number is very large).
func epoch(v *float64) time.Time {
	if v == nil || *v <= 0 {
		return time.Time{}
	}
	if *v > 1e11 {
		return time.UnixMilli(int64(*v))
	}
	return time.Unix(int64(*v), 0)
}

// jwtClaims decodes a token's payload without checking its signature: creampi only reads its own
// user's token for a header value, it does not trust it for anything.
func jwtClaims(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

// Unsupported is a provider Pi can hold credentials for but whose usage cannot be read.
type Unsupported struct{ PiID, Label, URL string }

// NoReader lists the subscriptions that are shown with "usage not available here".
var NoReader = []Unsupported{
	{"github-copilot", "GitHub Copilot", "https://github.com/settings/copilot"},
}

// Entry makes the report for a provider with no reader.
func (u Unsupported) Entry() Report {
	return Report{ID: u.PiID, Name: u.Label, Note: "usage not available here", Console: u.URL}
}

// timeNow and secondsDuration are variables so tests can fix the clock.
var timeNow = time.Now

func secondsDuration(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// Readers is every reader, in the order the window lists them.
func Readers() []Reader {
	return []Reader{NewClaude(), NewChatGPT(), NewOpenRouter(), NewXAI(), NewOpenCodeGo()}
}
