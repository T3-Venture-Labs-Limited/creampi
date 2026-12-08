package app

import "strings"

// fleetHist remembers every run and child the fleet has shown for the open session, with the
// last transcript text read for each, until the session changes or creampi closes. pi-subagents
// removes a finished run from its snapshot, and may later delete its folder; what the user has
// seen stays listed. It is memory only and never written to disk.
type fleetHist struct {
	file  string              // the session the entries belong to
	seen  map[string]fleetRow // by fleetRow.key
	order []string            // first-seen order
	tails map[string][]string // last text read, by transcript path
}

// reset forgets everything when the open session is another one.
func (h *fleetHist) reset(file string) {
	*h = fleetHist{file: file, seen: map[string]fleetRow{}, tails: map[string][]string{}}
}

// note records the rows of the live view.
func (h *fleetHist) note(file string, rows []fleetRow) {
	if h.seen == nil || h.file != file {
		h.reset(file)
	}
	for _, r := range rows {
		if r.kind == "other" || r.key == "" {
			continue // other sessions' runs are read-only and not ours to keep
		}
		if _, ok := h.seen[r.key]; !ok {
			h.order = append(h.order, r.key)
		}
		h.seen[r.key] = r
	}
}

// noteTail keeps the last non-empty text read for a transcript.
func (h *fleetHist) noteTail(path string, tail []string) {
	if path == "" || len(tail) == 0 || h.tails == nil {
		return
	}
	h.tails[path] = append([]string(nil), tail...)
}

// tailOf is the last text read for a transcript ("" path or never read: nil).
func (h *fleetHist) tailOf(path string) []string { return h.tails[path] }

// merge appends the rows the history has and the live view lacks: a run (with its children,
// in the order they were seen) that is no longer listed. A row last seen going keeps no
// invented ending: it is shown as "gone" unless it was already finished.
func (h *fleetHist) merge(live []fleetRow) []fleetRow {
	if len(h.order) == 0 {
		return live
	}
	have := map[string]bool{}
	for _, r := range live {
		have[r.key] = true
	}
	out := append([]fleetRow(nil), live...)
	for _, key := range h.order {
		if have[key] {
			continue
		}
		r := h.seen[key]
		switch r.state {
		case "done", "failed", "stopped", "gone":
		default:
			r.state = "gone" // it was going when last seen and nothing lists it any more
		}
		r.readOnly = true // nothing can be done to a run that is not there
		out = append(out, r)
	}
	return out
}

// groupByRun keeps each run's rows together, the run first and its children after it, in
// the order the runs first appear.
func groupByRun(rows []fleetRow) []fleetRow {
	var order []string
	byRun := map[string][]fleetRow{}
	for _, r := range rows {
		id := r.runID
		if r.kind == "other" {
			id = "other:" + r.runID
		}
		if _, ok := byRun[id]; !ok {
			order = append(order, id)
		}
		byRun[id] = append(byRun[id], r)
	}
	var out, others []fleetRow
	for _, id := range order {
		group := byRun[id]
		var head []fleetRow
		var kids []fleetRow
		for _, r := range group {
			if r.kind == "child" {
				kids = append(kids, r)
			} else {
				head = append(head, r)
			}
		}
		if strings.HasPrefix(id, "other:") {
			others = append(others, head...)
			continue
		}
		out = append(append(out, head...), kids...)
	}
	return append(out, others...) // other sessions' runs last, so each group has one header
}
