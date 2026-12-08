package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A probe extension reads the registry another extension (the tracing plugin) would read.
const registryProbe = `import { Type } from "typebox";
export default function (pi: any) {
	pi.registerTool({
		name: "probe_registry", label: "probe", description: "read the input actor registry",
		parameters: Type.Object({}),
		async execute() {
			const r = (globalThis as any)[Symbol.for("pi.input.actor")];
			const typed = r?.typed instanceof Map ? [...r.typed.keys()] : [];
			return { content: [{ type: "text", text: "REGISTRY client=" + (r?.client ?? "none") + " typed=" + typed.join(",") }], details: {} };
		},
	});
}
`

func TestATypedPromptIsMarkedInThePiProcess(t *testing.T) {
	dir := t.TempDir()
	probe := filepath.Join(dir, "probe.ts")
	if err := os.WriteFile(probe, []byte(registryProbe), 0o600); err != nil {
		t.Fatal(err)
	}
	g := start(t, true, "-e", probe)
	h, err := g.srv.WaitHello(ctxT(t, 30*time.Second), 0)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Has("input.typed") {
		t.Fatal("the extension does not offer input.typed")
	}
	sum := sha256.Sum256([]byte("fix the build"))
	want := hex.EncodeToString(sum[:])
	if _, err := g.srv.Call(ctxT(t, 10*time.Second), "input.typed", map[string]any{"sha256": want}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.srv.Call(ctxT(t, 10*time.Second), "input.typed", map[string]any{"sha256": "not a hash"}); err != nil {
		t.Fatal(err)
	}
	before := len(g.e.Fake.Requests())
	prompt(t, g, `CALL probe_registry {}`)
	reqs := requests(g, before)
	if !strings.Contains(reqs, "REGISTRY client=creampi typed="+want) {
		t.Fatalf("%.600s", reqs)
	}
	if strings.Contains(reqs, "not a hash") || strings.Contains(reqs, "fix the build") {
		t.Fatal("only valid hashes are kept, never text")
	}
}
