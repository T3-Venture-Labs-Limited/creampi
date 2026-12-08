package app

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/debuglog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

const (
	ctxMarkerFile  = "CTX-MARKER-IN-AGENTS-MD"
	ctxMarkerSkill = "CTX-MARKER-IN-THE-SKILL"
	ctxMarkerTool  = "CTX-MARKER-IN-A-TOOL-DESCRIPTION"
)

// ctxLive starts real Pi with an AGENTS.md, a skill and an extension that adds text to the prompt and a tool,
// and runs one turn so there is a request to measure.
func ctxLive(t *testing.T) (l *live, agentsPath string) {
	t.Helper()
	agents := "# Rules\n\n" + ctxMarkerFile + "\nAlways be brief.\n" + strings.Repeat("rule line\n", 40)
	var skillPath string
	l = newLive(t, liveOpt{
		exts: []string{"prompt-add.ts"},
		setup: func(e *harness.Env) []string {
			agentsPath = filepath.Join(e.WorkDir, "AGENTS.md")
			skillPath = filepath.Join(e.Root, "skills", "demo-skill", "SKILL.md")
			for p, c := range map[string]string{
				agentsPath: agents,
				skillPath:  "---\nname: demo-skill\ndescription: A demo skill. " + ctxMarkerSkill + "\n---\n\nBody that is never advertised.\n",
			} {
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			return []string{"--skill", skillPath}
		},
	})
	l.pump("the bridge to announce context.sizes", func() bool { return l.m.be.ContextSupport() == ContextReady })
	l.say("hello")
	l.settle()
	return l, agentsPath
}

// What the companion reports about a request is the real request's own sizes, names and paths only: the
// system prompt as sent (with what another extension added), each context file, each skill and each tool's
// declaration. Real Pi, fake model.
func TestE2EContextSizesAreTheRealRequestsSizesAndCarryNoText(t *testing.T) {
	l, agentsPath := ctxLive(t)
	agents, _ := os.ReadFile(agentsPath)
	req := lastRequest(t, l)
	cs, err := l.m.be.ContextSizes(context.Background())
	if err != nil || !cs.Seen {
		t.Fatalf("after a turn: %+v %v", cs, err)
	}
	if cs.Shape != "chat-messages" {
		t.Errorf("the request format is %q", cs.Shape)
	}

	// the system prompt as sent, including the 2,000 characters another extension added
	if want := utf8.RuneCountInString(req.System); cs.System != want {
		t.Errorf("system prompt: reported %d characters, the request carried %d", cs.System, want)
	}
	if !strings.Contains(req.System, strings.Repeat("A", 2000)) || cs.System < 2000 {
		t.Errorf("what the other extension added is not in the sent prompt or not counted (%d)", cs.System)
	}

	// the context file by its path, with its size
	var gotFile *Sized
	for i, f := range cs.Files {
		if f.Name == agentsPath {
			gotFile = &cs.Files[i]
		}
	}
	if gotFile == nil || gotFile.Chars != utf8.RuneCount(agents) {
		t.Errorf("AGENTS.md: %+v (all %+v), want %d characters", gotFile, cs.Files, utf8.RuneCount(agents))
	}

	// the skill's entry
	var gotSkill *Sized
	for i, s := range cs.Skills {
		if s.Name == "demo-skill" {
			gotSkill = &cs.Skills[i]
		}
	}
	if gotSkill == nil || gotSkill.Chars <= 98 {
		t.Errorf("demo-skill: %+v (all %+v)", gotSkill, cs.Skills)
	}
	if gotSkill != nil { // the estimate must not be far from what the prompt holds for it
		entry := entryOf(req.System, "demo-skill")
		if entry == "" || gotSkill.Chars < utf8.RuneCountInString(entry)-8 || gotSkill.Chars > utf8.RuneCountInString(entry)+8 {
			t.Errorf("the skill's entry in the sent prompt is %d characters, the estimate is %d:\n%s", utf8.RuneCountInString(entry), gotSkill.Chars, entry)
		}
	}

	// each tool's declaration, by the size of what was sent
	if cs.Tools == nil || len(cs.Tools) == 0 {
		t.Fatalf("no tools reported: %+v", cs)
	}
	sent := toolDeclSizes(t, l)
	if len(sent) != len(cs.Tools) {
		t.Errorf("reported %d tools, the request had %d", len(cs.Tools), len(sent))
	}
	for _, tl := range cs.Tools {
		if want, ok := sent[tl.Name]; !ok || tl.Chars != want {
			t.Errorf("tool %s: reported %d characters, the request carried %d (present %v)", tl.Name, tl.Chars, want, ok)
		}
	}

	// and the answer itself holds no text from any of it
	raw, err := l.srv.Call(context.Background(), "context.sizes", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{ctxMarkerFile, ctxMarkerSkill, ctxMarkerTool, "Always be brief", "rule line", "Body that is never advertised", "AAAAAAAAAA", "Read the contents of a file"} {
		if strings.Contains(string(raw), text) {
			t.Errorf("the answer contains text from the prompt: %q\n%s", text, raw)
		}
	}
	if !json.Valid(raw) {
		t.Error("not JSON")
	}
	// the marker tool is a real tool of this request, so its absence from the answer above means something
	if !strings.Contains(string(lastBody(t, l)), ctxMarkerTool) {
		t.Fatal("fixture: the marker tool was not in the request")
	}
	found := false
	for _, tl := range cs.Tools {
		found = found || tl.Name == "ctx_marker_tool"
	}
	if !found {
		t.Errorf("the extension's tool is missing from %+v", cs.Tools)
	}
}

// Opening and closing /context against a real session leaves no text from the prompt, a context file or a
// tool's declaration in creampi's debug log or state folder, and the window shows the names and sizes.
func TestE2EContextWindowKeepsNoPromptTextAnywhere(t *testing.T) {
	l, _ := ctxLive(t)
	log, err := debuglog.Open(filepath.Join(l.e.Root, "creampi-state", "debug.log"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	l.m.DebugLog = log
	l.exec(l.m.openContext())
	var out string
	l.pump("the window to show the tools", func() bool {
		out = ansi.Strip(screen(l.m))
		return strings.Contains(out, "Tools · ")
	})
	for _, want := range []string{"AGENTS.md", "demo-skill", "ctx_marker_tool", "System prompt", "Tool declarations"} {
		if !strings.Contains(out, want) {
			t.Errorf("the window lacks %q:\n%s", want, out)
		}
	}
	for _, text := range []string{ctxMarkerFile, ctxMarkerSkill, ctxMarkerTool, "Always be brief", "AAAAAAAAAA"} {
		if strings.Contains(out, text) {
			t.Errorf("the window shows prompt text %q", text)
		}
	}
	l.press("esc")
	if l.m.picker == "context" {
		t.Fatal("esc should close the window")
	}
	_ = filepath.WalkDir(l.e.Root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.Contains(p, "creampi-state") {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, text := range []string{ctxMarkerFile, ctxMarkerSkill, ctxMarkerTool, "Always be brief", "AAAAAAAAAA"} {
			if strings.Contains(string(b), text) {
				t.Errorf("%s holds prompt text %q", p, text)
			}
		}
		return nil
	})
}

// lastBody is the last request body the model got, as sent.
func lastBody(t *testing.T, l *live) []byte {
	t.Helper()
	reqs := l.e.Fake.Requests()
	if len(reqs) == 0 {
		t.Fatal("no model request recorded")
	}
	return reqs[len(reqs)-1]
}

// entryOf is the <skill> element of the named skill in a system prompt.
func entryOf(system, name string) string {
	i := strings.Index(system, "<name>"+name+"</name>")
	if i < 0 {
		return ""
	}
	start := strings.LastIndex(system[:i], "  <skill>")
	end := strings.Index(system[i:], "</skill>")
	if start < 0 || end < 0 {
		return ""
	}
	return system[start : i+end+len("</skill>\n")]
}

// toolDeclSizes is the size of each tool's declaration in the last request, as sent.
func toolDeclSizes(t *testing.T, l *live) map[string]int {
	t.Helper()
	reqs := l.e.Fake.Requests()
	var body struct {
		Tools []json.RawMessage `json:"tools"`
	}
	if err := json.Unmarshal(reqs[len(reqs)-1], &body); err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, raw := range body.Tools {
		var named struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		}
		_ = json.Unmarshal(raw, &named)
		out[named.Function.Name] = utf8.RuneCountInString(string(raw))
	}
	return out
}

// Before the first request there is nothing to read, and the companion says so rather than guessing.
func TestE2EContextSizesBeforeTheFirstRequestSaySoAndTheWindowSaysWhatToDo(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.pump("the bridge to announce context.sizes", func() bool { return l.m.be.ContextSupport() == ContextReady })
	cs, err := l.m.be.ContextSizes(context.Background())
	if err != nil || cs.Seen || cs.Tools != nil || cs.System != 0 {
		t.Fatalf("before a turn: %+v %v", cs, err)
	}
	l.exec(l.m.openContext())
	var out string
	l.pump("the window to say when sizes come", func() bool {
		out = ansi.Strip(screen(l.m))
		return strings.Contains(out, "measured from the first request")
	})
}
