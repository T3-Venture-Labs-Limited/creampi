package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

// compactionBackend answers get_session_stats and serves a session file with two compactions.
func compactionBackend(t *testing.T, compactions int) *fakeBackend {
	t.Helper()
	file := filepath.Join(t.TempDir(), "s.jsonl")
	lines := []string{`{"type":"session","id":"a"}`}
	for i := 0; i < compactions; i++ {
		lines = append(lines, `{"type":"compaction","id":"c`+string(rune('0'+i))+`","summary":"s","firstKeptEntryId":"1","tokensBefore":1000}`)
	}
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	be := &fakeBackend{file: file}
	be.respond = func(c map[string]any) (rpc.Response, error) {
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}
	return be
}

func TestCompactionsCountComesFromTheSessionFileOnLoad(t *testing.T) {
	m := newModel(compactionBackend(t, 2))
	run(m, m.loadFacts())
	if m.compactions != 2 {
		t.Fatalf("compactions %d, want 2", m.compactions)
	}
	m.list.Append(chat.NewUser("u", "hi"))
	m.Resize(160, 30)
	if line := modeLineOf(m); !strings.Contains(line, "↻ 2") {
		t.Fatalf("the mode line should show 2 compactions: %q", line)
	}
}

func TestASuccessfulCompactionAddsOneAndAFailedOneDoesNot(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.compactions = 2
	m.Update(ev("compaction_end", `{"type":"compaction_end","result":{"summary":"s","tokensBefore":9000,"estimatedTokensAfter":3000}}`))
	if m.compactions != 3 {
		t.Fatalf("after a success: %d, want 3", m.compactions)
	}
	m.Update(ev("compaction_end", `{"type":"compaction_end","aborted":false,"errorMessage":"model unavailable"}`))
	if m.compactions != 3 {
		t.Fatalf("after a failure: %d, want 3", m.compactions)
	}
	m.Update(ev("compaction_end", `{"type":"compaction_end","aborted":true}`))
	if m.compactions != 3 {
		t.Fatalf("after an abort: %d, want 3", m.compactions)
	}
}

func TestNoCompactionsShowsNothingAndANewSessionResetsTheCount(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.list.Append(chat.NewUser("u", "hi"))
	m.Resize(160, 30)
	if strings.Contains(modeLineOf(m), "↻") {
		t.Fatalf("no compactions, nothing shown: %q", modeLineOf(m))
	}
	m.compactions = 4
	m.afterSessionChange("new session", nil, "")
	if m.compactions != 0 {
		t.Fatalf("a new session starts at 0, got %d", m.compactions)
	}
}

func TestTheTurnTimerIsOnTheModeLineWhileBusyAndGoneWhenTheTurnEnds(t *testing.T) {
	m, now := busyModel()
	m.list.Append(chat.NewUser("u", "hi"))
	m.Resize(160, 30)
	m.Update(userStart(1000, "go"))
	*now = now.Add(65 * time.Second)
	if line := modeLineOf(m); !strings.Contains(line, "1m05s") {
		t.Fatalf("the turn's time should be on the mode line: %q", line)
	}
	m.Update(ev("agent_settled", `{"type":"agent_settled","aborted":false}`))
	if line := modeLineOf(m); strings.Contains(line, "1m05s") {
		t.Fatalf("the timer should leave at once: %q", line)
	}
}

func TestTheTokenRateShowsOnTheModeLine(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.list.Append(chat.NewUser("u", "hi"))
	m.Resize(160, 30)
	m.rate.has, m.rate.tps = true, 48.7
	if line := modeLineOf(m); !strings.Contains(line, "49 tok/s") {
		t.Fatalf("%q", line)
	}
	m.rate.tps = 7.25
	if line := modeLineOf(m); !strings.Contains(line, "7.2 tok/s") && !strings.Contains(line, "7.3 tok/s") {
		t.Fatalf("%q", line)
	}
}
