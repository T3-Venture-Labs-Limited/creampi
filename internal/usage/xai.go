package usage

import (
	"context"
	"fmt"
	"strings"
)

// XAI reads the credit usage that xAI's CLI shows (undocumented, observed in task 1.1).
type XAI struct{ c *client }

// NewXAI reads from the real service.
func NewXAI() *XAI { return &XAI{httpsHost("cli-chat-proxy.grok.com")} }

// NewXAIAt reads from base (tests).
func NewXAIAt(base string) (*XAI, error) {
	c, err := newClient(base)
	if err != nil {
		return nil, err
	}
	return &XAI{c}, nil
}

func (*XAI) ID() string      { return "xai" }
func (*XAI) Name() string    { return "xAI" }
func (*XAI) Console() string { return "https://console.x.ai" }

type xaiResponse struct {
	Config *struct {
		CurrentPeriod *struct {
			Type *string `json:"type"`
			End  *string `json:"end"`
		} `json:"currentPeriod"`
		CreditUsagePercent *float64 `json:"creditUsagePercent"`
		ProductUsage       []struct {
			Product      *string  `json:"product"`
			UsagePercent *float64 `json:"usagePercent"`
		} `json:"productUsage"`
	} `json:"config"`
}

func (r *XAI) Read(ctx context.Context, cred string) (Report, error) {
	var resp xaiResponse
	if err := r.c.get(ctx, "/v1/billing?format=credits", bearer(cred), &resp); err != nil {
		return Report{}, err
	}
	c := resp.Config
	if c == nil || c.CreditUsagePercent == nil {
		return Report{}, ErrUnreadable
	}
	w := Window{Name: "Credits", Percent: clamp(*c.CreditUsagePercent), HasPercent: true}
	if p := c.CurrentPeriod; p != nil {
		w.ResetsAt = parseTime(p.End)
		if p.Type != nil {
			// "USAGE_PERIOD_TYPE_WEEKLY" → "Weekly"
			if n := strings.TrimPrefix(*p.Type, "USAGE_PERIOD_TYPE_"); n != "" && n != *p.Type {
				w.Name = strings.ToUpper(n[:1]) + strings.ToLower(n[1:])
			}
		}
	}
	if len(c.ProductUsage) > 1 {
		var parts []string
		for _, p := range c.ProductUsage {
			if p.Product != nil && p.UsagePercent != nil {
				parts = append(parts, fmt.Sprintf("%s %.0f%%", *p.Product, *p.UsagePercent))
			}
		}
		w.Detail = strings.Join(parts, " · ")
	}
	return Report{ID: r.ID(), Name: r.Name(), Console: r.Console(), Windows: []Window{w}}, nil
}
