package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// Extension (package) updates, told without opening Settings. Pi shows a "Package Updates
// Available" notice in its own terminal UI, which is not running under creampi, so creampi asks
// the registry itself: at start, then every updateEvery while it runs (the registry is asked at
// most once per six hours, see packages.DefaultTTL; the rest are answered from the cache).
// The mode line carries "↑ N" while updates exist, a notice says so once, and /update runs
// "update all".

const updateEvery = 30 * time.Minute

type updateTickMsg struct{}

// piVersionMsg is the answer of one look at Pi's own version.
type piVersionMsg struct {
	installed, latest string
	err               error
}

// piCheck reads the installed Pi's version and the newest one. It is a field so tests never reach the
// network or run a real pi.
func (m *Model) piCheck() (installed, latest string, err error) {
	if m.piVersionCheck != nil {
		return m.piVersionCheck()
	}
	bin := m.piPath
	if bin == "" {
		return "", "", packages.ErrPiVersion
	}
	ctx := context.Background()
	if installed, err = packages.InstalledPi(ctx, bin, nil); err != nil {
		return "", "", err
	}
	latest, err = packages.LatestPi(ctx, packages.LatestPiURL)
	return installed, latest, err
}

// checkPiVersion asks, off the UI loop, whether a newer Pi exists. Pi's own offline switch
// (PI_OFFLINE, which Pi honours for its notice too) turns it off.
func (m *Model) checkPiVersion() tea.Cmd {
	if m.piVersionCheck == nil && (packages.OfflineEnv(os.Getenv) || m.piPath == "") {
		return nil
	}
	return func() tea.Msg {
		in, lat, err := m.piCheck()
		return piVersionMsg{installed: in, latest: lat, err: err}
	}
}

// piVersionDone records what was found and says so once per version.
func (m *Model) piVersionDone(msg piVersionMsg) tea.Cmd {
	if msg.err != nil || !packages.Newer(msg.latest, msg.installed) {
		m.piNewer, m.piHave = "", msg.installed
		return nil
	}
	m.piNewer, m.piHave = msg.latest, msg.installed
	if m.piAnnounced == msg.latest {
		return nil
	}
	m.piAnnounced = msg.latest
	return m.announceOnce("info", fmt.Sprintf("Pi %s is available (this is %s). /update pi updates it (it asks first and starts Pi again on this session). Changelog: https://pi.dev/changelog", msg.latest, msg.installed))
}

// piSegmentText is "↑ pi 1.4.0" while a newer Pi exists, else "".
func (m *Model) piSegmentText() string {
	if m.piNewer == "" {
		return ""
	}
	return "↑ pi " + m.piNewer
}

// autoUpdateCheck starts a check on its own. It needs Pi's settings to know the packages, which
// are read here when Settings has not been opened yet.
func (m *Model) autoUpdateCheck() tea.Cmd {
	if m.ownExts != nil { // creampi's own set and Pi change with creampi: a newer one of either is not news here
		return nil
	}
	if m.agentDir == "" || m.be == nil {
		return nil
	}
	if m.set.set == nil {
		m.set.set = settings.Load(m.agentDir, m.cwd)
	}
	var tick tea.Cmd
	if m.after != nil {
		tick = m.after(updateEvery, func() tea.Msg { return updateTickMsg{} })
	}
	if m.upd.running {
		return tick
	}
	return tea.Batch(m.checkUpdates(false), m.checkPiVersion(), tick)
}

// ownUpdateText answers /update when Pi and the extensions are creampi's own.
const ownUpdateText = "Pi and the extensions come with creampi, tested together: updating creampi updates them"

// updateNoticeSent keeps the notice to one per count: a recheck that finds the same number says
// nothing again.
func (m *Model) announceUpdates() tea.Cmd {
	n := m.updatesAvailable()
	if n == 0 || n == m.updAnnounced {
		return nil
	}
	m.updAnnounced = n
	return m.announceOnce("info", fmt.Sprintf("%d extension update%s available: /update installs %s, then /reload loads them.", n, plural(n), map[bool]string{true: "it", false: "them"}[n == 1]))
}

// updateSegmentText is "↑ 3" when packages can be updated, else "".
func (m *Model) updateSegmentText() string {
	if n := m.updatesAvailable(); n > 0 {
		return fmt.Sprintf("↑ %d", n)
	}
	return ""
}

// updateAll is /update: it says where things stand, and when there is something to update it
// runs "update all" the way Settings → Packages does (U), then Apply (/reload) loads the result.
func (m *Model) updateAll() tea.Cmd {
	if m.ownExts != nil {
		return m.showToast(ownUpdateText)
	}
	if m.agentDir == "" || m.be == nil {
		return m.showToast("updating extensions needs a running Pi session")
	}
	if m.set.set == nil {
		m.set.set = settings.Load(m.agentDir, m.cwd)
	}
	m.reloadPackages()
	if m.working {
		return m.showToast("wait until Pi is idle, then run /update again")
	}
	n := m.updatesAvailable()
	piNote := ""
	if m.piNewer != "" {
		piNote = fmt.Sprintf("; Pi %s is available too: /update pi updates it", m.piNewer)
	}
	if n == 0 {
		return tea.Batch(m.showToast(m.upToDateText()+piNote), m.checkUpdates(true), m.checkPiVersion())
	}
	return tea.Batch(m.showToast(fmt.Sprintf("updating %d extension%s…%s", n, plural(n), piNote)), m.runPkg(packages.Op{Verb: "update", All: true}))
}

// upToDateText says how current the answer is, and what was left out of the check.
func (m *Model) upToDateText() string {
	var pinned, other int
	for _, st := range m.upd.res {
		switch st.Kind {
		case "pinned":
			pinned++
		case "other":
			other++
		}
	}
	var b strings.Builder
	switch {
	case m.upd.err != "":
		return "updates could not be checked: " + m.upd.err
	case m.upd.at.IsZero():
		return "checking for extension updates…"
	}
	b.WriteString("extensions are up to date")
	if age := time.Since(m.upd.at); age >= time.Minute {
		b.WriteString(fmt.Sprintf(" (checked %s ago)", shortAge(age)))
	}
	if pinned+other > 0 {
		b.WriteString(fmt.Sprintf("; %d pinned or not from npm, not checked", pinned+other))
	}
	return b.String()
}

func shortAge(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours())/24)
}

func init() {
	// /update updates extensions; /update pi updates Pi itself, after a confirmation
	localCommands["update"] = func(m *Model, args string) tea.Cmd {
		if strings.EqualFold(strings.TrimSpace(args), "pi") {
			m.ed.Clear()
			return m.updatePi()
		}
		return m.updateAll()
	}
}
