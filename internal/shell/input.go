package shell

import (
	"errors"

	"github.com/charmbracelet/x/ansi"
)

// Input is what to send to a program, in this order: text, keys, raw bytes,
// paste, and Enter when Submit is set.
type Input struct {
	Text   string
	Keys   []string // names such as "enter", "ctrl+c", "up"
	Hex    []string // raw bytes, "0x1b"
	Paste  string
	Submit bool
}

// Encode turns Input into the bytes to write. Paste is wrapped in bracketed-paste
// markers only when the program has switched that mode on.
func (s *Session) Encode(in Input) ([]byte, error) {
	var out []byte
	out = append(out, in.Text...)
	app := s.Mode(ansi.ModeCursorKeys)
	for _, k := range in.Keys {
		b, err := EncodeKey(k, app)
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	if len(in.Hex) > 0 {
		b, err := ParseHex(in.Hex)
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	if in.Paste != "" {
		if s.Mode(ansi.ModeBracketedPaste) {
			out = append(out, ansi.BracketedPasteStart...)
			out = append(out, in.Paste...)
			out = append(out, ansi.BracketedPasteEnd...)
		} else {
			out = append(out, in.Paste...)
		}
	}
	if in.Submit {
		out = append(out, '\r')
	}
	if len(out) == 0 {
		return nil, errors.New("nothing to send")
	}
	return out, nil
}

// Send writes input to the program.
func (s *Session) Send(in Input) error {
	b, err := s.Encode(in)
	if err != nil {
		return err
	}
	return s.write(b)
}

// WriteRaw writes bytes exactly as given (the takeover view's stdin).
func (s *Session) WriteRaw(p []byte) error { return s.write(p) }
