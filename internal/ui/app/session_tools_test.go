package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

func toolsBackend() *fakeBackend {
	return &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		switch c["type"] {
		case "export_html":
			return rpc.Response{Success: true, Data: json.RawMessage(`{"path":"/work/session.html"}`)}, nil
		case "get_last_assistant_text":
			return rpc.Response{Success: true, Data: json.RawMessage(`{"text":"the final answer"}`)}, nil
		case "get_session_stats":
			return rpc.Response{Success: true, Data: json.RawMessage(`{"sessionFile":"/s/a.jsonl","sessionId":"abc","userMessages":5,"assistantMessages":5,"toolCalls":12,"totalMessages":22,"tokens":{"input":50000,"output":10000,"cacheRead":40000,"cacheWrite":5000,"total":105000},"cost":0.45,"contextUsage":{"tokens":60000,"contextWindow":200000,"percent":30}}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
}

func TestAutoAndManualCompactionShowProgressThenResultRow(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("compaction_start", `{"reason":"threshold"}`))
	if !m.compacting || !strings.Contains(screen(m), "compacting") {
		t.Fatalf("no progress indicator:\n%s", screen(m))
	}
	m.Update(ev("compaction_end", `{"reason":"threshold","result":{"summary":"Done.","tokensBefore":150000,"estimatedTokensAfter":32000},"aborted":false}`))
	out := screen(m)
	if m.compacting || strings.Contains(out, "compacting…") || !strings.Contains(out, "150k → ~32k tokens") {
		t.Fatalf("after compaction:\n%s", out)
	}
	m.Update(ev("compaction_start", `{"reason":"manual"}`))
	m.Update(ev("compaction_end", `{"reason":"manual","aborted":false,"errorMessage":"model unavailable"}`))
	if m.compacting || m.toastKind != "error" || !strings.Contains(m.toast, "model unavailable") {
		t.Fatalf("failure: compacting=%v toast=%q kind=%q", m.compacting, m.toast, m.toastKind)
	}
}

func TestManualCompactFailureToasts(t *testing.T) {
	be := &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "compact" {
			return rpc.Response{}, errors.New("Nothing to compact (session too small)")
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
	m := newModel(be)
	run(m, m.runCompact(""))
	if !strings.Contains(m.toast, "Nothing to compact") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestExportShowsPathAndEnterCopiesIt(t *testing.T) {
	m := newModel(toolsBackend())
	var copied string
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { copied = in; return nil },
	}
	run(m, m.doExport())
	if !strings.Contains(screen(m), "/work/session.html") {
		t.Fatalf("path not shown:\n%s", screen(m))
	}
	pressRun(m, "enter")
	if copied != "/work/session.html" || !strings.Contains(m.toast, "copied") {
		t.Fatalf("copied %q toast %q", copied, m.toast)
	}
}

func TestCopyLastReplyUsesPiNotTheScreen(t *testing.T) {
	m := newModel(toolsBackend())
	var copied string
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { copied = in; return nil },
	}
	run(m, m.copyLast())
	if copied != "the final answer" {
		t.Fatalf("copied %q", copied)
	}
}

func TestSessionInfoShowsFileCountsTokensCostAndContext(t *testing.T) {
	m := newModel(toolsBackend())
	run(m, m.loadInfo())
	out := screen(m)
	for _, want := range []string{"/s/a.jsonl", "abc", "22", "tool calls 12", "105000", "$0.4500", "30% of 200000"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	pressRun(m, "esc")
	if m.dialogs.Len() != 0 {
		t.Fatal("esc should close the info view")
	}
}
