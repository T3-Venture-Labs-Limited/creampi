// Package langfuse is creampi's small client for annotating a turn's Langfuse trace: find the trace, score it, comment on it,
// queue it, link to it. It makes a request only when the user asks (nothing here runs in the background), sends the keys to the
// configured server and nowhere else, and never shows or logs them.
package langfuse

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// DefaultBase is the address the Langfuse Pi plugin uses when none is set.
const DefaultBase = "https://cloud.langfuse.com"

// Settings are the project's keys and the server's address.
type Settings struct {
	PublicKey, SecretKey, BaseURL string
}

// Problem is why annotation is not available. Its text says what to do.
type Problem struct{ Text string }

func (p *Problem) Error() string { return p.Text }

// NotSetUp is the answer when no keys exist (or the plugin's switch is off): nothing is sent.
var NotSetUp = &Problem{"tracing is not set up for this profile: set LANGFUSE_PUBLIC_KEY, LANGFUSE_SECRET_KEY and LANGFUSE_BASE_URL (profile secrets or the environment), or put publicKey, secretKey and baseUrl in langfuse.json in the profile's agent folder"}

// Load reads the settings in the order the Langfuse Pi plugin reads them: the variables first (creampi's environment and the
// profile's secrets, joined into getenv by the caller), else langfuse.json in the agent folder (readFile gives its content, or an
// error when there is none). LANGFUSE_TRACING_ENABLED=false is the plugin's kill switch and wins over both. The address must be
// https, or http on the local machine.
func Load(getenv func(string) string, readFile func() ([]byte, error)) (Settings, error) {
	s, err := Keys(getenv, readFile)
	if err != nil {
		return Settings{}, err
	}
	if err := CheckAddress(s.BaseURL); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// Keys is Load without the check of the address: what is needed to hide the keys from a log even when the address is refused.
func Keys(getenv func(string) string, readFile func() ([]byte, error)) (Settings, error) {
	if strings.EqualFold(strings.TrimSpace(getenv("LANGFUSE_TRACING_ENABLED")), "false") {
		return Settings{}, NotSetUp
	}
	var file struct {
		PublicKey string `json:"publicKey"`
		SecretKey string `json:"secretKey"`
		BaseURL   string `json:"baseUrl"`
	}
	if b, err := readFile(); err == nil {
		_ = json.Unmarshal(b, &file) // an unreadable file counts as no file, as in the plugin
	}
	first := func(vals ...string) string {
		for _, v := range vals {
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		}
		return ""
	}
	s := Settings{
		PublicKey: first(getenv("LANGFUSE_PUBLIC_KEY"), file.PublicKey),
		SecretKey: first(getenv("LANGFUSE_SECRET_KEY"), file.SecretKey),
		BaseURL:   strings.TrimRight(first(getenv("LANGFUSE_BASE_URL"), getenv("LANGFUSE_HOST"), file.BaseURL, DefaultBase), "/"),
	}
	if s.PublicKey == "" || s.SecretKey == "" {
		return Settings{}, NotSetUp
	}
	return s, nil
}

// CheckAddress allows https, and http only on the local machine: the keys travel in every request.
func CheckAddress(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return &Problem{fmt.Sprintf("the Langfuse address %q is not a web address", base)}
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopback(u.Hostname()) {
			return nil
		}
	}
	return &Problem{fmt.Sprintf("the Langfuse address %q must be https (http is allowed only on this machine), because the keys are sent with every request", base)}
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Redact hides the keys in text.
func (s Settings) Redact(text string) string {
	for _, k := range []string{s.SecretKey, s.PublicKey} {
		if len(k) >= 4 {
			text = strings.ReplaceAll(text, k, "‹LANGFUSE_KEY›")
		}
	}
	return text
}

// Chain joins text scrubbers: each runs on the output of the one before. Nil ones are skipped.
func Chain(fs ...func(string) string) func(string) string {
	return func(s string) string {
		for _, f := range fs {
			if f != nil {
				s = f(s)
			}
		}
		return s
	}
}

// ErrNoRedirect is what a redirect becomes: the keys are not sent to wherever it points.
var ErrNoRedirect = errors.New("the server answered with a redirect, which creampi does not follow (the keys would go to another address)")
