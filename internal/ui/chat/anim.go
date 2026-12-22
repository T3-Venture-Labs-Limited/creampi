package chat

import (
	"charm.land/lipgloss/v2"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// Animated is implemented by items that change with the clock (a running
// spinner, a thinking label with an elapsed timer).
type Animated interface{ Animating() bool }

// Clock is the single animation clock (design D11). The app advances it with
// one 50 ms tick that runs only while a visible item is Animating, so every
// spinner on screen shares one beat and an idle chat costs nothing.
type Clock struct {
	frame int
	// Now is replaceable so tests can control elapsed-time labels.
	Now   func() time.Time
	spin  []string   // pre-rendered spinner frames
	scr   [][]string // pre-rendered scramble glyphs: [position][glyph], each in its place on the gradient
	still string     // the static running icon
	// Reduced makes the spinner a static icon and the label unanimated.
	Reduced bool
	// Density is the tool-output density the rows draw with (a setting). Changing
	// it needs List.Invalidate.
	Density Density
	// ShowReasoning is Pi's hideThinkingBlock turned round: reasoning text is shown
	// as it is written, unless the row's own toggle opens or closes it.
	ShowReasoning bool
	// Cwd and Home are the folders paths are shown against: a file under the working folder by its path in it.
	Cwd, Home string
	st        *theme.Styles
}

var spinnerRunes = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// NewClock pre-renders the spinner frames with the theme's primary colour.
func NewClock(st *theme.Styles) *Clock {
	c := &Clock{Now: time.Now, st: st}
	c.Rebuild()
	return c
}

// Rebuild re-renders the spinner frames after the styles changed.
func (c *Clock) Rebuild() {
	c.spin = c.spin[:0]
	stops := theme.Blend(len(spinnerRunes), c.st.T.Primary, c.st.T.Secondary)
	for i, r := range spinnerRunes {
		c.spin = append(c.spin, lipgloss.NewStyle().Foreground(stops[i]).Render(r))
	}
	c.still = c.st.Primary.Render("●")

	c.scr = c.scr[:0]
	pos := theme.Blend(ScrambleWidth, c.st.T.Primary, c.st.T.Secondary)
	for _, col := range pos {
		style := lipgloss.NewStyle().Foreground(col)
		row := make([]string, len(scrambleRunes))
		for i, r := range scrambleRunes {
			row[i] = style.Render(string(r))
		}
		c.scr = append(c.scr, row)
	}
}

// ScrambleWidth is how many glyphs the working label cycles through.
const ScrambleWidth = 10

// scrambleRunes are the glyphs the working label cycles through: hexadecimal digits
// and some punctuation, as in Crush's loading animation.
var scrambleRunes = []rune("0123456789abcdefABCDEF~!@#$%^&*+=_")

// Scramble is the run of cycling glyphs the working row shows, each coloured along the
// theme's primary-to-secondary gradient. Every position changes at its own rate (ten, five
// or three and a third times a second), so the run shimmers instead of flickering all at
// once. It is a lookup in glyphs drawn when the theme was built. Under reduced motion it is
// empty: the row shows plain text.
func (c *Clock) Scramble() string {
	if c.Reduced || len(c.scr) == 0 {
		return ""
	}
	step := c.frame / 2
	var sb strings.Builder
	for i := range c.scr {
		s := step / (1 + i%3)
		h := uint32(i+1)*2654435761 ^ uint32(s+1)*40503
		h ^= h >> 15
		sb.WriteString(c.scr[i][int(h%uint32(len(scrambleRunes)))])
	}
	return sb.String()
}

// Dots is the working label's trailing dots, from none to three, padded to three
// so the timer after it does not move. Static under reduced motion.
func (c *Clock) Dots() string {
	if c.Reduced {
		return "…"
	}
	n := (c.frame / 8) % 4
	return strings.Repeat(".", n) + strings.Repeat(" ", 3-n)
}

// Tick advances the clock one frame (called by the app on each frameMsg).
func (c *Clock) Tick() { c.frame++ }

// Frame is the current frame number.
func (c *Clock) Frame() int { return c.frame }

// Spinner is the current spinner glyph, already styled. Spinner frames advance
// every 2 ticks (10 fps) so the 20 fps tick still looks calm.
func (c *Clock) Spinner() string {
	if c.Reduced {
		return c.still
	}
	return c.spin[(c.frame/2)%len(c.spin)]
}

// Shimmer renders a label with a bright spot that travels along it.
func (c *Clock) Shimmer(label string) string {
	if c.Reduced {
		return c.st.Subtle.Render(label)
	}
	rs := []rune(label)
	if len(rs) == 0 {
		return ""
	}
	at := (c.frame / 2) % (len(rs) + 6)
	var sb strings.Builder
	for i, r := range rs {
		switch d := i - at; {
		case d == 0:
			sb.WriteString(c.st.Base.Render(string(r)))
		case d == -1 || d == 1:
			sb.WriteString(c.st.Subtle.Render(string(r)))
		default:
			sb.WriteString(c.st.Muted.Render(string(r)))
		}
	}
	return sb.String()
}

// Elapsed formats a duration the way tool rows and thinking labels show it.
func Elapsed(d time.Duration) string {
	switch {
	case d < 0:
		return ""
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < 10*time.Second:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// Live formats a running timer in whole seconds ("3s", "1m05s"), so the label
// changes once a second rather than every frame.
func Live(d time.Duration) string {
	if d < time.Second {
		return "0s"
	}
	d = d.Truncate(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return Elapsed(d)
}

// abs is a tool's path as an absolute one, when the working folder is known.
func (c *Clock) abs(p string) string {
	switch {
	case c == nil:
	case c.Home != "" && strings.HasPrefix(p, "~/"):
		return filepath.Join(c.Home, p[2:])
	case !filepath.IsAbs(p) && c.Cwd != "":
		return filepath.Join(c.Cwd, p)
	}
	return filepath.Clean(p)
}

// shortPath is a path as the user would name it: by its place in the working folder, else under ~, else whole.
func (c *Clock) shortPath(p string) string {
	if c == nil || !filepath.IsAbs(p) {
		return p
	}
	if c.Cwd != "" && c.Cwd != c.Home {
		if r, err := filepath.Rel(c.Cwd, p); err == nil && r != ".." && !strings.HasPrefix(r, "../") {
			return r
		}
	}
	if c.Home != "" {
		if r, ok := strings.CutPrefix(p, c.Home+"/"); ok {
			return "~/" + r
		}
	}
	return p
}
