package app

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Model errors: an assistant message that ended with an error is held until the run settles, so an error Pi retried
// and got past is never announced, and then goes to /notifications with a short category and, when the user has
// something to do, the fix.

// modelErr is the error held for the running turn.
type modelErr struct {
	provider string
	text     string
}

var (
	reOAuthFor  = regexp.MustCompile(`OAuth refresh failed for ([A-Za-z0-9_.-]+)`)
	reLeadCode  = regexp.MustCompile(`^\s*(\d{3})\b`)                                   // "429 {…", "429: {…"
	reParenCode = regexp.MustCompile(`(?i)(?:error|failed|status)\s*\(\s*(\d{3})\s*\)`) // "API error (402)", "failed (401)"
)

const (
	hintAuth    = "log in again: /login (a 403 can also mean the account may not use this model)"
	hintVersion = "the client version sent to the provider is too old: update Pi or the extension that provides this provider's login, and make sure subagents load that extension too (subagents.defaultExtensions)"
)

// classify gives a model error's category and, for the categories the user must act on, the fix.
func classify(text string) (category, hint string) {
	low := strings.ToLower(text)
	code := ""
	if m := reLeadCode.FindStringSubmatch(text); m != nil {
		code = m[1]
	} else if m := reParenCode.FindStringSubmatch(text); m != nil {
		code = m[1]
	}
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(low, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("claude_code_version_too_old"):
		return "version too old", hintVersion
	case has("oauth refresh failed", "invalid_grant", "refresh token expired", "authentication_error") || code == "401" || code == "403":
		return "auth", hintAuth
	case code == "402" || has("insufficient_quota", "usage limit", "quota exceeded", "billing"):
		return "quota/billing", ""
	case code == "429" || has("rate_limit", "rate limit", "too many requests"):
		return "rate limit", ""
	case code == "529" || (len(code) == 3 && code[0] == '5') || has("overloaded"):
		return "overloaded", ""
	}
	return "other", ""
}

// errProvider is the provider an error names ("OAuth refresh failed for anthropic"), else the message's.
func errProvider(text, provider string) string {
	if m := reOAuthFor.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return provider
}

// errFirstLine is the first non-empty line of an error, cut to n columns.
func errFirstLine(text string, n int) string {
	for _, ln := range strings.Split(text, "\n") {
		if ln = strings.TrimSpace(ln); ln != "" {
			return ansi.Truncate(ln, n, "…")
		}
	}
	return ""
}

// modelErrText is the notification for a model error.
func modelErrText(e modelErr) (text, category string) {
	category, hint := classify(e.text)
	text = "model error (" + category + ")"
	if p := errProvider(e.text, e.provider); p != "" {
		text += " " + p
	}
	text += ": " + errFirstLine(e.text, 160)
	if hint != "" {
		text += " — " + hint
	}
	return text, category
}

// holdModelErr keeps an assistant message's error for the end of the run, or drops the held one when the message
// ended cleanly (Pi recovered: a retry, or a compaction after a full context window).
func (m *Model) holdModelErr(msg piMessage) {
	if msg.Role != "assistant" || msg.StopReason == "aborted" {
		return
	}
	if msg.ErrorMessage == "" {
		m.modelErr = nil
		return
	}
	m.modelErr = &modelErr{provider: msg.Provider, text: msg.ErrorMessage}
}

// settleModelErr announces the held error, once, when the run settles; aborted runs announce nothing. It returns the
// category ("" when nothing was announced).
func (m *Model) settleModelErr(aborted bool) string {
	e := m.modelErr
	m.modelErr = nil
	if e == nil || aborted {
		return ""
	}
	text, category := modelErrText(*e)
	m.later = append(m.later, m.announce("error", text))
	return category
}
