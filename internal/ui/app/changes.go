package app

import (
	"fmt"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/gitdiff"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// maxSideEntries is how many entries a sidebar section lists under its totals; the rest is counted.
const maxSideEntries = 5

// moreLine is the line that counts the entries a section does not list.
func moreLine(n int) sidebar.Entry {
	return sidebar.Entry{Label: fmt.Sprintf("+%d more", n), Info: true}
}

// changeTotals counts the changed files by what happened to them. A file is new when it was added or is
// untracked, deleted when git says so, and changed otherwise: a renamed file counts as changed.
func changeTotals(files []gitdiff.File) (changed, added, deleted int) {
	for _, f := range files {
		switch f.Status {
		case "A", "?":
			added++
		case "D":
			deleted++
		default:
			changed++
		}
	}
	return changed, added, deleted
}

// totalsBadges is the parts of a totals line: each count with its word, in its colour. A part that is zero
// is left out.
func totalsBadges(parts ...totalPart) []sidebar.Badge {
	var out []sidebar.Badge
	for _, p := range parts {
		if p.n > 0 {
			out = append(out, sidebar.Badge{Text: fmt.Sprintf("%d %s", p.n, p.word), Kind: p.kind})
		}
	}
	return out
}

type totalPart struct {
	n    int
	word string
	kind sidebar.Kind
}

// changesSection is the Changes section: a totals line (changed, new and deleted files, as `git status`
// counts them) that opens the diff viewer, then the first five files, each with what happened to it (M, A,
// D, R, ?) in its colour and the lines it gained and lost, by its path under the repository. Outside a
// repository, or before the first read, it falls back to the files the agent's tools wrote or edited, by
// their path under the folder.
func (m *Model) changesSection() (sidebar.Section, bool) {
	sec := sidebar.Section{Title: "Changes", Cmd: "/diff"}
	if m.ds.cwd == m.cwd && m.ds.known && m.ds.files != nil {
		files := m.ds.files
		if len(files) == 0 {
			return sidebar.Section{}, false
		}
		ch, add, del := changeTotals(files)
		sec.Entries = append(sec.Entries, sidebar.Entry{Ref: "view:diff", Label: "changes", Totals: totalsBadges(
			totalPart{ch, "changed", sidebar.KindModified}, totalPart{add, "new", sidebar.KindAdded}, totalPart{del, "deleted", sidebar.KindDeleted})})
		for i, f := range files {
			if i == maxSideEntries {
				sec.Entries = append(sec.Entries, moreLine(len(files)-i))
				break
			}
			sec.Entries = append(sec.Entries, changeEntry(f))
		}
		return sec, true
	}
	if len(m.files) == 0 {
		return sidebar.Section{}, false
	}
	sec.Entries = append(sec.Entries, sidebar.Entry{Ref: "view:diff", Label: "changes", Totals: totalsBadges(totalPart{len(m.files), "changed", sidebar.KindModified})})
	for i, f := range m.files {
		if i == maxSideEntries {
			sec.Entries = append(sec.Entries, moreLine(len(m.files)-i))
			break
		}
		sec.Entries = append(sec.Entries, sidebar.Entry{Label: m.relPath(f), Lead: "M", Kind: sidebar.KindModified, Ref: "file:" + f})
	}
	return sec, true
}

// changeEntry is one changed file.
func changeEntry(f gitdiff.File) sidebar.Entry {
	e := sidebar.Entry{Label: f.Path, Lead: f.Status, Ref: "file:" + f.Path}
	if e.Lead == "" {
		e.Lead = "M"
	}
	switch e.Lead {
	case "A":
		e.Kind = sidebar.KindAdded
	case "D":
		e.Kind = sidebar.KindDeleted
	case "R":
		e.Kind = sidebar.KindRenamed
		e.Label = f.Name()
	case "?":
		e.Kind = sidebar.KindUntracked
	default:
		e.Kind = sidebar.KindModified
	}
	if f.Binary {
		e.Del = "bin"
		return e
	}
	if f.Added > 0 {
		e.Add = "+" + shortCount(f.Added)
	}
	if f.Removed > 0 {
		e.Del = "−" + shortCount(f.Removed)
	}
	return e
}
