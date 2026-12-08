# creampi's logo

The logo is a π of whole blocks after oh-my-pi's: a cream bar that drips at both ends over two legs that are pink
above and teal below, like icing over a paper case. It is 12 columns by 5 rows in a terminal (two pixels a cell, so
12 by 10 pixels), and these files are drawn from the same grid, so they match the terminal exactly. The grid and its
colours are in `internal/ui/logo`; `scripts/brand.sh` draws the files. They are committed, so you only run it when
the logo changes.

| File | For |
|---|---|
| `mark.svg` | The logo on a transparent background, for a dark page |
| `mark-dark.svg`, `mark-light.svg` | The logo on a rounded dark or light tile, for an app icon or an avatar. On the light tile the cream is caramel and the pink and teal are deeper, so they stay readable |
| `mark-mono.svg` | One colour (black), for print and places that allow one colour |
| `png/mark-N.png` | `mark.svg` at 16, 32, 48, 64, 128, 256, 512 and 1024 pixels. Each logo pixel is a whole number of image pixels, so it stays sharp; at 16 pixels it is one for one |
| `png/tile-N.png` | The same on the dark tile |
| `favicon.ico` | The dark tile at 16, 32 and 48 pixels |
| `social.svg`, `social.png` | The 1280×640 picture for a repository's social preview (Settings, Social preview on GitHub): the logo, the name and what creampi is. The name is outlines, so it needs no font |

## Colours

| Part | Dark background | Light background |
|---|---|---|
| Bar and drips | `#FFF5EA`, deepening to `#FFE3C4` towards the bottom | `#D9A066`, deepening to `#C98B4E` |
| Legs, upper half (frosting) | `#F7A1BE` | `#D9668F` |
| Legs, lower half (case) | `#65C4C8` | `#2E959C` |
| Tile | `#16161E` | `#F4F1EC` |

## Making the files again

```sh
scripts/brand.sh
```

The SVGs, PNGs and `favicon.ico` come from `go run ./scripts/brand` and need nothing else. The social preview has a
name in it, so the script also needs `usvg` (installed with resvg) to turn the text into outlines, `rsvg-convert` to
draw `social.png`, and the Maple Mono ExtraBold font (set `BRAND_FONT` to its `.ttf` if `fc-match` does not find
it). Maple Mono is under the SIL Open Font License, which allows its letters in a logo.
