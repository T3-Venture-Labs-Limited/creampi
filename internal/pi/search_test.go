package pi

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

const hdr = `{"type":"session","id":"%s","cwd":"/work/%s","timestamp":"2026-10-17T09:00:00Z"%s}` + "\n"

func msg(role, text string) string {
	return fmt.Sprintf(`{"type":"message","message":{"role":%q,"content":[{"type":"text","text":%q}]}}`+"\n", role, text)
}

func sessionBody(id string, parent string, parts ...string) string {
	extra := ""
	if parent != "" {
		extra = `,"parentSession":"` + parent + `"`
	}
	return fmt.Sprintf(hdr, id, id, extra) + strings.Join(parts, "")
}

func collect(t *testing.T, sums []Summary, q string) []Hit {
	t.Helper()
	pq, err := ParseQuery(q)
	if err != nil {
		t.Fatal(err)
	}
	var out []Hit
	for h := range Search(context.Background(), sums, pq) {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sum.ID < out[j].Sum.ID })
	return out
}

func fixtures(t *testing.T) []Summary {
	t.Helper()
	dir := t.TempDir()
	writeSession(t, dir, "a.jsonl", sessionBody("a", "",
		msg("user", "How do I rename a branch?"),
		msg("assistant", "Use git branch -m old new.\nThen push with --force-with-lease."),
		`{"type":"message","message":{"role":"toolResult","content":[{"type":"text","text":"SECRET-TOOL-OUTPUT zebra"}]}}`+"\n"))
	writeSession(t, dir, "b.jsonl", sessionBody("b", "",
		msg("user", "Explain the RPC framer"),
		`{"type":"message","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hidden thought quokka"},{"type":"toolCall","name":"read","arguments":{"path":"quokka.go"}},{"type":"text","text":"The framer splits JSON lines."}]}}`+"\n"))
	writeSession(t, dir, "c.jsonl", sessionBody("c", "/x/a.jsonl",
		msg("user", "branch protection rules"),
		msg("assistant", "Rename is not the issue here.")))
	return Scan(dir, nil)
}

func ids(hs []Hit) string {
	var s []string
	for _, h := range hs {
		s = append(s, h.Sum.ID)
	}
	return strings.Join(s, ",")
}

func TestParseQuery(t *testing.T) {
	q, _ := ParseQuery(`Rename "git branch" foo`)
	if strings.Join(q.Words, "|") != "rename|foo" || strings.Join(q.Phrases, "|") != "git branch" || q.Regex != nil {
		t.Fatalf("%+v", q)
	}
	q, _ = ParseQuery(`"unclosed quote here`)
	if len(q.Phrases) != 1 || q.Phrases[0] != "unclosed quote here" {
		t.Fatalf("%+v", q)
	}
	q, err := ParseQuery(`re:fra+mer`)
	if err != nil || q.Regex == nil || !q.Regex.MatchString("FRAAMER") {
		t.Fatalf("%+v %v", q, err)
	}
	if _, err := ParseQuery(`re:(`); err == nil {
		t.Fatal("a bad regex must be an error")
	}
	if q, _ := ParseQuery("   "); !q.Empty() {
		t.Fatal("blank must be empty")
	}
	if q, _ := ParseQuery("re:"); !q.Empty() {
		t.Fatal("bare re: must be empty")
	}
}

func TestWordsAreAndedAcrossTheSession(t *testing.T) {
	sums := fixtures(t)
	if got := ids(collect(t, sums, "rename branch")); got != "a,c" {
		t.Fatalf("got %s", got) // a: user+assistant; c: "branch" in user, "Rename" in assistant
	}
	if got := ids(collect(t, sums, "rename framer")); got != "" {
		t.Fatalf("words from different sessions matched: %s", got)
	}
}

func TestPhraseNeedsTheExactRun(t *testing.T) {
	sums := fixtures(t)
	if got := ids(collect(t, sums, `"branch -m"`)); got != "a" {
		t.Fatalf("got %s", got)
	}
	if got := ids(collect(t, sums, `"m branch"`)); got != "" {
		t.Fatalf("got %s", got)
	}
}

func TestRegexSearch(t *testing.T) {
	sums := fixtures(t)
	if got := ids(collect(t, sums, `re:json\s+lines`)); got != "b" {
		t.Fatalf("got %s", got)
	}
	if got := ids(collect(t, sums, `re:^Use git`)); got != "a" {
		t.Fatalf("got %s", got)
	}
}

func TestToolOutputAndThinkingAreNeverSearched(t *testing.T) {
	sums := fixtures(t)
	for _, q := range []string{"zebra", "SECRET-TOOL-OUTPUT", "quokka", "re:quokka"} {
		if got := ids(collect(t, sums, q)); got != "" {
			t.Errorf("%q matched tool output or thinking: %s", q, got)
		}
	}
}

func TestSnippetsAreTheMatchingLines(t *testing.T) {
	sums := fixtures(t)
	hs := collect(t, sums, "force-with-lease")
	if len(hs) != 1 || len(hs[0].Snippets) != 1 || hs[0].Snippets[0] != "Then push with --force-with-lease." {
		t.Fatalf("%+v", hs)
	}
}

func TestSearchStreamsAndStopsWhenCancelled(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 40; i++ {
		writeSession(t, dir, fmt.Sprintf("s%02d.jsonl", i), sessionBody(fmt.Sprintf("s%02d", i), "", msg("user", "needle in the haystack")))
	}
	sums := Scan(dir, nil)
	q, _ := ParseQuery("needle")
	ctx, cancel := context.WithCancel(context.Background())
	ch := Search(ctx, sums, q)
	first, ok := <-ch
	if !ok || first.Sum.ID == "" {
		t.Fatal("no streamed hit")
	}
	cancel()
	n := 1
	timeout := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				if n >= 40 {
					t.Logf("all %d arrived before the cancel took effect", n)
				}
				return
			}
			n++
		case <-timeout:
			t.Fatal("channel not closed after cancel")
		}
	}
}

func TestSearchUsesFourWorkers(t *testing.T) {
	if SearchWorkers != 4 {
		t.Fatal(SearchWorkers)
	}
}

func TestHugeSessionRegexStopsAtTheDeadline(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString(fmt.Sprintf(hdr, "big", "big", ""))
	line := msg("user", strings.Repeat("lorem ipsum dolor sit amet ", 200))
	for b.Len() < 60<<20 { // 60 MB
		b.WriteString(line)
	}
	b.WriteString(msg("assistant", "the END marker"))
	if err := os.WriteFile(filepath.Join(dir, "big.jsonl"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	sums := Scan(dir, nil)
	start := time.Now()
	hs := collect(t, sums, `re:END\s+marker`)
	d := time.Since(start)
	if d > 3*time.Second {
		t.Fatalf("regex scan ignored its deadline: %s", d)
	}
	if len(hs) == 1 && !hs[0].Partial {
		t.Log("the scan finished before the deadline on this machine")
	}
}

func TestIndexCacheIsPrivateAndHoldsNoMessageTextBeyondTheFirst(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("x", 500)
	writeSession(t, dir, "a.jsonl", sessionBody("a", "/p/parent.jsonl",
		msg("user", long),
		msg("assistant", "UNIQUE-ASSISTANT-SECRET-91"),
		msg("user", "UNIQUE-SECOND-USER-SECRET-92")))
	cache := Cache{}
	sums := Scan(dir, cache)
	if len(sums) != 1 || len([]rune(sums[0].First)) != FirstMax || sums[0].Parent != "/p/parent.jsonl" {
		t.Fatalf("%+v", sums)
	}
	path := filepath.Join(t.TempDir(), "cache", "creampi", "sessions-index.json")
	if err := SaveIndex(path, cache); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v err %v", st.Mode(), err)
	}
	if ds, _ := os.Stat(filepath.Dir(path)); ds.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", ds.Mode())
	}
	raw, _ := os.ReadFile(path)
	for _, secret := range []string{"UNIQUE-ASSISTANT-SECRET-91", "UNIQUE-SECOND-USER-SECRET-92", strings.Repeat("x", 250)} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("the cache holds message text: %.60s…", secret)
		}
	}
	// and it round-trips: an unchanged file is not read again
	loaded := LoadIndex(path)
	if got, ok := loaded[filepath.Join(dir, "a.jsonl")]; !ok || got.Sum.ID != "a" {
		t.Fatalf("not loaded: %+v", loaded)
	}
}

func TestIndexCacheDropsDeletedFilesAndSurvivesGarbage(t *testing.T) {
	dir := t.TempDir()
	f := writeSession(t, dir, "a.jsonl", sessionBody("a", "", msg("user", "hi")))
	cache := Cache{}
	Scan(dir, cache)
	path := filepath.Join(t.TempDir(), "idx.json")
	_ = os.Remove(f)
	if err := SaveIndex(path, cache); err != nil {
		t.Fatal(err)
	}
	if got := LoadIndex(path); len(got) != 0 {
		t.Fatalf("deleted session kept: %+v", got)
	}
	_ = os.WriteFile(path, []byte("{not json"), 0o600)
	if got := LoadIndex(path); len(got) != 0 {
		t.Fatal("garbage must give an empty cache")
	}
	if got := LoadIndex(filepath.Join(t.TempDir(), "absent.json")); got == nil || len(got) != 0 {
		t.Fatal("a missing file must give an empty cache")
	}
}

func TestIndexPathFollowsXDGCacheHome(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/x/cache")
	if got := IndexPath(); got != "/x/cache/creampi/sessions-index.json" {
		t.Fatal(got)
	}
}
