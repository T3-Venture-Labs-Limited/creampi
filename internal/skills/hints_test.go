package skills

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

func hintCmd(name, source, path string) pi.Command {
	c := pi.Command{Name: name, Source: source}
	c.SourceInfo.Path = path
	return c
}

func TestFillArgumentHintsReadsTheTemplateFrontMatter(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "review.md")
	os.WriteFile(tpl, []byte("---\ndescription: Review staged changes\nargument-hint: \"[focus]\"\n---\nReview ${1}.\n"), 0o600)
	plain := filepath.Join(dir, "plain.md")
	os.WriteFile(plain, []byte("---\ndescription: x\n---\nbody"), 0o600)

	in := []pi.Command{
		hintCmd("review", "prompt", tpl),
		hintCmd("plain", "prompt", plain),
		hintCmd("gone", "prompt", filepath.Join(dir, "missing.md")), // unreadable: no hint, no error
		hintCmd("ponytail", "extension", tpl),                       // extensions have no file to read
	}
	got := FillArgumentHints(in)
	want := []string{"[focus]", "", "", ""}
	for i, c := range got {
		if c.ArgumentHint != want[i] {
			t.Errorf("%s: hint %q, want %q", c.Name, c.ArgumentHint, want[i])
		}
	}
	if in[0].ArgumentHint != "" {
		t.Error("the input slice was changed")
	}
}
