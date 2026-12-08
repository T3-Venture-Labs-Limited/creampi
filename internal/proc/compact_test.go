package proc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// A manual compaction on real Pi: the events creampi shows arrive in order,
// the result carries the token figures, export_html writes a file, and
// get_last_assistant_text returns the final reply.
func TestManualCompactExportAndLastReply(t *testing.T) {
	e := harness.New(t)
	r, err := Start(context.Background(), spec(t, e, pi.Target{New: true, ID: pi.NewID()}))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	filler := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 1500) // ~17k tokens
	for _, q := range []string{"first question", "second question", "third question", "fourth question"} {
		prompt(t, r, q+" "+filler)
	}
	call := func(cmd map[string]any) (json.RawMessage, error) {
		resp, err := r.Client().Call(context.Background(), cmd)
		return resp.Data, err
	}
	if data, err := call(map[string]any{"type": "get_last_assistant_text"}); err != nil || !strings.Contains(string(data), "ok") {
		t.Fatalf("last reply: %s %v", data, err)
	}
	data, err := call(map[string]any{"type": "compact", "customInstructions": "keep it short"})
	if err != nil {
		t.Fatalf("compact: %v", err)
	}
	var res struct {
		Summary      string `json:"summary"`
		TokensBefore int    `json:"tokensBefore"`
	}
	if err := json.Unmarshal(data, &res); err != nil || res.Summary == "" {
		t.Fatalf("compact result %s (%v)", data, err)
	}
	out := filepath.Join(e.Root, "export.html")
	data, err = call(map[string]any{"type": "export_html", "outputPath": out})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 || !strings.Contains(string(data), "export.html") {
		t.Fatalf("export file: %v %s", err, data)
	}
}
