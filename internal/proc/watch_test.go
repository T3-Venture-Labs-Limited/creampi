package proc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/sessionwatch"
)

func piEntries(r *Runner) sessionwatch.Entries {
	return func(ctx context.Context, since string) ([]string, error) {
		cmd := map[string]any{"type": "get_entries"}
		if since != "" {
			cmd["since"] = since
		}
		resp, err := r.Client().Call(ctx, cmd)
		if err != nil {
			return nil, err
		}
		var d struct{ Entries []struct{ ID string } }
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(d.Entries))
		for _, e := range d.Entries {
			ids = append(ids, e.ID)
		}
		return ids, nil
	}
}

// Against real Pi: its own run, a thinking-level change, a shell command and a
// custom message added while idle raise nothing; a line appended by another
// process does.
func TestOutsideWriteDetectorAgainstRealPi(t *testing.T) {
	e := harness.New(t)
	ext, _ := filepath.Abs("../../testdata/ext/custom.ts")
	sp := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	sp.Args = append(sp.Args, "-e", ext)
	r, err := Start(context.Background(), sp)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()

	w := sessionwatch.New(r.SessionFile(), piEntries(r))
	if err := w.Baseline(); err != nil {
		t.Fatal(err)
	}
	quiet := func(step string) {
		t.Helper()
		time.Sleep(150 * time.Millisecond)
		f, err := w.Poll(context.Background())
		if err != nil {
			t.Fatal(step, err)
		}
		if len(f) != 0 {
			t.Fatalf("%s raised %v", step, f)
		}
	}

	prompt(t, r, "hello")
	quiet("a normal run")
	if _, err := r.Client().Call(context.Background(), map[string]any{"type": "set_thinking_level", "level": "low"}); err != nil {
		t.Fatal(err)
	}
	quiet("a thinking-level change")
	bash(t, r, "echo hi")
	quiet("a shell command")
	if _, err := r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "/sendcustom"}); err != nil {
		t.Fatal(err)
	}
	waitCustom(t, r)
	quiet("a custom message while idle")

	f, err := os.OpenFile(r.SessionFile(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"type":"message","id":"zzzzzzzz","parentId":null,"timestamp":"2026-10-16T00:00:00Z","message":{"role":"user","content":"sneaky"}}` + "\n")
	f.Close()
	got, err := w.Poll(context.Background())
	if err != nil || len(got) != 1 || got[0] != "zzzzzzzz" {
		t.Fatalf("external append: %v %v", got, err)
	}
	prompt(t, r, "after the foreign line") // Pi keeps working; the cursor still resolves
	quiet("a run after a foreign write")
}

// waitCustom waits for the live custom message the test extension sends.
func waitCustom(t *testing.T, r *Runner) {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case rec, ok := <-r.Client().Events():
			if !ok {
				t.Fatal("pi exited")
			}
			if rec.Type == "message_end" && strings.Contains(string(rec.Raw), "spike-live") {
				return
			}
		case <-deadline:
			t.Fatal("custom message never arrived")
		}
	}
}
