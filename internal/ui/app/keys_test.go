package app

import (
	"image"

	tea "charm.land/bubbletea/v2"
)

// keyPress builds the message Bubble Tea sends for a key string.
func keyPress(k string) tea.KeyPressMsg {
	switch k {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "f1":
		return tea.KeyPressMsg{Code: tea.KeyF1}
	case "ctrl+d":
		return tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	case "alt+delete":
		return tea.KeyPressMsg{Code: tea.KeyDelete, Mod: tea.ModAlt}
	case "ctrl+/":
		return tea.KeyPressMsg{Code: '/', Mod: tea.ModCtrl}
	}
	r := []rune(k)
	return tea.KeyPressMsg{Code: r[0], Text: k}
}

func image_pt(x, y int) image.Point { return image.Pt(x, y) }
