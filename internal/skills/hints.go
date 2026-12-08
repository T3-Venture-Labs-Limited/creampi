package skills

import (
	"os"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// maxHintFile bounds how much of a template is read: the front matter is at the top.
const maxHintFile = 8 << 10

// FillArgumentHints sets ArgumentHint on prompt templates and skills from the
// `argument-hint` line of their file. Pi's get_commands does not send it. A file
// that cannot be read, or has no hint, leaves the command unchanged. Extension
// commands have no file to read.
func FillArgumentHints(cmds []pi.Command) []pi.Command {
	out := make([]pi.Command, len(cmds))
	copy(out, cmds)
	for i, c := range out {
		if c.ArgumentHint != "" || c.SourceInfo.Path == "" || (c.Source != "prompt" && c.Source != "skill") {
			continue
		}
		f, err := os.Open(c.SourceInfo.Path)
		if err != nil {
			continue
		}
		buf := make([]byte, maxHintFile)
		n, _ := f.Read(buf)
		f.Close()
		if meta, ok := ParseFrontMatter(string(buf[:n])); ok {
			out[i].ArgumentHint = meta.ArgumentHint
		}
	}
	return out
}
