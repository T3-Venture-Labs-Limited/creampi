package kitty

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/exp/golden"
)

func TestTransmitSingleChunkKeys(t *testing.T) {
	got := Transmit(7, []byte("tiny"), 20, 6, false)
	want := "\x1b_Ga=T,U=1,f=100,i=7,c=20,r=6,q=2,m=0;" + base64.StdEncoding.EncodeToString([]byte("tiny")) + "\x1b\\"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestTransmitChunksAt4096AndContinuationsCarryOnlyMore(t *testing.T) {
	data := bytes.Repeat([]byte{0xAB}, 9000) // 12000 base64 chars → 3 chunks
	got := Transmit(9, data, 10, 5, false)
	parts := strings.Split(strings.TrimSuffix(got, "\x1b\\"), "\x1b\\")
	if len(parts) != 3 {
		t.Fatalf("%d chunks", len(parts))
	}
	var joined strings.Builder
	for i, p := range parts {
		head, payload, ok := strings.Cut(strings.TrimPrefix(p, "\x1b_G"), ";")
		if !ok || len(payload) > 4096 {
			t.Fatalf("chunk %d: ok=%v payload %d", i, ok, len(payload))
		}
		switch i {
		case 0:
			if head != "a=T,U=1,f=100,i=9,c=10,r=5,q=2,m=1" {
				t.Fatalf("first keys %q", head)
			}
		case 1:
			if head != "q=2,m=1" {
				t.Fatalf("middle keys %q", head)
			}
		case 2:
			if head != "q=2,m=0" {
				t.Fatalf("last keys %q", head)
			}
		}
		joined.WriteString(payload)
	}
	if dec, err := base64.StdEncoding.DecodeString(joined.String()); err != nil || !bytes.Equal(dec, data) {
		t.Fatalf("payload does not round-trip: %v", err)
	}
}

func TestTmuxWrapDoublesEveryInnerEscape(t *testing.T) {
	got := Transmit(3, []byte("x"), 4, 2, true)
	if !strings.HasPrefix(got, "\x1bPtmux;") || !strings.HasSuffix(got, "\x1b\\") {
		t.Fatalf("frame %q", got)
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(got, "\x1bPtmux;"), "\x1b\\")
	if !strings.HasPrefix(inner, "\x1b\x1b_G") || !strings.HasSuffix(inner, "\x1b\x1b\\") {
		t.Fatalf("inner escapes not doubled: %q", inner)
	}
	if strings.Contains(strings.ReplaceAll(inner, "\x1b\x1b", ""), "\x1b") {
		t.Fatal("a single ESC is left inside the tmux frame")
	}
	if d := Delete(3, true); !strings.HasPrefix(d, "\x1bPtmux;") || !strings.Contains(d, "d=I,i=3") {
		t.Fatalf("delete %q", d)
	}
}

func TestDeleteFreesImageData(t *testing.T) {
	if got := Delete(5, false); got != "\x1b_Ga=d,d=I,i=5,q=2\x1b\\" {
		t.Fatalf("%q", got)
	}
}

func TestPlaceholderGrid(t *testing.T) {
	ls := Placeholders(7, 3, 2)
	if len(ls) != 2 {
		t.Fatalf("%d rows", len(ls))
	}
	for r, ln := range ls {
		if !strings.HasPrefix(ln, "\x1b[38;5;7m") || !strings.HasSuffix(ln, "\x1b[39m") {
			t.Fatalf("row %d colour: %q", r, ln)
		}
		if n := strings.Count(ln, "\U0010EEEE"); n != 3 {
			t.Fatalf("row %d has %d cells", r, n)
		}
	}
	if ls[0] == ls[1] {
		t.Fatal("rows must differ in their row diacritic")
	}
}

// The id is a 256-colour index so colour downsampling cannot change it: under
// TrueColor the escape is passed through, under ANSI256 it is kept as is.
func TestPlaceholderColourSurvivesColourProfiles(t *testing.T) {
	line := Placeholders(200, 2, 1)[0]
	for _, c := range []struct {
		name string
		p    colorprofile.Profile
	}{{"truecolor", colorprofile.TrueColor}, {"ansi256", colorprofile.ANSI256}} {
		var out bytes.Buffer
		w := &colorprofile.Writer{Forward: &out, Profile: c.p}
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out.String(), "\x1b[38;5;200m") {
			t.Errorf("%s changed the image id: %q", c.name, out.String())
		}
		golden.RequireEqual(t, []byte(strings.ReplaceAll(out.String(), "\x1b", "<ESC>")+"\n"))
	}
}

func TestPoolHandsOut255AndReuses(t *testing.T) {
	var p Pool
	for i := 1; i <= MaxID; i++ {
		id, ok := p.Get()
		if !ok || id != i {
			t.Fatalf("get %d: id=%d ok=%v", i, id, ok)
		}
	}
	if _, ok := p.Get(); ok {
		t.Fatal("a 256th id was handed out")
	}
	p.Put(42)
	if id, ok := p.Get(); !ok || id != 42 {
		t.Fatalf("freed id not reused: %d", id)
	}
	p.Put(0)
	p.Put(999) // ignored
	if p.InUse() != MaxID {
		t.Fatalf("in use %d", p.InUse())
	}
}

func TestSupportedByTerminalAndSetting(t *testing.T) {
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	cases := []struct {
		name string
		mode Mode
		env  map[string]string
		want bool
	}{
		{"ghostty", Auto, map[string]string{"TERM_PROGRAM": "ghostty"}, true},
		{"ghostty inside tmux", Auto, map[string]string{"TERM_PROGRAM": "tmux", "GHOSTTY_RESOURCES_DIR": "/x"}, true},
		{"kitty", Auto, map[string]string{"KITTY_WINDOW_ID": "1"}, true},
		{"wezterm", Auto, map[string]string{"TERM_PROGRAM": "WezTerm"}, true},
		{"plain xterm", Auto, map[string]string{"TERM": "xterm-256color"}, false},
		{"herdr", Auto, map[string]string{"TERM_PROGRAM": "herdr", "GHOSTTY_RESOURCES_DIR": "/x"}, false},
		{"forced on", On, map[string]string{}, true},
		{"forced off", Off, map[string]string{"TERM_PROGRAM": "ghostty"}, false},
	}
	for _, c := range cases {
		if got := Supported(c.mode, env(c.env)); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
	for v, want := range map[string]bool{"on": true, "all": true, "off": false, "": false} {
		if PassthroughOK(v) != want {
			t.Errorf("passthrough %q", v)
		}
	}
}

func TestCellsKeepAspectAndFit(t *testing.T) {
	if c, r := Cells(480, 320, 40, 12); c != 40 || r != 13 && r != 12 {
		t.Logf("480x320 -> %dx%d", c, r)
	}
	c, r := Cells(480, 320, 40, 12)
	if c > 40 || r > 12 || c < 1 || r < 1 {
		t.Fatalf("out of bounds %dx%d", c, r)
	}
	c, r = Cells(100, 1000, 40, 12) // tall: limited by rows
	if r != 12 || c >= 40 {
		t.Fatalf("tall image %dx%d", c, r)
	}
	if c, r = Cells(0, 0, 40, 12); c != 1 || r != 1 {
		t.Fatal("empty size")
	}
}
