#!/usr/bin/env python3
"""Turn `tmux capture-pane -e -p` output into a standalone HTML page, for README screenshots.

usage: ansi2html.py CAPTURE.txt OUT.html [--font "Font Name"] [--size 15] [--bg "#11111b"] [--fg "#cdd6f4"]
                   [--scheme THEME_FILE] [--rows N] [--cursor X,Y]
Handles bold, dim, italic, underline, reverse, the 16 colours, the 256-colour cube and truecolor.
--scheme takes the 16 colours, the background and the foreground from a terminal colour scheme in Ghostty's format
(the files in internal/ui/theme/packs), as a terminal with that scheme would draw them; --bg and --fg still win.
--rows pads the page to that many rows, so a picture always has the terminal's full height.
--cursor draws the terminal's cursor as a reversed cell at column X, row Y (from 0, as tmux reports them).
"""
import html, re, sys

ANSI16 = ["#45475a", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#f5c2e7", "#94e2d5", "#bac2de",
          "#585b70", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#f5c2e7", "#94e2d5", "#a6adc8"]

def color256(n):
    if n < 16:
        return ANSI16[n]
    if n < 232:
        n -= 16
        r, g, b = n // 36, (n // 6) % 6, n % 6
        f = lambda v: 0 if v == 0 else 55 + 40 * v
        return "#%02x%02x%02x" % (f(r), f(g), f(b))
    v = 8 + (n - 232) * 10
    return "#%02x%02x%02x" % (v, v, v)

SGR = re.compile(r"\x1b\[([0-9;:]*)m")
OTHER = re.compile(r"\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()][A-Z0-9]")

def parse_line(line):
    style: dict = {"fg": None, "bg": None, "bold": False, "dim": False, "italic": False, "underline": False, "reverse": False}
    cells, pos = [], 0
    line = OTHER.sub(lambda m: m.group(0) if m.group(0).endswith("m") and m.group(0).startswith("\x1b[") else "", line)
    while pos < len(line):
        m = SGR.match(line, pos)
        if m:
            codes = [int(c) if c else 0 for c in re.split(r"[;:]", m.group(1))] or [0]
            i = 0
            while i < len(codes):
                c = codes[i]
                if c == 0: style.update(fg=None, bg=None, bold=False, dim=False, italic=False, underline=False, reverse=False)
                elif c == 1: style["bold"] = True
                elif c == 2: style["dim"] = True
                elif c == 3: style["italic"] = True
                elif c == 4: style["underline"] = True
                elif c == 7: style["reverse"] = True
                elif c == 22: style["bold"] = style["dim"] = False
                elif c == 23: style["italic"] = False
                elif c == 24: style["underline"] = False
                elif c == 27: style["reverse"] = False
                elif 30 <= c <= 37: style["fg"] = ANSI16[c - 30]
                elif 90 <= c <= 97: style["fg"] = ANSI16[c - 90 + 8]
                elif 40 <= c <= 47: style["bg"] = ANSI16[c - 40]
                elif 100 <= c <= 107: style["bg"] = ANSI16[c - 100 + 8]
                elif c == 39: style["fg"] = None
                elif c == 49: style["bg"] = None
                elif c in (38, 48):
                    key = "fg" if c == 38 else "bg"
                    if i + 1 < len(codes) and codes[i + 1] == 5 and i + 2 < len(codes):
                        style[key] = color256(codes[i + 2]); i += 2
                    elif i + 1 < len(codes) and codes[i + 1] == 2 and i + 4 < len(codes):
                        style[key] = "#%02x%02x%02x" % tuple(codes[i + 2:i + 5]); i += 4
                i += 1
            pos = m.end()
            continue
        ch = line[pos]
        pos += 1
        if ch == "\x1b":
            continue
        cells.append((ch, dict(style)))
    return cells

def render(cells, default_fg, default_bg):
    out, run, cur = [], [], None
    def flush():
        if run:
            text = html.escape("".join(run))
            if cur is None: out.append(text)
            else: out.append('<span style="%s">%s</span>' % (cur, text))
    for ch, st in cells:
        fg, bg = st["fg"], st["bg"]
        if st["reverse"]:
            fg, bg = bg or default_bg, fg or default_fg
        css = []
        if fg: css.append("color:" + fg)
        if bg: css.append("background:" + bg)
        if st["bold"]: css.append("font-weight:700")
        if st["dim"]: css.append("opacity:.6")
        if st["italic"]: css.append("font-style:italic")
        if st["underline"]: css.append("text-decoration:underline")
        key = ";".join(css) or None
        if key != cur:
            flush(); run.clear(); cur = key
        run.append(ch)
    flush()
    return "".join(out)

def read_scheme(path):
    """The palette, background and foreground of a Ghostty-format colour scheme."""
    out = {}
    with open(path, encoding="utf-8") as fh:
        text = fh.read()
    for line in text.splitlines():
        key, _, value = (part.strip() for part in line.partition("="))
        if key == "palette":
            n, _, colour = value.partition("=")
            if n.strip().isdigit() and int(n) < 16:
                ANSI16[int(n)] = colour.strip()
        elif key in ("background", "foreground"):
            out[key] = value
    return out

def main():
    args = sys.argv[1:]
    opts: dict = {"--font": "MonaspiceNe Nerd Font Mono", "--size": "15", "--bg": None, "--fg": None, "--scheme": None, "--rows": "0", "--cursor": None}
    pos = []
    i = 0
    while i < len(args):
        if args[i] in opts: opts[args[i]] = args[i + 1]; i += 2
        else: pos.append(args[i]); i += 1
    src, dst = pos
    scheme = read_scheme(opts["--scheme"]) if opts["--scheme"] else {}
    opts["--bg"] = opts["--bg"] or scheme.get("background", "#11111b")
    opts["--fg"] = opts["--fg"] or scheme.get("foreground", "#cdd6f4")
    lines = open(src, encoding="utf-8").read().rstrip("\n").split("\n")
    lines += [""] * (int(opts["--rows"]) - len(lines))
    rows = [parse_line(line) for line in lines]
    if opts["--cursor"]:
        x, y = (int(v) for v in opts["--cursor"].split(","))
        if y < len(rows):
            row = rows[y]
            row += [(" ", {"fg": None, "bg": None, "bold": False, "dim": False, "italic": False, "underline": False,
                           "reverse": False})] * (x + 1 - len(row))
            ch, st = row[x]
            row[x] = (ch, dict(st, reverse=not st["reverse"]))
    body = "\n".join(render(r, opts["--fg"], opts["--bg"]) for r in rows)
    page = f"""<!doctype html><meta charset="utf-8"><body style="margin:0;background:{opts['--bg']}">
<pre style="margin:0;padding:18px 22px;color:{opts['--fg']};background:{opts['--bg']};font:{opts['--size']}px/1.25 '{opts['--font']}','JetBrains Mono','DejaVu Sans Mono',monospace;display:inline-block">{body}</pre>"""
    open(dst, "w", encoding="utf-8").write(page)

main()
