package clip

import (
	"errors"
	"testing"
)

func fake(have map[string]bool, fail map[string]bool, got *[]string) Copier {
	return Copier{
		LookPath: func(n string) (string, error) {
			if have[n] {
				return "/bin/" + n, nil
			}
			return "", errors.New("not found")
		},
		Run: func(n string, _ []string, in string) error {
			*got = append(*got, n+":"+in)
			if fail[n] {
				return errors.New("boom")
			}
			return nil
		},
	}
}

func TestPrefersWlCopyThenXclipThenTerminal(t *testing.T) {
	var got []string
	if m := fake(map[string]bool{"wl-copy": true, "xclip": true}, nil, &got).Copy("hi"); m != WlCopy || got[0] != "wl-copy:hi" {
		t.Fatalf("%v %v", m, got)
	}
	got = nil
	if m := fake(map[string]bool{"xclip": true}, nil, &got).Copy("hi"); m != Xclip {
		t.Fatalf("%v", m)
	}
	got = nil
	if m := fake(nil, nil, &got).Copy("hi"); m != OSC52 || len(got) != 0 {
		t.Fatalf("no tools: %v %v", m, got)
	}
	got = nil
	if m := fake(map[string]bool{"wl-copy": true, "xclip": true}, map[string]bool{"wl-copy": true}, &got).Copy("x"); m != Xclip {
		t.Fatalf("failed wl-copy should fall through: %v", m)
	}
}

func TestMacUsesPbcopyAndNeverTheLinuxTools(t *testing.T) {
	var got []string
	c := fake(map[string]bool{"pbcopy": true, "wl-copy": true, "xclip": true}, nil, &got)
	c.GOOS = "darwin"
	if m := c.Copy("hi"); m != Pbcopy || len(got) != 1 || got[0] != "pbcopy:hi" {
		t.Fatalf("%v %v", m, got)
	}
	got = nil
	c = fake(map[string]bool{"wl-copy": true}, nil, &got)
	c.GOOS = "darwin"
	if m := c.Copy("hi"); m != OSC52 || len(got) != 0 {
		t.Fatalf("no pbcopy on a Mac must use the terminal: %v %v", m, got)
	}
}
