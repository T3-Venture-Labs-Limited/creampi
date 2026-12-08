package usage

import "context"

// Claude reads the Anthropic OAuth usage endpoint (undocumented).
type Claude struct{ c *client }

// NewClaude reads from the real service.
func NewClaude() *Claude { return &Claude{httpsHost("api.anthropic.com")} }

// NewClaudeAt reads from base (tests).
func NewClaudeAt(base string) (*Claude, error) {
	c, err := newClient(base)
	if err != nil {
		return nil, err
	}
	return &Claude{c}, nil
}

func (*Claude) ID() string      { return "anthropic" }
func (*Claude) Name() string    { return "Claude" }
func (*Claude) Console() string { return "https://claude.ai/settings/usage" }

type claudeWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    *string  `json:"resets_at"`
}

type claudeResponse struct {
	FiveHour       *claudeWindow `json:"five_hour"`
	SevenDay       *claudeWindow `json:"seven_day"`
	SevenDaySonnet *claudeWindow `json:"seven_day_sonnet"`
	SevenDayOpus   *claudeWindow `json:"seven_day_opus"`
}

func (r *Claude) Read(ctx context.Context, cred string) (Report, error) {
	var resp claudeResponse
	h := bearer(cred)
	h["anthropic-beta"] = "oauth-2025-04-20"
	if err := r.c.get(ctx, "/api/oauth/usage", h, &resp); err != nil {
		return Report{}, err
	}
	rep := Report{ID: r.ID(), Name: r.Name(), Console: r.Console()}
	for _, w := range []struct {
		name string
		w    *claudeWindow
	}{{"5-hour", resp.FiveHour}, {"Weekly", resp.SevenDay}, {"Weekly Sonnet", resp.SevenDaySonnet}, {"Weekly Opus", resp.SevenDayOpus}} {
		if w.w == nil || w.w.Utilization == nil {
			continue
		}
		rep.Windows = append(rep.Windows, Window{Name: w.name, Percent: clamp(*w.w.Utilization), HasPercent: true, ResetsAt: parseTime(w.w.ResetsAt)})
	}
	if len(rep.Windows) == 0 {
		return Report{}, ErrUnreadable
	}
	return rep, nil
}
