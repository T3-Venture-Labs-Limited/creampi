package diffview

import (
	"fmt"
	"image/color"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/aymanbagabas/go-udiff"
	"github.com/charmbracelet/x/ansi"
)

// Stop is one place the diff cursor can stand: a line of a unified diff, or a row of a side-by-side
// one (a removed line beside the added line that replaces it). A wrapped line is still one stop.
type Stop struct {
	Row, Rows int // the first row of the stop and how many rows its text takes
	Extra     int // rows after those that belong to the stop: its note
	Old, New  int // indexes into the lines of the removed and the added line the stop shows, or -1
}

// Line is the index of the line a note on this stop belongs to: the added line when the stop has
// one (a context line counts as added), else the removed line.
func (s Stop) Line() int {
	if s.New >= 0 {
		return s.New
	}
	return s.Old
}

func (s Stop) first() int {
	switch {
	case s.Old < 0:
		return s.New
	case s.New < 0:
		return s.Old
	}
	return min(s.Old, s.New)
}

// Options says how a diff is drawn beyond the palette.
type Options struct {
	Words  bool           // highlight the words that differ between a removed line and the added line it is paired with
	Wrap   bool           // wrap long lines instead of cutting them with …
	Search string         // mark this text in every line (lower case matches any case, a capital matches exactly)
	Notes  map[int]string // a note drawn under the stop that shows the line with this index (either line of a pair)
	Top    []string       // notes drawn before the first line
}

// Result is a drawn diff.
type Result struct {
	Rows      []string
	Stops     []Stop
	HunkRows  []int // for each mark: the row its line starts at
	HunkStops []int // for each mark: the first stop at or after its line
	Matches   []int // the stops that hold a search match, in order
}

// StopAtRow is the stop that row belongs to (its text or its note), or -1 when there is none.
func (r Result) StopAtRow(row int) int {
	best := -1
	for i, s := range r.Stops {
		if s.Row > row {
			break
		}
		best = i
		if row < s.Row+s.Rows+s.Extra {
			return i
		}
	}
	return best
}

type renderer struct {
	lines []Line
	width int
	p     Palette
	o     Options
	nw    int
	words map[int][]uint8 // cell classes by line index
	find  map[int][]uint8
	bgs   [4]string
	any   bool // some background can be drawn
}

const (
	clsNone  uint8 = iota
	clsDel         // a changed word of a removed line
	clsAdd         // a changed word of an added line
	clsMatch       // a search match
)

// Mix is b laid over a at strength t (0 gives a, 1 gives b). It is how a stronger background is made
// from a line's colour: the colour mixed into the theme's background.
func Mix(a, b color.Color, t float64) color.Color {
	if a == nil || b == nil {
		return nil
	}
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	mix := func(x, y uint32) uint8 { return uint8(float64(x>>8)*(1-t) + float64(y>>8)*t + 0.5) }
	return color.RGBA{mix(ar, br), mix(ag, bg), mix(ab, bb), 255}
}

func bgSeq(c color.Color) string {
	if c == nil {
		return ""
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r>>8, g>>8, b>>8)
}

// Render draws lines as a split or a unified diff. marks are the indexes of the lines that start a
// hunk (Gap lines, or 0), in order; Result says where each starts.
func Render(lines []Line, width int, split bool, p Palette, o Options, marks []int) Result {
	r := &renderer{lines: lines, width: max(width, 1), p: p, o: o, nw: NumWidth(lines)}
	r.bgs = [4]string{"", bgSeq(p.WordDel), bgSeq(p.WordAdd), bgSeq(p.Match)}
	r.prepare()
	var res Result
	for _, t := range o.Top {
		res.Rows = append(res.Rows, r.noteRows(t)...)
	}
	mark := func(i int) {
		for len(res.HunkRows) < len(marks) && marks[len(res.HunkRows)] <= i {
			row := len(res.Rows)
			if marks[len(res.HunkRows)] == 0 {
				row = 0
			}
			res.HunkRows = append(res.HunkRows, row)
		}
	}
	add := func(rows []string, old, nw int) {
		st := Stop{Row: len(res.Rows), Rows: len(rows), Old: old, New: nw}
		res.Rows = append(res.Rows, rows...)
		prev := -2 // a note may be on either line of a pair: the removed line's first, then the added line's
		for _, idx := range []int{old, nw} {
			if idx < 0 || idx == prev {
				continue
			}
			prev = idx
			if note := o.Notes[idx]; note != "" {
				nr := r.noteRows(note)
				st.Extra += len(nr)
				res.Rows = append(res.Rows, nr...)
			}
		}
		if r.hasMatch(old) || r.hasMatch(nw) {
			res.Matches = append(res.Matches, len(res.Stops))
		}
		res.Stops = append(res.Stops, st)
	}
	for i := 0; i < len(lines); {
		mark(i)
		l := lines[i]
		switch l.Sign {
		case Gap:
			if split {
				res.Rows = append(res.Rows, ansi.Truncate(gapText(l, p), r.width, ""))
			} else {
				res.Rows = append(res.Rows, ansi.Truncate(r.gutter(l)+gapText(l, p), r.width, "…"))
			}
			i++
		case Note:
			if split {
				res.Rows = append(res.Rows, ansi.Truncate(p.Faint.Render(" \\ "+l.Text), r.width, ""))
			} else {
				res.Rows = append(res.Rows, ansi.Truncate(r.gutter(l)+p.Faint.Render(" \\ "+l.Text), r.width, "…"))
			}
			i++
		case Context:
			if split {
				add(r.splitRows(i, i), i, i)
			} else {
				add(r.uniRows(i), i, i)
			}
			i++
		default:
			if !split {
				switch l.Sign {
				case Added:
					add(r.uniRows(i), -1, i)
				case Removed:
					add(r.uniRows(i), i, -1)
				default:
					// a sign this package does not know
				}
				i++
				continue
			}
			var dels, adds []int
			for i < len(lines) && lines[i].Sign == Removed {
				dels = append(dels, i)
				i++
			}
			for i < len(lines) && lines[i].Sign == Added {
				adds = append(adds, i)
				i++
			}
			if len(dels) == 0 && len(adds) == 0 { // a sign this package does not know: skip it
				i++
				continue
			}
			for k := 0; k < max(len(dels), len(adds)); k++ {
				d, a := -1, -1
				if k < len(dels) {
					d = dels[k]
				}
				if k < len(adds) {
					a = adds[k]
				}
				add(r.splitRows(d, a), d, a)
			}
		}
	}
	mark(len(lines))
	for len(res.HunkRows) < len(marks) {
		res.HunkRows = append(res.HunkRows, len(res.Rows))
	}
	for _, m := range marks {
		at := len(res.Stops) - 1
		for si, s := range res.Stops {
			if s.first() >= m {
				at = si
				break
			}
		}
		res.HunkStops = append(res.HunkStops, max(at, 0))
	}
	return res
}

// prepare works out the changed words and the search matches.
func (r *renderer) prepare() {
	r.any = r.bgs[clsDel] != "" || r.bgs[clsAdd] != "" || r.bgs[clsMatch] != ""
	if !r.any {
		return
	}
	if r.o.Words && (r.bgs[clsDel] != "" || r.bgs[clsAdd] != "") {
		r.words = pairWords(r.lines)
	}
	if r.o.Search != "" && r.bgs[clsMatch] != "" {
		r.find = map[int][]uint8{}
		for i, l := range r.lines {
			if l.Sign == Gap || l.Sign == Note {
				continue
			}
			if m := matchMask(l.Text, r.o.Search); m != nil {
				r.find[i] = m
			}
		}
	}
}

func (r *renderer) hasMatch(i int) bool {
	if i < 0 {
		return false
	}
	if r.o.Search == "" {
		return false
	}
	// a search that cannot be drawn (no colours) still finds its matches
	return matchMask(r.lines[i].Text, r.o.Search) != nil
}

// mask is the cell classes of line i's text: nil when nothing is to be drawn behind it.
func (r *renderer) mask(i int) []uint8 {
	if i < 0 || !r.any {
		return nil
	}
	w, f := r.words[i], r.find[i]
	switch {
	case w == nil:
		return f
	case f == nil:
		return w
	}
	out := make([]uint8, max(len(w), len(f)))
	copy(out, w)
	for k, c := range f {
		if c != clsNone {
			out[k] = c
		}
	}
	return out
}

// paint puts the background of each cell's class behind the cells of s. s may hold colour codes,
// which are kept; a background is drawn again after a code that clears it.
func paint(s string, cls []uint8, bgs [4]string) string {
	if len(cls) == 0 {
		return s
	}
	var sb strings.Builder
	cur, pos := clsNone, 0
	rs := []rune(s)
	for i := 0; i < len(rs); {
		ch := rs[i]
		if ch == 0x1b && i+1 < len(rs) && rs[i+1] == '[' {
			j := i + 2
			for j < len(rs) && (rs[j] < 0x40 || rs[j] > 0x7e) {
				j++
			}
			if j >= len(rs) {
				sb.WriteString(string(rs[i:]))
				break
			}
			sb.WriteString(string(rs[i : j+1]))
			if rs[j] == 'm' && cur != clsNone && clearsBackground(string(rs[i+2:j])) {
				sb.WriteString(bgs[cur])
			}
			i = j + 1
			continue
		}
		var c uint8
		if pos < len(cls) {
			c = cls[pos]
		}
		if c != cur {
			if c == clsNone || bgs[c] == "" {
				sb.WriteString("\x1b[49m")
				c = clsNone
			} else {
				sb.WriteString(bgs[c])
			}
			cur = c
		}
		sb.WriteRune(ch)
		pos += ansi.StringWidth(string(ch))
		i++
	}
	if cur != clsNone {
		sb.WriteString("\x1b[49m")
	}
	return sb.String()
}

// clearsBackground says whether the parameters of a colour code (the text between "\x1b[" and "m")
// reset the background: an empty list, 0 and 49 do. The numbers inside a 38 or 48 colour do not count.
func clearsBackground(params string) bool {
	if params == "" {
		return true
	}
	ps := strings.Split(params, ";")
	for i := 0; i < len(ps); i++ {
		switch ps[i] {
		case "", "0", "49":
			return true
		case "38", "48":
			if i+1 < len(ps) {
				if ps[i+1] == "2" {
					i += 4
				} else if ps[i+1] == "5" {
					i += 2
				}
			}
		}
	}
	return false
}

// Underlay draws row with bg behind every cell, padded to width, keeping the codes in it. It is
// how the cursor line is drawn: the rows are drawn once and the cursor moves without drawing them again.
func Underlay(row string, width int, bg color.Color, bold bool) string {
	if d := width - ansi.StringWidth(row); d > 0 {
		row += strings.Repeat(" ", d)
	}
	seq := bgSeq(bg)
	if bold {
		seq += "\x1b[1m"
	}
	if seq == "" {
		return row
	}
	var sb strings.Builder
	sb.WriteString(seq)
	rs := []rune(row)
	for i := 0; i < len(rs); {
		if rs[i] == 0x1b && i+1 < len(rs) && rs[i+1] == '[' {
			j := i + 2
			for j < len(rs) && (rs[j] < 0x40 || rs[j] > 0x7e) {
				j++
			}
			if j >= len(rs) {
				sb.WriteString(string(rs[i:]))
				break
			}
			sb.WriteString(string(rs[i : j+1]))
			if rs[j] == 'm' && clearsBackground(string(rs[i+2:j])) {
				sb.WriteString(seq)
			}
			i = j + 1
			continue
		}
		sb.WriteRune(rs[i])
		i++
	}
	sb.WriteString("\x1b[m")
	return sb.String()
}

// ---- changed words ----

type token struct{ start, end int } // rune indexes

func wordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// tokenize splits text into runs of letters, digits and underscores, runs of spaces, and single
// other characters.
func tokenize(rs []rune) []token {
	var out []token
	for i := 0; i < len(rs); {
		j := i + 1
		switch {
		case wordRune(rs[i]):
			for j < len(rs) && wordRune(rs[j]) {
				j++
			}
		case unicode.IsSpace(rs[i]):
			for j < len(rs) && unicode.IsSpace(rs[j]) {
				j++
			}
		}
		out = append(out, token{i, j})
		i = j
	}
	return out
}

const maxWordLine = 400

// changedTokens says which tokens of a are not in b, by diffing the two token lists.
func changedTokens(a, b []string) []bool {
	ja := strings.Join(a, "\n") + "\n"
	jb := strings.Join(b, "\n") + "\n"
	changed := make([]bool, len(a))
	off := make([]int, len(a)+1)
	for i, t := range a {
		off[i+1] = off[i] + len(t) + 1
	}
	for _, e := range udiff.Lines(ja, jb) {
		for i := range a {
			if off[i] < e.End && off[i+1] > e.Start {
				changed[i] = true
			}
		}
	}
	return changed
}

// wordMasks gives the cell classes of a removed line and the added line paired with it: the tokens
// that differ get clsDel on the removed line and clsAdd on the added one. A pair is left alone when a line is long or when most of it changed,
// since then the whole line is the change.
func wordMasks(oldText, newText string) (om, nm []uint8) {
	or, nr := []rune(oldText), []rune(newText)
	if len(or) > maxWordLine || len(nr) > maxWordLine {
		return nil, nil
	}
	ot, nt := tokenize(or), tokenize(nr)
	os, ns := make([]string, len(ot)), make([]string, len(nt))
	for i, t := range ot {
		os[i] = string(or[t.start:t.end])
	}
	for i, t := range nt {
		ns[i] = string(nr[t.start:t.end])
	}
	oc, nc := changedTokens(os, ns), changedTokens(ns, os)
	count := func(words []string, ch []bool) (total, changed int) {
		for i, w := range words {
			if strings.TrimSpace(w) == "" {
				continue
			}
			total++
			if ch[i] {
				changed++
			}
		}
		return
	}
	ototal, ochanged := count(os, oc)
	ntotal, nchanged := count(ns, nc)
	if ochanged == 0 && nchanged == 0 {
		return nil, nil
	}
	if ochanged*2 > ototal || nchanged*2 > ntotal {
		return nil, nil
	}
	build := func(rs []rune, toks []token, ch []bool, class uint8) []uint8 {
		var m []uint8
		pos := 0
		for i, t := range toks {
			w := ansi.StringWidth(string(rs[t.start:t.end]))
			if ch[i] {
				for len(m) < pos+w {
					m = append(m, clsNone)
				}
				for k := pos; k < pos+w; k++ {
					m[k] = class
				}
			}
			pos += w
		}
		return m
	}
	return build(or, ot, oc, clsDel), build(nr, nt, nc, clsAdd)
}

// pairWords pairs removed lines with the added lines that follow them, in order, as side by side
// does, and gives the changed words of each.
func pairWords(lines []Line) map[int][]uint8 {
	out := map[int][]uint8{}
	for i := 0; i < len(lines); {
		if lines[i].Sign != Removed {
			i++
			continue
		}
		var dels, adds []int
		for i < len(lines) && lines[i].Sign == Removed {
			dels = append(dels, i)
			i++
		}
		for i < len(lines) && lines[i].Sign == Added {
			adds = append(adds, i)
			i++
		}
		for k := 0; k < min(len(dels), len(adds)); k++ {
			om, nm := wordMasks(lines[dels[k]].Text, lines[adds[k]].Text)
			if om != nil { // a line that only gained words has nothing marked on its removed side
				out[dels[k]] = om
			}
			if nm != nil {
				out[adds[k]] = nm
			}
		}
	}
	return out
}

// ---- search ----

// smartCase says whether a search is case sensitive: it is when it holds a capital letter.
func smartCase(term string) bool { return term != strings.ToLower(term) }

// matchMask gives the cell classes of text with every match of term marked, or nil when there is none.
func matchMask(text, term string) []uint8 {
	if term == "" {
		return nil
	}
	hay, needle := text, term
	if !smartCase(term) {
		hay, needle = strings.ToLower(text), strings.ToLower(term)
	}
	if len(hay) != len(text) { // lower-casing changed the byte length: positions would not line up
		hay, needle = text, term
	}
	var m []uint8
	for from := 0; ; {
		k := strings.Index(hay[from:], needle)
		if k < 0 {
			break
		}
		start := from + k
		cs := ansi.StringWidth(text[:start])
		cw := ansi.StringWidth(text[start : start+len(needle)])
		for len(m) < cs+cw {
			m = append(m, clsNone)
		}
		for c := cs; c < cs+cw; c++ {
			m[c] = clsMatch
		}
		from = start + max(len(needle), 1)
	}
	return m
}

// ---- rows ----

type segment struct {
	text  string
	start int // the cell the segment starts at in the whole text
}

// wrapCells cuts text into segments of at most first cells, then rest cells each.
func wrapCells(text string, first, rest int) []segment {
	first, rest = max(first, 1), max(rest, 1)
	var out []segment
	var cur strings.Builder
	w, limit, start, pos := 0, first, 0, 0
	for _, ch := range text {
		cw := ansi.StringWidth(string(ch))
		if w+cw > limit && w > 0 {
			out = append(out, segment{cur.String(), start})
			cur.Reset()
			start, w, limit = pos, 0, rest
		}
		cur.WriteRune(ch)
		w += cw
		pos += cw
	}
	return append(out, segment{cur.String(), start})
}

func slice(m []uint8, from, n int) []uint8 {
	if from >= len(m) {
		return nil
	}
	return m[from:min(from+n, len(m))]
}

// paintAt paints row, whose text starts at cell textStart, with the classes of that text.
func (r *renderer) paintAt(row string, textStart int, m []uint8) string {
	if len(m) == 0 {
		return row
	}
	cls := make([]uint8, textStart, textStart+len(m))
	return paint(row, append(cls, m...), r.bgs)
}

func (r *renderer) gutter(l Line) string {
	if r.nw == 0 {
		return ""
	}
	return r.p.Faint.Render(pad(l.Old, r.nw)+" "+pad(l.New, r.nw)) + " "
}

// lineBg is the background of a whole line of this kind, or nil.
func (r *renderer) lineBg(sign rune) color.Color {
	switch sign {
	case Added:
		return r.p.LineAdd
	case Removed:
		return r.p.LineDel
	}
	return nil
}

// tint puts the line's background behind each of its rows, width cells wide.
func (r *renderer) tint(rows []string, sign rune, width int) []string {
	bg := r.lineBg(sign)
	if bg == nil {
		return rows
	}
	for i, row := range rows {
		rows[i] = Underlay(row, width, bg, false)
	}
	return rows
}

// uniRows draws line i as a unified row, or several when it wraps.
func (r *renderer) uniRows(i int) []string {
	return r.tint(r.uniPlain(i), r.lines[i].Sign, r.width)
}

func (r *renderer) uniPlain(i int) []string {
	l := r.lines[i]
	p := r.p
	gutter := r.gutter(l)
	gw := ansi.StringWidth(gutter)
	body := func(text string) string {
		switch l.Sign {
		case Added:
			return signed(p.Add, "+", text, p)
		case Removed:
			return signed(p.Del, "-", text, p)
		}
		if p.Hl != nil {
			return " " + p.Hl(text)
		}
		return p.Muted.Render(" " + text)
	}
	m := r.mask(i)
	if !r.o.Wrap {
		row := ansi.Truncate(gutter+body(l.Text), r.width, "…")
		return []string{r.paintAt(row, gw+1, m)}
	}
	room := max(r.width-gw-1, 1)
	var rows []string
	for k, seg := range wrapCells(l.Text, room, room) {
		var row string
		if k == 0 {
			row = gutter + body(seg.text)
		} else {
			row = strings.Repeat(" ", gw) + p.Faint.Render("↪")
			switch {
			case p.Hl != nil:
				row += p.Hl(seg.text)
			case l.Sign == Added:
				row += p.Add.Render(seg.text)
			case l.Sign == Removed:
				row += p.Del.Render(seg.text)
			default:
				row += p.Muted.Render(seg.text)
			}
		}
		row = ansi.Truncate(row, r.width, "…")
		rows = append(rows, r.paintAt(row, gw+1, slice(m, seg.start, room)))
	}
	return rows
}

// cell draws one side of a split row: the number, then the text, padded to the cell's width. It
// gives several rows when the text wraps.
func (r *renderer) cell(num, text string, st lipgloss.Style, m []uint8, half int, plainNum bool) []string {
	p := r.p
	gw := 0
	if r.nw > 0 {
		gw = r.nw + 1
	}
	room := max(half-r.nw-1, 1)
	style := func(t string) string {
		if p.Hl != nil {
			return p.Hl(t)
		}
		return st.Render(t)
	}
	number := func(plainRow bool) string {
		if r.nw == 0 {
			return ""
		}
		numStyle := p.Faint
		if p.Hl != nil && !plainRow {
			numStyle = st
		}
		return numStyle.Render(pad(num, r.nw)) + " "
	}
	one := func(g, t string, mm []uint8) string {
		t = ansi.Truncate(t, room, "…")
		fill := strings.Repeat(" ", max(room-ansi.StringWidth(t), 0))
		return r.paintAt(g+style(t)+fill, gw, mm) // the text may hold a cut mark; the classes clip to it
	}
	if !r.o.Wrap {
		return []string{one(number(plainNum), text, m)}
	}
	var rows []string
	for k, seg := range wrapCells(text, room, room) {
		g := number(plainNum)
		if k > 0 {
			g = strings.Repeat(" ", max(gw-1, 0)) + p.Faint.Render("↪")
			if r.nw == 0 {
				g = p.Faint.Render("↪")
			}
		}
		t := seg.text
		if k > 0 && r.nw == 0 {
			t = ansi.Truncate(t, max(room-1, 1), "")
		}
		fill := strings.Repeat(" ", max(room-ansi.StringWidth(t)-(ansi.StringWidth(g)-gw), 0))
		rows = append(rows, r.paintAt(g+style(t)+fill, ansi.StringWidth(g), slice(m, seg.start, room)))
	}
	return rows
}

const splitSep = " │ "

// splitRows draws a side-by-side row: the removed line on the left and the added line on the
// right (either may be missing), or a context line on both sides. A wrapped side keeps the pair level.
func (r *renderer) splitRows(oldIdx, newIdx int) []string {
	p := r.p
	half := max((r.width-ansi.StringWidth(splitSep))/2, 10)
	gw := 0
	if r.nw > 0 {
		gw = r.nw + 1
	}
	cellW := gw + max(half-r.nw-1, 1)
	blank := strings.Repeat(" ", cellW)
	rail := p.Faint.Render(splitSep)
	var left, right []string
	switch {
	case oldIdx >= 0 && newIdx >= 0 && r.lines[oldIdx].Sign == Context:
		l := r.lines[oldIdx]
		m := r.mask(oldIdx)
		left = r.cell(l.Old, l.Text, p.Muted, m, half, true)
		right = r.cell(l.New, l.Text, p.Muted, m, half, true)
	default:
		if oldIdx >= 0 {
			l := r.lines[oldIdx]
			left = r.tint(r.cell(l.Old, l.Text, p.Del, r.mask(oldIdx), half, false), l.Sign, cellW)
		}
		if newIdx >= 0 {
			l := r.lines[newIdx]
			right = r.tint(r.cell(l.New, l.Text, p.Add, r.mask(newIdx), half, false), l.Sign, cellW)
		}
	}
	n := max(len(left), len(right), 1)
	rows := make([]string, n)
	for k := range rows {
		lc, rc := blank, blank
		if k < len(left) {
			lc = left[k]
		}
		if k < len(right) {
			rc = right[k]
		}
		rows[k] = ansi.Truncate(lc+rail+rc, r.width, "")
	}
	return rows
}

// noteRows draws a note: "▎ text" wrapped to the width, one row per piece.
func (r *renderer) noteRows(text string) []string {
	room := max(r.width-2, 1)
	var rows []string
	for _, seg := range wrapCells(text, room, room) {
		rows = append(rows, ansi.Truncate(r.p.Note.Render("▎ "+seg.text), r.width, "…"))
	}
	return rows
}
