// Package memfiles lists and searches pi-memory's folder read-only: long-term
// memory, the scratchpad and the daily logs. It never writes.
package memfiles

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Dir is the memory folder: $PI_MEMORY_DIR, else <agentDir>/memory.
func Dir(agentDir string) string {
	if d := os.Getenv("PI_MEMORY_DIR"); d != "" {
		return d
	}
	return filepath.Join(agentDir, "memory")
}

// File is one memory file.
type File struct {
	Path     string
	Name     string // relative to the folder, slash-separated
	Size     int64
	Modified time.Time
	Kind     string // long-term, scratchpad, daily, other
}

// List returns the memory files: MEMORY.md and SCRATCHPAD.md first, then daily
// logs newest first, then anything else by name. A missing folder is not an
// error: it lists nothing.
func List(dir string) []File {
	var out []File
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		f := File{Path: p, Name: rel, Size: info.Size(), Modified: info.ModTime(), Kind: "other"}
		switch {
		case rel == "MEMORY.md":
			f.Kind = "long-term"
		case rel == "SCRATCHPAD.md":
			f.Kind = "scratchpad"
		case strings.HasPrefix(rel, "daily/"):
			f.Kind = "daily"
		}
		out = append(out, f)
		return nil
	})
	rank := map[string]int{"long-term": 0, "scratchpad": 1, "daily": 2, "other": 3}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if rank[a.Kind] != rank[b.Kind] {
			return rank[a.Kind] < rank[b.Kind]
		}
		if a.Kind == "daily" {
			return a.Name > b.Name // dates sort as text
		}
		return a.Name < b.Name
	})
	return out
}

// Hit is one matching line.
type Hit struct {
	File string // relative name
	Path string
	Line int // 1-based
	Text string
}

// MaxHits caps a search so a very common word stays quick to show.
const MaxHits = 200

// Search finds lines containing every word of the query (case-insensitive) in
// the files. It only reads.
func Search(files []File, query string) []Hit {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil
	}
	var hits []Hit
	for _, f := range files {
		fh, err := os.Open(f.Path)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		n := 0
		for sc.Scan() {
			n++
			low := strings.ToLower(sc.Text())
			ok := true
			for _, w := range words {
				if !strings.Contains(low, w) {
					ok = false
					break
				}
			}
			if ok {
				hits = append(hits, Hit{File: f.Name, Path: f.Path, Line: n, Text: strings.TrimSpace(sc.Text())})
				if len(hits) >= MaxHits {
					fh.Close()
					return hits
				}
			}
		}
		fh.Close()
	}
	return hits
}

// Read returns a file's lines.
func Read(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n"), nil
}
