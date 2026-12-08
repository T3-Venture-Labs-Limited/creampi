package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// What the Skills tab does beyond switching one skill in the running profile: show and switch a skill in the user's
// other Pi profiles, copy it, change a group of them at once, and say where it is updated from.

// ---- the other profiles ----

// profState is another Pi profile as the Skills tab knows it: its settings (nil when they cannot be read) and the
// skills it would load.
type profState struct {
	ref ProfileRef
	set *settings.Set
	inv skills.Inventory
	err string // why the profile's settings cannot be used, or ""
}

// readProfiles reads the other profiles' user settings and skills. It only reads files: it never runs a launcher.
func readProfiles(refs []ProfileRef, cwd, home string) []profState {
	var out []profState
	for _, ref := range refs {
		ps := profState{ref: ref}
		set := settings.Load(ref.AgentDir, cwd)
		if err := set.ParseError(settings.User); err != nil {
			ps.err = "unreadable: " + shortErr(err)
		} else {
			ps.set = set
			ps.inv = skills.Discover(skills.Options{Home: home, Cwd: cwd, Set: set})
		}
		out = append(out, ps)
	}
	return out
}

func shortErr(err error) string {
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > 60 {
		s = s[:59] + "…"
	}
	return s
}

// skillIn is the skill as the profile finds it, by its file; false when that profile does not find it.
func (ps profState) skillIn(s skills.Skill) (skills.Skill, bool) {
	want := canonDir(s.File)
	for _, o := range ps.inv.Skills {
		if canonDir(o.File) == want {
			return o, true
		}
	}
	return skills.Skill{}, false
}

// state is "on", "off", "not found there" or "unreadable" for the skill in this profile.
func (ps profState) state(s skills.Skill) string {
	if ps.err != "" {
		return "unreadable"
	}
	o, ok := ps.skillIn(s)
	switch {
	case !ok:
		return "not found there"
	case o.Effective():
		return "on"
	}
	return "off"
}

// profileName is the running profile's name as the tab shows it.
func (m *Model) profileName() string {
	if m.profile == "" {
		return "default"
	}
	return m.profile
}

// profilesLine is the details line that lists the skill in each profile: the running one first.
func (m *Model) profilesLine(s skills.Skill) string {
	if len(m.otherProfiles()) == 0 {
		return ""
	}
	here := "off"
	if s.Effective() {
		here = "on"
	}
	parts := []string{m.profileName() + " " + here}
	for _, ps := range m.set.profs {
		parts = append(parts, ps.ref.Name+" "+ps.state(s))
	}
	return "profiles: " + strings.Join(parts, " · ")
}

// skillOtherProfile is P: turn the highlighted skill on or off in another profile.
func (m *Model) skillOtherProfile(s skills.Skill) tea.Cmd {
	if len(m.set.profs) == 0 {
		return m.showToast("there is no other Pi profile to change")
	}
	var opts []string
	byOpt := map[string]profState{}
	for _, ps := range m.set.profs {
		o := ps.ref.Name + " · " + ps.state(s)
		opts = append(opts, o)
		byOpt[o] = ps
	}
	pick := func(choice string) tea.Cmd { return m.skillInProfile(s, byOpt[choice]) }
	if len(opts) == 1 {
		return pick(opts[0])
	}
	m.chooseEnum("Skill "+s.Name+": which profile?", "", opts, pick)
	return nil
}

// skillInProfile turns the skill on or off in that profile's user settings: the same planner and the same safe
// writer as for the running profile, a prompt that names the file, and no change to any other file.
func (m *Model) skillInProfile(s skills.Skill, ps profState) tea.Cmd {
	if ps.err != "" {
		return m.showToast(ps.ref.Name + ": its settings.json cannot be read, so creampi offers no change there")
	}
	o, ok := ps.skillIn(s)
	if !ok {
		return m.showToast(s.Name + " is not found in profile " + ps.ref.Name + ": copy it there first (C)")
	}
	want := skills.Off
	if !o.Effective() {
		want = skills.On
	}
	opts := skills.Options{Home: m.homeDir(), Cwd: m.cwd, Set: ps.set}
	edits, err := skills.Plan(ps.set, opts, o, settings.User, want)
	if err != nil {
		return m.showToast("skill: " + err.Error())
	}
	if len(edits) == 0 {
		return m.showToast("nothing to change in profile " + ps.ref.Name)
	}
	word := map[skills.Want]string{skills.On: "on", skills.Off: "off"}[want]
	return m.confirmEdits(saveJob{
		edits: edits, set: ps.set, how: settings.ApplyNext,
		label: "skill " + s.Name + " " + word + " in profile " + ps.ref.Name,
		note:  "This changes the profile " + ps.ref.Name + ", not the one running. A profile running elsewhere uses the change after its next reload.",
		after: func() tea.Cmd { return m.loadSkills() },
	})
}

// ---- copying a skill ----

type copyTarget struct {
	label string // shown in the list
	dir   string // the folder the skill's folder is copied into
	repo  bool   // the copy becomes part of a repository
}

// copyTargets are where a skill can be copied to, other than where it already is.
func (m *Model) copyTargets() []copyTarget {
	var out []copyTarget
	for _, ps := range m.set.profs {
		out = append(out, copyTarget{label: "profile " + ps.ref.Name, dir: filepath.Join(ps.ref.AgentDir, "skills")})
	}
	if m.cwd != "" {
		out = append(out, copyTarget{label: "this project", dir: filepath.Join(m.cwd, ".pi", "skills"), repo: true})
	}
	out = append(out, copyTarget{label: "the folder all profiles share (~/.agents/skills)", dir: filepath.Join(m.homeDir(), ".agents", "skills")})
	return out
}

// skillFolder is the folder a skill lives in, when it is a folder with a SKILL.md.
func skillFolder(s skills.Skill) (string, bool) {
	if filepath.Base(s.File) != "SKILL.md" {
		return "", false
	}
	return filepath.Dir(s.File), true
}

// askCopySkill is C: choose where to copy the highlighted skill.
func (m *Model) askCopySkill(s skills.Skill) tea.Cmd {
	src, ok := skillFolder(s)
	if !ok {
		return m.showToast(s.Name + " is a single file, not a folder with a SKILL.md: copy it by hand")
	}
	var opts []string
	byOpt := map[string]copyTarget{}
	for _, t := range m.copyTargets() {
		if sameDir(filepath.Join(t.dir, filepath.Base(src)), src) {
			continue // that is where it already is
		}
		opts = append(opts, t.label)
		byOpt[t.label] = t
	}
	if len(opts) == 0 {
		return m.showToast("there is nowhere else to copy " + s.Name + " to")
	}
	m.chooseEnum("Copy "+s.Name+" to…", "", opts, func(choice string) tea.Cmd {
		return m.confirmCopy(s, src, byOpt[choice])
	})
	return nil
}

// confirmCopy shows the source and the destination, and what the copy will not do, before copying.
func (m *Model) confirmCopy(s skills.Skill, src string, t copyTarget) tea.Cmd {
	dst := filepath.Join(t.dir, filepath.Base(src))
	if _, err := os.Lstat(dst); err == nil {
		return m.showToast("nothing copied: " + shortenPath(dst, m.homeDir()) + " already has a skill of that name")
	}
	lines := []string{
		"from  " + shortenPath(src, m.homeDir()),
		"to    " + shortenPath(dst, m.homeDir()),
		"",
		"The source is not changed. A link inside the skill that leads outside its folder is not copied.",
	}
	if t.repo {
		lines = append(lines, "", "A copy into the project becomes part of the repository: it will show as a new folder in git.")
	}
	m.skillCopy = &skillCopy{src: src, dst: dst, name: s.Name}
	m.picker = "skillcopy"
	m.OpenDialog(dialog.Frame{Title: "Copy " + s.Name + "?", Items: []dialog.Item{{Label: "Cancel"}, {Label: "Copy"}}, Preview: lines, Help: "enter choose · esc cancel"})
	return nil
}

type skillCopy struct{ src, dst, name string }

// copyChosen is Enter on the copy question.
func (m *Model) copyChosen() tea.Cmd {
	top := m.dialogs.Top()
	job := m.skillCopy
	if top == nil || job == nil {
		return nil
	}
	cur := top.Cursor
	m.picker = m.settingsPicker()
	m.closeDialog()
	m.skillCopy = nil
	if cur != 1 {
		return nil
	}
	res, err := skills.CopyDir(job.src, job.dst)
	switch {
	case errors.Is(err, skills.ErrExists):
		return m.showToast("nothing copied: the destination already has a skill of that name")
	case err != nil:
		return m.showToast("copy failed: " + err.Error())
	}
	msg := fmt.Sprintf("copied %s (%d files) to %s", job.name, res.Files, shortenPath(job.dst, m.homeDir()))
	if n := len(res.Skipped); n > 0 {
		msg += fmt.Sprintf("; %d link%s that led outside the folder %s not copied", n, map[bool]string{true: "", false: "s"}[n == 1], map[bool]string{true: "was", false: "were"}[n == 1])
	}
	return tea.Batch(m.showToast(msg), m.loadSkills())
}

// ---- groups ----

// skillItem is the dialog row of a skill, shared by the tab and by the filter that `A` reads.
func (m *Model) skillItem(s skills.Skill) dialog.Item {
	label := m.skillMark(s) + " " + s.Name
	if !s.ModelInvocable {
		label += " (command only)"
	}
	return dialog.Item{Label: label, Hint: m.skillHint(s)}
}

// shownSkills are the skills the tab's search filter shows, in order; every skill when no filter is typed.
func (m *Model) shownSkills() []skills.Skill {
	q := strings.ToLower(strings.TrimSpace(m.settingsSearch()))
	var out []skills.Skill
	for _, s := range m.set.skillRows {
		if matches(m.skillItem(s), q) {
			out = append(out, s)
		}
	}
	return out
}

// skillGroup is the highlighted skill's group: the skills that share its heading in the list.
func (m *Model) skillGroup(s skills.Skill) []skills.Skill {
	var out []skills.Skill
	for _, o := range m.set.skillRows {
		if o.Origin.Label() == s.Origin.Label() {
			out = append(out, o)
		}
	}
	return out
}

type groupPlanMsg struct {
	edits   []settings.Edit
	n       int
	want    skills.Want
	layer   settings.Layer
	what    string
	err     error
	nothing bool
}

// changeSkills turns every skill of list on or off at one scope, together: one save, one prompt that says how many
// skills will change. The planning (which discovers the skills again for each one, to be sure nothing else
// changes) runs off the UI loop.
func (m *Model) changeSkills(list []skills.Skill, want skills.Want, layer settings.Layer, what string) tea.Cmd {
	if layer == settings.Project && !m.set.set.ProjectTrusted() {
		return m.showToast("project scope needs a trusted project: open plain `pi` there and trust it")
	}
	var todo []skills.Skill
	for _, s := range list {
		if (want == skills.On) != s.Effective() {
			todo = append(todo, s)
		}
	}
	if len(todo) == 0 {
		return m.showToast("nothing to change: every one of them is already " + map[skills.Want]string{skills.On: "on", skills.Off: "off"}[want])
	}
	set, opts := m.set.set, skills.Options{Home: m.homeDir(), Cwd: m.cwd, Set: m.set.set}
	return func() tea.Msg {
		msg := groupPlanMsg{n: len(todo), want: want, layer: layer, what: what}
		var edits []settings.Edit
		cur := set
		for _, s := range todo {
			o := opts
			o.Set = cur
			e, err := skills.Plan(cur, o, s, layer, want)
			if err != nil {
				msg.err = fmt.Errorf("%s: %w", s.Name, err)
				return msg
			}
			edits = mergeEdits(edits, e)
			if cur, err = set.Simulate(edits); err != nil {
				msg.err = err
				return msg
			}
		}
		msg.edits = edits
		return msg
	}
}

// mergeEdits adds edits to a list, keeping only the last edit of each key: a later skill's plan is made against the
// result of the earlier ones, so its value for a key replaces theirs.
func mergeEdits(have, add []settings.Edit) []settings.Edit {
	for _, a := range add {
		replaced := false
		for i, h := range have {
			if h.Layer == a.Layer && h.File == a.File && h.Key == a.Key {
				have[i], replaced = a, true
			}
		}
		if !replaced {
			have = append(have, a)
		}
	}
	return have
}

// groupPlanned shows the prompt, which says how many skills will change.
func (m *Model) groupPlanned(msg groupPlanMsg) tea.Cmd {
	if !m.set.open {
		return nil
	}
	if msg.err != nil {
		return m.showToast("skills: " + msg.err.Error())
	}
	if len(msg.edits) == 0 {
		return m.showToast("nothing to change at " + string(msg.layer) + " scope")
	}
	word := map[skills.Want]string{skills.On: "on", skills.Off: "off"}[msg.want]
	plural := "s"
	if msg.n == 1 {
		plural = ""
	}
	return m.confirmEdits(saveJob{
		edits: msg.edits, how: settings.ApplyReload,
		label: fmt.Sprintf("%d skill%s %s (%s)", msg.n, plural, word, msg.layer),
		note:  fmt.Sprintf("%d skill%s will be turned %s for the %s: %s.", msg.n, plural, word, scopeName(msg.layer), msg.what),
		after: func() tea.Cmd { return m.loadSkills() },
	})
}

func scopeName(l settings.Layer) string {
	if l == settings.Project {
		return "project"
	}
	return "user"
}

// skillsGroupKey is `m` (the highlighted skill's group) and `M` (every skill the typed filter shows). The plan said
// `a` and `A`, but `a` applies pending changes in every Settings window, and after a save the footer tells the user to
// press it: it cannot also mean "change a group".
func (m *Model) skillsGroupKey(k string, s skills.Skill) tea.Cmd {
	want := skills.Off
	if !s.Effective() {
		want = skills.On
	}
	if k == "m" {
		return m.changeSkills(m.skillGroup(s), want, m.scopeLayer(), "every skill listed under "+s.Origin.Label())
	}
	if strings.TrimSpace(m.settingsSearch()) == "" {
		return m.showToast("type a search first (/), then press M: it changes every skill the search shows")
	}
	shown := m.shownSkills()
	if len(shown) == 0 {
		return m.showToast("the search shows no skills")
	}
	return m.changeSkills(shown, want, m.scopeLayer(), "every skill the search \""+strings.TrimSpace(m.settingsSearch())+"\" shows")
}

// ---- where a skill is updated from ----

type skillSource struct {
	kind string // "package", "git" or "none"
	text string // what the details say
	pkg  packages.Pkg
	root string // the git checkout
}

// skillSourceOf says where a skill is updated from: its package, a git checkout it sits in, or nowhere.
func (m *Model) skillSourceOf(s skills.Skill) skillSource {
	if s.Origin.Kind == "package" {
		if len(m.pkg.list) == 0 {
			m.reloadPackages()
		}
		for _, p := range m.pkg.list {
			if p.Identity != s.Origin.Package {
				continue
			}
			text := "package " + shortID(p.Identity)
			if p.Version != "" {
				text += " " + p.Version
			}
			if st, ok := m.upd.res[p.Identity]; ok && st.Newer && st.Latest != "" {
				text = "package " + shortID(p.Identity) + " " + orDefault(p.Version, "installed") + " → " + st.Latest
			}
			return skillSource{kind: "package", text: text, pkg: p}
		}
		return skillSource{kind: "package", text: "package " + shortID(s.Origin.Package) + " (not in the installed list)"}
	}
	if root := m.skillCheckout(s); root != "" {
		return skillSource{kind: "git", text: "git checkout " + shortenPath(root, m.homeDir()), root: root}
	}
	return skillSource{kind: "none", text: "not tracked: nothing updates it"}
}

// skillCheckout is the git checkout a skill sits in, found by walking up from its folder to the folder skills are
// scanned in (not above it: a repository around the whole skills folder, a dotfiles repository say, does not
// make each skill a checkout of its own).
func (m *Model) skillCheckout(s skills.Skill) string {
	dir := filepath.Dir(s.File)
	stop := ""
	switch s.Origin.Kind {
	case "user", "project", "agents-user", "agents-ancestor":
		stop = filepath.Join(s.Origin.Base, "skills")
	}
	for i := 0; i < 8; i++ {
		if stop != "" && sameDir(dir, stop) {
			return ""
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir || sameDir(dir, m.homeDir()) || (stop == "" && i >= 1) { // a skill listed in settings: its own folder and its parent only
			return ""
		}
		dir = parent
	}
	return ""
}

// skillUpdate is U: update the skill's package, or its git checkout after a confirmation.
func (m *Model) skillUpdate(s skills.Skill) tea.Cmd {
	src := m.skillSourceOf(s)
	switch src.kind {
	case "package":
		if src.pkg.Source == "" {
			return m.showToast(s.Name + ": its package is not in the installed list, so there is nothing to update")
		}
		return m.runPkg(packages.Op{Verb: "update", Source: src.pkg.Source})
	case "git":
		op := packages.Op{Verb: "git", Prog: "git", Raw: []string{"-C", src.root, "pull", "--ff-only"}}
		m.skillGit = &skillGit{op: op, root: src.root, name: s.Name}
		m.picker = "skillgit"
		m.OpenDialog(dialog.Frame{Title: "Update " + s.Name + "?", Items: []dialog.Item{{Label: "Cancel"}, {Label: "Update"}}, Help: "enter choose · esc cancel", Preview: []string{
			"This runs:  " + op.Label(),
			"",
			"It brings the checkout up to date without rewriting local changes: if the checkout has diverged, git stops and says so.",
			"Nothing can ask for a password: a server that wants one makes the command fail with a message.",
		}})
		return nil
	}
	return m.showToast(s.Name + " is not tracked: it has no update source")
}

type skillGit struct {
	op   packages.Op
	root string
	name string
}

// gitChosen is Enter on the checkout question.
func (m *Model) gitChosen() tea.Cmd {
	top := m.dialogs.Top()
	job := m.skillGit
	if top == nil || job == nil {
		return nil
	}
	cur := top.Cursor
	m.picker = m.settingsPicker()
	m.closeDialog()
	m.skillGit = nil
	if cur != 1 {
		return nil
	}
	return m.runPkg(job.op)
}

// gitEnv is the environment of a git command that cannot ask anything: no prompt on the terminal, no askpass program,
// and ssh in batch mode so a key that needs a passphrase fails instead of waiting.
func gitEnv(env []string) []string {
	out := envWithoutBridge(env)
	return append(out, "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=true", "SSH_ASKPASS=true", "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
}

func gitBin() (string, error) {
	bin, err := exec.LookPath("git")
	if err != nil {
		return "", errors.New("git was not found on PATH")
	}
	return bin, nil
}

// skillsSortedByName is for tests that want a stable order.
func skillsSortedByName(l []skills.Skill) []skills.Skill {
	out := append([]skills.Skill(nil), l...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
