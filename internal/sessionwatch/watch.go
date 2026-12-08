// Package sessionwatch notices when something other than creampi's own Pi
// appends entries to the open session file (design D9, outside-write detector).
//
// Pi writes many entries itself (messages, model changes, shell results,
// extension entries and custom messages, even while idle). So the file alone
// cannot tell "foreign" from "Pi's own". The rule: an id that shows up in the
// file is Pi's own if Pi lists it in get_entries; only ids Pi does not list are
// foreign. Pi adds an entry to its memory before it persists it, so reading
// the file first and asking Pi second cannot produce a false alarm.
package sessionwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
)

// Entries returns the ids Pi lists strictly after `since` ("" = all entries).
type Entries func(ctx context.Context, since string) ([]string, error)

// Unreadable is reported in place of an id for a complete line that is not a
// JSON object with an id.
const Unreadable = "(unreadable line)"

// Watcher follows one session file. It is not safe for concurrent use.
type Watcher struct {
	path    string
	entries Entries

	offset  int64  // bytes consumed from the file
	buf     []byte // an incomplete last line
	info    os.FileInfo
	known   map[string]struct{} // ids accounted for (Pi's, or already reported)
	last    string              // last id Pi confirmed, the `since` cursor
	pending []string            // ids read from the file, not yet checked with Pi
}

// New creates a watcher; call Baseline before the first Poll.
func New(path string, entries Entries) *Watcher {
	return &Watcher{path: path, entries: entries, known: map[string]struct{}{}}
}

// Baseline treats everything already in the file as accounted for. The file
// may not exist yet (a brand-new session): then the baseline is empty.
func (w *Watcher) Baseline() error {
	w.offset, w.buf, w.pending, w.last, w.info = 0, nil, nil, "", nil
	w.known = map[string]struct{}{}
	ids, err := w.read()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if id != Unreadable {
			w.known[id] = struct{}{}
			w.last = id
		}
	}
	w.pending = nil
	return nil
}

// Poll reads what was appended since the last call and returns the ids that
// Pi does not own, once each. An error leaves the unchecked ids for the next
// call.
func (w *Watcher) Poll(ctx context.Context) ([]string, error) {
	st, err := os.Stat(w.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if w.info != nil && (!os.SameFile(w.info, st) || st.Size() < w.offset) {
		return w.rebaseline(ctx)
	}
	ids, err := w.read()
	if err != nil {
		return nil, err
	}
	w.pending = append(w.pending, ids...)
	return w.resolve(ctx)
}

// rebaseline handles a shrunk or replaced file (for example Pi migrating an old
// session on load): read it again from the start and let Pi say which ids are
// its own.
func (w *Watcher) rebaseline(ctx context.Context) ([]string, error) {
	keep := w.known
	w.offset, w.buf, w.pending, w.last, w.info = 0, nil, nil, "", nil
	w.known = map[string]struct{}{}
	ids, err := w.read()
	if err != nil {
		w.known = keep
		return nil, err
	}
	w.pending = ids
	return w.resolve(ctx)
}

func (w *Watcher) resolve(ctx context.Context) ([]string, error) {
	if len(w.pending) == 0 {
		return nil, nil
	}
	mine, err := w.entries(ctx, w.last)
	if err != nil && w.last != "" { // the cursor may be unknown to Pi now
		mine, err = w.entries(ctx, "")
	}
	if err != nil {
		return nil, err
	}
	own := make(map[string]struct{}, len(mine))
	for _, id := range mine {
		own[id] = struct{}{}
	}
	var foreign []string
	for _, id := range w.pending {
		if id == Unreadable {
			foreign = append(foreign, id)
			continue
		}
		if _, dup := w.known[id]; dup {
			continue
		}
		w.known[id] = struct{}{}
		if _, ok := own[id]; ok {
			w.last = id
		} else {
			foreign = append(foreign, id)
		}
	}
	w.pending = nil
	return foreign, nil
}

// read consumes the bytes appended since offset and returns the ids of the
// complete lines in them. A trailing partial line stays in buf.
func (w *Watcher) read() ([]string, error) {
	f, err := os.Open(w.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if w.info == nil {
		w.info = st
	}
	if _, err := f.Seek(w.offset, io.SeekStart); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	w.offset += int64(len(b))
	data := append(w.buf, b...)
	w.buf = nil
	var ids []string
	for {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		line := bytes.TrimSpace(data[:i])
		data = data[i+1:]
		if len(line) == 0 {
			continue
		}
		var e struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		switch {
		case json.Unmarshal(line, &e) != nil || e.ID == "":
			ids = append(ids, Unreadable)
		case e.Type == "session": // the header is not an entry
		default:
			ids = append(ids, e.ID)
		}
	}
	w.buf = append([]byte(nil), data...)
	return ids, nil
}
