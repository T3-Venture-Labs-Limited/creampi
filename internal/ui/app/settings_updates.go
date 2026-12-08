package app

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/tidwall/gjson"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
)

// Update status of the Packages tab: for each npm package, whether the registry has a newer
// version. The check is read-only, runs in the background, and its answers are cached, so
// opening the window never waits for it.

// updatesMsg is the answer of one check. forced says the cache was ignored; only lists the
// package identities that were asked (empty: all of them).
type updatesMsg struct {
	res  map[string]packages.Status
	only []string
}

type updateState struct {
	res     map[string]packages.Status
	at      time.Time
	running bool
	err     string // why no package could be checked, when none could
	// check asks the registry; it is packages.CheckUpdates except in tests, which never
	// reach the network.
	check func(context.Context, []packages.Pkg, packages.UpdateOptions) map[string]packages.Status
}

// updateOptions are how this user's check runs: their npm command, a cache in creampi's
// state folder, the default six hours.
func (m *Model) updateOptions(force bool) packages.UpdateOptions {
	o := packages.UpdateOptions{TTL: packages.DefaultTTL, Force: force}
	if m.stateDir != "" {
		o.CacheFile = filepath.Join(m.stateDir, "package-updates.json")
	}
	if m.set.set != nil {
		if v := m.set.set.Get("npmCommand"); v.Found && v.Raw.IsArray() {
			v.Raw.ForEach(func(_, w gjson.Result) bool {
				o.NPM = append(o.NPM, w.String())
				return true
			})
		}
	}
	return o
}

// checkUpdates asks the registry about every package, or only the given identities. It
// returns at once; the answer arrives as an updatesMsg.
func (m *Model) checkUpdates(force bool, only ...string) tea.Cmd {
	if m.set.set == nil {
		return nil
	}
	m.reloadPackages()
	var pkgs []packages.Pkg
	for _, p := range m.pkg.list {
		if len(only) == 0 || containsStr(only, p.Identity) {
			pkgs = append(pkgs, p)
		}
	}
	if len(pkgs) == 0 {
		return nil
	}
	m.upd.running = true
	opts, check := m.updateOptions(force), m.upd.check
	if check == nil {
		check = packages.CheckUpdates
	}
	return func() tea.Msg {
		return updatesMsg{res: check(context.Background(), pkgs, opts), only: only}
	}
}

func (m *Model) updatesLoaded(msg updatesMsg) tea.Cmd {
	m.upd.running = false
	if m.upd.res == nil || len(msg.only) == 0 {
		m.upd.res = map[string]packages.Status{}
	}
	asked, failed, firstErr := 0, 0, ""
	for id, st := range msg.res {
		m.upd.res[id] = st
		if st.Kind == "npm" {
			asked++
			if st.Err != "" {
				failed++
				if firstErr == "" {
					firstErr = st.Err
				}
			}
		}
	}
	m.upd.err = ""
	if asked > 0 && failed == asked {
		m.upd.err = firstErr
	}
	if m.upd.err == "" {
		m.upd.at = time.Now()
	}
	m.refreshSettings()
	return m.announceUpdates()
}

// updateWord is the package row's version text: "5.3.1 → 5.3.2" when there is a newer one.
func (m *Model) updateWord(p packages.Pkg, installed string) string {
	if st, ok := m.upd.res[p.Identity]; ok && st.Newer {
		return installed + " → " + st.Latest
	}
	return installed
}

// updateNote is what a row says about packages the registry is not asked about.
func (m *Model) updateNote(p packages.Pkg) string {
	if st, ok := m.upd.res[p.Identity]; ok {
		switch st.Kind {
		case "other":
			return "not checked"
		case "pinned":
			return "pinned"
		}
	}
	return ""
}

// updatesAvailable is how many packages have a newer version.
func (m *Model) updatesAvailable() int { return packages.Count(m.upd.res) }

// updatesLine is the status the Packages tab's first group header carries, and updatesSub
// the same fact for the window's sub line.
func (m *Model) updatesLine() string {
	n := m.updatesAvailable()
	switch {
	case n == 1:
		return "1 update available"
	case n > 1:
		return fmt.Sprintf("%d updates available", n)
	case m.upd.running && m.upd.at.IsZero():
		return "checking for updates…"
	case m.upd.err != "":
		return "updates could not be checked: " + m.upd.err
	case m.upd.at.IsZero():
		return ""
	}
	return "all packages are up to date"
}

func (m *Model) updatesSub() string {
	switch n := m.updatesAvailable(); {
	case n == 1:
		return m.styles.Warn.Render("1 update")
	case n > 1:
		return m.styles.Warn.Render(fmt.Sprintf("%d updates", n))
	case m.upd.err != "":
		return m.styles.Faint.Render("update check failed")
	}
	return ""
}

func containsStr(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
