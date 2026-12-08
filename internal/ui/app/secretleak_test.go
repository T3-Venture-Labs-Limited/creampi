package app

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
)

const (
	leakValue = "rw-0123456789abcdef"
	leakKey   = "-----BEGIN KEY-----\nabc\"def\n-----END KEY-----"
)

func leakModel(t *testing.T) *Model {
	t.Helper()
	m := newModel(&fakeBackend{})
	m.Resize(140, 50)
	v := secrets.NewVault(filepath.Join(t.TempDir(), "k.env"))
	if err := v.Put("RAILWAY_TOKEN", leakValue); err != nil {
		t.Fatal(err)
	}
	if err := v.Put("SERVICE_PRIVATE_KEY", leakKey); err != nil {
		t.Fatal(err)
	}
	m.SetSecrets(v, nil)
	return m
}

func jsonStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// everywhere lists every place creampi keeps text the user or a log could see.
func everywhere(m *Model) string {
	var b strings.Builder
	b.WriteString(m.Render())
	b.WriteString("\n" + m.toast)
	b.WriteString("\n" + m.ed.Value())
	for _, raw := range m.histRaw {
		b.Write(raw)
	}
	for _, it := range m.ntf.list {
		b.WriteString("\n" + it.text)
	}
	return b.String()
}

func TestASecretNeverReachesTheScreenToastsNoticesOrHistory(t *testing.T) {
	m := leakModel(t)
	conversation(m, 2)
	// a tool's streamed partial output, then its end, with the plain and the multi-line value
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"env"}}`))
	m.Update(ev("tool_execution_update", `{"toolCallId":"c","toolName":"bash","partialResult":{"content":[{"type":"text","text":`+jsonStr("RAILWAY_TOKEN="+leakValue+"\nSERVICE_PRIVATE_KEY="+leakKey)+`}]}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":`+jsonStr("RAILWAY_TOKEN="+leakValue+"\n"+leakKey)+`}]},"isError":false}`))
	// a notice and a toast from an extension or an error
	m.Update(NoticeMsg{Level: "warning", Text: "failed with " + leakValue})
	m.showToast("could not use " + leakValue)
	// a user's !command in the session file, loaded again
	hist := `{"role":"bashExecution","command":"printenv RAILWAY_TOKEN","output":` + jsonStr(leakValue+"\n"+leakKey) + `,"exitCode":0}`
	m.Update(historyMsg{msgs: []json.RawMessage{json.RawMessage(hist)}})
	// a !command just run
	m.Update(bashDoneMsg{cmd: "printenv RAILWAY_TOKEN # " + leakValue, res: rpc.BashResult{Output: leakValue + "\n", ExitCode: 0}})
	// a crash whose stderr echoes the environment
	m.Update(CrashMsg{Err: errors.New("exit status 1"), Stderr: []string{"RAILWAY_TOKEN=" + leakValue, "key " + leakKey}})

	all := everywhere(m)
	for _, secret := range []string{leakValue, "BEGIN KEY-----\nabc", "abc\"def", "abc\\\"def"} {
		if strings.Contains(all, secret) {
			t.Fatalf("%q is somewhere the user or a log could see it:\n%.2000s", secret, all)
		}
	}
	if !strings.Contains(all, "‹RAILWAY_TOKEN›") {
		t.Errorf("nothing shows the placeholder:\n%.1500s", all)
	}
}

func TestAnUnrelatedWordIsNotHidden(t *testing.T) {
	m := leakModel(t)
	if err := m.sec.vault.Put("NODE_ENV", "production"); err != nil {
		t.Fatal(err)
	}
	m.showToast("running in production")
	if !strings.Contains(m.toast, "production") {
		t.Errorf("%q", m.toast)
	}
}
