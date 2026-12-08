package layout

import (
	"image"
	"testing"
)

func in(w, h int) Input { return Input{W: w, H: h, EditorRows: 1, SidebarShown: true} }

func TestModes(t *testing.T) {
	cases := []struct {
		w, h int
		want Mode
	}{
		{160, 50, Wide}, {120, 30, Wide}, {119, 50, Compact}, {160, 29, Compact},
		{100, 40, Compact}, {60, 15, Compact}, {40, 10, Compact}, {50, 12, Compact}, {49, 60, Compact},
		{39, 40, TooSmall}, {100, 9, TooSmall}, {20, 5, TooSmall},
	}
	for _, c := range cases {
		if got := Compute(in(c.w, c.h)).Mode; got != c.want {
			t.Errorf("%dx%d: %v want %v", c.w, c.h, got, c.want)
		}
	}
}

func TestWideHasSidebarOnTheRight(t *testing.T) {
	l := Compute(in(160, 50))
	if l.Sidebar != image.Rect(102, 0, 160, 49) { // 150 columns and up: the wide sidebar, 58 columns
		t.Errorf("sidebar %v", l.Sidebar)
	}
	if l := Compute(in(149, 50)); l.Sidebar != image.Rect(117, 0, 149, 49) { // below that: 32 columns
		t.Errorf("sidebar at 149: %v", l.Sidebar)
	}
	if !l.Header.Empty() {
		t.Errorf("wide layout must not have a header: %v", l.Header)
	}
	if l.ModeLine != image.Rect(0, 49, 160, 50) {
		t.Errorf("mode line %v", l.ModeLine)
	}
	if l.Chat.Dx() != 102 || l.Editor.Dx() != 102 {
		t.Errorf("main column width: chat %d editor %d", l.Chat.Dx(), l.Editor.Dx())
	}
}

func TestCompactHasHeaderNoSidebar(t *testing.T) {
	l := Compute(in(100, 40))
	if l.Header != image.Rect(0, 0, 100, 1) || !l.Sidebar.Empty() {
		t.Errorf("header %v sidebar %v", l.Header, l.Sidebar)
	}
	if l.Chat.Min.Y != 1 || l.Chat.Dx() != 100 {
		t.Errorf("chat %v", l.Chat)
	}
}

func TestSidebarToggleInWide(t *testing.T) {
	i := in(160, 50)
	i.SidebarShown = false
	l := Compute(i)
	if !l.Sidebar.Empty() || l.Chat.Dx() != 160 || l.Header.Empty() {
		t.Errorf("sidebar hidden: %+v", l)
	}
}

func TestRegionsTileTheScreenWithoutOverlap(t *testing.T) {
	for _, c := range []Input{
		{W: 160, H: 50, EditorRows: 1, SidebarShown: true},
		{W: 160, H: 50, EditorRows: 7, QueueRows: 2, StatusRows: 1, SidebarShown: true},
		{W: 100, H: 40, EditorRows: 15, QueueRows: 1, StatusRows: 1},
		{W: 60, H: 15, EditorRows: 15, QueueRows: 3, StatusRows: 1},
		{W: 200, H: 60, EditorRows: 3, SidebarShown: true},
	} {
		l := Compute(c)
		rs := []image.Rectangle{l.Header, l.Chat, l.Queue, l.Above, l.Status, l.Editor, l.Below, l.Sidebar, l.ModeLine}
		area := 0
		for i, a := range rs {
			if !a.In(image.Rect(0, 0, c.W, c.H)) && !a.Empty() {
				t.Errorf("%+v: region %d out of screen: %v", c, i, a)
			}
			area += a.Dx() * a.Dy()
			for j := i + 1; j < len(rs); j++ {
				if !a.Intersect(rs[j]).Empty() {
					t.Errorf("%+v: regions %d and %d overlap: %v %v", c, i, j, a, rs[j])
				}
			}
		}
		if area != c.W*c.H {
			t.Errorf("%+v: regions cover %d of %d cells", c, area, c.W*c.H)
		}
		if l.Chat.Dy() < 3 {
			t.Errorf("%+v: chat squeezed to %d rows", c, l.Chat.Dy())
		}
	}
}

func TestDetailsPanelOnlyInCompact(t *testing.T) {
	i := in(100, 40)
	i.DetailsOpen = true
	l := Compute(i)
	// the panel takes the header's place, so it starts at the top, and is ten rows when there is room
	if l.Details.Empty() || l.Details.Min.Y != 0 || l.Details.Dy() != DetailsRows || l.Details.Dx() != 100 || !l.Header.In(l.Details) {
		t.Errorf("details %v header %v chat %v", l.Details, l.Header, l.Chat)
	}
	i = in(160, 50)
	i.DetailsOpen = true
	if !Compute(i).Details.Empty() {
		t.Error("wide layout with the sidebar has no details panel")
	}
}

func TestDetailsPanelLeavesTheChatOneRowOnASmallScreen(t *testing.T) {
	i := in(40, 10)
	i.DetailsOpen = true
	l := Compute(i)
	if l.Details.Dy() != 5 || l.Details.Min.Y != 0 {
		t.Errorf("at 40x10 the panel is 5 rows from the top: %v (chat %v)", l.Details, l.Chat)
	}
	if rest := l.Chat.Max.Y - l.Details.Max.Y; rest != 1 {
		t.Errorf("one row of the chat stays below it: %d (%v %v)", rest, l.Details, l.Chat)
	}
	// 100x30 has room for all ten rows
	i = in(100, 30)
	i.DetailsOpen = true
	if got := Compute(i).Details.Dy(); got != DetailsRows {
		t.Errorf("100x30: %d rows", got)
	}
}

func TestEditorGrowsThenChatKeepsMinimum(t *testing.T) {
	small := Compute(Input{W: 100, H: 40, EditorRows: 1})
	big := Compute(Input{W: 100, H: 40, EditorRows: 15})
	if big.Editor.Dy() != 17 || small.Editor.Dy() != 3 || big.Chat.Dy() >= small.Chat.Dy() {
		t.Errorf("editor %d/%d chat %d/%d", small.Editor.Dy(), big.Editor.Dy(), small.Chat.Dy(), big.Chat.Dy())
	}
}
