package usage

import (
	"context"
	"encoding/json"
	"fmt"
)

// ChatGPT reads the ChatGPT backend's usage endpoint that the Codex CLI uses (undocumented).
type ChatGPT struct{ c *client }

// NewChatGPT reads from the real service.
func NewChatGPT() *ChatGPT { return &ChatGPT{httpsHost("chatgpt.com")} }

// NewChatGPTAt reads from base (tests).
func NewChatGPTAt(base string) (*ChatGPT, error) {
	c, err := newClient(base)
	if err != nil {
		return nil, err
	}
	return &ChatGPT{c}, nil
}

func (*ChatGPT) ID() string      { return "openai-codex" }
func (*ChatGPT) Name() string    { return "ChatGPT" }
func (*ChatGPT) Console() string { return "https://chatgpt.com/codex/settings/usage" }

type chatgptWindow struct {
	UsedPercent        *float64 `json:"used_percent"`
	LimitWindowSeconds *float64 `json:"limit_window_seconds"`
	ResetAt            *float64 `json:"reset_at"`
	ResetAfterSeconds  *float64 `json:"reset_after_seconds"`
}

type chatgptResponse struct {
	PlanType  *string `json:"plan_type"`
	RateLimit *struct {
		Primary   *chatgptWindow `json:"primary_window"`
		Secondary *chatgptWindow `json:"secondary_window"`
	} `json:"rate_limit"`
	Credits *struct {
		HasCredits *bool           `json:"has_credits"`
		Unlimited  *bool           `json:"unlimited"`
		Balance    json.RawMessage `json:"balance"`
	} `json:"credits"`
}

// accountID is the ChatGPT account the token belongs to, from the token's own claims.
func accountID(token string) string {
	auth, _ := jwtClaims(token)["https://api.openai.com/auth"].(map[string]any)
	id, _ := auth["chatgpt_account_id"].(string)
	return id
}

func (r *ChatGPT) Read(ctx context.Context, cred string) (Report, error) {
	id := accountID(cred)
	if id == "" {
		return Report{}, ErrUnreadable
	}
	h := bearer(cred)
	h["ChatGPT-Account-Id"] = id
	var resp chatgptResponse
	if err := r.c.get(ctx, "/backend-api/wham/usage", h, &resp); err != nil {
		return Report{}, err
	}
	rep := Report{ID: r.ID(), Name: r.Name(), Console: r.Console()}
	if resp.PlanType != nil {
		rep.Plan = *resp.PlanType
	}
	if resp.RateLimit != nil {
		for i, w := range []*chatgptWindow{resp.RateLimit.Primary, resp.RateLimit.Secondary} {
			if w == nil || w.UsedPercent == nil {
				continue
			}
			win := Window{Name: windowName(w.LimitWindowSeconds, []string{"5-hour", "Weekly"}[i]), Percent: clamp(*w.UsedPercent), HasPercent: true, ResetsAt: epoch(w.ResetAt)}
			if win.ResetsAt.IsZero() && w.ResetAfterSeconds != nil {
				win.ResetsAt = timeNow().Add(secondsDuration(*w.ResetAfterSeconds))
			}
			rep.Windows = append(rep.Windows, win)
		}
	}
	if c := resp.Credits; c != nil {
		switch {
		case c.Unlimited != nil && *c.Unlimited:
			rep.Lines = append(rep.Lines, "credits: unlimited")
		case c.HasCredits != nil && *c.HasCredits && len(c.Balance) > 0 && string(c.Balance) != "null":
			var s string
			if json.Unmarshal(c.Balance, &s) != nil {
				var f float64
				if json.Unmarshal(c.Balance, &f) == nil {
					s = fmt.Sprint(f)
				}
			}
			if s != "" {
				rep.Lines = append(rep.Lines, "credits: "+s+" left")
			}
		}
	}
	if len(rep.Windows) == 0 && len(rep.Lines) == 0 {
		return Report{}, ErrUnreadable
	}
	return rep, nil
}

// windowName names a window from its length; fallback is used when the length is missing.
func windowName(seconds *float64, fallback string) string {
	if seconds == nil || *seconds <= 0 {
		return fallback
	}
	s := int(*seconds)
	switch {
	case s == 5*3600:
		return "5-hour"
	case s == 7*24*3600:
		return "Weekly"
	case s%(24*3600) == 0:
		return fmt.Sprintf("%d-day", s/(24*3600))
	case s%3600 == 0:
		return fmt.Sprintf("%d-hour", s/3600)
	}
	return fallback
}
