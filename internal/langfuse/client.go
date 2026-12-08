package langfuse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Timeout is how long one request may take.
const Timeout = 10 * time.Second

// Client talks to one Langfuse server with one project's keys.
type Client struct {
	s    Settings
	http *http.Client
}

// New makes a client. It follows no redirect, and a request ends after Timeout.
func New(s Settings) *Client {
	return &Client{s: s, http: &http.Client{
		Timeout:       Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Base is the server's address.
func (c *Client) Base() string { return c.s.BaseURL }

// APIError is a failure the server reported: its status and its own words.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("the server answered %d", e.Status)
	}
	return fmt.Sprintf("the server answered %d: %s", e.Status, e.Message)
}

// Down says the failure was the server not answering, not the server saying no.
func Down(err error) bool {
	var api *APIError
	return err != nil && !errors.As(err, &api) && !errors.Is(err, ErrNoRedirect)
}

// do sends one request and decodes the answer into out (when out is not nil). The keys are in the Authorization header and
// nowhere else; an error text never holds them.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	u := c.s.BaseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.s.PublicKey, c.s.SecretKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("the server did not answer: %s", c.s.Redact(shortErr(err)))
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return ErrNoRedirect
	}
	if resp.StatusCode >= 400 {
		return &APIError{Status: resp.StatusCode, Message: c.s.Redact(apiMessage(data))}
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("the server's answer could not be read: %w", err)
	}
	return nil
}

// apiMessage is the server's own explanation: its "message" (or "error") field, else the start of the body.
func apiMessage(b []byte) string {
	var m struct {
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(b, &m) == nil {
		if m.Message != "" {
			return m.Message
		}
		if m.Error != "" {
			return m.Error
		}
	}
	s := strings.Join(strings.Fields(string(b)), " ")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

func shortErr(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err // without the address, which holds nothing secret but is noise
	}
	return err.Error()
}

// ---- project, configs, queues ----

// ProjectID is the id of the project the keys belong to.
func (c *Client) ProjectID(ctx context.Context) (string, error) {
	var r struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/public/projects", nil, nil, &r); err != nil {
		return "", err
	}
	if len(r.Data) == 0 || r.Data[0].ID == "" {
		return "", errors.New("the server did not say which project these keys belong to")
	}
	return r.Data[0].ID, nil
}

// ScoreConfigs are the project's configs that are not archived.
func (c *Client) ScoreConfigs(ctx context.Context) ([]ScoreConfig, error) {
	var out []ScoreConfig
	for page := 1; page <= 5; page++ {
		var r struct {
			Data []struct {
				ID         string   `json:"id"`
				Name       string   `json:"name"`
				DataType   string   `json:"dataType"`
				Archived   bool     `json:"isArchived"`
				Min        *float64 `json:"minValue"`
				Max        *float64 `json:"maxValue"`
				Categories []struct {
					Label string `json:"label"`
				} `json:"categories"`
			} `json:"data"`
			Meta struct {
				TotalPages int `json:"totalPages"`
			} `json:"meta"`
		}
		q := url.Values{"limit": {"100"}, "page": {fmt.Sprint(page)}}
		if err := c.do(ctx, http.MethodGet, "/api/public/score-configs", q, nil, &r); err != nil {
			return nil, err
		}
		for _, d := range r.Data {
			if d.Archived || d.Name == "" {
				continue
			}
			sc := ScoreConfig{ID: d.ID, Name: d.Name, DataType: strings.ToUpper(d.DataType), Min: d.Min, Max: d.Max}
			for _, cat := range d.Categories {
				sc.Categories = append(sc.Categories, cat.Label)
			}
			out = append(out, sc)
		}
		if page >= r.Meta.TotalPages {
			break
		}
	}
	return out, nil
}

// Queue is an annotation queue.
type Queue struct{ ID, Name string }

// Queues are the project's annotation queues.
func (c *Client) Queues(ctx context.Context) ([]Queue, error) {
	var r struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/public/annotation-queues", url.Values{"limit": {"100"}}, nil, &r); err != nil {
		return nil, err
	}
	var out []Queue
	for _, d := range r.Data {
		out = append(out, Queue{ID: d.ID, Name: d.Name})
	}
	return out, nil
}

// AddToQueue makes the trace an item of the queue.
func (c *Client) AddToQueue(ctx context.Context, queueID, traceID string) error {
	return c.do(ctx, http.MethodPost, "/api/public/annotation-queues/"+url.PathEscape(queueID)+"/items", nil,
		map[string]any{"objectId": traceID, "objectType": "TRACE"}, nil)
}

// ---- scores and comments ----

// Score is a score a trace has.
type Score struct {
	ID, Name, DataType string
	Value              Value
	Source             string
	Comment            string
	At                 time.Time
}

// Scores are the scores the trace already has.
func (c *Client) Scores(ctx context.Context, traceID string) ([]Score, error) {
	var r struct {
		Data []struct {
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			DataType    string   `json:"dataType"`
			Value       *float64 `json:"value"`
			StringValue string   `json:"stringValue"`
			Source      string   `json:"source"`
			Comment     string   `json:"comment"`
			CreatedAt   string   `json:"createdAt"`
			Timestamp   string   `json:"timestamp"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/public/v3/scores", url.Values{"traceId": {traceID}, "limit": {"100"}}, nil, &r); err != nil {
		return nil, err
	}
	var out []Score
	for _, d := range r.Data {
		s := Score{ID: d.ID, Name: d.Name, DataType: strings.ToUpper(d.DataType), Source: d.Source, Comment: d.Comment}
		s.Value = Value{Number: d.Value, Text: d.StringValue}
		for _, ts := range []string{d.CreatedAt, d.Timestamp} {
			if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
				s.At = t
				break
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// SaveScore stores a score on the trace under the id given (see ScoreID): the same id again replaces it (Langfuse documents the id
// as an idempotency key). The value is sent as the type needs it.
func (c *Client) SaveScore(ctx context.Context, id, traceID string, cfg ScoreConfig, v Value, comment string) error {
	body := map[string]any{"id": id, "traceId": traceID, "name": cfg.Name, "dataType": cfg.DataType}
	if cfg.ID != "" {
		body["configId"] = cfg.ID
	}
	switch {
	case v.Number != nil:
		body["value"] = *v.Number
	default:
		body["value"] = v.Text
	}
	if comment = strings.TrimSpace(comment); comment != "" {
		body["comment"] = comment
	}
	return c.do(ctx, http.MethodPost, "/api/public/scores", nil, body, nil)
}

// Comment adds a comment to the trace.
func (c *Client) Comment(ctx context.Context, projectID, traceID, text string) error {
	return c.do(ctx, http.MethodPost, "/api/public/comments", nil,
		map[string]any{"projectId": projectID, "objectType": "TRACE", "objectId": traceID, "content": strings.TrimSpace(text)}, nil)
}

// TraceURL is the page of a trace on the server.
func (c *Client) TraceURL(projectID, traceID string) string {
	return c.s.BaseURL + "/project/" + url.PathEscape(projectID) + "/traces/" + url.PathEscape(traceID)
}
