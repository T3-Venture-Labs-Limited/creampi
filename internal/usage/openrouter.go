package usage

import (
	"context"
	"fmt"
)

// OpenRouter reads a key's usage and, when the key may, the account's credits (documented).
type OpenRouter struct{ c *client }

// NewOpenRouter reads from the real service.
func NewOpenRouter() *OpenRouter { return &OpenRouter{httpsHost("openrouter.ai")} }

// NewOpenRouterAt reads from base (tests).
func NewOpenRouterAt(base string) (*OpenRouter, error) {
	c, err := newClient(base)
	if err != nil {
		return nil, err
	}
	return &OpenRouter{c}, nil
}

func (*OpenRouter) ID() string      { return "openrouter" }
func (*OpenRouter) Name() string    { return "OpenRouter" }
func (*OpenRouter) Console() string { return "https://openrouter.ai/settings/credits" }

type openrouterKey struct {
	Data *struct {
		Limit          *float64 `json:"limit"`
		LimitRemaining *float64 `json:"limit_remaining"`
		LimitReset     *string  `json:"limit_reset"`
		Usage          *float64 `json:"usage"`
		UsageDaily     *float64 `json:"usage_daily"`
		UsageWeekly    *float64 `json:"usage_weekly"`
		UsageMonthly   *float64 `json:"usage_monthly"`
		IsFreeTier     *bool    `json:"is_free_tier"`
	} `json:"data"`
}

type openrouterCredits struct {
	Data *struct {
		TotalCredits *float64 `json:"total_credits"`
		TotalUsage   *float64 `json:"total_usage"`
	} `json:"data"`
}

func usd(v float64) string { return fmt.Sprintf("$%.2f", v) }

func (r *OpenRouter) Read(ctx context.Context, cred string) (Report, error) {
	var key openrouterKey
	if err := r.c.get(ctx, "/api/v1/key", bearer(cred), &key); err != nil {
		return Report{}, err
	}
	d := key.Data
	if d == nil || (d.Usage == nil && d.Limit == nil) {
		return Report{}, ErrUnreadable
	}
	rep := Report{ID: r.ID(), Name: r.Name(), Console: r.Console()}
	w := Window{Name: "Key limit"}
	var used float64
	if d.Usage != nil {
		used = *d.Usage
	}
	period := ""
	if d.LimitReset != nil && *d.LimitReset != "" {
		period = " · resets " + *d.LimitReset
	}
	switch {
	case d.Limit != nil && *d.Limit > 0:
		w.Percent, w.HasPercent = clamp(used / *d.Limit * 100), true
		left := *d.Limit - used
		if d.LimitRemaining != nil {
			left = *d.LimitRemaining
		}
		w.Detail = fmt.Sprintf("%s of %s · %s left%s", usd(used), usd(*d.Limit), usd(max(left, 0)), period)
	default:
		w.Detail = usd(used) + " used · no limit set"
	}
	rep.Windows = append(rep.Windows, w)

	// credits need a management key; any other key is refused, and that is fine
	var cr openrouterCredits
	if err := r.c.get(ctx, "/api/v1/credits", bearer(cred), &cr); err == nil && cr.Data != nil && cr.Data.TotalCredits != nil {
		var spent float64
		if cr.Data.TotalUsage != nil {
			spent = *cr.Data.TotalUsage
		}
		rep.Lines = append(rep.Lines, fmt.Sprintf("credits: %s left (%s bought, %s used)", usd(max(*cr.Data.TotalCredits-spent, 0)), usd(*cr.Data.TotalCredits), usd(spent)))
	}
	return rep, nil
}
