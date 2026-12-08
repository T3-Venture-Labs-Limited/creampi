package usage

import "context"

// OpenCodeGo reads the usage endpoint of the OpenCode Go subscription (undocumented, found in
// task 1.1). The key goes to opencode.ai, the host Pi itself sends it to.
type OpenCodeGo struct{ c *client }

// NewOpenCodeGo reads from the real service.
func NewOpenCodeGo() *OpenCodeGo { return &OpenCodeGo{httpsHost("opencode.ai")} }

// NewOpenCodeGoAt reads from base (tests).
func NewOpenCodeGoAt(base string) (*OpenCodeGo, error) {
	c, err := newClient(base)
	if err != nil {
		return nil, err
	}
	return &OpenCodeGo{c}, nil
}

func (*OpenCodeGo) ID() string      { return "opencode-go" }
func (*OpenCodeGo) Name() string    { return "OpenCode Go" }
func (*OpenCodeGo) Console() string { return "https://opencode.ai/console" }

type ocgWindow struct {
	Status   *string  `json:"status"`
	Percent  *float64 `json:"percent"`
	ResetsAt *string  `json:"resetsAt"`
}

type ocgResponse struct {
	Usage *struct {
		Rolling *ocgWindow `json:"rolling"`
		Weekly  *ocgWindow `json:"weekly"`
		Monthly *ocgWindow `json:"monthly"`
	} `json:"usage"`
}

func (r *OpenCodeGo) Read(ctx context.Context, cred string) (Report, error) {
	var resp ocgResponse
	if err := r.c.get(ctx, "/inference/go/v1/usage", bearer(cred), &resp); err != nil {
		return Report{}, err
	}
	rep := Report{ID: r.ID(), Name: r.Name(), Console: r.Console()}
	if resp.Usage != nil {
		for _, w := range []struct {
			name string
			w    *ocgWindow
		}{{"5-hour", resp.Usage.Rolling}, {"Weekly", resp.Usage.Weekly}, {"Monthly", resp.Usage.Monthly}} {
			if w.w == nil || w.w.Percent == nil {
				continue
			}
			win := Window{Name: w.name, Percent: clamp(*w.w.Percent), HasPercent: true, ResetsAt: parseTime(w.w.ResetsAt)}
			if w.w.Status != nil && *w.w.Status != "ok" && *w.w.Status != "" {
				win.Detail = *w.w.Status // "limited" and the like, as the service words it
			}
			rep.Windows = append(rep.Windows, win)
		}
	}
	if len(rep.Windows) == 0 {
		return Report{}, ErrUnreadable
	}
	return rep, nil
}
