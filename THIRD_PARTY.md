# Third-party software

creampi is built on these libraries. Crush is studied for design only; none of its code is used.

| Module | Licence |
|---|---|
| The Go standard library and runtime | BSD-3-Clause |
| charm.land/bubbletea/v2, bubbles/v2, lipgloss/v2, glamour/v2 | MIT |
| github.com/charmbracelet/x/{ansi,conpty,exp/charmtone,exp/ordered,exp/slice,term,termios,vt,windows,xpty} | MIT |
| github.com/charmbracelet/ultraviolet, colorprofile | MIT |
| github.com/alecthomas/chroma/v2 | MIT |
| github.com/sahilm/fuzzy | MIT |
| github.com/aymanbagabas/go-udiff | BSD-3-Clause (Go authors) + MIT |
| github.com/atotto/clipboard | BSD-3-Clause |
| github.com/creack/pty | MIT |
| github.com/tidwall/gjson, sjson, pretty, match | MIT |
| golang.org/x/image, x/sys, x/text, x/sync, x/net | BSD-3-Clause |
| github.com/yuin/goldmark, goldmark-emoji | MIT |
| github.com/microcosm-cc/bluemonday, aymerick/douceur, gorilla/css | BSD-3-Clause / MIT |
| github.com/lucasb-eyer/go-colorful, mattn/go-runewidth, rivo/uniseg, clipperhouse/{displaywidth,uax29} | MIT |
| github.com/muesli/cancelreader, xo/terminfo, dlclark/regexp2/v2 | MIT |

## Downloaded by creampi

creampi does not contain these. It downloads them from their own publishers (GitHub releases and the npm registry) to the
user's computer, unchanged, with their licence files.

| Program or package | Licence |
|---|---|
| [Pi](https://github.com/earendil-works/pi) | MIT |
| pi-subagents, pi-lens, pi-memory, @vanillagreen/pi-session-manager, @parallel-web/pi-extension, @ff-labs/pi-fff | MIT |
| @gotgenes/pi-anthropic-auth, @ogulcancelik/pi-session-recall, @dietrichgebert/ponytail | MIT |
| Their dependencies | listed with versions in `internal/pack/files/pack-lock.json` |

## Contained in creampi

`internal/pack/files/tracing/` is a modified copy of the [Langfuse plugin for Pi](https://github.com/langfuse/pi-observability-plugin)
(MIT, Copyright (c) 2026 Langfuse GmbH; the licence is in that folder).

## Fonts and artwork

- The name in `assets/brand/social.svg` (and `social.png`) is drawn as outlines of
  [Maple Mono](https://github.com/subframe7536/maple-font) ExtraBold, licensed under the SIL Open Font License 1.1. No
  font file is included.
- The logo is an original drawing in the style of the logo of [oh-my-pi](https://github.com/can1357/oh-my-pi) (MIT).

## Colour schemes

The theme packs in `internal/ui/theme/packs/` are terminal colour schemes in Ghostty's theme format, taken from the
files Ghostty installs, which come from [iTerm2-Color-Schemes](https://github.com/mbadolato/iTerm2-Color-Schemes) (MIT).
The schemes are the work of their own projects: Catppuccin (MIT), Dracula (MIT), Everforest (MIT), GitHub's Primer
themes (MIT), Gruvbox (MIT/X11), Kanagawa (MIT), Nord (MIT), One Dark (MIT), Rosé Pine (MIT), Solarized (MIT) and
Tokyo Night (MIT). Only the colour values are used.

The iTerm2-Color-Schemes collection is distributed under this notice:

```text
MIT License

Copyright (c) 2011 to Present Mark Badolato

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
