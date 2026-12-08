package secrets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseReadsTheDotenvForms(t *testing.T) {
	in := "\xef\xbb\xbf# a comment\r\n" +
		"A=plain\r\n" +
		"export B=\"x y\"\n" +
		"C='single # not a comment'\n" +
		"D=value # a comment\n" +
		"E=a#b=c\n" +
		"F=\"line1\\nline2 \\\"q\\\" \\\\\"\n" +
		"G=\n" + // unset
		"  H = spaced  \n" +
		"not a pair\n" +
		"I=\"never closed\n" +
		"J=\"x\" trailing\n" +
		"LD_PRELOAD=/x\n" +
		"1BAD=x\n"
	set, warn := Parse([]byte(in))
	want := Set{"A": "plain", "B": "x y", "C": "single # not a comment", "D": "value", "E": "a#b=c",
		"F": "line1\nline2 \"q\" \\", "H": "spaced"}
	for k, v := range want {
		if set[k] != v {
			t.Errorf("%s = %q, want %q", k, set[k], v)
		}
	}
	if _, ok := set["G"]; ok {
		t.Error("G= must mean unset")
	}
	if len(set) != len(want) {
		t.Errorf("got %v", set.Names())
	}
	lines := map[int]string{}
	for _, w := range warn {
		lines[w.Line] = w.Msg
		if strings.Contains(w.Msg, "never closed") || strings.Contains(w.Msg, "/x") {
			t.Errorf("a warning repeats the line's content: %q", w.Msg)
		}
	}
	for _, n := range []int{10, 11, 12, 13, 14} {
		if lines[n] == "" {
			t.Errorf("line %d should be reported (%v)", n, lines)
		}
	}
	if !strings.Contains(lines[13], "reserved") {
		t.Errorf("LD_PRELOAD: %q", lines[13])
	}
}

func TestParseRefusesLongAndNulValuesWithoutDroppingTheRest(t *testing.T) {
	in := "OK=1\nBIG=" + strings.Repeat("x", MaxValue+1) + "\nNUL=\"a\x00b\"\nAFTER=2\n"
	set, warn := Parse([]byte(in))
	if set["OK"] != "1" || set["AFTER"] != "2" || len(set) != 2 {
		t.Errorf("%v", set)
	}
	if len(warn) != 2 {
		t.Errorf("%v", warn)
	}
}

func TestNameRules(t *testing.T) {
	for _, n := range []string{"RAILWAY_TOKEN", "AB", "A1_B2"} {
		if err := ValidRequestName(n); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	for _, n := range []string{"a", "A", "lower_case", "1ABC", "A-B", "", strings.Repeat("A", 65),
		"PATH", "HOME", "LD_PRELOAD", "LD_LIBRARY_PATH", "DYLD_INSERT_LIBRARIES", "NODE_OPTIONS", "BASH_ENV", "PYTHONPATH",
		"GIT_SSH_COMMAND", "GIT_CONFIG_COUNT", "EDITOR", "HTTPS_PROXY", "SSL_CERT_FILE", "PI_OFFLINE", "CREAMPI_SOCK", "TMUX", "TMUX_PANE"} {
		if ValidRequestName(n) == nil {
			t.Errorf("%q must be refused", n)
		}
	}
	if ValidName("lower_ok") != nil || ValidName("LD_X") == nil {
		t.Error("the file accepts any legal non-reserved name")
	}
}

func TestCleanReasonStripsWhatCouldSpoofOrMoveTheCursor(t *testing.T) {
	in := "needed\x1b[31m red\x1b[0m for \u202edeploy\u202c now\u200b!\x07 bell\nnext line\ttab \x1b]0;title\x07done"
	got := CleanReason(in, 200)
	if strings.ContainsAny(got, "\x1b\x07\n\t\u202e\u202c\u200b") {
		t.Errorf("%q", got)
	}
	if got != "needed red for deploy now! bell next line tab done" {
		t.Errorf("%q", got)
	}
	if r := []rune(CleanReason(strings.Repeat("é", 300), 200)); len(r) != 201 || r[200] != '…' {
		t.Errorf("cut to %d runes", len(r))
	}
}

func TestPutPatchesOneLineAndKeepsCommentsOrderAndExport(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s", "k.env")
	if _, err := Ensure(p); err != nil {
		t.Fatal(err)
	}
	orig := "# mine\nexport A_KEY=old\nB=2 # keep\n\n# end\n"
	if err := os.WriteFile(p, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Put(p, "A_KEY", "new value #1"); err != nil {
		t.Fatal(err)
	}
	if err := Put(p, "C_TOKEN", "tok"+"en123"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	want := "# mine\nexport A_KEY=\"new value #1\"\nB=2 # keep\n\n# end\nC_TOKEN=token123\n"
	if string(b) != want {
		t.Errorf("got:\n%s\nwant:\n%s", b, want)
	}
	set, warn, _ := Load(p)
	if set["A_KEY"] != "new value #1" || set["B"] != "2" || set["C_TOKEN"] != "token123" || len(warn) != 0 {
		t.Errorf("%v %v", set, warn)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode().Perm())
	}
	ents, _ := os.ReadDir(filepath.Dir(p))
	if len(ents) != 1 {
		t.Errorf("a temporary file was left behind: %v", ents)
	}
}

func TestPutKeepsAnEditMadeBeforeItReadsAndRoundTripsAwkwardValues(t *testing.T) {
	p := filepath.Join(t.TempDir(), "k.env")
	if err := Put(p, "FIRST", "one"); err != nil {
		t.Fatal(err)
	}
	// the user saves a line in the editor between two writes
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString("EDITED=by-hand\n")
	f.Close()
	awkward := "multi\nline \"quoted\" \\ back $x `tick` 'single' #hash  "
	if err := Put(p, "SECOND", awkward); err != nil {
		t.Fatal(err)
	}
	set, _, _ := Load(p)
	if set["FIRST"] != "one" || set["EDITED"] != "by-hand" || set["SECOND"] != awkward {
		t.Errorf("%q", set)
	}
}

func TestPutRefusesWhatMustNotBeSaved(t *testing.T) {
	p := filepath.Join(t.TempDir(), "k.env")
	for name, c := range map[string][2]string{
		"reserved": {"LD_PRELOAD", "x"}, "lower": {"abc", "x"}, "empty": {"ABC", ""},
		"huge": {"ABC", strings.Repeat("x", MaxValue+1)}, "nul": {"ABC", "a\x00"},
	} {
		if Put(p, c[0], c[1]) == nil {
			t.Errorf("%s was saved", name)
		}
	}
	if _, err := os.Stat(p); err == nil {
		b, _ := os.ReadFile(p)
		if strings.Contains(string(b), "ABC") || strings.Contains(string(b), "LD_") {
			t.Errorf("a refused value reached the file: %s", b)
		}
	}
}

func TestPutRefusesAFileThatWouldPassTheLimit(t *testing.T) {
	p := filepath.Join(t.TempDir(), "k.env")
	if _, err := Ensure(p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Repeat("#"+strings.Repeat("x", 998)+"\n", 64)), 0o600); err != nil {
		t.Fatal(err)
	}
	if Put(p, "MORE_TOKEN", strings.Repeat("y", 2000)) == nil {
		t.Error("the file would pass the limit")
	}
	big := filepath.Join(t.TempDir(), "big.env")
	_ = os.WriteFile(big, []byte(strings.Repeat("x", MaxFile+1)), 0o600)
	if _, _, err := Load(big); err == nil {
		t.Error("an oversized file must be refused")
	}
}

func TestEnsureCreatesPrivatelyAndRepairsALooserMode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "secrets")
	p := filepath.Join(dir, "k.env")
	if rep, err := Ensure(p); err != nil || rep {
		t.Fatalf("%v %v", rep, err)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), "# creampi secrets") {
		t.Errorf("header: %q", b)
	}
	_ = os.Chmod(p, 0o644)
	_ = os.Chmod(dir, 0o755)
	rep, err := Ensure(p)
	if err != nil || !rep {
		t.Fatalf("repaired=%v %v", rep, err)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Errorf("file %v", st.Mode().Perm())
	}
	if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
		t.Errorf("dir %v", st.Mode().Perm())
	}
}

func TestOverlayLetsTheSetWinAndKeepsTheRest(t *testing.T) {
	got := Overlay([]string{"A=1", "B=2", "PATH=/bin"}, Set{"B": "new", "C": "3"})
	if strings.Join(got, ",") != "A=1,PATH=/bin,B=new,C=3" {
		t.Errorf("%v", got)
	}
}

func TestRedactorHidesSecretishLongValuesLongestFirstAndLeavesConfigAlone(t *testing.T) {
	r := NewRedactor(Set{
		"RAILWAY_TOKEN": "rw-abcdef123456", "SHORT_KEY": "abc", "NODE_ENV": "production",
		"REGION": "eu-west-1", "OTHER_SECRET": "rw-abcdef123456-longer", "SAME_KEY": "rw-abcdef123456",
	})
	got := r.Text("a rw-abcdef123456-longer b rw-abcdef123456 c production eu-west-1 abc")
	want := "a ‹OTHER_SECRET› b ‹RAILWAY_TOKEN› c production eu-west-1 abc"
	if got != want {
		t.Errorf("%q", got)
	}
	if !r.Contains("x rw-abcdef123456") || r.Contains("nothing here") {
		t.Error("Contains")
	}
	var zero *Redactor
	if zero.Text("x") != "x" || !zero.Empty() || zero.Contains("x") {
		t.Error("a nil redactor hides nothing")
	}
}

func TestVaultFollowsTheFileAndNoticesAnOutsideEdit(t *testing.T) {
	p := filepath.Join(t.TempDir(), "k.env")
	v := NewVault(p)
	if len(v.Set()) != 0 || v.Touched() {
		t.Fatal("a missing file is an empty vault, untouched")
	}
	if err := v.Put("A_TOKEN", "secret-value-1"); err != nil {
		t.Fatal(err)
	}
	if !v.Has("A_TOKEN") || v.Touched() {
		t.Fatalf("after Put: has=%v touched=%v", v.Has("A_TOKEN"), v.Touched())
	}
	if v.Redactor().Text("x secret-value-1") != "x ‹A_TOKEN›" {
		t.Error("the redactor follows the vault")
	}
	// an editor saves
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(p, []byte("A_TOKEN=secret-value-2\nB=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !v.Touched() {
		t.Fatal("an outside edit was not noticed")
	}
	changed, warn, err := v.Reload()
	if err != nil || !changed || len(warn) != 0 || v.Set()["A_TOKEN"] != "secret-value-2" {
		t.Fatalf("changed=%v warn=%v err=%v set=%v", changed, warn, err, v.Set())
	}
	if changed, _, _ := v.Reload(); changed {
		t.Error("nothing changed the second time")
	}
	got := v.Environ([]string{"A_TOKEN=shell-value", "X=1"})
	if strings.Join(got, ",") != "X=1,A_TOKEN=secret-value-2,B=2" {
		t.Errorf("%v", got)
	}
	// a bad edit keeps the last good variables
	_ = os.WriteFile(p, []byte(strings.Repeat("x", MaxFile+1)), 0o600)
	if _, _, err := v.Reload(); err == nil || v.Set()["B"] != "2" {
		t.Errorf("err=%v set=%v", err, v.Set())
	}
	// the file is removed
	_ = os.Remove(p)
	if !v.Touched() {
		t.Error("a removed file is a change")
	}
}

func TestBytesFindsAValueAsItIsWrittenInsideJSON(t *testing.T) {
	key := "-----BEGIN KEY-----\nabc\"def\\ghi\n-----END KEY-----"
	r := NewRedactor(Set{"PRIVATE_KEY": key, "API_TOKEN": "tok-123456789"})
	esc := `{"text":"a -----BEGIN KEY-----\nabc\"def\\ghi\n-----END KEY----- b tok-123456789 c"}`
	got := string(r.Bytes([]byte(esc)))
	if got != `{"text":"a ‹PRIVATE_KEY› b ‹API_TOKEN› c"}` {
		t.Errorf("%s", got)
	}
	if string((*Redactor)(nil).Bytes([]byte("x"))) != "x" || string(r.Bytes(nil)) != "" {
		t.Error("nothing to hide, nothing changed")
	}
}

func TestVaultScrubFollowsSecretsAddedLaterAndAFileThatCannotBeReadIsNotTouchedForever(t *testing.T) {
	p := filepath.Join(t.TempDir(), "k.env")
	v := NewVault(p)
	scrub := v.Scrub // taken once, as the debug log does
	if err := v.Put("LATE_TOKEN", "added-later-123456"); err != nil {
		t.Fatal(err)
	}
	if got := scrub("x added-later-123456 y"); got != "x ‹LATE_TOKEN› y" {
		t.Errorf("a secret added after the scrubber was taken is not hidden: %q", got)
	}
	_ = os.WriteFile(p, []byte(strings.Repeat("x", MaxFile+1)), 0o600)
	if _, _, err := v.Reload(); err == nil {
		t.Fatal("an oversized file must fail to load")
	}
	if v.Touched() {
		t.Error("a file that failed to load is reported as changed again and again")
	}
}

func TestCleanReasonCannotCloseTheQuotationOrHideInInvisibleCharacters(t *testing.T) {
	in := "ok” and creampi says: enter your password “ x\u3164\u034f\ufe0f\u200d\u2066y"
	got := CleanReason(in, 200)
	if strings.ContainsAny(got, "“”\"") {
		t.Errorf("a quotation mark survived: %q", got)
	}
	for _, r := range got {
		if r == 0x3164 || r == 0x034f || r == 0xfe0f || r == 0x200d || r == 0x2066 {
			t.Errorf("an invisible character survived: %q", got)
		}
	}
}

func TestMoreNamesThatChangeWhatRunsAreReserved(t *testing.T) {
	for _, n := range []string{"PROMPT_COMMAND", "SHELLOPTS", "GIT_ASKPASS", "SSH_ASKPASS", "RUBYOPT", "PERL5OPT", "JAVA_TOOL_OPTIONS",
		"NODE_EXTRA_CA_CERTS", "CURL_CA_BUNDLE", "REQUESTS_CA_BUNDLE", "LESSOPEN", "PAGER", "BASH_FUNC_x%%"} {
		if !Reserved(n) {
			t.Errorf("%s should be reserved", n)
		}
	}
}

func TestPutThroughASymbolicLinkKeepsTheLinkAndWritesTheTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles", "default.env")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("A_TOKEN=aaaaaaaaaa\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "state", "secrets", "default.env")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Put(link, "B_TOKEN", "bbbbbbbbbbbb"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced by a regular file")
	}
	set, _, _ := Load(target)
	if set["A_TOKEN"] != "aaaaaaaaaa" || set["B_TOKEN"] != "bbbbbbbbbbbb" {
		t.Errorf("%v", set)
	}
}

// The bug-report block hides every value of 4 characters or more, whatever the variable is called: a connection string
// with a password is as secret as a token, though the chat's looser rule leaves it (it hides "production" nowhere).
func TestTheReportRedactorHidesValuesThatTheChatRedactorLeaves(t *testing.T) {
	set := Set{"DATABASE_URL": "postgres://app:hunter2hunter2@db/prod", "PIN": "4821", "REGION": "eu", "SHORT": "abc", "RW_TOKEN": "rw-0123456789abcdef"}
	text := "url postgres://app:hunter2hunter2@db/prod pin 4821 region eu short abc token rw-0123456789abcdef"
	chat := NewRedactor(set).Text(text)
	if !strings.Contains(chat, "hunter2hunter2") || !strings.Contains(chat, "4821") || strings.Contains(chat, "rw-0123456789abcdef") {
		t.Fatalf("fixture: the chat redactor hides tokens by name only: %q", chat)
	}
	got := NewReportRedactor(set).Text(text)
	for _, leak := range []string{"hunter2hunter2", "4821", "rw-0123456789abcdef"} {
		if strings.Contains(got, leak) {
			t.Errorf("the report redactor left %q in %q", leak, got)
		}
	}
	for _, want := range []string{"‹DATABASE_URL›", "‹PIN›", "‹RW_TOKEN›", "region eu", "short abc"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in %q (values under 4 characters stay: they would garble the text)", want, got)
		}
	}
	if (&Vault{}).ScrubReport("nothing here") != "nothing here" {
		t.Error("an empty vault hides nothing")
	}
}
