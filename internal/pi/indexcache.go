package pi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const indexVersion = 1

type indexFile struct {
	Version int                   `json:"version"`
	Entries map[string]indexEntry `json:"entries"`
}

type indexEntry struct {
	Mod time.Time `json:"mod"`
	Sum Summary   `json:"sum"`
}

// IndexPath is $XDG_CACHE_HOME/creampi/sessions-index.json (else ~/.cache).
func IndexPath() string {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "creampi", "sessions-index.json")
}

// LoadIndex reads the persisted cache. A missing, unreadable or foreign-version
// file gives an empty cache: it is only a speed-up.
func LoadIndex(path string) Cache {
	c := Cache{}
	b, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	var f indexFile
	if json.Unmarshal(b, &f) != nil || f.Version != indexVersion {
		return c
	}
	for file, e := range f.Entries {
		c[file] = cached{Mod: e.Mod, Sum: e.Sum}
	}
	return c
}

// SaveIndex writes the cache atomically with mode 0600 in a 0700 folder. It
// holds header fields, names, counts and each session's first user message
// (at most FirstMax characters), and no other message text. Entries for files
// that no longer exist are dropped.
func SaveIndex(path string, c Cache) error {
	if path == "" {
		return nil
	}
	f := indexFile{Version: indexVersion, Entries: map[string]indexEntry{}}
	for file, e := range c {
		if _, err := os.Stat(file); err != nil {
			continue
		}
		e.Sum.First = clip(e.Sum.First, FirstMax)
		e.Sum.Name = clip(e.Sum.Name, FirstMax)
		f.Entries[file] = indexEntry{Mod: e.Mod, Sum: e.Sum}
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".index-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
