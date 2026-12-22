package snapshot

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type fixture struct {
	t   *testing.T
	dir string
	tr  *Tracker
}

func (f fixture) sh(script string) {
	f.t.Helper()
	c := exec.Command("sh", "-ec", script)
	c.Dir = f.dir
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	if out, err := c.CombinedOutput(); err != nil {
		f.t.Fatalf("%s: %v\n%s", script, err, out)
	}
}

func newRepo(t *testing.T) fixture {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{t, dir, New()}
	f.sh("git init -q -b main; printf 'one\\ntwo\\n' > a.txt; printf 'x\\n' > b.txt; printf 'ignored/\\n' > .gitignore; git add .; git commit -qm init")
	return f
}

// after runs a command between two states and says what changed, as "name old>new".
func (f fixture) after(script string, skip ...string) string {
	f.t.Helper()
	<-f.tr.Watch(f.dir)
	f.sh(script)
	var out []string
	for _, c := range <-f.tr.Collect(skip) {
		rel, _ := filepath.Rel(f.dir, c.Path)
		s := rel + " " + strings.ReplaceAll(c.Old, "\n", "/") + ">" + strings.ReplaceAll(c.New, "\n", "/")
		if c.Created {
			s += " created"
		}
		if c.Deleted {
			s += " deleted"
		}
		if c.Opaque {
			s += " opaque"
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func TestWhatACommandChanged(t *testing.T) {
	f := newRepo(t)
	for _, c := range []struct{ name, do, want string }{
		{"a clean file", "sed -i.bak s/two/2/ a.txt && rm a.txt.bak", "a.txt one/two/>one/2/"},
		{"the same file again: only the new change", "sed -i.bak s/one/1/ a.txt && rm a.txt.bak", "a.txt one/2/>1/2/"},
		{"nothing", "cat a.txt >/dev/null", ""},
		{"a new file", "mkdir -p d && printf 'n\\n' > d/new.txt", "d/new.txt >n/ created"},
		{"a new file changed", "printf 'm\\n' >> d/new.txt", "d/new.txt n/>n/m/"},
		{"a commit changes no file", "git add -A && git commit -qm two", ""},
		{"a file deleted", "rm b.txt", "b.txt x/> deleted"},
		{"a file put back", "git checkout -q b.txt", "b.txt >x/ created"},
		{"a change and its commit in one command", "printf 'y\\n' > b.txt && git commit -qam three", "b.txt x/>y/"},
		{"another branch's old commits", "git checkout -q -b old HEAD~1 && git checkout -q main", ""},
		{"a switch to an older commit", "GIT_COMMITTER_DATE=2001-01-01T00:00:00Z git commit -q --allow-empty -m old && printf q > b.txt", "b.txt y/>q"},
		{"an ignored file", "mkdir -p ignored && echo z > ignored/z", ""},
		{"a binary file", "printf 'a\\0b' > bin", "bin > created opaque"},
	} {
		if got := f.after(c.do); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAPathAnEditToolChangedIsLeftOut(t *testing.T) {
	f := newRepo(t)
	if got := f.after("echo 3 >> a.txt; echo 3 >> b.txt", filepath.Join(f.dir, "a.txt")); got != "b.txt x/>x/3/" {
		t.Fatalf("got %q", got)
	}
}

func TestRefreshTakesWhatHappenedOutOfTheNextReport(t *testing.T) {
	f := newRepo(t)
	<-f.tr.Watch(f.dir)
	f.sh("echo user >> a.txt")
	<-f.tr.Refresh()
	if got := f.after("echo agent >> b.txt"); got != "b.txt x/>x/agent/" {
		t.Fatalf("got %q", got)
	}
}

func TestAFolderOutsideARepositoryAndOneThatGoesAway(t *testing.T) {
	tr := New()
	<-tr.Watch(t.TempDir(), "relative", "")
	if got := <-tr.Collect(nil); got != nil {
		t.Fatalf("%v", got)
	}
	f := newRepo(t)
	<-f.tr.Watch(f.dir)
	if err := os.RemoveAll(f.dir); err != nil {
		t.Fatal(err)
	}
	if got := <-f.tr.Collect(nil); got != nil {
		t.Fatalf("%v", got)
	}
}

func TestARepositoryWithoutACommit(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{t, dir, New()}
	f.sh("git init -q")
	if got := f.after("echo a > a.txt"); got != "a.txt >a/ created" {
		t.Fatalf("got %q", got)
	}
}

func TestTheFoldersACommandNames(t *testing.T) {
	for cmd, want := range map[string]string{
		"make test":                             "",
		"cd sub && sed -i s/a/b/ x":             "/w/sub",
		"cd ~/projects/other; ls":               "/home/me/projects/other",
		`git -C "/srv/repo" pull`:               "/srv/repo",
		`python3 -c "open('/srv/x/f.txt','w')"`: "/srv/x/f.txt",
		"cat > $HOME/p/f.txt <<'E'\nhello\nE":   "/home/me/p/f.txt",
		"echo a/b/c and/or 1/2":                 "",
	} {
		got := map[string]bool{}
		for _, d := range Dirs(cmd, "/w", "/home/me") {
			got[d] = true
		}
		if want == "" && len(got) != 0 || want != "" && !got[want] {
			t.Errorf("%q: got %v, want %q", cmd, got, want)
		}
	}
}
