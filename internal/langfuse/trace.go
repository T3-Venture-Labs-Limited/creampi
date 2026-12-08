package langfuse

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"time"
)

// Trace is the trace a turn was recorded as.
type Trace struct {
	ID    string
	Start time.Time
	// ByTime says the turn number did not match and the trace was chosen by the time it started.
	ByTime bool
}

// Short is the first eight characters of the id.
func (t Trace) Short() string {
	if len(t.ID) > 8 {
		return t.ID[:8]
	}
	return t.ID
}

// TurnRef says which turn: its number among the session's prompts (counting from 1) and the time the prompt was sent (zero when not known).
type TurnRef struct {
	Number int
	At     time.Time
}

// ErrNoTrace is the answer when the session has no trace for the turn (yet).
var ErrNoTrace = errors.New("no trace was found for this turn: it may not have reached the server yet")

const (
	numberWindow = 2 * time.Minute  // a trace of the right number must start this close to the prompt
	timeBefore   = 2 * time.Second  // a trace chosen by time may start this much before the prompt's time...
	timeAfter    = 10 * time.Second // ...or this much after it
)

type candidate struct {
	id    string
	start time.Time
	turn  int
}

// FindTrace finds the turn's trace among the traces of the Pi session: a root span of the plugin's whose turn number is the
// turn's and which started within two minutes of the prompt, else the one that started nearest to the prompt within ten seconds
// after it (ByTime). It asks the observations list; a server that does not have it (404) is asked for the older trace list.
func (c *Client) FindTrace(ctx context.Context, sessionID string, t TurnRef) (Trace, error) {
	cands, err := c.rootSpans(ctx, sessionID)
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		cands, err = c.oldTraces(ctx, sessionID)
	}
	if err != nil {
		return Trace{}, err
	}
	return pick(cands, t)
}

func pick(cands []candidate, t TurnRef) (Trace, error) {
	near := func(c candidate) time.Duration {
		d := c.start.Sub(t.At)
		if d < 0 {
			d = -d
		}
		return d
	}
	var byNumber []candidate
	for _, c := range cands {
		if c.turn == t.Number && c.turn > 0 && (t.At.IsZero() || near(c) <= numberWindow) {
			byNumber = append(byNumber, c)
		}
	}
	if len(byNumber) > 0 {
		sort.SliceStable(byNumber, func(i, j int) bool { return near(byNumber[i]) < near(byNumber[j]) })
		return Trace{ID: byNumber[0].id, Start: byNumber[0].start}, nil
	}
	if t.At.IsZero() {
		return Trace{}, ErrNoTrace
	}
	var best *candidate
	for i, c := range cands {
		d := c.start.Sub(t.At)
		if d < -timeBefore || d > timeAfter {
			continue
		}
		if best == nil || near(c) < near(*best) {
			best = &cands[i]
		}
	}
	if best == nil {
		return Trace{}, ErrNoTrace
	}
	return Trace{ID: best.id, Start: best.start, ByTime: true}, nil
}

// rootSpans are the session's spans that have no parent: one per prompt.
func (c *Client) rootSpans(ctx context.Context, sessionID string) ([]candidate, error) {
	var out []candidate
	cursor := ""
	for page := 0; page < 5; page++ {
		var r struct {
			Data []struct {
				TraceID  string `json:"traceId"`
				Parent   string `json:"parentObservationId"`
				Start    string `json:"startTime"`
				Metadata struct {
					Turn *float64 `json:"turn_number"`
				} `json:"metadata"`
			} `json:"data"`
			Meta struct {
				Cursor string `json:"cursor"`
			} `json:"meta"`
		}
		q := url.Values{"sessionId": {sessionID}, "type": {"SPAN"}, "fields": {"core,basic,metadata"}, "limit": {"1000"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		if err := c.do(ctx, http.MethodGet, "/api/public/v2/observations", q, nil, &r); err != nil {
			return nil, err
		}
		for _, d := range r.Data {
			if d.Parent != "" || d.TraceID == "" {
				continue
			}
			ts, err := time.Parse(time.RFC3339Nano, d.Start)
			if err != nil {
				continue
			}
			turn := 0
			if d.Metadata.Turn != nil {
				turn = int(*d.Metadata.Turn)
			}
			out = append(out, candidate{id: d.TraceID, start: ts, turn: turn})
		}
		if r.Meta.Cursor == "" {
			break
		}
		cursor = r.Meta.Cursor
	}
	return out, nil
}

// oldTraces is the older trace list, for a server that has no observations list. It is written from Langfuse's documentation and
// tested against a fake server only: no server this was written against answers it.
func (c *Client) oldTraces(ctx context.Context, sessionID string) ([]candidate, error) {
	var r struct {
		Data []struct {
			ID        string `json:"id"`
			Timestamp string `json:"timestamp"`
			Metadata  struct {
				Turn *float64 `json:"turn_number"`
			} `json:"metadata"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/public/traces", url.Values{"sessionId": {sessionID}, "limit": {"100"}}, nil, &r); err != nil {
		return nil, fmt.Errorf("neither the observations list nor the trace list answered: %w", err)
	}
	var out []candidate
	for _, d := range r.Data {
		ts, err := time.Parse(time.RFC3339Nano, d.Timestamp)
		if err != nil || d.ID == "" {
			continue
		}
		turn := 0
		if d.Metadata.Turn != nil {
			turn = int(*d.Metadata.Turn)
		}
		out = append(out, candidate{id: d.ID, start: ts, turn: turn})
	}
	return out, nil
}
