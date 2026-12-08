package sidebar

import "testing"

func TestShortPath(t *testing.T) {
	const home = "/home/u"
	for _, c := range []struct {
		path  string
		width int
		want  string
	}{
		{"/home/u/creampi", 40, "~/creampi"},
		{"/home/u/.local/share/work-scratch/creampi/work", 40, "~/.local/share/work-scratch/creampi/work"},
		{"/home/u/.local/share/work-scratch/creampi/work", 36, "~/.l/share/work-scratch/creampi/work"},
		{"/home/u/.local/share/work-scratch/creampi/work", 33, "~/.l/s/work-scratch/creampi/work"},
		{"/home/u/.local/share/work-scratch/creampi/work", 30, "~/.l/s/w/creampi/work"},
		{"/home/u/.local/share/work-scratch/creampi/work", 20, "~/.l/s/w/c/work"},
		{"/home/u/.local/share/work-scratch/creampi/work", 14, "~/…/s/w/c/work"},
		{"/home/u/.local/share/work-scratch/creampi/work", 10, "~/…/c/work"},
		{"/home/u/.local/share/work-scratch/creampi/work", 9, "~/…/work"},
		{"/home/u/.local/share/work-scratch/creampi/work", 5, "work"},
		{"/srv/data/projects/app", 40, "/srv/data/projects/app"},
		{"/srv/data/projects/app", 20, "/s/data/projects/app"},
		{"/srv/data/projects/app", 17, "/s/d/projects/app"},
		{"/srv/data/projects/app", 9, "/…/p/app"},
		{"", 10, "—"},
	} {
		if got := ShortPath(c.path, home, c.width); got != c.want {
			t.Errorf("ShortPath(%q, %d) = %q, want %q", c.path, c.width, got, c.want)
		}
	}
}
