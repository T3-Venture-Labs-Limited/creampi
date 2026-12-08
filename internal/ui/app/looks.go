package app

import (
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/logo"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// logoLook is how the logo is drawn now. The background it sits on is the terminal's own (creampi
// paints none), so when the terminal has said whether it is light, that decides; until then, and for
// a terminal that does not answer, the theme's background does.
func (m *Model) logoLook() logo.Look {
	light := m.bgLight
	if !m.bgKnown {
		light = theme.IsLight(m.styles.T.Bg)
	}
	return logo.Look{Light: light, NoColor: m.noColor}
}
