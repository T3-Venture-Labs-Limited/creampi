package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/addons"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/guide"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

const guideMarker = "the user sees creampi's screen"

// guideLive starts real Pi the way creampi does when the skill is on: the folder in the environment, Pi's own skill
// discovery on, and one turn so there is a request to look at.
func guideLive(t *testing.T, on bool) *live {
	t.Helper()
	l := newLive(t, liveOpt{
		skills: true,
		env: func(e *harness.Env) []string {
			if !on {
				return nil
			}
			dir, err := guide.Write(filepath.Join(e.Root, "data"), guide.Facts{Version: "e2e", Addons: addons.Catalog()})
			if err != nil {
				t.Fatal(err)
			}
			return []string{"CREAMPI_SKILL_DIR=" + dir}
		},
	})
	l.pump("the bridge to announce context.sizes", func() bool { return l.m.be.ContextSupport() == ContextReady })
	l.say("hello")
	l.settle()
	return l
}

// A session creampi starts has the short section and the skill's entry; the skill's body is loaded on demand, not sent.
func TestE2ETheCreampiSkillAndPromptSectionAreInASessionCreampiStarts(t *testing.T) {
	l := guideLive(t, true)
	sys := lastRequest(t, l).System
	if !strings.Contains(strings.ToLower(sys), guideMarker) {
		t.Fatalf("the system prompt has no creampi section:\n%s", sys)
	}
	if !strings.Contains(sys, "load the `creampi` skill") {
		t.Error("the section does not name the skill")
	}
	entry := entryOf(sys, "creampi")
	if entry == "" || !strings.Contains(entry, "report a problem with creampi") {
		t.Fatalf("the skill is not offered:\n%s", sys)
	}
	if strings.Contains(sys, "## Reporting a creampi bug") || strings.Contains(sys, "gh issue create") {
		t.Error("the skill's body is sent with every request")
	}
	if n := len(strings.Split(sys[strings.Index(strings.ToLower(sys), guideMarker)-200:], "creampi, a terminal front end")); n != 2 {
		t.Errorf("the section is in the prompt %d times", n-1)
	}
	// the context view counts it among the sections
	cs, err := l.m.be.ContextSizes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range cs.Sections {
		found = found || s.Name == "creampi"
	}
	if !found {
		t.Errorf("the context view lacks the creampi section: %+v", cs.Sections)
	}
}

// Nothing in the session's tools can see where the skill is, the way they cannot see the socket and token.
func TestE2EToolsDoNotSeeTheSkillFolderOrTheBridgeVariables(t *testing.T) {
	l := guideLive(t, true)
	file := filepath.Join(l.e.WorkDir, "env.txt")
	l.say(`CALL bash {"command":"env > ` + file + `; echo done-env"}`)
	l.pump("the env check", func() bool { return strings.Contains(screen(l.m), "✓ $ env") })
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 20 {
		t.Fatalf("fixture: the tool's environment is empty: %q", b)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "CREAMPI_") {
			t.Errorf("a tool sees %s", strings.SplitN(line, "=", 2)[0])
		}
	}
}

// Without the folder (the switch is off, or plain Pi loaded the file by hand) there is neither the section nor the skill.
func TestE2EWithoutTheFolderThereIsNeitherSectionNorSkill(t *testing.T) {
	l := guideLive(t, false)
	sys := lastRequest(t, l).System
	if strings.Contains(strings.ToLower(sys), guideMarker) || entryOf(sys, "creampi") != "" {
		t.Errorf("the guide is in a session that did not get the folder:\n%s", sys)
	}
}

// The section names the skill, so it is only there while the skill is: a session with Pi's skills off gets neither, and
// switching the skill off for the session (the Skills window's o) removes the section from the next request too.
func TestE2ETheSectionGoesWhenTheSkillIsNotLoaded(t *testing.T) {
	t.Run("Pi's skill discovery off", func(t *testing.T) {
		// --no-skills turns off discovery; a skill an extension supplies is still loaded, so both are there, never one
		l := newLive(t, liveOpt{
			env: func(e *harness.Env) []string {
				dir, _ := guide.Write(filepath.Join(e.Root, "data"), guide.Facts{Version: "e2e", Addons: addons.Catalog()})
				return []string{"CREAMPI_SKILL_DIR=" + dir}
			},
		})
		l.pump("the bridge", func() bool { return l.m.be.ContextSupport() == ContextReady })
		l.say("hello")
		l.settle()
		sys := lastRequest(t, l).System
		if has := strings.Contains(strings.ToLower(sys), guideMarker); has != (entryOf(sys, "creampi") != "") {
			t.Errorf("the section and the skill must come and go together (section %v):\n%s", has, sys)
		}
	})
	t.Run("off for this session", func(t *testing.T) {
		l := guideLive(t, true)
		// the skill's file is where creampi wrote it
		skillFile := filepath.Join(l.e.Root, "data", "skills", "e2e", "creampi", "SKILL.md")
		l.pump("the bridge to offer the switches", func() bool { return l.m.be.CanOverride() })
		l.exec(l.m.toggleSkillOff(skillFile, true))
		l.say("after the switch")
		l.settle()
		sys := lastRequest(t, l).System
		if strings.Contains(strings.ToLower(sys), guideMarker) || entryOf(sys, "creampi") != "" {
			t.Errorf("the skill or the section survived the session switch:\n%s", sys)
		}
		l.exec(l.m.toggleSkillOff(skillFile, false))
		l.say("after switching back")
		l.settle()
		if sys := lastRequest(t, l).System; !strings.Contains(strings.ToLower(sys), guideMarker) || entryOf(sys, "creampi") == "" {
			t.Errorf("switching back did not bring both back:\n%s", sys)
		}
	})
}

// The section is one text for the whole session: every request carries it identically.
func TestE2ETheSectionIsTheSameInEveryRequest(t *testing.T) {
	l := guideLive(t, true)
	pick := func(sys string) string {
		i := strings.Index(strings.ToLower(sys), guideMarker)
		if i < 0 {
			return ""
		}
		return sys[max(0, i-60):min(len(sys), i+700)]
	}
	first := pick(lastRequest(t, l).System)
	if first == "" {
		t.Fatal("no section in the first request")
	}
	for i := 0; i < 4; i++ {
		l.say("again")
		l.settle()
		if got := pick(lastRequest(t, l).System); got != first {
			t.Fatalf("request %d: the section changed:\n%s\n->\n%s", i+2, first, got)
		}
	}
	if len(guideSection(lastRequest(t, l).System)) > 700 {
		t.Errorf("the section is longer than about 600 characters")
	}
}

// guideSection is the creampi section's text in a system prompt.
func guideSection(sys string) string {
	i := strings.Index(sys, "This session runs in creampi")
	if i < 0 {
		return ""
	}
	j := strings.Index(sys[i:], "press.")
	if j < 0 {
		return sys[i:]
	}
	return sys[i : i+j+len("press.")]
}

// A session started in creampi and resumed in plain pi: the companion is not loaded there, so nothing of creampi's is in
// the request (Pi sends the prompt it builds there, not the one saved in the history) and the resume works.
func TestE2EASessionResumedInPlainPiCarriesNeitherSectionNorSkill(t *testing.T) {
	l := guideLive(t, true)
	if !strings.Contains(lastRequest(t, l).System, "This session runs in creampi") {
		t.Fatal("fixture: the creampi session has the section")
	}
	before := len(l.e.Fake.Requests())
	cmd := exec.Command(harness.PiPath(t), "-p", "--provider", "fake", "--model", "fake-1", "--session", l.m.openFile(), "continue in plain pi")
	cmd.Dir = l.e.WorkDir
	cmd.Env = l.e.Environ() // no CREAMPI_ variable, no companion
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("plain pi could not resume the session: %v\n%s", err, out)
	}
	reqs := l.e.Fake.Requests()
	if len(reqs) <= before {
		t.Fatal("plain pi sent no request")
	}
	body := string(reqs[len(reqs)-1])
	if strings.Contains(body, "This session runs in creampi") || strings.Contains(body, "<name>creampi</name>") {
		t.Errorf("plain pi sent creampi's section or skill:\n%s", body)
	}
}

// The model reads the skill with its read tool: the file is outside the folder the secrets guard refuses.
func TestE2ETheModelCanReadTheSkillFile(t *testing.T) {
	l := guideLive(t, true)
	file := filepath.Join(l.e.Root, "data", "skills", "e2e", "creampi", "SKILL.md")
	l.say(`CALL read {"path":"` + file + `"}`)
	l.pump("the read to finish", func() bool { return strings.Contains(screen(l.m), "✓ read") })
	if strings.Contains(screen(l.m), "✗ read") {
		t.Errorf("the read failed:\n%s", screen(l.m))
	}
}

// Side questions and session titles are model calls of their own: only the agent's own requests carry the section.
func TestE2ESideQuestionsAndTitlesDoNotCarryTheSection(t *testing.T) {
	l := newLive(t, liveOpt{
		skills: true, titles: true,
		env: func(e *harness.Env) []string {
			dir, _ := guide.Write(filepath.Join(e.Root, "data"), guide.Facts{Version: "e2e", Addons: addons.Catalog()})
			return []string{"CREAMPI_SKILL_DIR=" + dir}
		},
	})
	l.m.SetPiPath(harness.PiPath(t))
	l.m.SetPiEnv(pi.ChildEnv(l.e.Environ()))
	l.pump("the bridge", func() bool { return l.m.be.ContextSupport() == ContextReady })
	l.say("fix the login redirect")
	l.settle()
	l.pump("the model's title", func() bool { return l.m.sessionName != "" })
	l.exec(l.m.openBtw("what is this folder?"))
	l.pump("the side answer", func() bool {
		st := l.m.btw
		return st != nil && len(st.turns) == 1 && (st.turns[0].done || st.turns[0].err != "")
	})
	reqs := l.e.Fake.Requests()
	with := 0
	for _, r := range reqs {
		if strings.Contains(string(r), "This session runs in creampi") {
			with++
		}
	}
	if len(reqs) < 3 || with != 1 {
		t.Errorf("%d requests, %d carry the section: only the agent's own request should", len(reqs), with)
	}
}
