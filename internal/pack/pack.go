// Package pack is the set of Pi extensions creampi comes with, and the Pi they run on.
//
// creampi carries the list, the exact versions and the checksums (files/pack-lock.json); the packages themselves are
// downloaded once, into creampi's own folder, by `creampi install` or on the first start. Pi is then started with
// --no-extensions and a -e for each of them, so the set is the same everywhere, plain `pi` and its settings are never
// touched, and one creampi release always means one tested combination.
package pack

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

//go:embed files
var files embed.FS

// Item is one extension of the set.
type Item struct {
	ID      string
	Title   string // what it is, in a few words
	Gives   string // what it adds
	Package string // its npm package; "" for the one creampi carries itself
	Default bool   // on unless switched off; else off unless switched on
	Needs   string // what it needs before it does anything, for the list

	// What of the package is loaded. Naming the parts keeps skills and prompts nobody asked for out of the model's context.
	entries, skills, prompts []string
	child                    bool // subagents get it too
}

// Items is the set, in the order Pi loads it.
func Items() []Item {
	return []Item{
		{ID: "claude", Title: "Claude subscription", Package: "@gotgenes/pi-anthropic-auth", entries: []string{"src/index.ts"}, child: true,
			Gives: "makes a Claude Pro or Max sign-in work reliably; API keys do not need it"},
		{ID: "subagents", Title: "Subagents", Package: "pi-subagents", Default: true, entries: []string{"index.js"}, skills: []string{"skills/pi-subagents"},
			Gives: "agents that run beside yours: the fleet window (ctrl+f), live cards in the chat and the agents window (/agents)"},
		{ID: "lens", Title: "Diagnostics", Package: "pi-lens", Default: true, entries: []string{"dist/index.js"},
			Gives: "language-server and lint findings after every edit, in the sidebar and for the agent"},
		{ID: "memory", Title: "Memory", Package: "pi-memory", Default: true, entries: []string{"index.ts"},
			Gives: "long-term notes the agent keeps between sessions, and the Memory window"},
		{ID: "sessions", Title: "Live-session guard", Package: "@vanillagreen/pi-session-manager", Default: true, entries: []string{"extensions/session-manager.ts"},
			Gives: "a warning when plain Pi already has a session open"},
		{ID: "web", Title: "Web search", Package: "@parallel-web/pi-extension", Default: true, entries: []string{"dist/index.js"}, child: true,
			Needs: "a Parallel sign-in or key (/login)", Gives: "web search, page fetching and research with sources"},
		{ID: "files", Title: "File search", Package: "@ff-labs/pi-fff", Default: true, entries: []string{"src/index.ts"}, child: true,
			Gives: "fast fuzzy search for files and text"},
		{ID: "tracing", Title: "Tracing", Default: true, entries: []string{"src/index.ts"},
			Needs: "Langfuse keys", Gives: "a Langfuse trace for every turn, which you can score and comment on (/annotate)"},
		{ID: "recall", Title: "Session recall", Package: "@ogulcancelik/pi-session-recall", entries: []string{"session-recall.ts"},
			Gives: "lets the agent search and question your past sessions"},
		{ID: "ponytail", Title: "Ponytail", Package: "@dietrichgebert/ponytail", entries: []string{"pi-extension/index.js"}, skills: []string{"skills/ponytail"},
			Gives: "a working style that prefers the smallest change that does the job"},
	}
}

// Find looks an item up by its ID or its package.
func Find(name string) (Item, bool) {
	want := strings.ToLower(strings.TrimSpace(name))
	for _, it := range Items() {
		if it.ID == want || (it.Package != "" && strings.ToLower(it.Package) == want) {
			return it, true
		}
	}
	return Item{}, false
}

// IDs lists the item IDs for a message.
func IDs() string {
	var out []string
	for _, it := range Items() {
		out = append(out, it.ID)
	}
	return strings.Join(out, ", ")
}

// lockPkg is one package of the lock file.
type lockPkg struct {
	Version   string   `json:"version"`
	Resolved  string   `json:"resolved"`
	Integrity string   `json:"integrity"`
	Optional  bool     `json:"optional"`
	OS        []string `json:"os"`
	CPU       []string `json:"cpu"`
	Libc      []string `json:"libc"`
	path      string   // node_modules/…
}

func readLock() (map[string]lockPkg, []byte, error) {
	raw, err := files.ReadFile("files/pack-lock.json")
	if err != nil {
		return nil, nil, err
	}
	var d struct {
		Packages map[string]lockPkg `json:"packages"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, nil, err
	}
	delete(d.Packages, "")
	return d.Packages, raw, nil
}

// Version is the version of an item's package, or "" for the one creampi carries itself.
func (it Item) Version() string {
	pkgs, _, err := readLock()
	if err != nil || it.Package == "" {
		return ""
	}
	return pkgs["node_modules/"+it.Package].Version
}

// forPlatform are the locked packages this computer needs, in a fixed order.
func forPlatform(goos, goarch string, musl bool) ([]lockPkg, error) {
	pkgs, _, err := readLock()
	if err != nil {
		return nil, err
	}
	cpu := map[string]string{"amd64": "x64"}[goarch]
	if cpu == "" {
		cpu = goarch
	}
	libc := "glibc"
	if musl {
		libc = "musl"
	}
	var out []lockPkg
	for path, p := range pkgs {
		if !allows(p.OS, goos) || !allows(p.CPU, cpu) || (goos == "linux" && !allows(p.Libc, libc)) {
			continue
		}
		p.path = path
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, nil
}

func allows(list []string, v string) bool {
	if len(list) == 0 {
		return true
	}
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func isMusl() bool {
	m, _ := filepath.Glob("/lib/ld-musl-*")
	return len(m) > 0
}

// Store is where creampi keeps the set and Pi: ~/.local/share/creampi.
type Store struct{ Dir string }

// DefaultStore is the store under a home folder. CREAMPI_DATA names another place.
func DefaultStore(home string, getenv func(string) string) Store {
	if d := getenv("CREAMPI_DATA"); d != "" {
		return Store{Dir: d}
	}
	return Store{Dir: filepath.Join(home, ".local", "share", "creampi")}
}

// key names one build of the set: another list, version or platform is another folder, so an update never changes files
// a running session has loaded.
func key() string {
	h := sha256.New()
	_ = fs.WalkDir(files, "files", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := files.ReadFile(p)
			h.Write([]byte(p + "\x00"))
			h.Write(b)
		}
		return nil
	})
	h.Write([]byte(runtime.GOOS + runtime.GOARCH))
	return hex.EncodeToString(h.Sum(nil))[:12]
}

const doneFile = ".complete"

// ExtDir is the folder of this build's extensions.
func (s Store) ExtDir() string { return filepath.Join(s.Dir, "pack", key()) }

// Pi is the pinned Pi's program.
func (s Store) Pi() string { return filepath.Join(s.Dir, "pi", PiVersion, "pi", "pi") }

// Ready says whether the extensions and Pi are both installed.
func (s Store) Ready() bool { return s.hasExtensions() && s.hasPi() }

func (s Store) hasExtensions() bool { return exists(filepath.Join(s.ExtDir(), doneFile)) }
func (s Store) hasPi() bool         { return exists(filepath.Join(s.Dir, "pi", PiVersion, doneFile)) }

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// Root is the folder of an item's package.
func (s Store) Root(it Item) string {
	if it.Package == "" {
		return filepath.Join(s.ExtDir(), it.ID)
	}
	return filepath.Join(s.ExtDir(), "node_modules", filepath.FromSlash(it.Package))
}
